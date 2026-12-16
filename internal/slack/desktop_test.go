package slack

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// encryptCookie is Chromium's side of decryptCookie.
func encryptCookie(t *testing.T, key []byte, host, value string) []byte {
	sum := sha256.Sum256([]byte(host))
	plain := append(sum[:], value...)
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	plain = append(plain, bytes.Repeat([]byte{byte(pad)}, pad)...)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, bytes.Repeat([]byte{' '}, aes.BlockSize)).CryptBlocks(out, plain)
	return append([]byte("v10"), out...)
}

func TestDecryptCookie(t *testing.T) {
	key, _ := pbkdf2.Key(sha1.New, "secret", []byte("saltysalt"), 1003, 16)
	enc := encryptCookie(t, key, ".slack.com", "xoxd-abc%2Fdef")
	got, err := decryptCookie(enc, key, 24, ".slack.com")
	if err != nil || got != "xoxd-abc%2Fdef" {
		t.Fatalf("got %q, %v", got, err)
	}
	wrong, _ := pbkdf2.Key(sha1.New, "nope", []byte("saltysalt"), 1003, 16)
	if v, err := decryptCookie(enc, wrong, 24, ".slack.com"); err == nil && v == "xoxd-abc%2Fdef" {
		t.Fatal("the wrong key shouldn't decrypt it")
	}
}

func TestSessionFromReadsTheWorkspacePage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Cookie"), "d=xoxd-1") {
			_, _ = w.Write([]byte(`<html>sign in</html>`))
			return
		}
		_, _ = w.Write([]byte(`<script>var boot = {"team_id":"T1","api_token":"xoxc-123-456-abc","x":1}</script>`))
	}))
	defer srv.Close()
	s, err := sessionFrom(srv.URL+"/", map[string]string{"d": "xoxd-1", "d-s": "99", "utm": "ignored"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Token != "xoxc-123-456-abc" || s.Cookie != "xoxd-1" || strings.Contains(s.Jar, "utm") || !strings.Contains(s.Jar, "d-s=99") {
		t.Fatalf("got %+v", s)
	}
	if _, err := sessionFrom(srv.URL+"/", map[string]string{"d": "other"}); err == nil {
		t.Fatal("cookies that aren't signed in shouldn't make a session")
	}
}
