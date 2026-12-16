package store

import (
	"errors"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/ui"
)

// Everything you can change. Each is made here at once, wherever the message
// shows, and on Slack in the background: if Slack says no, it's put back and
// a toast says why.

var errSending = errors.New("that's still being sent: try again in a moment")

// Mark names the reactions that are your todo marks.
const (
	MarkViewed = "eyes"
	MarkDone   = "white_check_mark"
)

// SentMsg is a message that's been sent: Slack's copy, and the stand-in it
// replaces.
type SentMsg struct {
	Was string // the stand-in's TS
	Msg slack.Message
}

// Send sends a message to a conversation, or a reply in a thread; with
// broadcast, a reply that's also sent to the channel. It shows at once.
func (s *Store) Send(channel, thread, text string, broadcast bool) tea.Cmd {
	wire := s.Mrkdwn(text)
	m := slack.Message{Channel: channel, TS: s.newID(), ThreadTS: thread, User: s.Me.Data.UserID, Text: wire, Pending: true, Broadcast: broadcast}
	if thread == "" || broadcast {
		c := s.Channel(channel)
		c.Msgs = append(c.Msgs, m)
		c.Version++
	}
	if thread != "" {
		t := s.Thread(channel, thread)
		t.Msgs = append(t.Msgs, m)
		t.Version++
		s.live.mineMu.Lock()
		if s.live.mine == nil {
			s.live.mine = map[string]bool{}
		}
		s.live.mine[channel+"/"+thread] = true
		s.live.mineMu.Unlock()
	}
	return tea.Batch(changed(), func() tea.Msg {
		sent, err := s.Slack.Post(channel, thread, wire, broadcast)
		return do(func() tea.Cmd {
			replace := func(ms []slack.Message) []slack.Message {
				out := ms[:0:0]
				for _, x := range ms {
					switch {
					case x.TS != m.TS:
						out = append(out, x)
					case err == nil && !slices.ContainsFunc(ms, func(y slack.Message) bool { return y.TS == sent.TS }):
						if sent.ThreadTS == "" {
							sent.ThreadTS = thread
						}
						out = append(out, sent)
					}
				}
				return out
			}
			if c := s.chans[channel]; c != nil {
				c.Msgs = replace(c.Msgs)
				c.Version++
			}
			if thread != "" {
				t := s.Thread(channel, thread)
				t.Msgs = replace(t.Msgs)
				t.Version++
				if err == nil {
					s.replied(sent, false)
				}
			}
			if err != nil {
				s.Drafts[draftKey(channel, thread)] = text // so it isn't lost
				return tea.Batch(changed(), ui.Fail(errors.New("not sent: "+err.Error()+" (your text is back in the box)")))
			}
			info := s.Infos[channel]
			if thread == "" || broadcast {
				info.Latest = sent.TS
			}
			if slack.CmpTS(sent.TS, info.LastRead) > 0 && (thread == "" || broadcast) {
				info.LastRead = sent.TS
			}
			s.Infos[channel] = info
			return tea.Batch(changed(), ui.Emit(SentMsg{Was: m.TS, Msg: sent}))
		})
	})
}

func draftKey(channel, thread string) string {
	if thread == "" {
		return channel
	}
	return channel + "/" + thread
}

// DraftKey names what's being written in a conversation or thread.
func DraftKey(channel, thread string) string { return draftKey(channel, thread) }

// change makes f to a message wherever it shows, and on Slack with write; if
// that fails it's put back.
func (s *Store) change(m slack.Message, f func(*slack.Message), write func() error, done string) tea.Cmd {
	if Sending(m) {
		return ui.Fail(errSending)
	}
	key := m.Key()
	before := []slack.Message{}
	s.eachMessage(func(x *slack.Message) {
		if x.Key() == key {
			before = append(before, *x)
			f(x)
		}
	})
	s.pending[key]++
	return tea.Batch(changed(), func() tea.Msg {
		err := write()
		return do(func() tea.Cmd {
			if s.pending[key]--; s.pending[key] <= 0 {
				delete(s.pending, key)
			}
			if err != nil {
				i := 0
				s.eachMessage(func(x *slack.Message) {
					if x.Key() == key && i < len(before) {
						*x = before[i]
						i++
					}
				})
				return tea.Batch(changed(), ui.Fail(err))
			}
			if done == "" {
				return nil
			}
			return ui.Toast(done)
		})
	})
}

// Edit changes the text of one of your messages.
func (s *Store) Edit(m slack.Message, text string) tea.Cmd {
	wire := s.Mrkdwn(text)
	return s.change(m, func(x *slack.Message) { x.Text, x.Edited = wire, true },
		func() error { return s.Slack.Edit(m.Channel, m.TS, wire) }, "✓ edited")
}

// Delete takes one of your messages away.
func (s *Store) Delete(m slack.Message) tea.Cmd {
	if Sending(m) {
		return ui.Fail(errSending)
	}
	key := m.Key()
	type spot struct {
		list *[]slack.Message
		at   int
		m    slack.Message
		v    *int
	}
	var removed []spot
	take := func(list *[]slack.Message, v *int) {
		for i, x := range *list {
			if x.Key() == key {
				removed = append(removed, spot{list, i, x, v})
				*list = slices.Delete(slices.Clone(*list), i, i+1)
				*v++
				return
			}
		}
	}
	for _, c := range s.chans {
		take(&c.Msgs, &c.Version)
	}
	for _, t := range s.threads {
		take(&t.Msgs, &t.Version)
	}
	return tea.Batch(changed(), func() tea.Msg {
		err := s.Slack.Delete(m.Channel, m.TS)
		return do(func() tea.Cmd {
			if err != nil {
				for _, r := range removed {
					*r.list = slices.Insert(*r.list, min(r.at, len(*r.list)), r.m)
					*r.v++
				}
				return tea.Batch(changed(), ui.Fail(err))
			}
			if m.IsReply() {
				s.eachMessage(func(x *slack.Message) {
					if x.Channel == m.Channel && x.TS == m.ThreadTS && x.ReplyCount > 0 {
						x.ReplyCount--
					}
				})
			}
			return ui.Toast("🗑 deleted")
		})
	})
}

// React adds your emoji to a message, or takes it away.
func (s *Store) React(m slack.Message, name string, on bool) tea.Cmd {
	me := s.Me.Data.UserID
	done := ""
	if e := slack.Emoji(name); on && e != "" {
		done = e + " reacted"
	}
	cmd := s.change(m, func(x *slack.Message) { *x = x.WithReaction(name, me, on) },
		func() error { return s.Slack.React(m.Channel, m.TS, name, on) }, done)
	if name == MarkViewed || name == MarkDone { // your todo marks: the list of what you've reacted to
		in := slices.ContainsFunc(s.Reacted.Data, func(x slack.Message) bool { return x.Key() == m.Key() })
		if on && !in {
			next := append([]slack.Message{m.WithReaction(name, me, true)}, s.Reacted.Data...)
			s.Reacted.Data, s.Reacted.base = next, next
		}
	}
	return cmd
}

// Toggle is React, on if it isn't yours already.
func (s *Store) Toggle(m slack.Message, name string) tea.Cmd {
	return s.React(m, name, !m.Reacted(name, s.Me.Data.UserID))
}

// SendFiles sends files with a message (text may be empty) to a
// conversation or thread. It shows at once, uploading, then as Slack has it.
func (s *Store) SendFiles(channel, thread, text string, files []slack.Upload) tea.Cmd {
	wire := s.Mrkdwn(text)
	m := slack.Message{Channel: channel, TS: s.newID(), ThreadTS: thread, User: s.Me.Data.UserID, Text: wire, Pending: true}
	for _, f := range files {
		m.Files = append(m.Files, slack.File{Name: f.Name, Size: int64(len(f.Data))})
	}
	add := func(ms []slack.Message) []slack.Message { return append(ms, m) }
	drop := func(ms []slack.Message) []slack.Message {
		return slices.DeleteFunc(slices.Clone(ms), func(x slack.Message) bool { return x.TS == m.TS })
	}
	c := s.Channel(channel)
	if thread == "" {
		c.Msgs = add(c.Msgs)
		c.Version++
	} else {
		t := s.Thread(channel, thread)
		t.Msgs = add(t.Msgs)
		t.Version++
	}
	return tea.Batch(changed(), ui.Toast("uploading "+ui.Plural(len(files), "file")+"…"), func() tea.Msg {
		err := s.Slack.SendFiles(channel, thread, wire, files)
		return do(func() tea.Cmd {
			var reload tea.Cmd
			if thread == "" {
				c.Msgs = drop(c.Msgs)
				c.Version++
				reload = s.loadChannel(c, false)
			} else {
				t := s.Thread(channel, thread)
				t.Msgs = drop(t.Msgs)
				t.Version++
				reload = s.loadThread(t)
			}
			if err != nil {
				s.Drafts[draftKey(channel, thread)] = text
				return tea.Batch(changed(), ui.Fail(errors.New("not sent: "+err.Error()+" (your text is back in the box)")))
			}
			return tea.Batch(changed(), reload, ui.Toast("✓ sent"))
		})
	})
}
