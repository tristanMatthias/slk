package store

import (
	"testing"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/slack/sim"
)

func TestFirstDMFromSomeoneShowsAtOnce(t *testing.T) {
	s, w := world(t)
	id, _ := s.Slack.OpenDM(sim.Sam) // Slack makes it as they write
	m := w.Say(sim.Sam, id, "", "hi! quick question")
	s.event(slack.Event{Type: "message", ChannelType: "im", Message: m})
	c, known := s.Conv(id)
	if !known || c.Kind != slack.KindDM || c.User != sim.Sam {
		t.Fatalf("the new DM should be on your list now: %+v %v", c, known)
	}
	if !s.Unread(id) {
		t.Fatal("and unread")
	}
	if len(s.Activity.Data) == 0 || s.Activity.Data[0].TS != m.TS || s.Activity.Data[0].Kind != KindDM {
		t.Fatal("and on your activity as a DM")
	}
	s.Convs.Data = nil // a load of the list that's a moment behind Slack
	s.keepMet()
	if _, known := s.Conv(id); !known {
		t.Fatal("a load that hasn't got it yet shouldn't drop it")
	}
}

func TestSweepFillsInTheOpenConversationToo(t *testing.T) {
	s, w := world(t)
	c := s.Channel(sim.Engineering)
	s.live.channel = sim.Engineering
	s.live.last = c.Msgs[len(c.Msgs)-1].TS
	n := len(c.Msgs)
	m := w.Say(sim.Mira, sim.Engineering, "", "the socket missed this one")
	s.arrived([]slack.Found{{Message: m}}, false)
	if len(c.Msgs) != n+1 || c.Msgs[len(c.Msgs)-1].TS != m.TS {
		t.Fatal("the sweep should put a message the socket missed in the open conversation")
	}
}
