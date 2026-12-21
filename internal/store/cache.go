package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/state"
)

// What's here is saved as you go, so the next start shows it straight away:
// who's who, your conversations and where you've read to, your activity, and
// the newest messages of the conversations you've opened lately. It's
// loaded again behind what's shown.

const (
	saveEvery   = 20 * time.Second
	keepOpened  = 30 // conversations whose messages are kept
	keepPerConv = 60 // messages kept of each
)

type saveTick struct{}

type snapshot struct {
	Version  int                        `json:"version"`
	Me       slack.Me                   `json:"me"`
	Users    []slack.User               `json:"users"`
	Convs    []slack.Conversation       `json:"convs"`
	Infos    map[string]slack.Info      `json:"infos"`
	Activity []Item                     `json:"activity"`
	Reacted  []slack.Message            `json:"reacted"`
	Msgs     map[string][]slack.Message `json:"msgs"`
	More     map[string]bool            `json:"more"`
	Opened   []string                   `json:"opened"`
	Drafts   map[string]string          `json:"drafts"`
	// Strangers are people from other organizations, looked up one by one.
	Strangers []slack.User `json:"strangers,omitempty"`
}

const snapshotVersion = 2 // 2: app messages read from their blocks

func cachePath() string { return state.Path("cache.json") }

// Load fills the store from the last run's snapshot, if there is one. It's
// all shown at once and loaded again from Slack behind it.
func (s *Store) Load() {
	if s.Demo {
		return
	}
	b, err := os.ReadFile(cachePath())
	if err != nil {
		return
	}
	var snap snapshot
	if json.Unmarshal(b, &snap) != nil || snap.Version != snapshotVersion {
		return
	}
	if snap.Me.UserID != "" {
		s.Me.Seed(snap.Me)
		s.me.Store(&snap.Me.UserID)
		team := snap.Me.URL
		s.Slack.SetTeam(team)
	}
	if len(snap.Users) > 0 {
		s.Users.Seed(snap.Users)
		s.indexUsers()
	}
	if len(snap.Convs) > 0 {
		s.Convs.Seed(snap.Convs)
		s.indexConvs()
	}
	if snap.Infos != nil {
		s.Infos = snap.Infos
	}
	if snap.Activity != nil {
		s.Activity.Seed(snap.Activity)
	}
	if snap.Reacted != nil {
		s.Reacted.Seed(snap.Reacted)
	}
	for id, ms := range snap.Msgs {
		c := s.Channel(id)
		c.Msgs, c.More, c.Has = ms, snap.More[id] || len(ms) >= keepPerConv, true
		c.full = time.Time{} // loaded again whole when it's opened
	}
	s.opened = snap.Opened
	if snap.Drafts != nil {
		s.Drafts = snap.Drafts
	}
	if len(snap.Strangers) > 0 {
		s.strange.known = make(map[string]slack.User, len(snap.Strangers))
		for _, u := range snap.Strangers {
			s.strange.known[u.ID] = u
		}
	}
}

// remember is that a conversation was opened: its messages are kept.
func (s *Store) remember(id string) {
	s.opened = slices.DeleteFunc(s.opened, func(x string) bool { return x == id })
	s.opened = append(s.opened, id)
	if len(s.opened) > keepOpened {
		s.opened = s.opened[len(s.opened)-keepOpened:]
	}
}

// Opened is the conversations opened lately, most recent last.
func (s *Store) Opened() []string { return s.opened }

func (s *Store) snapshot() snapshot {
	snap := snapshot{Version: snapshotVersion, Me: s.Me.Data, Users: s.Users.Data, Convs: s.Convs.Data,
		Infos: make(map[string]slack.Info, len(s.Infos)), Activity: s.Activity.Data, Reacted: s.Reacted.Data,
		Msgs: map[string][]slack.Message{}, More: map[string]bool{}, Opened: slices.Clone(s.opened),
		Drafts: map[string]string{}}
	for _, u := range s.strange.known {
		snap.Strangers = append(snap.Strangers, u)
	}
	for k, v := range s.Infos {
		snap.Infos[k] = v
	}
	for k, v := range s.Drafts {
		if v != "" {
			snap.Drafts[k] = v
		}
	}
	for _, id := range s.opened {
		c := s.chans[id]
		if c == nil || !c.Has {
			continue
		}
		var ms []slack.Message
		for _, m := range c.Msgs {
			if !Sending(m) {
				ms = append(ms, m)
			}
		}
		if len(ms) > keepPerConv {
			ms = ms[len(ms)-keepPerConv:]
			snap.More[id] = true
		} else {
			snap.More[id] = c.More
		}
		snap.Msgs[id] = slices.Clone(ms)
	}
	return snap
}

func (s *Store) saveTick() tea.Cmd {
	next := tea.Tick(saveEvery, func(time.Time) tea.Msg { return saveTick{} })
	if !s.dirty || s.Demo || !s.Me.Has {
		return next
	}
	s.dirty = false
	snap := s.snapshot() // on the UI thread; written off it
	return tea.Batch(next, func() tea.Msg { s.write(snap); return nil })
}

// Save writes the snapshot now, for quitting.
func (s *Store) Save() {
	if s.Demo || !s.Me.Has {
		return
	}
	s.write(s.snapshot())
}

func (s *Store) write(snap snapshot) {
	s.saving.Lock()
	defer s.saving.Unlock()
	b, err := json.Marshal(snap)
	if err != nil {
		return
	}
	p := cachePath()
	if os.MkdirAll(filepath.Dir(p), 0o700) != nil {
		return
	}
	tmp := p + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, p)
	}
}
