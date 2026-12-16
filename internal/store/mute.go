package store

import (
	"slices"

	"github.com/tristanmatthias/slk/internal/state"
)

// mutedSetting is the conversations you've muted here. Slack's own mute
// isn't readable with a user token, so this is slk's.
var mutedSetting = state.Setting[[]string]{Key: "notify.muted"}

// Muted is whether a conversation is muted: no notifications from it but
// mentions of you.
func (s *Store) Muted(id string) bool {
	if s.muted == nil {
		s.muted = map[string]bool{}
		for _, id := range mutedSetting.Get(nil) {
			s.muted[id] = true
		}
	}
	return s.muted[id]
}

// SetMuted mutes or unmutes a conversation.
func (s *Store) SetMuted(id string, on bool) {
	s.Muted(id)
	if on {
		s.muted[id] = true
	} else {
		delete(s.muted, id)
	}
	ids := make([]string, 0, len(s.muted))
	for id := range s.muted {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	mutedSetting.Set(ids)
}
