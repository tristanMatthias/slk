package store

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/slack/sim"
)

// told runs what a command leads to, as far as it goes without waiting,
// and says whether it told of a message.
func told(t *testing.T, s *Store, cmd tea.Cmd, ts string) bool {
	t.Helper()
	found := false
	var run func(tea.Msg, int)
	run = func(msg tea.Msg, depth int) {
		if depth > 6 || msg == nil {
			return
		}
		switch m := msg.(type) {
		case tea.BatchMsg:
			for _, c := range m {
				if c != nil {
					run(c(), depth+1)
				}
			}
		case NewMsg:
			if m.Item.TS == ts {
				found = true
			}
		case feedMsg:
			run(s.fed(m)(), depth+1)
		case askMsg:
			if c := s.asked(); c != nil {
				run(c(), depth+1)
			}
		case doMsg:
			if c := m.do(); c != nil {
				run(c(), depth+1)
			}
		}
	}
	if cmd != nil {
		run(cmd(), 0)
	}
	return found
}

func TestAReplyUnderYourMessageIsToldAtOnce(t *testing.T) {
	s, w := world(t)
	root := w.Say(sim.Me, sim.Engineering, "", "anyone know why the build's red?")
	s.event(slack.Event{Type: "message", Message: root})
	reply := w.Say(sim.Mira, sim.Engineering, root.TS, "flaky test, rerun it")
	if !told(t, s, s.event(slack.Event{Type: "message", Message: reply}), reply.TS) {
		t.Fatal("a reply to your message is for you, as it arrives")
	}
}

func TestAReplyInAThreadSlackSaysYouFollowIsTold(t *testing.T) {
	s, w := world(t)
	root := w.Say(sim.Mira, sim.Engineering, "", "<@"+sim.Me+"> can you look at the deploy?")
	s.event(slack.Event{Type: "message", Message: root})
	reply := w.Say(sim.Kenji, sim.Engineering, root.TS, "it's back up") // you've not written in it
	if !told(t, s, s.event(slack.Event{Type: "message", Message: reply}), reply.TS) {
		t.Fatal("Slack's inbox has the thread: the reply is told, without waiting for the next look")
	}
	if len(s.Activity.Data) == 0 || s.Activity.Data[0].TS != reply.TS || s.Activity.Data[0].Kind != KindReply {
		t.Fatal("it's on your activity as a reply")
	}
	again := w.Say(sim.Mira, sim.Engineering, root.TS, "thanks")
	s.feed.asked = time.Now() // too soon to look again: it needn't
	cmd := s.event(slack.Event{Type: "message", Message: again})
	if !told(t, s, cmd, again.TS) {
		t.Fatal("the inbox has it now: the next reply is told as it arrives")
	}
}

func TestAReplyNobodyFollowsIsntTold(t *testing.T) {
	s, w := world(t)
	root := w.Say(sim.Mira, sim.Engineering, "", "lunch?")
	s.event(slack.Event{Type: "message", Message: root})
	reply := w.Say(sim.Kenji, sim.Engineering, root.TS, "yes")
	if told(t, s, s.event(slack.Event{Type: "message", Message: reply}), reply.TS) {
		t.Fatal("not a thread of yours")
	}
}

func TestAFollowedThreadIsTold(t *testing.T) {
	s, w := world(t)
	root := w.Say(sim.Mira, sim.Engineering, "", "incident: payments")
	s.event(slack.Event{Type: "message", Message: root})
	w.Follows = map[string]bool{sim.Engineering + "/" + root.TS: true}
	reply := w.Say(sim.Kenji, sim.Engineering, root.TS, "mitigated")
	if !told(t, s, s.event(slack.Event{Type: "message", Message: reply}), reply.TS) {
		t.Fatal("you followed it in Slack: its replies are told")
	}
}
