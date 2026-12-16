package notify

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestMethod(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"SLK_NOTIFY": "off"}, Off},
		{map[string]string{"TERM_PROGRAM": "iTerm.app"}, Terminal},
		{map[string]string{"TERM_PROGRAM": "ghostty", "TMUX": "/tmp/tmux"}, System},
		{map[string]string{"KITTY_WINDOW_ID": "1"}, Kitty},
		{map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, System},
	} {
		for _, k := range []string{"SLK_NOTIFY", "TMUX", "KITTY_WINDOW_ID", "TERM", "TERM_PROGRAM"} {
			t.Setenv(k, c.env[k])
		}
		if got := Method(); got != c.want {
			t.Errorf("%v: Method() = %q, want %q", c.env, got, c.want)
		}
	}
}

func TestCleanKeepsEscapesOut(t *testing.T) {
	got := clean("hi\x1b]9;evil\x07\nthere\u009b")
	if strings.ContainsAny(got, "\x1b\x07\n\u009b") {
		t.Fatalf("clean left control characters: %q", got)
	}
	if got != "hi]9;evil there" {
		t.Fatalf("clean = %q", got)
	}
	if long := clean(strings.Repeat("é", 500)); len([]rune(long)) != 200 {
		t.Fatalf("not truncated: %d", len([]rune(long)))
	}
}

func TestSendTerminal(t *testing.T) {
	msg := Send(Note{Title: "#eng", Subtitle: "mira", Body: "hello\nthere"}, Terminal)()
	if got := strings.TrimSuffix(strings.TrimPrefix(msg.(tea.RawMsg).Msg.(string), "\x1b]9;"), "\x07"); got != "#eng · mira: hello there" {
		t.Fatalf("OSC 9 = %q", got)
	}
	if Send(Note{}, Off) != nil {
		t.Fatal("off sends nothing")
	}
}

func TestClickOpensLink(t *testing.T) {
	t.Setenv("REX_BLOCK", "")
	t.Setenv("TMUX_PANE", "")
	got := make(chan string, 1)
	stop := Listen(func(link string) { got <- link })
	defer stop()
	c, err := net.Dial("unix", socketPath())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fmt.Fprint(c, "open https://acme.slack.com/archives/C1/p1700000000000100\n")
	_ = c.Close()
	select {
	case l := <-got:
		if l != "https://acme.slack.com/archives/C1/p1700000000000100" {
			t.Fatalf("link = %q", l)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("click never arrived")
	}
}
