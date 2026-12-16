package sim

import (
	"context"
	"testing"
	"time"

	"github.com/tristanmatthias/slk/internal/slack"
)

func next(t *testing.T, ch <-chan slack.Event) slack.Event {
	t.Helper()
	select {
	case ev := <-ch:
		return ev
	case <-time.After(3 * time.Second):
		t.Fatal("no event")
	}
	return slack.Event{}
}

func TestSocketPushesWhatHappens(t *testing.T) {
	w := New()
	c := w.Client()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	ch := make(chan slack.Event, 16)
	go c.Listen(ctx, "xapp-sim", ch)
	if ev := next(t, ch); ev.Type != "status" || !ev.Connected {
		t.Fatalf("first event = %+v, want connected", ev)
	}

	said := w.Say(Mira, Engineering, "", "<@"+Me+"> instant?")
	ev := next(t, ch)
	if ev.Type != "message" || ev.Message.TS != said.TS || ev.Message.Channel != Engineering || ev.Message.User != Mira {
		t.Fatalf("message event = %+v", ev)
	}

	reply := w.Say(Kenji, Engineering, said.TS, "in the thread")
	if ev := next(t, ch); ev.Message.ThreadTS != said.TS || ev.Message.TS != reply.TS {
		t.Fatalf("reply event = %+v", ev)
	}

	posted, err := c.Post(Engineering, "", "mine", false)
	if err != nil {
		t.Fatal(err)
	}
	next(t, ch) // the post itself
	if err := c.React(Engineering, said.TS, "eyes", true); err != nil {
		t.Fatal(err)
	}
	if ev := next(t, ch); ev.Type != "reaction_added" || ev.Reaction != "eyes" || ev.TS != said.TS || ev.User != Me {
		t.Fatalf("reaction event = %+v", ev)
	}
	if err := c.Edit(Engineering, posted.TS, "mine, edited"); err != nil {
		t.Fatal(err)
	}
	if ev := next(t, ch); ev.Subtype != "message_changed" || ev.Message.Text != "mine, edited" || !ev.Message.Edited {
		t.Fatalf("edit event = %+v", ev)
	}
	if err := c.Delete(Engineering, posted.TS); err != nil {
		t.Fatal(err)
	}
	if ev := next(t, ch); ev.Subtype != "message_deleted" || ev.Deleted != posted.TS {
		t.Fatalf("delete event = %+v", ev)
	}
}

func TestSocketBadTokenStops(t *testing.T) {
	w := New()
	w.Fail["apps.connections.open"] = "invalid_auth"
	ch := make(chan slack.Event, 4)
	done := make(chan bool)
	go func() { w.Client().Listen(context.Background(), "xapp-bad", ch); done <- true }()
	if ev := next(t, ch); ev.Type != "status" || ev.Err == nil {
		t.Fatalf("want a status with the error, got %+v", ev)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("a bad token should stop it, not retry forever")
	}
}
