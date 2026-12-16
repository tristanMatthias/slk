// Package thread is a thread on its own screen: the message that started
// it, every reply, and the box to reply in. It's kept up to date while it's
// open. esc (or h) goes back to where you came from.
package thread

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/slk/internal/chat"
	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/ui"
)

type Model struct {
	st          *store.Store
	channel, ts string
	log         *chat.Log
	input       *chat.Input
	reply       bool // open with the box ready
	find        ui.Search
	keys        ui.KeyState
	goTo        string // a reply to put the cursor on once it's loaded
	w, h        int
}

// New is the thread started by the message at ts; with reply, the box is
// ready to write in.
func New(st *store.Store, channel, ts string, reply bool) *Model {
	m := &Model{st: st, channel: channel, ts: ts, reply: reply, log: chat.NewLog(st, true), input: chat.NewInput(st, "reply"),
		find: ui.NewSearch("find", "in this thread")}
	m.log.Match = m.matches
	m.input.SetPlaceholder("Reply…")
	m.input.SetChannel(channel)
	m.input.Set(st.Drafts[store.DraftKey(channel, ts)])
	m.label()
	return m
}

// At puts the cursor on a reply once it's there.
func (m *Model) At(ts string) *Model { m.goTo = ts; return m }

func (m *Model) label() {
	m.input.SetLabel("reply in thread")
	m.input.SetCheck("also send to " + m.st.Title(m.channel))
}

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.st.Watch(m.channel, m.ts)}
	m.sync()
	if m.reply {
		cmds = append(cmds, m.input.Focus())
	}
	return tea.Batch(cmds...)
}

// Activate is coming back to it.
func (m *Model) Activate() tea.Cmd { return m.st.Watch(m.channel, m.ts) }

var keys = ui.Keymap[*Model]{
	{Key: ui.K.Nav.Down, Label: "j/k", Help: "move", Icon: "↕️", Count: true, Doc: "Moves through the replies.", Do: func(m *Model) tea.Cmd { m.log.Move(1); return nil }},
	{Key: ui.K.Nav.Up, Hidden: true, Count: true, Do: func(m *Model) tea.Cmd { m.log.Move(-1); return nil }},
	{Key: ui.K.Nav.HalfDown, Label: "^d/^u", Help: "half page", Hidden: true, Icon: "⏬", Doc: "Half a screen at a time.", Do: func(m *Model) tea.Cmd { m.log.Page(1); return nil }},
	{Key: ui.K.Nav.HalfUp, Hidden: true, Do: func(m *Model) tea.Cmd { m.log.Page(-1); return nil }},
	{Key: ui.K.Nav.Top, Label: "gg/G", Help: "first / last", Hidden: true, Icon: "⏫", Doc: "The message that started it, or the last reply.", Do: func(m *Model) tea.Cmd { m.log.First(); return nil }},
	{Key: ui.K.Nav.Bottom, Hidden: true, Do: func(m *Model) tea.Cmd { m.log.Last(); return nil }},
	{Key: ui.K.Write.Reply, Label: "r/i", Help: "reply", Icon: "↩️", Doc: "Puts you in the box to reply. `esc` comes out, keeping what you've written.", Do: (*Model).insert},
	{Key: ui.K.Write.Insert, Hidden: true, Do: (*Model).insert},
	{Key: ui.K.Write.Append, Hidden: true, Do: (*Model).insert},
	{Key: ui.K.Chat.Broadcast, Help: "also to channel", Icon: "📣", Doc: "Your replies are also sent to the channel, or not.", Do: func(m *Model) tea.Cmd {
		m.input.ToggleCheck()
		m.label()
		return ui.Toast(map[bool]string{true: "replies also go to " + m.st.Title(m.channel), false: "replies stay in the thread"}[m.input.Checked()])
	}},
	{Key: ui.K.Chat.Person, Help: "who", Icon: "👤", When: (*Model).onMsg, Doc: "Their card: who they are, whether they're active, their status and local time, and a DM with them.", Do: func(m *Model) tea.Cmd { msg, _ := m.log.Cur(); return chat.Card(m.st, msg.User) }},
	{Key: ui.K.Write.React, Help: "react", Icon: "😀", When: (*Model).onMsg, Doc: "Adds an emoji.", Do: func(m *Model) tea.Cmd { msg, _ := m.log.Cur(); return chat.ReactPicker(m.st, msg) }},
	{Key: ui.K.Mark.Viewed, Help: "keep", Icon: "📌", When: (*Model).onMsg, Doc: "Puts just this message on your [todo](@todo) list, viewed, or takes it off. Kept here, not on Slack: no reaction.", Do: func(m *Model) tea.Cmd { msg, _ := m.log.Cur(); return chat.Keep(m.st, msg) }},
	{Key: ui.K.Mark.Done, Help: "✅", Icon: "✅", When: (*Model).onMsg, Doc: "Your ✅: done on your todo list.", Do: func(m *Model) tea.Cmd { msg, _ := m.log.Cur(); return m.st.Toggle(msg, store.MarkDone) }},
	{Key: ui.K.Write.Edit, Help: "edit", Icon: "📝", When: (*Model).onMine, Doc: "Edits your message.", Do: func(m *Model) tea.Cmd { msg, _ := m.log.Cur(); return chat.EditMessage(m.st, msg) }},
	{Key: ui.K.Write.Delete, Label: "dd", Help: "delete", Icon: "🗑", When: (*Model).onMine, Doc: "Deletes your message, after asking.", Do: func(m *Model) tea.Cmd { msg, _ := m.log.Cur(); return chat.DeleteMessage(m.st, msg) }},
	{Key: ui.K.List.Search, Help: "find", Icon: "🔎", Doc: "Finds replies; `n` and `N` step through them.", Do: func(m *Model) tea.Cmd { cmd := m.find.Open(); m.resize(); return cmd }},
	{Key: ui.K.Find.Next, Label: "n/N", Help: "next match", Hidden: true, When: func(m *Model) bool { return m.find.Query() != "" }, Do: func(m *Model) tea.Cmd { m.log.Seek(1, m.matches); return nil }},
	{Key: ui.K.Find.Prev, Hidden: true, When: func(m *Model) bool { return m.find.Query() != "" }, Do: func(m *Model) tea.Cmd { m.log.Seek(-1, m.matches); return nil }},
	{Key: ui.K.Nav.Cancel, Hidden: true, When: func(m *Model) bool { return m.find.Query() != "" }, Do: func(m *Model) tea.Cmd { m.find.Clear(); m.resize(); return nil }},
	{Key: ui.K.List.Refresh, Help: "refresh", Hidden: true, Icon: "🔄", Doc: "Loads the thread again.", Do: func(m *Model) tea.Cmd { return m.st.RefreshThread(m.channel, m.ts) }},
	{Key: ui.K.Thread.Close, Label: "esc/h", Help: "back", Icon: "⬅️", Doc: "Back to where you were.", Do: func(m *Model) tea.Cmd { return ui.Pop() }},
}

func (m *Model) onMsg() bool { _, ok := m.log.Cur(); return ok }
func (m *Model) onMine() bool {
	msg, ok := m.log.Cur()
	return ok && m.st.Mine(msg) && !store.Sending(msg)
}

func (m *Model) matches(msg slack.Message) bool {
	return m.find.Query() != "" && m.find.Match(m.st.Plain(msg.Text), m.st.Author(msg))
}

func (m *Model) insert() tea.Cmd {
	m.log.Last()
	cmd := m.input.Focus()
	m.resize()
	return cmd
}

func (m *Model) sync() {
	t := m.st.Thread(m.channel, m.ts)
	m.log.Set(t.Msgs, t.Version, false, false)
	if m.goTo != "" && m.log.Goto(m.goTo) {
		m.goTo = ""
	}
}

func (m *Model) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case store.ChangedMsg, store.SentMsg:
		m.sync()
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
		case "tlog":
			m.log.Click(msg.Y)
		case "tinput":
			if msg.Y == m.input.Height()-1 { // the checkbox's edge
				m.input.ToggleCheck()
				return nil
			}
			return m.insert()
		}
		return nil
	case ui.WheelMsg:
		if msg.Kind == "tlog" {
			m.log.Wheel(msg.Delta)
		}
		return nil
	}
	if m.input.Focused() {
		cmd, _, _ := m.input.Update(msg)
		return cmd
	}
	if m.find.Typing() {
		cmd, _ := m.find.Update(msg)
		return cmd
	}
	return nil
}

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	key := store.DraftKey(m.channel, m.ts)
	switch {
	case m.input.Focused():
		cmd, ev, text := m.input.Update(msg)
		m.resize()
		switch ev {
		case chat.Sent:
			m.st.Drafts[key] = ""
			m.log.Last()
			if files := m.input.TakeFiles(); len(files) > 0 {
				m.resize()
				cmd = tea.Batch(cmd, m.st.SendFiles(m.channel, m.ts, text, files))
			} else {
				cmd = tea.Batch(cmd, m.st.Send(m.channel, m.ts, text, m.input.Checked()))
			}
			if m.input.Checked() { // like Slack: once per reply
				m.input.ToggleCheck()
			}
			return cmd
		case chat.EditLast:
			t := m.st.Thread(m.channel, m.ts)
			for i := len(t.Msgs) - 1; i >= 0; i-- {
				if m.st.Mine(t.Msgs[i]) && !store.Sending(t.Msgs[i]) {
					return chat.EditMessage(m.st, t.Msgs[i])
				}
			}
			return ui.Toast("nothing of yours here to edit")
		}
		m.st.Drafts[key] = m.input.Value()
		return cmd
	case m.find.Typing():
		cmd, changed := m.find.Update(msg)
		m.resize()
		if changed && m.find.Query() != "" {
			m.log.Seek(1, m.matches)
		}
		return cmd
	}
	cmd, _ := keys.HandleSeq(m, &m.keys, msg, true)
	return cmd
}

func (m *Model) Crumb() string { return "thread" }

func (m *Model) Typing() bool { return m.input.Focused() || m.find.Typing() }

func (m *Model) Help() []ui.HelpSection {
	return []ui.HelpSection{keys.Section(m, "Thread"), chat.InputHelp}
}

// Link is the selected reply's, for y and o.
// CurMessage is the message selected.
func (m *Model) CurMessage() (slack.Message, bool) { return m.log.Cur() }

func (m *Model) Link() (string, string) {
	if msg, ok := m.log.Cur(); ok && !store.Sending(msg) {
		return m.st.Link(msg), "message"
	}
	return m.st.Link(slack.Message{Channel: m.channel, TS: m.ts}), "thread"
}

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h; m.resize() }

const headerH = 2

func (m *Model) top() int {
	if m.find.Shown() {
		return headerH + m.find.Height()
	}
	return headerH
}

func (m *Model) resize() {
	m.input.Resize(m.w - 2)
	m.find.SetWidth(m.w - 2)
	m.log.Resize(m.w-1, max(1, m.h-m.top()-m.input.Height()))
}

func (m *Model) View() *lipgloss.Layer {
	root := ui.Canvas(m.h)
	title := ui.L(ui.Gap(1), ui.S("🧵 Thread", ui.Title), ui.S("  in "+m.st.Title(m.channel), ui.FgS(ui.Cyan)))
	var right ui.Line
	if p := m.keys.Pending(); p != "" {
		right = ui.L(ui.S(" "+p+" ", ui.FgS(ui.Yellow).Bold(true)))
	}
	root.AddLayers(lipgloss.NewLayer(ui.Spread(title, right, m.w, ui.BgRaised) + "\n" + ui.Rule(m.w)))
	if m.find.Shown() {
		root.AddLayers(lipgloss.NewLayer(m.find.View(m.w - 2)).X(1).Y(headerH))
	}
	t := m.st.Thread(m.channel, m.ts)
	var body string
	switch {
	case t.Err != nil && !t.Has:
		body = "\n" + ui.Failed(t.Err, m.w)
	case t.Loading():
		body = strings.Join(ui.SkelLines(m.w-2, 8, 3), "\n")
	default:
		body = m.log.View(!m.input.Focused())
	}
	root.AddLayers(lipgloss.NewLayer(body).Y(m.top()).ID(ui.Zone("tlog", 0)))
	root.AddLayers(lipgloss.NewLayer(m.input.View()).X(1).Y(m.h - m.input.Height()).ID(ui.Zone("tinput", 0)))
	if pop, h := m.input.Popup(); h > 0 {
		root.AddLayers(lipgloss.NewLayer(pop).X(2).Y(max(0, m.h-m.input.Height()-h)).Z(5))
	}
	return root
}

// Conversation is the thread's channel.
func (m *Model) Conversation() string { return m.channel }
