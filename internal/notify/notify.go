// Package notify puts desktop notifications up, through the terminal when it
// can (OSC 9 or kitty's OSC 99, so a click brings the terminal forward), or
// the system's notifier otherwise.
package notify

import (
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
)

// Note is one notification. Group is what a newer one replaces, where the
// notifier supports it (the conversation, so a busy one doesn't pile up).
// Link is the Slack link of the message, opened when it's clicked.
type Note struct{ Title, Subtitle, Body, Group, Link string }

// How a notification is shown.
const (
	Off      = "off"
	Terminal = "terminal" // OSC 9
	Kitty    = "kitty"    // OSC 99
	System   = "system"   // slk.app on a Mac (else terminal-notifier or osascript), notify-send on Linux
)

// Method is how this terminal shows them: SLK_NOTIFY if set, else what the
// terminal is known to support, else the system's notifier.
func Method() string {
	if m := os.Getenv("SLK_NOTIFY"); m != "" {
		return m
	}
	if os.Getenv("TMUX") != "" { // tmux swallows OSC notifications
		return System
	}
	if os.Getenv("KITTY_WINDOW_ID") != "" || os.Getenv("TERM") == "xterm-kitty" {
		return Kitty
	}
	switch os.Getenv("TERM_PROGRAM") {
	case "iTerm.app", "WezTerm", "ghostty":
		return Terminal
	}
	return System
}

// Send shows n the given way.
func Send(n Note, how string) tea.Cmd {
	title := clean(n.Title)
	if n.Subtitle != "" {
		title += " · " + clean(n.Subtitle)
	}
	body := clean(n.Body)
	n = Note{Title: clean(n.Title), Subtitle: clean(n.Subtitle), Body: body, Group: n.Group, Link: n.Link}
	switch how {
	case Off, "":
		return nil
	case Terminal:
		return tea.Raw("\x1b]9;" + title + ": " + body + "\x07")
	case Kitty:
		return tea.Raw("\x1b]99;i=slk:d=0;" + title + "\x1b\\" + "\x1b]99;i=slk:d=1:p=body;" + body + "\x1b\\")
	}
	return func() tea.Msg {
		if cmd := system(n); cmd != nil {
			_ = cmd.Run() // a notification that can't show isn't worth a toast
		}
		return nil
	}
}

// system is the command that shows n on this OS, or nil.
func system(n Note) *exec.Cmd {
	switch runtime.GOOS {
	case "darwin":
		if exe, err := macApp(); err == nil {
			return exec.Command(exe, "--title", n.Title, "--subtitle", n.Subtitle, "--body", n.Body,
				"--group", n.Group, "--link", n.Link, "--socket", socketPath(), "--app", terminalApp())
		}
		if p, err := exec.LookPath("terminal-notifier"); err == nil {
			args := []string{"-title", n.Title, "-message", n.Body, "-group", "slk:" + n.Group, "-sound", "default"}
			if n.Subtitle != "" {
				args = append(args, "-subtitle", n.Subtitle)
			}
			if p := iconPath(); p != "" {
				args = append(args, "-appIcon", p)
			}
			if app := terminalApp(); app != "" {
				args = append(args, "-activate", app)
			}
			return exec.Command(p, args...)
		}
		// Arguments, not string building: nothing in a message can escape.
		return exec.Command("osascript",
			"-e", "on run argv",
			"-e", `display notification (item 3 of argv) with title (item 1 of argv) subtitle (item 2 of argv) sound name "default"`,
			"-e", "end run",
			n.Title, n.Subtitle, n.Body)
	case "linux", "freebsd", "openbsd":
		if p, err := exec.LookPath("notify-send"); err == nil {
			title := n.Title
			if n.Subtitle != "" {
				title += " · " + n.Subtitle
			}
			args := []string{"-a", "slk"}
			if p := iconPath(); p != "" {
				args = append(args, "-i", p)
			}
			return exec.Command(p, append(args, title, n.Body)...)
		}
	}
	return nil
}

// terminalApp is the bundle ID of the app slk is running in, for bringing it
// forward when a notification is clicked.
func terminalApp() string {
	if id := os.Getenv("__CFBundleIdentifier"); id != "" {
		return id
	}
	return map[string]string{
		"Apple_Terminal": "com.apple.Terminal",
		"iTerm.app":      "com.googlecode.iterm2",
		"WezTerm":        "com.github.wez.wezterm",
		"ghostty":        "com.mitchellh.ghostty",
		"vscode":         "com.microsoft.VSCode",
		"rex":            "com.superlogical.rex",
	}[os.Getenv("TERM_PROGRAM")]
}

// clean makes text safe inside an escape sequence: one line, no control
// characters, not too long.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		case r < 0x20 || r == 0x7f || r >= 0x80 && r < 0xa0:
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 200 {
		s = string(r[:199]) + "…"
	}
	return s
}

//go:embed icon.png
var icon []byte

// iconPath is slk's icon written out where notifiers can read it, once; ""
// if it can't be.
var iconPath = sync.OnceValue(func() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	p := filepath.Join(dir, "slk", "icon.png")
	if b, err := os.ReadFile(p); err == nil && len(b) == len(icon) {
		return p
	}
	if os.MkdirAll(filepath.Dir(p), 0o755) != nil || os.WriteFile(p, icon, 0o644) != nil {
		return ""
	}
	return p
})
