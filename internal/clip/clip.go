// Package clip reads images off the clipboard, which terminals don't paste:
// they only ever send text.
package clip

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrNone is a clipboard with no image on it.
var ErrNone = errors.New("no image on the clipboard")

// Image is the image on the clipboard, as PNG.
func Image() ([]byte, error) {
	switch runtime.GOOS {
	case "darwin":
		return macImage()
	case "linux":
		for _, try := range [][]string{{"wl-paste", "--no-newline", "--type", "image/png"}, {"xclip", "-selection", "clipboard", "-t", "image/png", "-o"}} {
			if _, err := exec.LookPath(try[0]); err != nil {
				continue
			}
			if out, err := exec.Command(try[0], try[1:]...).Output(); err == nil && isPNG(out) {
				return out, nil
			}
		}
	}
	return nil, ErrNone
}

func macImage() ([]byte, error) {
	dir, err := os.MkdirTemp("", "slk-paste")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "clip.png")
	script := []string{
		"try",
		"set d to (the clipboard as «class PNGf»)",
		"on error",
		`return "none"`,
		"end try",
		`set f to open for access (POSIX file "` + path + `") with write permission`,
		"set eof f to 0",
		"write d to f",
		"close access f",
		`return "ok"`,
	}
	var args []string
	for _, l := range script {
		args = append(args, "-e", l)
	}
	out, err := exec.Command("osascript", args...).Output()
	if err != nil || strings.TrimSpace(string(out)) != "ok" {
		return nil, ErrNone
	}
	b, err := os.ReadFile(path)
	if err != nil || !isPNG(b) {
		return nil, ErrNone
	}
	return b, nil
}

func isPNG(b []byte) bool { return len(b) > 8 && string(b[:8]) == "\x89PNG\r\n\x1a\n" }

// PastedPath is the file a paste names, if it's one: what dropping a file
// on a terminal types (maybe quoted, maybe with its spaces escaped).
func PastedPath(text string) (string, bool) {
	p := strings.TrimSpace(text)
	if p == "" || strings.Contains(p, "\n") {
		return "", false
	}
	if len(p) > 1 && (p[0] == '\'' || p[0] == '"') && p[len(p)-1] == p[0] {
		p = p[1 : len(p)-1]
	}
	p = strings.ReplaceAll(p, `\ `, " ")
	p = strings.TrimPrefix(p, "file://")
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		p = filepath.Join(home, p[2:])
	}
	if !filepath.IsAbs(p) {
		return "", false
	}
	if st, err := os.Stat(p); err != nil || st.IsDir() {
		return "", false
	}
	return p, true
}
