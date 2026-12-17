package store

import (
	"testing"
	"time"

	"github.com/tristanmatthias/slk/internal/slack/sim"
)

func waitOnline(t *testing.T, w *sim.World, want int) {
	t.Helper()
	for range 200 {
		if w.Online() == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("holding %d connections, want %d", w.Online(), want)
}

func TestYouShowAsActiveWhileYouUseSlk(t *testing.T) {
	s, w := world(t)
	s.Active()
	waitOnline(t, w, 1)
	if active, known := s.Presence(s.Me.Data.UserID); !active || !known {
		t.Fatal("you should show as active to yourself too")
	}
	s.Active() // more keys: still the one connection
	time.Sleep(50 * time.Millisecond)
	waitOnline(t, w, 1)

	s.on.used = time.Now().Add(-onlineIdle - time.Second) // you left it alone
	s.idle()
	waitOnline(t, w, 0)
	if s.Online() {
		t.Fatal("idle: away, as Slack's own apps go")
	}
	s.Active() // back
	waitOnline(t, w, 1)
	s.Close()
	waitOnline(t, w, 0)
}

func TestARenderOfSomeoneElsesSlkStaysOffline(t *testing.T) {
	s, w := world(t)
	s.Away = true
	s.Active()
	time.Sleep(100 * time.Millisecond)
	if w.Online() != 0 {
		t.Fatal("a read-only store shouldn't show anyone as active")
	}
}
