package store

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
)

// Channel is a conversation's history as far back as it's been loaded:
// messages oldest first, with thread replies left in their threads (but
// those also sent to the channel shown).
type Channel struct {
	ID   string
	Msgs []slack.Message
	More bool  // there are older ones on Slack
	Has  bool  // it's been loaded
	Err  error // why the last load didn't work
	// Version goes up with every change, for what draws it to know.
	Version int

	busy, older bool
	full        time.Time // the last load of the newest page whole, for edits and reactions
}

// Loading is whether it's on its way, the first time.
func (c *Channel) Loading() bool { return !c.Has && c.Err == nil }

// LoadingOlder is whether older messages are on their way.
func (c *Channel) LoadingOlder() bool { return c.older }

// Thread is a thread: the message that started it, then the replies.
type Thread struct {
	Channel, TS string
	Msgs        []slack.Message
	Has         bool
	Err         error
	Version     int
	busy        bool
}

func (t *Thread) Loading() bool { return !t.Has && t.Err == nil }

// pageSize is how many messages a load of a conversation gets.
const pageSize = 80

// fullEvery is how often the newest page of what's on screen is loaded whole,
// for edits, deletions and reactions; in between only what's new is.
const fullEvery = 20 * time.Second

// Channel is a conversation's history, loading it if it isn't here.
func (s *Store) Channel(id string) *Channel {
	c := s.chans[id]
	if c == nil {
		c = &Channel{ID: id}
		s.chans[id] = c
	}
	return c
}

// Thread is a thread, by its channel and the TS of its first message.
func (s *Store) Thread(channel, ts string) *Thread {
	key := channel + "/" + ts
	t := s.threads[key]
	if t == nil {
		t = &Thread{Channel: channel, TS: ts}
		s.threads[key] = t
	}
	return t
}

// Watch is that a conversation (and maybe a thread in it) is on screen: it's
// loaded if it has to be, and kept up to date while it's watched. "" for
// none.
func (s *Store) Watch(channel, thread string) tea.Cmd {
	s.live.channel, s.live.thread = channel, thread
	var cmds []tea.Cmd
	if channel != "" {
		s.remember(channel)
		if c := s.Channel(channel); !c.Has && !c.busy {
			cmds = append(cmds, s.loadChannel(c, true))
		}
	}
	if thread != "" {
		if t := s.Thread(channel, thread); !t.Has && !t.busy {
			cmds = append(cmds, s.loadThread(t))
		}
	}
	return tea.Batch(cmds...)
}

// Use loads a conversation if it isn't here, without watching it.
func (s *Store) Use(channel string) tea.Cmd {
	if c := s.Channel(channel); !c.Has && !c.busy {
		return s.loadChannel(c, true)
	}
	return nil
}

// UseThread loads a thread if it isn't here.
func (s *Store) UseThread(channel, ts string) tea.Cmd {
	if t := s.Thread(channel, ts); !t.Has && !t.busy {
		return s.loadThread(t)
	}
	return nil
}

// RefreshChannel loads a conversation's newest messages again, whole.
func (s *Store) RefreshChannel(id string) tea.Cmd { return s.loadChannel(s.Channel(id), true) }

// RefreshThread loads a thread again.
func (s *Store) RefreshThread(channel, ts string) tea.Cmd { return s.loadThread(s.Thread(channel, ts)) }

// loadChannel loads the newest messages: the whole page, or only what's
// newer than what's here.
func (s *Store) loadChannel(c *Channel, whole bool) tea.Cmd {
	if c.busy {
		return nil
	}
	c.busy = true
	oldest := ""
	if !whole && len(c.Msgs) > 0 {
		oldest = c.Msgs[len(c.Msgs)-1].TS
		for i := len(c.Msgs) - 1; i >= 0 && Sending(c.Msgs[i]); i-- {
			if i > 0 {
				oldest = c.Msgs[i-1].TS
			}
		}
	}
	id := c.ID
	return func() tea.Msg {
		msgs, more, err := s.Slack.History(id, "", oldest, pageSize)
		return do(func() tea.Cmd {
			c.busy = false
			if err != nil {
				c.Err = err
				c.Version++
				return changed()
			}
			slices.Reverse(msgs) // oldest first
			if whole {
				c.Msgs = s.mergeWindow(c.Msgs, msgs, !more)
				c.full = time.Now()
				if !c.Has {
					c.More = more
				}
			} else {
				c.Msgs = s.mergeNew(c.Msgs, msgs)
			}
			c.Has, c.Err = true, nil
			c.Version++
			s.sawLatest(id, c.Msgs)
			return changed()
		})
	}
}

// LoadOlder loads the page before the oldest message here.
func (s *Store) LoadOlder(id string) tea.Cmd {
	c := s.Channel(id)
	if c.older || !c.More || len(c.Msgs) == 0 {
		return nil
	}
	c.older = true
	latest := c.Msgs[0].TS
	return func() tea.Msg {
		msgs, more, err := s.Slack.History(id, latest, "", pageSize)
		return do(func() tea.Cmd {
			c.older = false
			if err != nil {
				c.Err = err
				return changed()
			}
			slices.Reverse(msgs)
			var older []slack.Message
			for _, m := range msgs {
				if slack.CmpTS(m.TS, latest) < 0 {
					older = append(older, m)
				}
			}
			c.Msgs = append(older, c.Msgs...)
			c.More = more
			c.Version++
			return changed()
		})
	}
}

func (s *Store) loadThread(t *Thread) tea.Cmd {
	if t.busy {
		return nil
	}
	t.busy = true
	return func() tea.Msg {
		msgs, err := s.Slack.Replies(t.Channel, t.TS)
		return do(func() tea.Cmd {
			t.busy = false
			if err != nil {
				t.Err = err
				t.Version++
				return changed()
			}
			t.Msgs = s.mergeWindow(t.Msgs, msgs, true)
			t.Has, t.Err = true, nil
			t.Version++
			// the channel's copy of the first message: its reply count
			if len(msgs) > 0 {
				root := msgs[0]
				s.eachMessage(func(m *slack.Message) {
					if m.Channel == t.Channel && m.TS == t.TS && !m.IsReply() {
						m.ReplyCount, m.LatestReply, m.ReplyUsers = root.ReplyCount, root.LatestReply, root.ReplyUsers
					}
				})
			}
			return changed()
		})
	}
}

// mergeWindow puts a freshly loaded run of messages in place of what's here
// over the same span. Older messages stay; messages being sent, or with a
// change on its way, stay as they are here.
func (s *Store) mergeWindow(have, got []slack.Message, all bool) []slack.Message {
	from := ""
	if len(got) > 0 && !all {
		from = got[0].TS
	}
	out := make([]slack.Message, 0, len(have)+len(got))
	for _, m := range have {
		if from != "" && slack.CmpTS(m.TS, from) < 0 && !Sending(m) {
			out = append(out, m) // older than what was loaded
		}
	}
	local := map[string]slack.Message{}
	for _, m := range have {
		if s.pending[m.Key()] > 0 {
			local[m.TS] = m
		}
	}
	for _, m := range got {
		if l, ok := local[m.TS]; ok {
			m = l
		}
		out = append(out, m)
	}
	for _, m := range have { // still on their way
		if Sending(m) {
			out = append(out, m)
		}
	}
	return out
}

// mergeNew adds messages that are newer than what's here, or not here.
func (s *Store) mergeNew(have, got []slack.Message) []slack.Message {
	there := make(map[string]bool, len(have))
	for _, m := range have {
		there[m.TS] = true
	}
	var sending []slack.Message
	out := have[:0:0]
	for _, m := range have {
		if Sending(m) {
			sending = append(sending, m)
		} else {
			out = append(out, m)
		}
	}
	for _, m := range got {
		if !there[m.TS] {
			out = append(out, m)
		}
	}
	slices.SortStableFunc(out, func(a, b slack.Message) int { return slack.CmpTS(a.TS, b.TS) })
	return append(out, sending...)
}

// eachMessage is every copy of every message here, to change one wherever
// it shows.
func (s *Store) eachMessage(f func(m *slack.Message)) {
	for _, c := range s.chans {
		for i := range c.Msgs {
			f(&c.Msgs[i])
		}
		c.Version++
	}
	for _, t := range s.threads {
		for i := range t.Msgs {
			f(&t.Msgs[i])
		}
		t.Version++
	}
	acts := s.Activity.Data
	for i := range acts {
		f(&acts[i].Message)
	}
	for i := range s.Reacted.Data {
		f(&s.Reacted.Data[i])
	}
}

// Messages is a conversation's messages here, for finding one.
func (s *Store) Message(channel, ts string) (slack.Message, bool) {
	if c := s.chans[channel]; c != nil {
		for _, m := range c.Msgs {
			if m.TS == ts {
				return m, true
			}
		}
	}
	for _, t := range s.threads {
		if t.Channel == channel {
			for _, m := range t.Msgs {
				if m.TS == ts {
					return m, true
				}
			}
		}
	}
	return slack.Message{}, false
}
