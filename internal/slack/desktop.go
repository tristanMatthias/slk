package slack

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Getting the browser session (see Session) without anyone copying
// anything: from the Slack desktop app if it's installed and signed in
// (FromDesktop), or by signing in in a browser window slk opens
// (FromBrowser). Either way, the token comes from the workspace's own page
// with those cookies (tokenFor), and is checked against the workspace slk
// is signed in to.

// sessionCookies are Slack's own sign-in cookies; the rest are analytics.
var sessionCookies = map[string]bool{"d": true, "d-s": true, "b": true, "x": true, "lc": true, "ec": true, "dbd": true, "uc": true}

// ErrNoDesktop is no Slack desktop app (signed in) to take the session from.
var ErrNoDesktop = errors.New("the Slack desktop app isn't installed or signed in here")

// desktopDirs are where the desktop app keeps its data.
func desktopDirs() []string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		return []string{
			filepath.Join(home, "Library/Application Support/Slack"),
			filepath.Join(home, "Library/Containers/com.tinyspeck.slackmacgap/Data/Library/Application Support/Slack"),
		}
	case "linux":
		return []string{filepath.Join(home, ".config/Slack"), filepath.Join(home, "snap/slack/current/.config/Slack"), filepath.Join(home, ".var/app/com.slack.Slack/config/Slack")}
	}
	return nil
}

// FromDesktop takes the session from the Slack desktop app, for the
// workspace at teamURL (https://team.slack.com/). On a Mac, the first time,
// macOS asks whether slk may use "Slack Safe Storage", the key the app
// keeps its cookies under.
func FromDesktop(teamURL string) (Session, error) {
	for _, dir := range desktopDirs() {
		db := filepath.Join(dir, "Cookies")
		if _, err := os.Stat(db); err != nil {
			continue
		}
		jar, err := desktopCookies(db)
		if err != nil {
			return Session{}, err
		}
		if jar["d"] == "" {
			continue
		}
		return sessionFrom(teamURL, jar)
	}
	return Session{}, ErrNoDesktop
}

// desktopCookies reads and decrypts the app's slack.com cookies.
func desktopCookies(db string) (map[string]string, error) {
	tmp, err := os.MkdirTemp("", "slk-cookies")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	cp := filepath.Join(tmp, "Cookies") // a copy: the app may have it open
	if err := copyFile(db, cp); err != nil {
		return nil, err
	}
	out, err := exec.Command("sqlite3", "-readonly", "-separator", "|", cp,
		"select value from meta where key='version';",
		"select host_key, name, hex(encrypted_value), value from cookies where host_key like '%slack.com';").Output()
	if err != nil {
		return nil, fmt.Errorf("reading the desktop app's cookies (needs sqlite3): %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) == 0 {
		return nil, ErrNoDesktop
	}
	version, _ := strconv.Atoi(strings.TrimSpace(lines[0]))
	var key []byte
	jar := map[string]string{}
	for _, l := range lines[1:] {
		f := strings.SplitN(l, "|", 4)
		if len(f) < 4 || !sessionCookies[f[1]] {
			continue
		}
		host, name, encHex, plain := f[0], f[1], f[2], f[3]
		if plain != "" {
			jar[name] = plain
			continue
		}
		enc, err := hex.DecodeString(encHex)
		if err != nil || len(enc) < 3 {
			continue
		}
		if key == nil {
			if key, err = safeStorageKey(string(enc[:3])); err != nil {
				return nil, err
			}
		}
		v, err := decryptCookie(enc, key, version, host)
		if err != nil {
			return nil, err
		}
		jar[name] = v
	}
	return jar, nil
}

// safeStorageKey is the key Chromium (and so the Slack app) encrypts
// cookies with: from the Keychain on a Mac, the desktop's keyring (or
// Chromium's well-known fallback) on Linux.
func safeStorageKey(prefix string) ([]byte, error) {
	pass, iter := []byte("peanuts"), 1 // Linux v10
	switch runtime.GOOS {
	case "darwin":
		out, err := exec.Command("security", "find-generic-password", "-w", "-s", "Slack Safe Storage").Output()
		if err != nil {
			return nil, errors.New(`macOS didn't let slk use "Slack Safe Storage" (choose Always Allow when it asks)`)
		}
		pass, iter = bytes.TrimSpace(out), 1003
	case "linux":
		if prefix == "v11" {
			out, err := exec.Command("secret-tool", "lookup", "application", "Slack").Output()
			if err != nil {
				return nil, errors.New("couldn't read Slack's key from the keyring (needs secret-tool)")
			}
			pass = bytes.TrimSpace(out)
		}
	}
	return pbkdf2.Key(sha1.New, string(pass), []byte("saltysalt"), iter, 16)
}

// decryptCookie undoes Chromium's cookie encryption: "v10"/"v11", then
// AES-128-CBC with an IV of spaces. Since version 24 the value starts with
// a hash of the cookie's host, which isn't part of it.
func decryptCookie(enc, key []byte, version int, host string) (string, error) {
	enc = enc[3:]
	if len(enc) == 0 || len(enc)%aes.BlockSize != 0 {
		return "", errors.New("a desktop cookie isn't in a form slk knows")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	out := make([]byte, len(enc))
	cipher.NewCBCDecrypter(block, bytes.Repeat([]byte{' '}, aes.BlockSize)).CryptBlocks(out, enc)
	pad := int(out[len(out)-1])
	if pad < 1 || pad > aes.BlockSize || pad > len(out) {
		return "", errors.New(`couldn't decrypt the desktop app's cookies: the key from "Slack Safe Storage" didn't fit`)
	}
	out = out[:len(out)-pad]
	if version >= 24 && len(out) >= 32 {
		out = out[32:]
	}
	return string(out), nil
}

var apiTokenRE = regexp.MustCompile(`"api_token":"(xoxc-[a-zA-Z0-9-]+)"`)

// sessionFrom finishes a session from its cookies: the token is on the
// workspace's own page, as it is for Slack in a browser.
func sessionFrom(teamURL string, jar map[string]string) (Session, error) {
	if teamURL == "" {
		return Session{}, errors.New("don't know your workspace's address yet: sign in first (slk login)")
	}
	var parts []string
	for name := range sessionCookies {
		if v := jar[name]; v != "" {
			parts = append(parts, name+"="+v)
		}
	}
	header := strings.Join(parts, "; ")
	req, err := http.NewRequest(http.MethodGet, strings.TrimSuffix(teamURL, "/")+"/", nil)
	if err != nil {
		return Session{}, err
	}
	req.Header.Set("Cookie", header)
	req.Header.Set("User-Agent", browserUA)
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return Session{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	m := apiTokenRE.FindSubmatch(body)
	if m == nil {
		return Session{}, errors.New("those cookies aren't signed in to " + teamURL + " (signed out, or a different workspace)")
	}
	return Session{Token: string(m[1]), Cookie: jar["d"], Jar: header, URL: teamURL}, nil
}

const browserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

func copyFile(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, b, 0o600)
}
