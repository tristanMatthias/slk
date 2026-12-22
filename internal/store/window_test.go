package store

import (
	"testing"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/slack/sim"
)

// Slack's inbox is read 150 items deep; your activity goes back further.
// What slips out of that window mustn't turn up as new.
func TestWhatSlipsOutOfSlacksInboxStaysRead(t *testing.T) {
	s, w := world(t)
	old := w.Say(sim.Mira, sim.Engineering, "", "<@"+sim.Me+"> a while ago")
	mid := w.Say(sim.Mira, sim.Engineering, "", "<@"+sim.Me+"> read in Slack")
	unread := w.Say(sim.Mira, sim.Engineering, "", "<@"+sim.Me+"> not read yet")
	item := func(m slack.Message, unread bool) slack.FeedItem {
		return slack.FeedItem{Type: "at_user", Key: "at_user-" + m.Channel + "-" + m.TS, FeedTS: m.TS, Unread: unread, Channel: m.Channel, TS: m.TS}
	}
	// the window holds mid and unread, and Slack's inbox goes back further
	s.fed(feedMsg{items: []slack.FeedItem{item(unread, true), item(mid, false)}, more: true})
	if !s.Viewed(mid) || s.Viewed(unread) {
		t.Fatal("in the window: Slack's read state")
	}
	if !s.Viewed(old) {
		t.Fatal("older than the window reaches: past, not new")
	}
	// newer activity pushes mid out of the window
	s.fed(feedMsg{items: []slack.FeedItem{item(unread, true)}, more: true})
	if !s.Viewed(mid) {
		t.Fatal("read in Slack, it stays read once it's slipped out")
	}
	if s.Viewed(unread) {
		t.Fatal("still unread")
	}
	s.SetViewed(false, mid) // you can still mark it unviewed
	if s.Viewed(mid) {
		t.Fatal("your own mark wins")
	}
}
