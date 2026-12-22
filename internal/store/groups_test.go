package store

import (
	"strings"
	"testing"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/slack/sim"
)

func TestAMentionOfYourGroupIsAMentionOfYou(t *testing.T) {
	s, w := world(t)
	w.Groups = []sim.Group{{ID: "S0ONCALL", Handle: "on-call", Users: []string{sim.Me, sim.Mira}}, {ID: "S0DESIGN", Handle: "design", Users: []string{sim.Mira}}}
	s.gotGroups(s.lookGroups()().(groupsMsg))

	m := w.Say(sim.Mira, sim.Engineering, "", "<!subteam^S0ONCALL|@on-call> the API's down")
	if !s.MentionsMe(m) {
		t.Fatal("your group's mention is yours")
	}
	other := w.Say(sim.Mira, sim.Engineering, "", "<!subteam^S0DESIGN|@design> new mocks")
	if s.MentionsMe(other) {
		t.Fatal("a group you're not in isn't")
	}
	s.event(slack.Event{Type: "message", Message: m})
	if len(s.Activity.Data) == 0 || s.Activity.Data[0].TS != m.TS || s.Activity.Data[0].Kind != KindMention {
		t.Fatal("as it arrives, it's on your activity as a mention")
	}
}

func TestMentionsOnlySlacksInboxHadAreKept(t *testing.T) {
	s, w := world(t)
	w.Groups = []sim.Group{{ID: "S0ONCALL", Handle: "on-call", Users: []string{sim.Me}}}
	m := w.Say(sim.Mira, sim.Engineering, "", "<!subteam^S0ONCALL|@on-call> can someone look") // before slk knew your groups
	items, _, err := s.Slack.ActivityFeed(50, "")
	if err != nil {
		t.Fatal(err)
	}
	fetch := s.feedMentions(items)
	if fetch == nil {
		t.Fatal("Slack's inbox has a mention slk's activity doesn't: it should be fetched")
	}
	fetch().(doMsg).do()
	found := func() bool {
		for _, it := range s.Activity.Data {
			if it.TS == m.TS && it.Kind == KindMention {
				return true
			}
		}
		return false
	}
	if !found() {
		t.Fatal("it should be on your activity")
	}
	if s.feedMentions(items) != nil {
		t.Fatal("once is enough")
	}
	all, err := s.fetchActivity() // a reload of your activity keeps it
	if err != nil {
		t.Fatal(err)
	}
	s.Activity.Data = all
	if !found() {
		t.Fatal("a reload shouldn't drop it")
	}
}

func TestGroupsAreNamed(t *testing.T) {
	s, w := world(t)
	w.Groups = []sim.Group{{ID: "S0ONCALL", Handle: "on-call", Users: []string{sim.Mira}}}
	s.gotGroups(s.lookGroups()().(groupsMsg))
	for in, want := range map[string]string{
		"<!subteam^S0ONCALL> can you look": "@on-call can you look", // no label: named all the same
		"you are <@S0ONCALL>":              "you are @on-call",      // a group, written as a person
		"<!subteam^S0ONCALL|@oncall> hi":   "@oncall hi",            // Slack's label wins
	} {
		if got := s.Plain(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
	if !strings.Contains(s.Markdown("<!subteam^S0ONCALL> hi"), "@on-call") {
		t.Error("and in a message")
	}
}

func TestWhatArrivedLiveSurvivesAReloadBeforeSearchHasIt(t *testing.T) {
	s, w := world(t)
	m := w.Say(sim.Mira, sim.Engineering, "", "<@"+sim.Me+"> got a sec?")
	w.Unindexed = map[string]bool{m.TS: true} // search hasn't caught up
	s.event(slack.Event{Type: "message", ChannelType: "channel", Message: m})
	all, err := s.fetchActivity() // the reload every minute and a half
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range all {
		found = found || it.TS == m.TS
	}
	if !found {
		t.Fatal("a reload shouldn't drop what's just arrived")
	}
	s.deleted(sim.Engineering, m.TS) // and one that's deleted doesn't come back
	all, _ = s.fetchActivity()
	for _, it := range all {
		if it.TS == m.TS {
			t.Fatal("deleted, it should stay gone")
		}
	}
}
