package store

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/ui"
)

// What Slack tells you of that slk can't tell from a message alone: a reply
// in a thread you follow without having written in it (you were mentioned
// there, it's under your message, you followed it), or a keyword of yours.
// Slack's Activity inbox knows. So a message that might be one is held a
// while, the inbox is asked at once, and if Slack has made it an item of
// yours it's told of then, seconds after it arrived, not at the next look.

const (
	askEvery = 3 * time.Second // most often a reply sends slk to the inbox
	holdFor  = 2 * time.Minute // how long an arrival waits for the inbox to claim it
	holdMost = 300
)

type held struct {
	m  slack.Message
	at time.Time
}

// tell is something for you that's arrived: on your activity, and said, if
// it's not on screen.
func (s *Store) tell(it Item) tea.Cmd {
	s.addActivity(it)
	s.keepLive(it)
	m := it.Message
	if s.Away || m.Channel != s.live.channel || m.IsReply() && m.ThreadTS != s.live.thread {
		return ui.Emit(NewMsg{it})
	}
	return nil
}

// follows is whether you follow a thread, as far as slk can tell: you've
// written in it, Slack's inbox has it, or it's under a message of yours.
func (s *Store) follows(channel, root string) bool {
	if s.inThread(channel, root) {
		return true
	}
	if _, ok := s.feed.byThread[channel+"/"+root]; ok {
		return true
	}
	if c := s.chans[channel]; c != nil {
		if i := slices.IndexFunc(c.Msgs, func(x slack.Message) bool { return x.TS == root }); i >= 0 {
			return s.Mine(c.Msgs[i])
		}
	}
	return false
}

// hold keeps an arrival that isn't plainly for you, for the inbox to claim;
// a reply sends slk to look now.
func (s *Store) hold(m slack.Message) tea.Cmd {
	if s.Slack == nil || !s.Slack.HasSession() || s.Mine(m) {
		return nil
	}
	if s.live.held == nil {
		s.live.held = map[string]held{}
	}
	s.live.held[m.Channel+"/"+m.TS] = held{m, time.Now()}
	s.pruneHeld()
	if !m.IsReply() {
		return nil // a keyword's rarer: the next look claims it
	}
	return s.askFeed()
}

func (s *Store) pruneHeld() {
	for k, h := range s.live.held {
		if time.Since(h.at) > holdFor {
			delete(s.live.held, k)
		}
	}
	for len(s.live.held) > holdMost { // a busy workspace: the oldest go
		var oldest string
		for k, h := range s.live.held {
			if oldest == "" || h.at.Before(s.live.held[oldest].at) {
				oldest = k
			}
		}
		delete(s.live.held, oldest)
	}
}

// askFeed looks at the inbox now, or as soon as it may.
func (s *Store) askFeed() tea.Cmd {
	if s.feed.loading {
		s.feed.again = true
		return nil
	}
	if wait := askEvery - time.Since(s.feed.asked); wait > 0 {
		if s.feed.ticking {
			return nil // already on its way
		}
		s.feed.ticking = true
		return tea.Tick(wait, func(time.Time) tea.Msg { return askMsg{} })
	}
	return s.loadFeed()
}

type askMsg struct{}

func (s *Store) asked() tea.Cmd {
	s.feed.ticking = false
	return s.askFeed()
}

// claimed tells of what's held that the inbox has made yours, unread.
func (s *Store) claimed() tea.Cmd {
	var cmds []tea.Cmd
	for k, h := range s.live.held {
		m := h.m
		var key string
		kind := KindMention
		if m.IsReply() {
			key = s.feed.byThread[m.Channel+"/"+m.ThreadTS]
			kind = KindReply
		}
		if key == "" {
			key = s.feed.byMsg[m.Channel+"/"+m.TS]
			kind = KindMention
		}
		it, ok := s.feed.items[key]
		if !ok {
			continue
		}
		delete(s.live.held, k)
		if !it.Unread || it.Archived {
			continue
		}
		cmds = append(cmds, s.tell(Item{Kind: kind, Message: m, Link: s.Link(m)}))
	}
	s.pruneHeld()
	return tea.Batch(cmds...)
}
