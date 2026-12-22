package store

import (
	"context"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/state"
	"github.com/tristanmatthias/slk/internal/ui"
)

// The socket: with an app-level token, Slack pushes what happens as it
// happens, and the polling in live.go drops to a slow check that nothing's
// been missed.

type eventMsg struct{ ev slack.Event }

// Live is whether events are arriving as they happen, over the socket.
func (s *Store) Live() bool { return s.live.socket }

// startSocket connects, if there's an app token.
func (s *Store) startSocket() tea.Cmd {
	if s.AppToken == "" || s.events != nil {
		return nil
	}
	s.events = make(chan slack.Event, 256)
	ctx, stop := context.WithCancel(context.Background())
	s.stopSocket = stop
	dir := slack.ConfigDir()
	if s.Demo { // the demo's own: it mustn't feed your real slk its pretend events, or take yours
		dir = state.Path("live")
	}
	go s.Slack.ListenShared(ctx, s.AppToken, dir, s.events) // one for all your slk windows
	return s.nextEvent()
}

// Close stops the socket.
func (s *Store) Close() {
	s.offline()
	if s.stopSocket != nil {
		s.stopSocket()
	}
}

// EventMsg is an event as if the socket had brought it: for tests.
func EventMsg(ev slack.Event) tea.Msg { return eventMsg{ev} }

func (s *Store) nextEvent() tea.Cmd {
	if s.events == nil {
		return nil // no socket: an event from EventMsg
	}
	ch := s.events
	return func() tea.Msg { return eventMsg{<-ch} }
}

// event takes one event in, then waits for the next.
func (s *Store) event(ev slack.Event) tea.Cmd {
	next := s.nextEvent()
	switch ev.Type {
	case "status":
		was := s.live.socket
		s.live.socket = ev.Connected
		switch {
		case ev.Connected && !was:
			return tea.Batch(next, changed(), s.sweep(false)) // anything from while it was down
		case !ev.Connected && was:
			return tea.Batch(next, changed(), ui.Toast("live updates dropped, reconnecting…"))
		case ev.Err != nil && !was:
			s.live.socketErr = ev.Err
			return tea.Batch(next, changed())
		}
		return next
	case "message":
		switch ev.Subtype {
		case "message_changed":
			s.changedMsg(ev.Message)
		case "message_deleted":
			s.deleted(ev.Channel, ev.Deleted)
		default:
			return tea.Batch(next, s.arrive(ev.Message, ev.ChannelType))
		}
	case "reaction_added", "reaction_removed":
		s.reacted(ev.Channel, ev.TS, ev.User, ev.Reaction, ev.Type == "reaction_added")
	default:
		return next
	}
	s.dirty = true
	return tea.Batch(next, changed())
}

// arrive is a new message, from anyone, anywhere you are.
func (s *Store) arrive(m slack.Message, channelType string) tea.Cmd {
	if s.Mine(m) && s.sendingLike(m) {
		return nil // the send's own answer will put it in place
	}
	me := s.Me.Data.UserID
	if !m.IsReply() || m.Broadcast {
		if c := s.chans[m.Channel]; c != nil && c.Has {
			c.Msgs = s.mergeNew(c.Msgs, []slack.Message{m})
			c.Version++
		}
		info := s.Infos[m.Channel]
		if slack.CmpTS(m.TS, info.Latest) > 0 {
			info.Latest = m.TS
		}
		if m.User == me && slack.CmpTS(m.TS, info.LastRead) > 0 {
			info.LastRead = m.TS
		}
		s.Infos[m.Channel] = info
	}
	if m.IsReply() {
		s.replied(m, true)
		if s.Mine(m) {
			s.live.mineMu.Lock()
			if s.live.mine == nil {
				s.live.mine = map[string]bool{}
			}
			s.live.mine[m.Channel+"/"+m.ThreadTS] = true
			s.live.mineMu.Unlock()
		}
	}
	if slack.CmpTS(m.TS, s.live.last) > 0 {
		s.live.last = m.TS // the sweep needn't tell of it again
	}
	cmds := []tea.Cmd{changed()}
	c, known := s.Conv(m.Channel)
	if k, ok := kindOf(channelType, m.Channel); ok && !known {
		c.Kind = k
		cmds = append(cmds, s.met(m, k))
	}
	if it, ok := s.forYou(slack.Found{Message: m, Kind: c.Kind}); ok {
		it.Link = s.Link(m)
		s.addActivity(it)
		s.keepLive(it)
		if s.Away || m.Channel != s.live.channel || m.IsReply() && m.ThreadTS != s.live.thread {
			cmds = append(cmds, ui.Emit(NewMsg{it}))
		}
	}
	s.dirty = true
	return tea.Batch(cmds...)
}

// sendingLike is whether one of your sends on its way is this message.
func (s *Store) sendingLike(m slack.Message) bool {
	var list []slack.Message
	if m.IsReply() {
		if t := s.threads[m.Channel+"/"+m.ThreadTS]; t != nil {
			list = t.Msgs
		}
	} else if c := s.chans[m.Channel]; c != nil {
		list = c.Msgs
	}
	return slices.ContainsFunc(list, func(x slack.Message) bool { return Sending(x) && x.Text == m.Text })
}

// changedMsg is an edit, wherever the message shows.
func (s *Store) changedMsg(m slack.Message) {
	s.eachMessage(func(x *slack.Message) {
		if x.Channel == m.Channel && x.TS == m.TS {
			x.Text, x.Edited, x.Attachments, x.Files = m.Text, true, m.Attachments, m.Files
		}
	})
}

// deleted takes a message away, wherever it shows.
func (s *Store) deleted(channel, ts string) {
	gone := func(x slack.Message) bool { return x.Channel == channel && x.TS == ts }
	for _, c := range s.chans {
		if c.ID == channel {
			c.Msgs = slices.DeleteFunc(slices.Clone(c.Msgs), gone)
			c.Version++
		}
	}
	for _, t := range s.threads {
		t.Msgs = slices.DeleteFunc(slices.Clone(t.Msgs), gone)
		t.Version++
	}
	s.Activity.Data = slices.DeleteFunc(slices.Clone(s.Activity.Data), func(it Item) bool { return gone(it.Message) })
	s.forget(channel + "/" + ts)
}

// reacted puts someone's reaction on a message, or takes it off.
func (s *Store) reacted(channel, ts, user, name string, on bool) {
	s.eachMessage(func(x *slack.Message) {
		if x.Channel != channel || x.TS != ts {
			return
		}
		x.Reactions = slices.Clone(x.Reactions)
		i := slices.IndexFunc(x.Reactions, func(r slack.Reaction) bool { return r.Name == name })
		switch {
		case on && i < 0:
			x.Reactions = append(x.Reactions, slack.Reaction{Name: name, Count: 1, Users: []string{user}})
		case on && !slices.Contains(x.Reactions[i].Users, user):
			r := &x.Reactions[i]
			r.Users, r.Count = append(slices.Clone(r.Users), user), r.Count+1
		case !on && i >= 0 && slices.Contains(x.Reactions[i].Users, user):
			r := &x.Reactions[i]
			r.Users, r.Count = slices.DeleteFunc(slices.Clone(r.Users), func(u string) bool { return u == user }), r.Count-1
			if r.Count <= 0 {
				x.Reactions = slices.Delete(x.Reactions, i, i+1)
			}
		}
	})
}
