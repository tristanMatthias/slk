// Package chats is the conversations page: your channels and DMs down the
// left, the one you're on beside them, and the box to write in under it.
// It's two panes, as in vim: h and l (or tab) move between them, and the
// keys are the pane's. Moving through the list shows each conversation as you
// pass it; it's marked read once you're in it and at the bottom.
package chats

import (
	"cmp"
	"fmt"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/slk/internal/chat"
	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/state"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/thread"
	"github.com/tristanmatthias/slk/internal/ui"
)

type pane int

const (
	side pane = iota
	msgs
)

// section is a part of the list. A conversation is in the first that takes
// it.
type section struct {
	Key, Title string
	Match      func(m *Model, c slack.Conversation) bool
	Less       func(m *Model, a, b slack.Conversation) int
}

var sections = []section{
	{Key: "starred", Title: "★ Starred",
		Match: func(m *Model, c slack.Conversation) bool { return m.starred[c.ID] },
		Less:  byName},
	{Key: "channels", Title: "Channels",
		Match: func(m *Model, c slack.Conversation) bool { return !c.IsDM() },
		Less:  byName},
	{Key: "dms", Title: "Direct messages",
		Match: func(m *Model, c slack.Conversation) bool { return c.IsDM() },
		Less:  byRecent},
}

func byName(m *Model, a, b slack.Conversation) int {
	return strings.Compare(strings.ToLower(m.st.Title(a.ID)), strings.ToLower(m.st.Title(b.ID)))
}

func byRecent(m *Model, a, b slack.Conversation) int {
	return cmp.Or(slack.CmpTS(m.st.Newest(b.ID), m.st.Newest(a.ID)), byName(m, a, b))
}

// dmsShown is how many DMs are listed: the most recent. ^k finds the rest.
const dmsShown = 40

// row is a line of the list: a section's title, or a conversation.
type row struct {
	section int
	conv    string // "" for the title
}

type Model struct {
	st    *store.Store
	rows  []row
	list  ui.List
	focus pane
	folds ui.Folds

	cur   string // the conversation shown
	log   *chat.Log
	input *chat.Input

	starred    map[string]bool
	unreadOnly bool

	filter ui.Search // narrows the list
	find   ui.Search // finds in the conversation
	keys   ui.KeyState

	peek        int    // counts cursor moves, so only the one it rests on is loaded
	pendingGoto string // a message to put the cursor on once it's loaded

	w, h, sideW int
	hidden      bool // the sidebar's collapsed (it shows while you're in it)
	laidOut     int  // the sidebar width the panes were last sized for
}

var (
	starredSetting    = state.Setting[[]string]{Key: "chats.starred"}
	unreadOnlySetting = state.Setting[bool]{Key: "chats.unreadOnly"}
	lastSetting       = state.Setting[string]{Key: "chats.last"}
	hiddenSetting     = state.Setting[bool]{Key: "chats.sidebarHidden"}
)

func New(st *store.Store) *Model {
	m := &Model{st: st, folds: ui.Folds{}, starred: map[string]bool{}, log: chat.NewLog(st, false), input: chat.NewInput(st, ""),
		filter: ui.NewSearch("filter", "channels and people"), find: ui.NewSearch("find", "in this conversation"),
		unreadOnly: unreadOnlySetting.Get(false), cur: lastSetting.Get(""), hidden: hiddenSetting.Get(false)}
	for _, id := range starredSetting.Get(nil) {
		m.starred[id] = true
	}
	m.log.Match = m.matches
	return m
}

// peekMsg opens the conversation the cursor stopped on.
type peekMsg struct{ n int }

const peekAfter = 90 * time.Millisecond

func (m *Model) Init() tea.Cmd {
	m.layout()
	if m.cur != "" {
		return m.open(m.cur)
	}
	return nil
}

// Activate is the page coming on screen: it watches what it shows again.
func (m *Model) Activate() tea.Cmd {
	if m.cur == "" {
		return nil
	}
	return m.st.Watch(m.cur, "")
}

// ---- keys ----

var sideKeys = ui.Keymap[*Model]{
	{Key: ui.K.Chat.Sidebar, Help: "sidebar", Icon: "◧", Doc: "Collapses the conversation list, or brings it back. While it's collapsed, going to it (h) shows it until you're back in the messages. slk remembers.", Do: (*Model).toggleSidebar},
	{Key: ui.K.Chat.Person, Help: "who", Icon: "👤", Hidden: true, When: func(m *Model) bool { c, _ := m.st.Conv(m.selected()); return c.Kind == slack.KindDM },
		Doc: "On a DM: their card, with whether they're active, their status and local time.", Do: func(m *Model) tea.Cmd { c, _ := m.st.Conv(m.selected()); return chat.Card(m.st, c.User) }},
	{Key: ui.K.Nav.Down, Label: "j/k", Help: "move", Icon: "↕️", Doc: "Moves through your conversations, showing each one as you pass it.", Do: func(m *Model) tea.Cmd { return m.moveSide(1) }, Count: true},
	{Key: ui.K.Nav.Up, Hidden: true, Count: true, Do: func(m *Model) tea.Cmd { return m.moveSide(-1) }},
	{Key: ui.K.Nav.HalfDown, Label: "^d/^u", Help: "half page", Hidden: true, Icon: "⏬", Doc: "Half a screen at a time.", Do: func(m *Model) tea.Cmd { return m.moveSide(m.list.Page()) }},
	{Key: ui.K.Nav.HalfUp, Hidden: true, Do: func(m *Model) tea.Cmd { return m.moveSide(-m.list.Page()) }},
	{Key: ui.K.Nav.Top, Label: "gg/G", Help: "top / bottom", Hidden: true, Icon: "⏫", Doc: "The top or bottom of the list.", Do: func(m *Model) tea.Cmd { return m.moveSide(-1 << 20) }},
	{Key: ui.K.Nav.Bottom, Hidden: true, Do: func(m *Model) tea.Cmd { return m.moveSide(1 << 20) }},
	{Key: ui.K.Nav.Into, Help: "open", Label: "⏎/l", Icon: "📂", Doc: "Goes into the conversation, to read and write.", Do: func(m *Model) tea.Cmd {
		if c := m.selected(); c != "" {
			return tea.Batch(m.open(c), m.focusMsgs())
		}
		return m.toggleFold()
	}},
	{Key: ui.K.Write.Insert, Help: "write", Icon: "✏️", When: func(m *Model) bool { return m.selected() != "" }, Doc: "Opens the conversation and puts you in the box to write in.", Do: func(m *Model) tea.Cmd {
		return tea.Batch(m.open(m.selected()), m.insert())
	}},
	{Key: ui.K.Chat.NextUnread, Label: "u/U", Help: "next unread", Icon: "🔵", Doc: "Jumps to the next conversation with something you haven't read, and shows it. `U` goes back.", Do: func(m *Model) tea.Cmd { return m.nextUnread(1) }},
	{Key: ui.K.Chat.PrevUnread, Hidden: true, Do: func(m *Model) tea.Cmd { return m.nextUnread(-1) }},
	{Key: ui.K.Filter.Next, Help: "unread only", Icon: "🔎", Doc: "Lists only the conversations with something unread, or all of them again. slk remembers.", Do: func(m *Model) tea.Cmd {
		m.unreadOnly = !m.unreadOnly
		unreadOnlySetting.Set(m.unreadOnly)
		m.layout()
		return ui.Toast(map[bool]string{true: "unread only", false: "all conversations"}[m.unreadOnly])
	}},
	{Key: ui.K.Chat.Star, Help: "star", Icon: "⭐", When: func(m *Model) bool { return m.selected() != "" }, Doc: "Stars the conversation, to keep it at the top, or unstars it.", Do: (*Model).toggleStar},
	{Key: ui.K.Chat.MarkRead, Help: "mark read", Icon: "✔️", When: func(m *Model) bool { return m.selected() != "" }, Doc: "Marks the conversation read, on Slack too.", Do: func(m *Model) tea.Cmd { return m.st.MarkRead(m.selected()) }},
	{Key: ui.K.Chat.MarkAllRead, Help: "mark all read", Icon: "🧹", Doc: "Marks every conversation read, after asking.", Do: (*Model).markAllRead},
	{Key: ui.K.List.Fold, Help: "fold", Icon: "📁", Hidden: true, Doc: "Folds a section of the list away, or opens it.", Do: (*Model).toggleFold},
	{Key: ui.K.List.Search, Help: "filter", Icon: "🔎", Doc: "Narrows the list to conversations whose name has what you type.", Do: func(m *Model) tea.Cmd { cmd := m.filter.Open(); m.resize(); return cmd }},
	{Key: ui.K.Nav.Cancel, Hidden: true, When: func(m *Model) bool { return m.filter.Query() != "" }, Do: func(m *Model) tea.Cmd {
		m.filter.Clear()
		m.resize()
		m.layout()
		return nil
	}},
	{Key: ui.K.Panes.Switch, Label: "tab", Help: "messages", Hidden: true, Icon: "➡️", Doc: "Goes to the messages.", Do: (*Model).focusMsgs},
	{Key: ui.K.Panes.Right, Hidden: true, Do: (*Model).focusMsgs},
	{Key: ui.K.List.Refresh, Help: "refresh", Hidden: true, Icon: "🔄", Doc: "Loads your conversations again.", Do: func(m *Model) tea.Cmd { return tea.Batch(m.st.Convs.Refresh(), m.st.RefreshChannel(m.cur)) }},
	{Key: ui.K.App.Quit, Help: "quit", Hidden: true, Icon: "🚪", Doc: "Quits slk.", Do: func(*Model) tea.Cmd { return tea.Quit }},
}

var msgKeys = ui.Keymap[*Model]{
	{Key: ui.K.Chat.Sidebar, Help: "sidebar", Icon: "◧", Doc: "Collapses the conversation list, or brings it back. While it's collapsed, going to it (h) shows it until you're back in the messages. slk remembers.", Do: (*Model).toggleSidebar},
	{Key: ui.K.Nav.Down, Label: "j/k", Help: "move", Icon: "↕️", Count: true, Doc: "Moves a message at a time. Going up past the oldest loads older ones.", Do: func(m *Model) tea.Cmd { m.log.Move(1); return m.read() }},
	{Key: ui.K.Nav.Up, Hidden: true, Count: true, Do: func(m *Model) tea.Cmd { m.log.Move(-1); return m.older() }},
	{Key: ui.K.Nav.HalfDown, Label: "^d/^u", Help: "half page", Hidden: true, Icon: "⏬", Doc: "Half a screen at a time.", Do: func(m *Model) tea.Cmd { m.log.Page(1); return m.read() }},
	{Key: ui.K.Nav.HalfUp, Hidden: true, Do: func(m *Model) tea.Cmd { m.log.Page(-1); return m.older() }},
	{Key: ui.K.Nav.Top, Label: "gg/G", Help: "oldest / newest", Hidden: true, Icon: "⏫", Doc: "The oldest message loaded, or the newest.", Do: func(m *Model) tea.Cmd { m.log.First(); return m.older() }},
	{Key: ui.K.Nav.Bottom, Hidden: true, Do: func(m *Model) tea.Cmd { m.log.Last(); return m.read() }},
	{Key: ui.K.Chat.Thread, Label: "⏎/l", Help: "thread", Icon: "🧵", When: (*Model).onMsg, Doc: "Opens the message's thread, to read the replies or start one.", Do: func(m *Model) tea.Cmd { return m.openThread(false) }},
	{Key: ui.K.Write.Reply, Help: "reply", Icon: "↩️", When: (*Model).onMsg, Doc: "Opens the message's thread with the box ready to reply in.", Do: func(m *Model) tea.Cmd { return m.openThread(true) }},
	{Key: ui.K.Chat.Unfold, Help: "read it all", Icon: "📜", Hidden: true, When: (*Model).onMsg, Doc: "Shows a long message whole, or folds it again.", Do: func(m *Model) tea.Cmd {
		m.log.Unfold()
		return nil
	}},
	{Key: ui.K.Write.Insert, Label: "i/a", Help: "write", Icon: "✏️", Doc: "Puts you in the box at the bottom, to write to the conversation. `esc` comes out, keeping what you've written.", Do: (*Model).insert},
	{Key: ui.K.Write.Append, Hidden: true, Do: (*Model).insert},
	{Key: ui.K.Chat.Person, Help: "who", Icon: "👤", When: (*Model).onMsg, Doc: "Their card: who they are, whether they're active, their status and local time, and a DM with them.", Do: func(m *Model) tea.Cmd { msg, _ := m.log.Cur(); return chat.Card(m.st, msg.User) }},
	{Key: ui.K.Write.React, Help: "react", Icon: "😀", When: (*Model).onMsg, Doc: "Adds an emoji: pick one of the usual, or type to find any.", Do: func(m *Model) tea.Cmd { msg, _ := m.log.Cur(); return chat.ReactPicker(m.st, msg) }},
	{Key: ui.K.Mark.Viewed, Help: "keep", Icon: "📌", When: (*Model).onMsg, Doc: "Puts just this message on your [todo](@todo) list, viewed, or takes it off. Kept here, not on Slack: no reaction.", Do: func(m *Model) tea.Cmd { msg, _ := m.log.Cur(); return chat.Keep(m.st, msg) }},
	{Key: ui.K.Mark.Done, Help: "✅", Icon: "✅", When: (*Model).onMsg, Doc: "Puts your ✅ on the message: done, on your [todo](@todo) list.", Do: func(m *Model) tea.Cmd { msg, _ := m.log.Cur(); return m.st.Toggle(msg, store.MarkDone) }},
	{Key: ui.K.Write.Edit, Help: "edit", Icon: "📝", When: func(m *Model) bool { return m.onMine() }, Doc: "Edits your message. `↑` in an empty box edits your last one.", Do: func(m *Model) tea.Cmd { msg, _ := m.log.Cur(); return chat.EditMessage(m.st, msg) }},
	{Key: ui.K.Write.Delete, Label: "dd", Help: "delete", Icon: "🗑", When: func(m *Model) bool { return m.onMine() }, Doc: "Deletes your message, after asking.", Do: func(m *Model) tea.Cmd { msg, _ := m.log.Cur(); return chat.DeleteMessage(m.st, msg) }},
	{Key: ui.K.Chat.MarkRead, Help: "mark unread", Icon: "🔵", Hidden: true, When: (*Model).onMsg, Doc: "Marks the conversation unread from this message on.", Do: func(m *Model) tea.Cmd {
		msg, _ := m.log.Cur()
		m.log.Unread = prev(msg.TS)
		m.log.Reset()
		m.sync()
		m.log.Goto(msg.TS)
		return m.st.MarkUnread(m.cur, msg.TS)
	}},
	{Key: ui.K.List.Search, Help: "find", Icon: "🔎", Doc: "Finds messages in what's loaded of the conversation; `n` and `N` step through them.", Do: func(m *Model) tea.Cmd { cmd := m.find.Open(); m.resize(); return cmd }},
	{Key: ui.K.Find.Next, Label: "n/N", Help: "next match", Hidden: true, When: func(m *Model) bool { return m.find.Query() != "" }, Do: func(m *Model) tea.Cmd { return m.seek(-1) }},
	{Key: ui.K.Find.Prev, Hidden: true, When: func(m *Model) bool { return m.find.Query() != "" }, Do: func(m *Model) tea.Cmd { return m.seek(1) }},
	{Key: ui.K.Nav.Cancel, Hidden: true, When: func(m *Model) bool { return m.find.Query() != "" }, Do: func(m *Model) tea.Cmd { m.find.Clear(); m.resize(); return nil }},
	{Key: ui.K.Chat.Older, Help: "older", Hidden: true, Icon: "⏪", Doc: "Loads older messages.", Do: func(m *Model) tea.Cmd { return m.st.LoadOlder(m.cur) }},
	{Key: ui.K.Nav.Left, Label: "h/esc", Help: "conversations", Icon: "⬅️", Doc: "Back to the list of conversations.", Do: (*Model).focusSide},
	{Key: ui.K.Panes.Switch, Hidden: true, Do: (*Model).focusSide},
	{Key: ui.K.Panes.Left, Hidden: true, Do: (*Model).focusSide},
	{Key: ui.K.Nav.Cancel, Hidden: true, Do: (*Model).focusSide},
	{Key: ui.K.List.Refresh, Help: "refresh", Hidden: true, Icon: "🔄", Doc: "Loads the conversation again.", Do: func(m *Model) tea.Cmd { return m.st.RefreshChannel(m.cur) }},
	{Key: ui.K.App.Quit, Hidden: true, Do: func(*Model) tea.Cmd { return tea.Quit }},
}

func prev(ts string) string { return slack.TS(slack.TSTime(ts).Add(-time.Microsecond)) }

func (m *Model) onMsg() bool { _, ok := m.log.Cur(); return ok }
func (m *Model) onMine() bool {
	msg, ok := m.log.Cur()
	return ok && m.st.Mine(msg) && !store.Sending(msg)
}

// ---- update ----

func (m *Model) Update(msg tea.Msg) tea.Cmd {
	cmd := m.update(msg)
	if m.sw() != m.laidOut { // the sidebar came or went (you went to it, or left it)
		m.resize()
	}
	return cmd
}

// sw is the sidebar's width as it shows now: none while it's collapsed and
// you're not in it.
func (m *Model) sw() int {
	if m.hidden && m.focus != side {
		return 0
	}
	return m.sideW
}

func (m *Model) toggleSidebar() tea.Cmd {
	m.hidden = !m.hidden
	hiddenSetting.Set(m.hidden)
	if m.hidden && m.focus == side && m.cur != "" {
		m.focus = msgs
	}
	m.resize()
	return nil
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case store.ChangedMsg:
		m.layout()
		m.sync()
		return m.read()
	case store.SentMsg:
		m.sync()
		return nil
	case peekMsg:
		if msg.n == m.peek {
			if c := m.selected(); c != "" && c != m.cur {
				return m.open(c)
			}
		}
		return nil
	case tea.KeyPressMsg:
		return m.key(msg)
	case tea.PasteMsg:
		if m.input.Focused() {
			cmd, _, _ := m.input.Update(msg)
			m.resize()
			return cmd
		}
	case ui.ClickMsg:
		switch msg.Kind {
		case "side":
			m.list.Click(msg.Y)
			m.focus = side
			if c := m.selected(); c != "" {
				if msg.Double {
					return tea.Batch(m.open(c), m.focusMsgs())
				}
				return m.open(c)
			}
			return m.toggleFold()
		case "log":
			m.focus = msgs
			m.log.Click(msg.Y)
			if msg.Double {
				return m.openThread(false)
			}
		case "input":
			return m.insert()
		}
		return nil
	case ui.WheelMsg:
		switch msg.Kind {
		case "side":
			m.list.Wheel(msg.Delta)
		case "log":
			m.log.Wheel(msg.Delta)
			if msg.Delta < 0 {
				return m.older()
			}
		}
		return nil
	}
	// the cursor's blink
	if m.input.Focused() {
		cmd, _, _ := m.input.Update(msg)
		return cmd
	}
	if m.filter.Typing() {
		cmd, _ := m.filter.Update(msg)
		return cmd
	}
	if m.find.Typing() {
		cmd, _ := m.find.Update(msg)
		return cmd
	}
	return nil
}

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	switch {
	case m.input.Focused():
		cmd, ev, text := m.input.Update(msg)
		m.resize()
		switch ev {
		case chat.Sent:
			m.st.Drafts[m.cur] = ""
			m.log.Last()
			if files := m.input.TakeFiles(); len(files) > 0 {
				m.resize()
				return tea.Batch(cmd, m.st.SendFiles(m.cur, "", text, files))
			}
			return tea.Batch(cmd, m.st.Send(m.cur, "", text, false))
		case chat.EditLast:
			if last, ok := m.lastMine(); ok {
				return chat.EditMessage(m.st, last)
			}
			return ui.Toast("nothing of yours here to edit")
		case chat.Left:
			m.st.Drafts[m.cur] = m.input.Value()
			m.focus = msgs
			m.resize()
		}
		m.st.Drafts[m.cur] = m.input.Value()
		return cmd
	case m.filter.Typing():
		cmd, changed := m.filter.Update(msg)
		m.resize()
		if changed {
			m.layout()
			m.list.Land(func(i int) bool { return m.rows[i].conv != "" })
			return tea.Batch(cmd, m.peekSoon())
		}
		return cmd
	case m.find.Typing():
		cmd, changed := m.find.Update(msg)
		m.resize()
		if changed && m.find.Query() != "" {
			m.log.Seek(-1, m.matches)
		}
		return cmd
	}
	km := sideKeys
	if m.focus == msgs {
		km = msgKeys
	}
	cmd, _ := km.HandleSeq(m, &m.keys, msg, true)
	return cmd
}

// ---- the list ----

func (m *Model) convs() []slack.Conversation { return m.st.Convs.Data }

// layout works out the list's rows: each section's conversations.
func (m *Model) layout() {
	keep := m.selected()
	if keep == "" && m.list.Cursor < len(m.rows) {
		keep = "§" + sections[m.rows[m.list.Cursor].section].Key
	}
	if keep == "" {
		keep = m.cur
	}
	placed := map[string]bool{}
	m.rows = m.rows[:0]
	for si, sec := range sections {
		var in []slack.Conversation
		for _, c := range m.convs() {
			if placed[c.ID] || c.Archived || !sec.Match(m, c) {
				continue
			}
			placed[c.ID] = true
			if m.unreadOnly && !m.st.Unread(c.ID) && c.ID != m.cur {
				continue
			}
			if !m.filter.Match(m.st.Title(c.ID), c.Name) {
				continue
			}
			in = append(in, c)
		}
		if len(in) == 0 {
			continue
		}
		slices.SortStableFunc(in, func(a, b slack.Conversation) int { return sec.Less(m, a, b) })
		if sec.Key == "dms" && m.filter.Query() == "" && !m.unreadOnly && len(in) > dmsShown {
			kept := in[:0:0]
			for i, c := range in {
				if i < dmsShown || m.st.Unread(c.ID) || c.ID == m.cur {
					kept = append(kept, c)
				}
			}
			in = kept
		}
		m.rows = append(m.rows, row{section: si})
		if m.folds[sec.Key] && m.filter.Query() == "" {
			continue
		}
		for _, c := range in {
			m.rows = append(m.rows, row{section: si, conv: c.ID})
		}
	}
	m.list.Layout(len(m.rows), nil)
	for i, r := range m.rows {
		if r.conv == keep && keep != "" || r.conv == "" && keep == "§"+sections[r.section].Key {
			m.list.Set(i)
			return
		}
	}
}

func (m *Model) selected() string {
	if m.list.Cursor < len(m.rows) {
		return m.rows[m.list.Cursor].conv
	}
	return ""
}

func (m *Model) moveSide(d int) tea.Cmd {
	m.list.Move(d)
	return m.peekSoon()
}

// peekSoon shows the conversation under the cursor once it stops there, so
// running down the list doesn't load every one on the way.
func (m *Model) peekSoon() tea.Cmd {
	m.peek++
	n := m.peek
	c := m.selected()
	if c == "" || c == m.cur {
		return nil
	}
	if ch := m.st.Channel(c); ch.Has { // it's here: show it now
		return m.open(c)
	}
	return tea.Tick(peekAfter, func(time.Time) tea.Msg { return peekMsg{n} })
}

func (m *Model) nextUnread(d int) tea.Cmd {
	if m.list.Seek(d, func(i int) bool { c := m.rows[i].conv; return c != "" && m.st.Unread(c) }) {
		return m.open(m.selected())
	}
	return ui.Toast("nothing unread ✨")
}

func (m *Model) toggleFold() tea.Cmd {
	if m.list.Cursor >= len(m.rows) {
		return nil
	}
	sec := sections[m.rows[m.list.Cursor].section]
	m.folds.Toggle(sec.Key)
	m.layout()
	m.list.Land(func(i int) bool { return m.rows[i].conv == "" && sections[m.rows[i].section].Key == sec.Key })
	return nil
}

func (m *Model) toggleStar() tea.Cmd {
	id := m.selected()
	m.starred[id] = !m.starred[id]
	if !m.starred[id] {
		delete(m.starred, id)
	}
	var ids []string
	for k := range m.starred {
		ids = append(ids, k)
	}
	slices.Sort(ids)
	starredSetting.Set(ids)
	m.layout()
	return ui.Toast(map[bool]string{true: "⭐ starred " + m.st.Title(id), false: "unstarred " + m.st.Title(id)}[m.starred[id]])
}

func (m *Model) markAllRead() tea.Cmd {
	var ids []string
	for _, c := range m.convs() {
		if m.st.Unread(c.ID) {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return ui.Toast("nothing unread ✨")
	}
	return ui.Confirm(fmt.Sprintf("Mark %s read?", ui.Plural(len(ids), "conversation")), "On Slack too, so they're read everywhere.", m.st.Do(func() tea.Cmd {
		var cmds []tea.Cmd
		for _, id := range ids {
			cmds = append(cmds, m.st.MarkRead(id))
		}
		return tea.Batch(append(cmds, ui.Toast("✔ all read"))...)
	}))
}

// ---- the conversation ----

// open shows a conversation beside the list.
func (m *Model) open(id string) tea.Cmd {
	if id == "" {
		return nil
	}
	if id != m.cur {
		if m.cur != "" {
			m.st.Drafts[m.cur] = m.input.Value()
		}
		m.cur = id
		lastSetting.Set(id)
		m.log.Reset()
		m.log.Unread = m.st.Infos[id].LastRead
		m.find.Clear()
		m.input.Set(m.st.Drafts[id])
		m.input.SetLabel(m.st.Title(id))
		m.input.SetChannel(id)
		m.input.SetPlaceholder("Message " + m.st.Title(id))
		m.resize()
	}
	cmd := m.st.Watch(id, "")
	m.sync()
	return tea.Batch(cmd, m.read())
}

// Open shows a conversation, with the cursor on a message if ts is set, from
// elsewhere (a link, the switcher, activity).
func (m *Model) Open(id, ts string) tea.Cmd {
	if m.filter.Query() != "" {
		m.filter.Clear()
		m.resize()
	}
	if m.unreadOnly && !m.st.Unread(id) {
		m.unreadOnly = false
	}
	m.cur = "" // fresh, even if it's the one on screen
	cmd := m.open(id)
	m.layout()
	for i, r := range m.rows {
		if r.conv == id {
			m.list.Set(i)
		}
	}
	m.focus = msgs
	if ts != "" {
		if !m.log.Goto(ts) {
			m.pendingGoto = ts
		}
	}
	return cmd
}

// sync gives the log the conversation's messages as they are now.
func (m *Model) sync() {
	if m.cur == "" {
		return
	}
	c := m.st.Channel(m.cur)
	m.log.Set(c.Msgs, c.Version, c.More, c.LoadingOlder())
	if m.pendingGoto != "" && m.log.Goto(m.pendingGoto) {
		m.pendingGoto = ""
	}
}

// read marks the conversation read when you're in it and at the bottom.
func (m *Model) read() tea.Cmd {
	if m.cur == "" || m.st.Away || m.focus != msgs && !m.input.Focused() || !m.log.Stuck() || !m.st.Unread(m.cur) {
		return nil
	}
	return m.st.MarkRead(m.cur)
}

// older loads older messages when you're at the top of what's here.
func (m *Model) older() tea.Cmd {
	if m.cur != "" && m.log.AtTop() {
		return m.st.LoadOlder(m.cur)
	}
	return nil
}

func (m *Model) focusMsgs() tea.Cmd {
	if m.cur == "" {
		return ui.Toast("pick a conversation first")
	}
	m.focus = msgs
	return m.read()
}

func (m *Model) focusSide() tea.Cmd {
	m.focus = side
	for i, r := range m.rows {
		if r.conv == m.cur {
			m.list.Set(i)
		}
	}
	return nil
}

func (m *Model) insert() tea.Cmd {
	if m.cur == "" {
		return ui.Toast("pick a conversation first")
	}
	m.focus = msgs
	m.log.Last()
	cmd := m.input.Focus()
	m.resize()
	return tea.Batch(cmd, m.read())
}

func (m *Model) openThread(reply bool) tea.Cmd {
	msg, ok := m.log.Cur()
	if !ok {
		return nil
	}
	if store.Sending(msg) {
		return ui.Toast("that's still being sent")
	}
	return ui.Push(thread.New(m.st, msg.Channel, msg.Root(), reply))
}

func (m *Model) lastMine() (slack.Message, bool) {
	ms := m.st.Channel(m.cur).Msgs
	for i := len(ms) - 1; i >= 0; i-- {
		if m.st.Mine(ms[i]) && !store.Sending(ms[i]) {
			return ms[i], true
		}
	}
	return slack.Message{}, false
}

func (m *Model) matches(msg slack.Message) bool {
	return m.find.Query() != "" && m.find.Match(m.st.Plain(msg.Text), m.st.Author(msg))
}

func (m *Model) seek(d int) tea.Cmd {
	if !m.log.Seek(d, m.matches) {
		return ui.Toast("no matches")
	}
	return nil
}

// ---- view ----

func (m *Model) Crumb() string {
	if m.cur == "" {
		return "chats"
	}
	return m.st.Title(m.cur)
}

func (m *Model) Typing() bool {
	return m.input.Focused() || m.filter.Typing() || m.find.Typing()
}

func (m *Model) Help() []ui.HelpSection {
	if m.focus == msgs {
		return []ui.HelpSection{msgKeys.Section(m, "Messages"), ui.OffBar(sideKeys.Section(m, "Conversations")), chat.InputHelp}
	}
	return []ui.HelpSection{sideKeys.Section(m, "Conversations"), ui.OffBar(msgKeys.Section(m, "Messages")), chat.InputHelp}
}

// Badge is the count on the page's tab: conversations with mentions or DMs
// waiting.
func (m *Model) Badge() string {
	n := 0
	for _, c := range m.convs() {
		if m.st.Mentions(c.ID) > 0 {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// Link is the selected message's, or the conversation's, for y and o.
// CurMessage is the message selected, if the messages have the focus.
func (m *Model) CurMessage() (slack.Message, bool) {
	if m.focus != msgs {
		return slack.Message{}, false
	}
	return m.log.Cur()
}

func (m *Model) Link() (string, string) {
	if m.focus == msgs {
		if msg, ok := m.log.Cur(); ok && !store.Sending(msg) {
			return m.st.Link(msg), "message"
		}
	}
	id := m.cur
	if m.focus == side {
		id = m.selected()
	}
	if id == "" {
		return "", ""
	}
	return m.st.Link(slack.Message{Channel: id}), "conversation"
}

func (m *Model) SetSize(w, h int) {
	m.w, m.h = w, h
	m.sideW = max(22, min(34, w/4))
	m.resize()
}

const headerH = 2

func (m *Model) resize() {
	m.laidOut = m.sw()
	m.filter.SetWidth(m.sideW - 1)
	m.list.Resize(m.h - m.sideTop())
	mw := m.w - m.sw() - 1
	m.input.Resize(mw - 1)
	m.find.SetWidth(mw - 1)
	m.log.Resize(mw, m.logH())
}

func (m *Model) sideTop() int {
	if m.filter.Shown() {
		return m.filter.Height()
	}
	return 0
}

func (m *Model) logTop() int {
	if m.find.Shown() {
		return headerH + m.find.Height()
	}
	return headerH
}

func (m *Model) logH() int { return max(1, m.h-m.logTop()-m.input.Height()) }

func (m *Model) View() *lipgloss.Layer {
	root := ui.Canvas(m.h)
	sw := m.sw()
	if sw > 0 {
		if m.filter.Shown() {
			root.AddLayers(lipgloss.NewLayer(m.filter.View(sw - 1)))
		}
		var edge color.Color = ui.Border
		if m.focus == side {
			edge = ui.Blue
		}
		root.AddLayers(lipgloss.NewLayer(strings.TrimSuffix(strings.Repeat(ui.FgS(edge).Render("│")+"\n", m.h), "\n")).X(sw - 1))
		if m.list.Inner(sw) < sw { // it scrolls: its scrollbar is the divider
			root.AddLayers(lipgloss.NewLayer(m.sideView(sw)).Y(m.sideTop()).Z(1).ID(ui.Zone("side", 0)))
		} else {
			root.AddLayers(lipgloss.NewLayer(m.sideView(sw - 1)).Y(m.sideTop()).ID(ui.Zone("side", 0)))
		}
	}
	x := sw
	mw := m.w - sw
	root.AddLayers(lipgloss.NewLayer(m.header(mw)).X(x))
	if m.find.Shown() {
		root.AddLayers(lipgloss.NewLayer(m.find.View(mw - 1)).X(x).Y(headerH))
	}
	var body string
	c := m.st.Channel(m.cur)
	switch {
	case m.cur == "":
		body = "\n" + ui.Empty("pick a conversation on the left (j/k, then l), or ^k to jump to one", mw)
	case c.Err != nil && !c.Has:
		body = "\n" + ui.Failed(c.Err, mw)
	case c.Loading():
		body = strings.Join(ui.SkelLines(mw-2, min(m.logH(), 14), 3), "\n")
	case m.log.Len() == 0:
		body = "\n" + ui.Empty("no messages yet: i to say something", mw)
	default:
		body = m.log.View(m.focus == msgs && !m.input.Focused())
	}
	root.AddLayers(lipgloss.NewLayer(body).X(x).Y(m.logTop()).ID(ui.Zone("log", 0)))
	if m.cur != "" {
		root.AddLayers(lipgloss.NewLayer(m.input.View()).X(x).Y(m.h - m.input.Height()).ID(ui.Zone("input", 0)))
		if pop, h := m.input.Popup(); h > 0 {
			root.AddLayers(lipgloss.NewLayer(pop).X(x + 1).Y(max(0, m.h-m.input.Height()-h)).Z(5))
		}
	}
	return root
}

func (m *Model) header(w int) string {
	if m.cur == "" {
		return ""
	}
	conv, _ := m.st.Conv(m.cur)
	title := ui.L(ui.Gap(1), ui.S(m.st.Title(m.cur), ui.Title))
	if m.sw() == 0 { // the sidebar's collapsed: say what's waiting there
		n := 0
		for _, c := range m.convs() {
			if c.ID != m.cur && m.st.Unread(c.ID) && !m.st.Muted(c.ID) {
				n++
			}
		}
		pre := ui.L(ui.Gap(1), ui.S("◧ "+ui.K.Chat.Sidebar.Label(), ui.Dim))
		if n > 0 {
			pre = append(pre, ui.S(" "+strconv.Itoa(n)+" unread", ui.FgS(ui.Blue).Bold(true)))
		}
		title = append(append(pre, ui.S(" ·", ui.Dim)), title...)
	}
	if conv.Kind == slack.KindDM {
		u := m.st.User(conv.User)
		if p := chat.PresenceWord(m.st, conv.User); p.Text != "" {
			title = append(title, ui.Gap(2), p)
		}
		if t := chat.LocalTime(u, time.Now()); t != "" {
			title = append(title, ui.S("  🕐 "+t, ui.Dim))
		}
		if u.Title != "" {
			title = append(title, ui.S("  "+u.Title, ui.Dim))
		}
		if u.Status != "" {
			title = append(title, ui.S("  "+slack.EmojiText(u.Status), ui.Soft))
		}
	} else if t := cmp.Or(conv.Topic, conv.Purpose); t != "" {
		title = append(title, ui.S("  "+m.st.Plain(t), ui.Dim))
	}
	var right ui.Line
	c := m.st.Channel(m.cur)
	if c.Has && (c.LoadingOlder()) {
		right = ui.Busy("older")
	}
	if p := m.keys.Pending(); p != "" {
		right = append(right, ui.S(" "+p+" ", ui.FgS(ui.Yellow).Bold(true)))
	}
	return ui.Spread(title, right, w, ui.BgRaised) + "\n" + ui.Rule(w)
}

func (m *Model) sideView(w int) string {
	if !m.st.Convs.Has {
		if m.st.Convs.Err != nil {
			return ui.Failed(m.st.Convs.Err, w)
		}
		return strings.Join(ui.SkelList(w, min(m.list.Height(), 20), 1), "\n")
	}
	if len(m.rows) == 0 {
		if m.unreadOnly {
			return "\n" + ui.Empty("all read ✨  f for all", w)
		}
		return "\n" + ui.Empty("nothing matches", w)
	}
	return m.list.View(w, func(i int, sel bool) []string {
		return []string{m.sideRow(m.rows[i], sel, m.list.Inner(w))}
	})
}

func (m *Model) sideRow(r row, sel bool, w int) string {
	focused := m.focus == side
	bg, bar := ui.Selected(sel && focused)
	switch {
	case sel && focused:
	case r.conv != "" && r.conv == m.cur:
		bg, bar = ui.BgRaised, ui.Mark(ui.Border)
		if !focused {
			bar = ui.Mark(ui.Blue)
		}
	}
	sec := sections[r.section]
	if r.conv == "" {
		fold := "▾ "
		if m.folds[sec.Key] {
			fold = "▸ "
		}
		return ui.L(bar, ui.S(fold, ui.Dim), ui.S(sec.Title, ui.Soft.Bold(true))).Render(w, bg)
	}
	c, _ := m.st.Conv(r.conv)
	muted := m.st.Muted(c.ID)
	unread := m.st.Unread(c.ID) && !muted // muted: like Slack, only mentions stand out
	name := ui.Soft
	switch {
	case unread:
		name = ui.Title
	case muted:
		name = ui.Dim
	}
	icon := ui.S(map[slack.Kind]string{slack.KindChannel: "# ", slack.KindPrivate: "🔒", slack.KindDM: "• ", slack.KindGroup: "👥"}[c.Kind], ui.Dim)
	status := ""
	if c.Kind == slack.KindDM {
		u := m.st.User(c.User)
		if u.Bot {
			icon = ui.S("⚙ ", ui.Dim)
		} else {
			icon = chat.Dot(m.st, c.User) // green while they're active, like Slack
		}
		if e, _, _ := strings.Cut(slack.EmojiText(u.Status), " "); e != "" && lipgloss.Width(e) <= 2 && e[0] >= 0x80 {
			status = " " + e
		}
	}
	title := m.st.Title(c.ID)
	if !c.IsDM() {
		title = c.Name
	}
	l := ui.L(bar, ui.Gap(1), icon, ui.S(ui.Truncate(title, w-8-lipgloss.Width(status)), name))
	if status != "" {
		l = append(l, ui.Raw(status))
	}
	var right ui.Line
	if n := m.st.Mentions(c.ID); n > 0 {
		right = ui.L(ui.S(fmt.Sprintf(" %d ", n), ui.FgS(ui.Bg).Background(ui.Red).Bold(true)), ui.Gap(1))
	} else if unread {
		right = ui.L(ui.S("● ", ui.FgS(ui.Blue)))
	}
	if muted {
		right = append(ui.L(ui.S("🔕", ui.Dim), ui.Gap(1)), right...)
	}
	if d := m.st.Drafts[c.ID]; d != "" && c.ID != m.cur {
		right = append(ui.L(ui.S("✎ ", ui.FgS(ui.Yellow))), right...)
	}
	return ui.Spread(l, right, w, bg)
}

// Conversation is the one you're on: under the cursor in the sidebar, or
// the one shown.
func (m *Model) Conversation() string {
	if m.focus == side {
		return m.selected()
	}
	return m.cur
}
