package store

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/ui"
)

// The live feed. Slack only streams events to apps with a bot, so slk asks:
//
//   - every liveEvery, the conversation and thread on screen, for what's new
//     (and every fullEvery their newest page whole, for edits and reactions);
//   - every other time, the whole workspace, with one search for the newest
//     messages anywhere. That's what moves unread marks, puts mentions and
//     replies on your activity, and fills in conversations that are loaded but
//     not on screen.
//
// So everything arrives within a few seconds, for about 30 calls a minute.

const (
	liveEvery = 3 * time.Second
	sweepN    = 30 // messages the workspace search gets each time
	// socketSlow is how much less often slk asks while the socket's up.
	socketSlow = 10
)

type live struct {
	channel, thread string // on screen
	last            string // the newest message the workspace search has seen
	n               int    // ticks
	sweeping        bool
	infos           bool // where you've read to is loading
	mineMu          sync.Mutex
	mine            map[string]bool               // threads you've written in, by channel/ts
	socket          bool                          // events are arriving over the socket
	socketErr       error                         // why it couldn't connect
	met             map[string]slack.Conversation // conversations messages came from before your list had them
}

type liveTick struct{}

// NewMsg is a message that's just arrived that's for you: a mention, a DM, a
// reply in a thread you're in. The app says so, unless it's on screen.
type NewMsg struct{ Item Item }

func (s *Store) startLive() tea.Cmd {
	return tea.Batch(s.sweep(true), tea.Tick(liveEvery, func(time.Time) tea.Msg { return liveTick{} }))
}

func (s *Store) liveTick() tea.Cmd {
	s.live.n++
	s.idle()
	cmds := []tea.Cmd{tea.Tick(liveEvery, func(time.Time) tea.Msg { return liveTick{} }), s.lookGroups()}
	if s.live.n%feedEvery == 0 { // the socket doesn't say when Activity's read state changes
		cmds = append(cmds, s.loadFeed())
	}
	if s.live.socket && s.live.n%socketSlow != 0 {
		return tea.Batch(cmds...) // the socket brings it; this is only a check now and then
	}
	if id := s.live.channel; id != "" {
		if c := s.Channel(id); c.Has && !c.busy {
			cmds = append(cmds, s.loadChannel(c, time.Since(c.full) > fullEvery))
		}
	}
	if s.live.thread != "" && s.live.n%2 == 0 {
		if t := s.Thread(s.live.channel, s.live.thread); t.Has && !t.busy {
			cmds = append(cmds, s.loadThread(t))
		}
	}
	if s.live.n%2 == 1 {
		cmds = append(cmds, s.sweep(false))
	}
	return tea.Batch(cmds...)
}

// sweep searches the whole workspace for its newest messages. The first
// goes further back, to find each conversation's newest message for its
// unread mark.
func (s *Store) sweep(first bool) tea.Cmd {
	if s.live.sweeping {
		return nil
	}
	s.live.sweeping = true
	pages := 1
	if first {
		pages = 3
	}
	return func() tea.Msg {
		var all []slack.Found
		var err error
		for p := 1; p <= pages; p++ {
			n := sweepN
			if first {
				n = 100
			}
			var found []slack.Found
			found, _, err = s.Slack.Search("*", n, p)
			all = append(all, found...)
			if err != nil || len(found) < n {
				break
			}
		}
		return do(func() tea.Cmd {
			s.live.sweeping = false
			if err != nil && len(all) == 0 {
				return nil // it'll try again in a moment
			}
			return s.arrived(all, first)
		})
	}
}

// arrived takes what the workspace search found, newest first.
func (s *Store) arrived(found []slack.Found, first bool) tea.Cmd {
	slices.SortFunc(found, func(a, b slack.Found) int { return slack.CmpTS(a.TS, b.TS) })
	me := s.Me.Data.UserID
	var cmds []tea.Cmd
	news := false
	for _, f := range found {
		m := f.Message
		if m.Channel == "" || s.live.last != "" && slack.CmpTS(m.TS, s.live.last) <= 0 {
			continue
		}
		news = true
		info := s.Infos[m.Channel]
		if !m.IsReply() || m.Broadcast {
			if slack.CmpTS(m.TS, info.Latest) > 0 {
				info.Latest = m.TS
			}
			if m.User == me && slack.CmpTS(m.TS, info.LastRead) > 0 {
				info.LastRead = m.TS
			}
			if c := s.chans[m.Channel]; c != nil && c.Has && !first && !(s.Mine(m) && s.sendingLike(m)) { // the one on screen too: the socket may have missed it
				c.Msgs = s.mergeNew(c.Msgs, []slack.Message{m})
				c.Version++
			}
		}
		s.Infos[m.Channel] = info
		if m.IsReply() && !first {
			s.replied(m, false)
		}
		cmds = append(cmds, s.met(m, f.Kind))
		if first || s.live.last == "" {
			continue
		}
		if it, ok := s.forYou(f); ok {
			s.addActivity(it)
			s.keepLive(it)
			if s.Away || m.Channel != s.live.channel || m.IsReply() && m.ThreadTS != s.live.thread {
				cmds = append(cmds, ui.Emit(NewMsg{it}))
			}
		}
	}
	if len(found) > 0 {
		if newest := found[len(found)-1].TS; slack.CmpTS(newest, s.live.last) > 0 {
			s.live.last = newest
		}
	}
	if news {
		s.dirty = true
		cmds = append(cmds, changed())
	}
	return tea.Batch(cmds...)
}

// replied is a reply that's arrived: the thread's count, and the thread if
// it's loaded.
func (s *Store) replied(m slack.Message, onScreenToo bool) {
	for _, c := range s.chans {
		if c.ID != m.Channel {
			continue
		}
		for i := range c.Msgs {
			if p := &c.Msgs[i]; p.TS == m.ThreadTS && slack.CmpTS(m.TS, p.LatestReply) > 0 {
				p.ThreadTS, p.ReplyCount, p.LatestReply = p.TS, p.ReplyCount+1, m.TS
				if !slices.Contains(p.ReplyUsers, m.User) {
					p.ReplyUsers = append(p.ReplyUsers, m.User)
				}
				c.Version++
			}
		}
	}
	if t := s.threads[m.Channel+"/"+m.ThreadTS]; t != nil && t.Has && (onScreenToo || m.ThreadTS != s.live.thread) {
		t.Msgs = s.mergeNew(t.Msgs, []slack.Message{m})
		t.Version++
	}
}

// met is a conversation a message's come from that isn't on your list yet:
// someone's DMed you for the first time, or you've been added somewhere.
// A DM shows at once; the list's loaded again for the rest of it.
func (s *Store) met(m slack.Message, kind slack.Kind) tea.Cmd {
	if _, known := s.Conv(m.Channel); known || m.Channel == "" {
		return nil
	}
	if s.live.met == nil {
		s.live.met = map[string]slack.Conversation{}
	}
	if _, done := s.live.met[m.Channel]; !done {
		c := slack.Conversation{ID: m.Channel, Kind: kind, Updated: m.Time().UnixMilli()}
		if kind == slack.KindDM && !s.Mine(m) {
			c.User = m.User
		}
		s.live.met[m.Channel] = c
		s.keepMet()
	}
	return s.Convs.Invalidate()
}

// keepMet keeps the conversations met that a load of your list hasn't got
// yet: Slack can be a moment behind.
func (s *Store) keepMet() {
	var add []slack.Conversation
	for id, c := range s.live.met {
		switch {
		case slices.ContainsFunc(s.Convs.Data, func(x slack.Conversation) bool { return x.ID == id }):
			delete(s.live.met, id) // it's on the list now, all of it
		case c.Kind == slack.KindDM && c.User != "":
			add = append(add, c)
		}
	}
	if len(add) > 0 {
		s.Convs.Data = slices.Concat(s.Convs.Data, add)
	}
	s.indexConvs()
}

// kindOf is the kind of conversation an event's channel_type says, or if
// it says none, the channel's ID (a DM's starts with D).
func kindOf(channelType, id string) (slack.Kind, bool) {
	if channelType == "" && strings.HasPrefix(id, "D") {
		return slack.KindDM, true
	}
	switch channelType {
	case "im":
		return slack.KindDM, true
	case "mpim":
		return slack.KindGroup, true
	case "group":
		return slack.KindPrivate, true
	case "channel":
		return slack.KindChannel, true
	}
	return 0, false
}

// forYou is whether a message that's arrived belongs on your activity.
func (s *Store) forYou(f slack.Found) (Item, bool) {
	m := f.Message
	if s.Mine(m) {
		return Item{}, false
	}
	it := Item{Message: m, Link: f.Link}
	c, _ := s.Conv(m.Channel)
	switch {
	case s.MentionsMe(m):
		it.Kind = KindMention
	case m.IsReply() && s.inThread(m.Channel, m.ThreadTS):
		it.Kind = KindReply
	case c.IsDM() || f.Kind == slack.KindDM || f.Kind == slack.KindGroup:
		it.Kind = KindDM
	default:
		return Item{}, false
	}
	return it, true
}

func (s *Store) inThread(channel, ts string) bool {
	s.live.mineMu.Lock()
	defer s.live.mineMu.Unlock()
	return s.live.mine[channel+"/"+ts]
}

// ---- where you've read to ----

// loadInfos asks where you've read to in every conversation that's new, the
// DMs first as Slack counts their unread messages too.
func (s *Store) loadInfos() tea.Cmd {
	if s.live.infos {
		return nil
	}
	var todo []slack.Conversation
	for _, c := range s.Convs.Data {
		if _, ok := s.Infos[c.ID]; !ok || c.IsDM() {
			todo = append(todo, c)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	slices.SortStableFunc(todo, func(a, b slack.Conversation) int {
		ad, bd := a.IsDM(), b.IsDM()
		if ad != bd {
			if ad {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.Updated, a.Updated)
	})
	s.live.infos = true
	// in batches, each shown as it comes
	const batch = 12
	var next func(i int) tea.Cmd
	next = func(i int) tea.Cmd {
		if i >= len(todo) {
			s.live.infos = false
			return nil
		}
		chunk := todo[i:min(i+batch, len(todo))]
		return func() tea.Msg {
			got := make([]slack.Info, len(chunk))
			ok := make([]bool, len(chunk))
			var wg sync.WaitGroup
			for j, c := range chunk {
				wg.Add(1)
				go func() {
					defer wg.Done()
					info, err := s.Slack.Info(c.ID)
					got[j], ok[j] = info, err == nil
				}()
			}
			wg.Wait()
			return do(func() tea.Cmd {
				for j, c := range chunk {
					if !ok[j] {
						continue
					}
					was := s.Infos[c.ID]
					info := got[j]
					if slack.CmpTS(was.Latest, info.Latest) > 0 {
						info.Latest = was.Latest // the search saw newer
					}
					if slack.CmpTS(was.LastRead, info.LastRead) > 0 {
						info.LastRead = was.LastRead
					}
					if info.Unread > 0 && info.Latest == "" {
						info.Latest = slack.TS(time.Now())
					}
					s.Infos[c.ID] = info
				}
				s.dirty = true
				return tea.Batch(changed(), next(i+batch))
			})
		}
	}
	return next(0)
}

// sawLatest notes a conversation's newest message, from loading it.
func (s *Store) sawLatest(id string, msgs []slack.Message) {
	for i := len(msgs) - 1; i >= 0; i-- {
		if m := msgs[i]; !Sending(m) && (!m.IsReply() || m.Broadcast) {
			info := s.Infos[id]
			if slack.CmpTS(m.TS, info.Latest) > 0 {
				info.Latest = m.TS
				s.Infos[id] = info
			}
			return
		}
	}
}

// Unread is whether a conversation has messages you haven't read.
func (s *Store) Unread(id string) bool {
	info, ok := s.Infos[id]
	if !ok {
		return false
	}
	if info.Unread > 0 && info.Latest == "" {
		return true
	}
	return info.Latest != "" && slack.CmpTS(info.Latest, info.LastRead) > 0
}

// Mentions is how many messages in a conversation mention you that you
// haven't read; for a DM, how many unread messages there are.
func (s *Store) Mentions(id string) int {
	info := s.Infos[id]
	if !s.Unread(id) {
		return 0
	}
	c, _ := s.Conv(id)
	n := 0
	for _, it := range s.Activity.Data {
		if it.Channel == id && slack.CmpTS(it.TS, info.LastRead) > 0 && (!it.IsReply() || it.Broadcast) {
			n++
		}
	}
	if c.IsDM() {
		return max(n, info.Unread, 1)
	}
	return n
}

// MarkRead says you've read a conversation up to its newest message.
func (s *Store) MarkRead(id string) tea.Cmd {
	info := s.Infos[id]
	latest := info.Latest
	if c := s.chans[id]; c != nil {
		for i := len(c.Msgs) - 1; i >= 0; i-- {
			if !Sending(c.Msgs[i]) {
				if slack.CmpTS(c.Msgs[i].TS, latest) > 0 {
					latest = c.Msgs[i].TS
				}
				break
			}
		}
	}
	if latest == "" || slack.CmpTS(latest, info.LastRead) <= 0 && info.Unread == 0 {
		return nil
	}
	info.LastRead, info.Latest, info.Unread = latest, latest, 0
	s.Infos[id] = info
	s.dirty = true
	return tea.Batch(changed(), func() tea.Msg {
		if err := s.Slack.Mark(id, latest); err != nil {
			return ui.ToastMsg{Text: "couldn't mark it read on Slack: " + err.Error(), Err: true}
		}
		return nil
	})
}

// MarkUnread puts a conversation back to unread from a message on.
func (s *Store) MarkUnread(id, ts string) tea.Cmd {
	info := s.Infos[id]
	before := prevTS(ts)
	info.LastRead = before
	s.Infos[id] = info
	s.dirty = true
	return tea.Batch(changed(), func() tea.Msg {
		if err := s.Slack.Mark(id, before); err != nil {
			return ui.ToastMsg{Text: err.Error(), Err: true}
		}
		return ui.ToastMsg{Text: "marked unread"}
	})
}

// prevTS is a timestamp just before ts.
func prevTS(ts string) string {
	t := slack.TSTime(ts).Add(-time.Microsecond)
	return slack.TS(t)
}

// Newest is a conversation's newest message's time, for ordering them.
func (s *Store) Newest(id string) string { return s.Infos[id].Latest }
