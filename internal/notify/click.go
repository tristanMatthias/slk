package notify

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// socketPath is where this slk listens for clicks on its notifications.
var socketPath = sync.OnceValue(func() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("slk-%d.sock", os.Getpid()))
})

// Listen takes clicks on slk's notifications while it runs: it brings slk's
// pane forward (in Rex or tmux) and calls open with the message's link.
// stop closes it.
func Listen(open func(link string)) (stop func()) {
	path := socketPath()
	_ = os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return func() {}
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				line, _ := bufio.NewReader(c).ReadString('\n')
				if link, ok := strings.CutPrefix(strings.TrimSpace(line), "open"); ok {
					focusPane()
					if link = strings.TrimSpace(link); link != "" {
						open(link)
					}
				}
			}()
		}
	}()
	return func() { _ = l.Close(); _ = os.Remove(path) }
}

// focusPane shows the pane slk is in, when the terminal has several.
func focusPane() {
	if b := os.Getenv("REX_BLOCK"); b != "" {
		_ = exec.Command("rex", "focus", b).Run()
	}
	if p := os.Getenv("TMUX_PANE"); p != "" {
		_ = exec.Command("tmux", "select-window", "-t", p).Run()
		_ = exec.Command("tmux", "select-pane", "-t", p).Run()
	}
}
