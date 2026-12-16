package store

import (
	"testing"
	"time"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/slack/sim"
)

// world is a store with who you are, people and conversations loaded, and
// #engineering's history.
func world(t *testing.T) (*Store, *sim.World) {
	t.Helper()
	t.Setenv("SLK_STATE_DIR", t.TempDir())
	w := sim.New()
	s := New(w.Client())
	me, err := s.Slack.AuthTest()
	if err != nil {
		t.Fatal(err)
	}
	s.Me.Seed(me)
	s.Me.Data = me
	users, _ := s.Slack.Users()
	s.Users.Data = users
	s.indexUsers()
	convs, _ := s.Slack.Conversations()
	s.Convs.Data = convs
	s.indexConvs()
	msgs, _, _ := s.Slack.History(sim.Engineering, "", "", 80)
	c := s.Channel(sim.Engineering)
	for i := len(msgs) - 1; i >= 0; i-- {
		c.Msgs = append(c.Msgs, msgs[i])
	}
	c.Has = true
	return s, w
}

func TestEventsChangeWhatsLoaded(t *testing.T) {
	s, w := world(t)
	c := s.Channel(sim.Engineering)
	n := len(c.Msgs)

	m := w.Say(sim.Mira, sim.Engineering, "", "<@"+sim.Me+"> live!")
	s.event(slack.Event{Type: "message", Message: m})
	if len(c.Msgs) != n+1 || c.Msgs[len(c.Msgs)-1].TS != m.TS {
		t.Fatal("a new message should join the channel")
	}
	if len(s.Activity.Data) == 0 || s.Activity.Data[0].TS != m.TS || s.Activity.Data[0].Kind != KindMention {
		t.Fatal("a mention should be on your activity")
	}
	if !s.Unread(sim.Engineering) {
		t.Fatal("and the channel unread")
	}

	r := w.Say(sim.Kenji, sim.Engineering, m.TS, "a reply")
	s.event(slack.Event{Type: "message", Message: r})
	if root := c.Msgs[len(c.Msgs)-1]; root.ReplyCount != 1 || root.LatestReply != r.TS {
		t.Fatalf("the reply should count on its thread: %+v", root)
	}
	if len(c.Msgs) != n+1 {
		t.Fatal("a reply isn't in the channel itself")
	}

	s.event(slack.Event{Type: "reaction_added", Channel: sim.Engineering, TS: m.TS, User: sim.Kenji, Reaction: "tada"})
	s.event(slack.Event{Type: "reaction_added", Channel: sim.Engineering, TS: m.TS, User: sim.Kenji, Reaction: "tada"})
	if got := c.Msgs[len(c.Msgs)-1].Reactions; len(got) != 1 || got[0].Count != 1 {
		t.Fatalf("one 🎉, counted once: %+v", got)
	}
	s.event(slack.Event{Type: "reaction_removed", Channel: sim.Engineering, TS: m.TS, User: sim.Kenji, Reaction: "tada"})
	if got := c.Msgs[len(c.Msgs)-1].Reactions; len(got) != 0 {
		t.Fatalf("and gone again: %+v", got)
	}

	edited := m
	edited.Text = "edited"
	s.event(slack.Event{Type: "message", Subtype: "message_changed", Message: edited})
	if got := c.Msgs[len(c.Msgs)-1]; got.Text != "edited" || !got.Edited {
		t.Fatalf("edit: %+v", got)
	}

	s.event(slack.Event{Type: "message", Subtype: "message_deleted", Channel: sim.Engineering, Deleted: m.TS})
	if len(c.Msgs) != n {
		t.Fatal("a deleted message should go")
	}
}

func TestEventForYourSendOnItsWayIsSkipped(t *testing.T) {
	s, _ := world(t)
	c := s.Channel(sim.Engineering)
	c.Msgs = append(c.Msgs, slack.Message{Channel: sim.Engineering, TS: "sending:1", User: sim.Me, Text: "hi", Pending: true})
	n := len(c.Msgs)
	s.event(slack.Event{Type: "message", Message: slack.Message{Channel: sim.Engineering, TS: slack.TS(time.Now()), User: sim.Me, Text: "hi"}})
	if len(c.Msgs) != n {
		t.Fatal("the send's answer puts it in place, not the event too")
	}
}
