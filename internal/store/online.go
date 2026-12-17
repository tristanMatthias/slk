package store

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Online is you showing as active on Slack while you use slk. Slack counts
// only clients holding a real-time connection, so slk holds one (see
// slack.StayOnline) from your first key until you've been idle onlineIdle,
// as Slack's own apps go away when you leave them.

const (
	onlineIdle  = 10 * time.Minute
	onlineAfter = 5 * time.Minute // after it couldn't, before it tries again
)

type online struct {
	stop   context.CancelFunc // holding, while set
	used   time.Time          // your last key or click
	failed time.Time
	gen    int // which hold is current
}

type onlineDone struct {
	gen int
	err error
}

// Active is you doing something in slk: you show as active, if you weren't.
func (s *Store) Active() tea.Cmd {
	s.on.used = time.Now()
	return s.goOnline()
}

func (s *Store) goOnline() tea.Cmd {
	if s.on.stop != nil || s.Slack == nil || s.Away || s.Demo || !s.Slack.HasSession() || time.Since(s.on.failed) < onlineAfter {
		return nil
	}
	ctx, stop := context.WithCancel(context.Background())
	s.on.stop = stop
	s.on.gen++
	gen := s.on.gen
	go func() { s.async <- onlineDone{gen, s.Slack.StayOnline(ctx)} }() // held for hours: not a command
	return changed()
}

// Online is whether slk is showing you as active on Slack.
func (s *Store) Online() bool { return s.on.stop != nil }

func (s *Store) onlineDone(msg onlineDone) tea.Cmd {
	if msg.gen != s.on.gen {
		return nil // an earlier hold, let go of
	}
	s.on.stop = nil
	if msg.err != nil {
		s.on.failed = time.Now()
	}
	return changed()
}

// idle lets you go away once you've left slk alone a while.
func (s *Store) idle() {
	if s.on.stop != nil && time.Since(s.on.used) > onlineIdle {
		s.offline()
	}
}

func (s *Store) offline() {
	if s.on.stop != nil {
		s.on.stop()
		s.on.stop = nil
		s.on.gen++ // what it says as it ends isn't news
	}
}
