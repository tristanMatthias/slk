package store

import (
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
)

// Groups: a mention of a user group you're in (@on-call) is a mention of
// you, as in Slack. Slack's search for <@you> doesn't find them, so what
// Slack's Activity inbox has that slk's searches don't is fetched and kept.

const groupsEvery = 30 * time.Minute

type groups struct {
	mu    sync.Mutex
	ids   []string          // the groups you're in
	names map[string]string // every group's handle, by ID
	at    time.Time         // looked up
	feed  map[string]Item   // mentions from Slack's Activity inbox, by key
	live  map[string]Item   // what's arrived live lately, until search has it
	trie  map[string]bool   // asked for already this run
}

type groupsMsg struct{ all []slack.Group }

// mentionsGroup is whether m mentions a group you're in.
func (s *Store) mentionsGroup(m slack.Message) bool {
	if !strings.Contains(m.Text, "<!subteam^") {
		return false
	}
	s.groups.mu.Lock()
	defer s.groups.mu.Unlock()
	for _, id := range s.groups.ids {
		if strings.Contains(m.Text, "<!subteam^"+id) {
			return true
		}
	}
	return false
}

// lookGroups finds which groups you're in, now and then.
func (s *Store) lookGroups() tea.Cmd {
	if s.Slack == nil || time.Since(s.groups.at) < groupsEvery {
		return nil
	}
	s.groups.at = time.Now()
	return func() tea.Msg {
		me, err := s.meID()
		if err != nil {
			return nil
		}
		all, err := s.Slack.Groups()
		if err != nil {
			return nil
		}
		for i := range all { // only whether you're in them is kept
			if slices.Contains(all[i].Users, me) {
				all[i].Users = []string{me}
			} else {
				all[i].Users = nil
			}
		}
		return groupsMsg{all}
	}
}

func (s *Store) gotGroups(msg groupsMsg) tea.Cmd {
	s.groups.mu.Lock()
	s.groups.ids, s.groups.names = nil, map[string]string{}
	for _, g := range msg.all {
		s.groups.names[g.ID] = g.Handle
		if len(g.Users) > 0 { // you're in it
			s.groups.ids = append(s.groups.ids, g.ID)
		}
	}
	s.groups.mu.Unlock()
	return changed()
}

// GroupName is a user group's handle (on-call), for slack.Names.
func (s *Store) GroupName(id string) string {
	s.groups.mu.Lock()
	defer s.groups.mu.Unlock()
	return s.groups.names[id]
}

// feedMentions fetches the mentions in Slack's Activity inbox that aren't
// on yours: a group's, and any other its search didn't find.
func (s *Store) feedMentions(items []slack.FeedItem) tea.Cmd {
	have := map[string]bool{}
	for _, it := range s.Activity.Data {
		have[it.Key()] = true
	}
	s.groups.mu.Lock()
	if s.groups.trie == nil {
		s.groups.trie = map[string]bool{}
	}
	var want []slack.FeedItem
	for _, it := range items {
		k := it.Channel + "/" + it.TS
		if it.Type == "dm" || it.Type == "thread_v2" || it.Archived || it.Channel == "" || it.TS == "" || have[k] || s.groups.trie[k] || len(want) >= 25 {
			continue
		}
		s.groups.trie[k] = true
		want = append(want, it)
	}
	s.groups.mu.Unlock()
	if len(want) == 0 || s.Slack == nil {
		return nil
	}
	return func() tea.Msg {
		me, _ := s.meID()
		var got []Item
		for _, it := range want {
			m, err := s.Slack.Message(it.Channel, it.TS, it.ThreadTS)
			if err != nil || m.User == me {
				continue
			}
			got = append(got, Item{Kind: KindMention, Message: m, Link: s.Link(m)})
		}
		return do(func() tea.Cmd {
			if len(got) == 0 {
				return nil
			}
			s.groups.mu.Lock()
			if s.groups.feed == nil {
				s.groups.feed = map[string]Item{}
			}
			for _, it := range got {
				s.groups.feed[it.Key()] = it
			}
			s.groups.mu.Unlock()
			for _, it := range got {
				s.addActivity(it)
			}
			s.sortActivity()
			s.dirty = true
			return changed()
		})
	}
}

// sortActivity puts your activity newest first again.
func (s *Store) sortActivity() {
	all := slices.Clone(s.Activity.Data)
	slices.SortStableFunc(all, func(a, b Item) int { return slack.CmpTS(b.TS, a.TS) })
	s.Activity.Data, s.Activity.base = all, all
}

// keepLive is something that's arrived for you live: Slack's search takes a
// while to find a message, so a load of your activity in the meantime keeps
// it rather than dropping it.
func (s *Store) keepLive(it Item) {
	s.groups.mu.Lock()
	defer s.groups.mu.Unlock()
	if s.groups.live == nil {
		s.groups.live = map[string]Item{}
	}
	s.groups.live[it.Key()] = it
	for k, x := range s.groups.live {
		if time.Since(x.Time()) > liveKeep {
			delete(s.groups.live, k)
		}
	}
}

// forget is a message that's gone, so a load doesn't bring it back.
func (s *Store) forget(key string) {
	s.groups.mu.Lock()
	defer s.groups.mu.Unlock()
	delete(s.groups.live, key)
	delete(s.groups.feed, key)
}

// liveKeep is how long what arrived live is kept through loads: longer than
// search takes to find it.
const liveKeep = time.Hour

// fromFeed is what a load of your activity keeps that its searches may not
// find: the mentions from Slack's Activity inbox, and what arrived live.
func (s *Store) fromFeed() []Item {
	s.groups.mu.Lock()
	defer s.groups.mu.Unlock()
	out := make([]Item, 0, len(s.groups.feed)+len(s.groups.live))
	for _, it := range s.groups.feed {
		out = append(out, it)
	}
	for _, it := range s.groups.live {
		if time.Since(it.Time()) < liveKeep {
			out = append(out, it)
		}
	}
	return out
}
