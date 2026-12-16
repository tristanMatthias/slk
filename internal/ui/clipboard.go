package ui

import (
	"errors"
	"os/exec"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// A Linker has a link to what's in focus: the selected pull request,
// comment, reply, thread, line, job or log line. On every screen y copies
// it and o opens it: the same place, always.
type Linker interface {
	// Link is the URL and what it points at ("pull request", "comment"),
	// or "" when nothing linkable is selected.
	Link() (url, what string)
}

// Clipboard puts text on the system clipboard with the platform's tool.
// Tests replace it.
var Clipboard = func(text string) error {
	for _, c := range clipboardTools() {
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		cmd := exec.Command(c[0], c[1:]...)
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run()
	}
	return errors.New("no clipboard tool found")
}

func clipboardTools() [][]string {
	switch runtime.GOOS {
	case "darwin":
		return [][]string{{"pbcopy"}}
	case "windows":
		return [][]string{{"clip.exe"}}
	}
	return [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}, {"clip.exe"}}
}

// CopyLink copies url both ways: with the system's clipboard tool, and with
// the terminal's (OSC 52), which also works over ssh where there's no tool.
func CopyLink(url, what string) tea.Cmd {
	if url == "" {
		return Toast("nothing to copy a link to here")
	}
	return copyText(url, "🔗 copied link to "+what)
}

// Copy copies text the same two ways, and says done.
func Copy(text, done string) tea.Cmd { return copyText(text, done) }

func copyText(text, done string) tea.Cmd {
	return tea.Batch(tea.SetClipboard(text), func() tea.Msg {
		_ = Clipboard(text) // OSC 52 may have done it; a missing tool isn't worth an error
		return ToastMsg{Text: done}
	})
}

// OpenLink opens url in the browser, saying what it was.
func OpenLink(url, what string) tea.Cmd {
	if url == "" {
		return Toast("nothing to open here")
	}
	return func() tea.Msg {
		if err := openInBrowser(url); err != nil {
			return ToastMsg{Text: err.Error(), Err: true}
		}
		return ToastMsg{Text: "🌐 opened " + what}
	}
}
