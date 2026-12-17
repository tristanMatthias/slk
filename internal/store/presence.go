package store

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// Presence is who's active on Slack. Slack only tells apps one person at a
// time (users.getPresence; the live presence feed is the old RTM API's), so
// slk asks about who's on screen: whoever's shown asks for theirs, and it's
// looked up again every presenceEvery while they still are.

const (
	presenceEvery = 2 * time.Minute
	presenceLook  = time.Second     // how often the store checks for who to ask about
	presenceKeep  = 5 * time.Minute // asked for nothing this long: not looked up any more
	presenceBatch = 8               // looked up at once, one after another
)

type presence struct {
	active  bool
	known   bool
	at      time.Time // looked up
	wanted  time.Time // last shown
	pending bool
}

type presenceMsg struct {
	got map[string]bool
	err map[string]bool
	one bool // from LookPresence, not a round
}

// Presence is whether someone's active on Slack, and whether that's known
// yet. Asking for it is what keeps it up to date.
func (s *Store) Presence(id string) (active, known bool) {
	if id == "" || s.Demo && s.Slack == nil {
		return false, false
	}
	if u := s.User(id); u.Bot || u.Deleted || id == "USLACKBOT" {
		return false, false
	}
	if id == s.Me.Data.UserID && s.Online() { // slk's holding you active
		return true, true
	}
	if s.presence == nil {
		s.presence = map[string]*presence{}
	}
	p := s.presence[id]
	if p == nil {
		p = &presence{}
		s.presence[id] = p
	}
	p.wanted = time.Now()
	return p.active, p.known
}

// lookPresence asks Slack about who's shown and not known lately.
func (s *Store) lookPresence() tea.Cmd {
	now := time.Now()
	if s.Slack == nil || s.presenceBusy || now.Before(s.presenceNext) {
		return nil
	}
	var ids []string
	for id, p := range s.presence {
		switch {
		case now.Sub(p.wanted) > presenceKeep:
			delete(s.presence, id)
		case !p.pending && now.Sub(p.at) > presenceEvery && len(ids) < presenceBatch:
			p.pending = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	s.presenceNext = now.Add(presenceLook)
	s.presenceBusy = true
	return func() tea.Msg {
		msg := presenceMsg{got: map[string]bool{}, err: map[string]bool{}}
		for _, id := range ids {
			active, err := s.Slack.Presence(id)
			if err != nil {
				msg.err[id] = true
				continue
			}
			msg.got[id] = active
		}
		return msg
	}
}

func (s *Store) gotPresence(msg presenceMsg) tea.Cmd {
	if !msg.one {
		s.presenceBusy = false
	}
	now := time.Now()
	changes := false
	for id, active := range msg.got {
		p := s.presence[id]
		if p == nil {
			p = &presence{wanted: now}
			s.presence[id] = p
		}
		changes = changes || !p.known || p.active != active
		p.active, p.known, p.at, p.pending = active, true, now, false
	}
	for id := range msg.err { // tried: try again next round
		if p := s.presence[id]; p != nil {
			p.at, p.pending = now, false
		}
	}
	if changes {
		return changed()
	}
	return nil
}

// LookPresence asks about someone now, if it's not known lately: for their
// card.
func (s *Store) LookPresence(id string) tea.Cmd {
	if _, known := s.Presence(id); known && time.Since(s.presence[id].at) < presenceEvery || s.Slack == nil {
		return nil
	}
	p := s.presence[id]
	if p == nil || p.pending {
		return nil
	}
	p.pending = true
	return func() tea.Msg {
		active, err := s.Slack.Presence(id)
		if err != nil {
			return presenceMsg{err: map[string]bool{id: true}, one: true}
		}
		return presenceMsg{got: map[string]bool{id: active}, one: true}
	}
}
