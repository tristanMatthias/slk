package store

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
)

// Strangers are people users.list doesn't have: those from other
// organizations in shared (Slack Connect) channels. Whoever's shown and not
// known is looked up with users.info, a few at a time, and kept.

const strangersBatch = 10

type strangers struct {
	known map[string]slack.User
	want  map[string]bool
	tried map[string]bool // looked up this run, found or not
	busy  bool
}

type strangersMsg struct{ got []slack.User }

// stranger is someone from elsewhere, if they've been looked up; and if not,
// a note to.
func (s *Store) stranger(id string) (slack.User, bool) {
	if u, ok := s.strange.known[id]; ok {
		return u, true
	}
	if (strings.HasPrefix(id, "U") || strings.HasPrefix(id, "W") || strings.HasPrefix(id, "B")) && !s.strange.tried[id] {
		if s.strange.want == nil {
			s.strange.want = map[string]bool{}
		}
		s.strange.want[id] = true
	}
	return slack.User{}, false
}

// lookStrangers asks Slack about who's been shown and isn't known, once the
// workspace's own people are, so they aren't all asked about.
func (s *Store) lookStrangers() tea.Cmd {
	if s.Slack == nil || s.strange.busy || len(s.strange.want) == 0 || !s.Users.Has {
		return nil
	}
	var ids []string
	for id := range s.strange.want {
		delete(s.strange.want, id)
		if _, ok := s.users[id]; ok || s.strange.tried[id] {
			continue
		}
		if s.strange.tried == nil {
			s.strange.tried = map[string]bool{}
		}
		s.strange.tried[id] = true
		if ids = append(ids, id); len(ids) == strangersBatch {
			break
		}
	}
	if len(ids) == 0 {
		return nil
	}
	s.strange.busy = true
	return func() tea.Msg {
		var msg strangersMsg
		for _, id := range ids {
			if strings.HasPrefix(id, "B") { // an app
				if n, err := s.Slack.BotName(id); err == nil && n != "" {
					msg.got = append(msg.got, slack.User{ID: id, Name: n, RealName: n, Bot: true})
				}
				continue
			}
			if u, err := s.Slack.UserInfo(id); err == nil && u.ID != "" {
				msg.got = append(msg.got, u)
			}
		}
		return msg
	}
}

func (s *Store) gotStrangers(msg strangersMsg) tea.Cmd {
	s.strange.busy = false
	if len(msg.got) == 0 {
		return nil
	}
	if s.strange.known == nil {
		s.strange.known = map[string]slack.User{}
	}
	for _, u := range msg.got {
		s.strange.known[u.ID] = u
	}
	s.dirty = true
	return changed()
}
