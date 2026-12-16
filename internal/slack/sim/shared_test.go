package sim

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/tristanmatthias/slk/internal/slack"
)

// until waits for a message event with ts, skipping status events.
func until(t *testing.T, ch <-chan slack.Event, ts string) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Type == "message" && ev.Message.TS == ts {
				return
			}
		case <-deadline:
			t.Fatalf("never got %s", ts)
		}
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 300 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(what)
}

func TestTwoWindowsBothGetEveryEvent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows doesn't share the connection: each window has its own")
	}
	dir, err := os.MkdirTemp("", "slk") // short: unix socket paths have a limit
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	w := New()
	ctxA, stopA := context.WithCancel(context.Background())
	defer stopA()
	ctxB, stopB := context.WithCancel(context.Background())
	defer stopB()
	a, b := make(chan slack.Event, 64), make(chan slack.Event, 64)
	go w.Client().ListenShared(ctxA, "xapp-sim", dir, a)
	waitFor(t, "the first window should connect", func() bool { return w.Connected() == 1 })
	go w.Client().ListenShared(ctxB, "xapp-sim", dir, b)
	time.Sleep(300 * time.Millisecond)
	if w.Connected() != 1 {
		t.Fatalf("one connection for both windows, got %d", w.Connected())
	}
	for _, text := range []string{"one", "two", "three"} { // Slack would share these out
		m := w.Say(Mira, DMMira, "", text)
		until(t, a, m.TS)
		until(t, b, m.TS)
	}

	stopA() // the first window closes: the second takes over
	for {   // it says it's lost it, then that it's back
		if ev := next(t, b); ev.Type == "status" && ev.Connected {
			break
		}
	}
	m := w.Say(Mira, DMMira, "", "still there?")
	until(t, b, m.TS)
}
