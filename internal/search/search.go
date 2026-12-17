// Package search finds messages across the whole workspace, with Slack's
// own search and its syntax: from:@mira, in:#engineering, before:2026-12-01,
// "exact words". / types a search; enter runs it; the results are a list
// like any other.
package search

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/slk/internal/chat"
	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/ui"
)

type resultsMsg struct {
	n     int
	query string
	found []slack.Found
	total int
	err   error
}

type Model struct {
	st      *store.Store
	in      ui.Input
	query   string
	found   []slack.Found
	total   int
	err     error
	busy    bool
	n       int // searches run, to drop the answers to old ones
	list    ui.List
	keys    ui.KeyState
	w, h    int
	started bool
}

func New(st *store.Store) *Model {
	in := ui.TextInput()
	in.Prompt = "› "
	in.Placeholder = `words, from:@someone, in:#channel, before:2026-12-01, "exact words"`
	return &Model{st: st, in: in}
}

var keys = ui.Keymap[*Model]{
	{Key: ui.K.Nav.Down, Label: "j/k", Help: "move", Icon: "↕️", Count: true, Doc: "Moves through the results.", Do: func(m *Model) tea.Cmd { m.list.Move(1); return nil }},
	{Key: ui.K.Nav.Up, Hidden: true, Count: true, Do: func(m *Model) tea.Cmd { m.list.Move(-1); return nil }},
	{Key: ui.K.Nav.HalfDown, Hidden: true, Do: func(m *Model) tea.Cmd { m.list.Move(m.list.Page()); return nil }},
	{Key: ui.K.Nav.HalfUp, Hidden: true, Do: func(m *Model) tea.Cmd { m.list.Move(-m.list.Page()); return nil }},
	{Key: ui.K.Nav.Top, Hidden: true, Do: func(m *Model) tea.Cmd { m.list.Set(0); return nil }},
	{Key: ui.K.Nav.Bottom, Hidden: true, Do: func(m *Model) tea.Cmd { m.list.Set(len(m.found)); return nil }},
	{Key: ui.K.List.Search, Label: "/ or i", Help: "search", Icon: "🔎", Doc: "Types a new search.", Do: func(m *Model) tea.Cmd { return m.in.Focus() }},
	{Key: ui.K.Write.Insert, Hidden: true, Do: func(m *Model) tea.Cmd { return m.in.Focus() }},
	{Key: ui.K.Nav.Open, Label: "⏎", Help: "open", Icon: "📂", When: (*Model).onItem, Doc: "Opens the message where it was said.", Do: (*Model).open},
	{Key: ui.K.Write.Reply, Help: "reply", Icon: "↩️", When: (*Model).onItem, Doc: "Replies in its thread.", Do: func(m *Model) tea.Cmd { return chat.Reply(m.st, m.cur().Message, m.w) }},
	{Key: ui.K.Chat.Person, Help: "who", Icon: "👤", Hidden: true, When: (*Model).onItem, Doc: "Their card: who they are, whether they're active, their status and local time, and a DM with them.", Do: func(m *Model) tea.Cmd { return chat.Card(m.st, m.cur().User) }},
	{Key: ui.K.Write.React, Help: "react", Icon: "😀", When: (*Model).onItem, Doc: "Adds an emoji.", Do: func(m *Model) tea.Cmd { return chat.ReactPicker(m.st, m.cur().Message) }},
	{Key: ui.K.Mark.Viewed, Help: "keep", Icon: "📌", When: (*Model).onItem, Doc: "Puts just this message on your [todo](@todo) list, viewed, or takes it off. Kept here, not on Slack: no reaction.", Do: func(m *Model) tea.Cmd { return chat.Keep(m.st, m.cur().Message) }},
	{Key: ui.K.List.Refresh, Help: "again", Icon: "🔄", Hidden: true, Doc: "Runs the search again.", Do: func(m *Model) tea.Cmd { return m.run(m.query) }},
	{Key: ui.K.App.Quit, Hidden: true, Do: func(*Model) tea.Cmd { return tea.Quit }},
}

func (m *Model) Init() tea.Cmd { return nil }

// Activate puts you in the field, the first time.
func (m *Model) Activate() tea.Cmd {
	if !m.started {
		m.started = true
		return m.in.Focus()
	}
	return nil
}

func (m *Model) onItem() bool           { return m.list.Cursor < len(m.found) }
func (m *Model) cur() slack.Found       { return m.found[m.list.Cursor] }
func (m *Model) Typing() bool           { return m.in.Focused() }
func (m *Model) Crumb() string          { return "search" }
func (m *Model) SetSize(w, h int)       { m.w, m.h = w, h; m.in.SetWidth(w - 8); m.list.Resize(h - 4) }
func (m *Model) Help() []ui.HelpSection { return []ui.HelpSection{keys.Section(m, "Search")} }

// CurMessage is the message selected.
func (m *Model) CurMessage() (slack.Message, bool) {
	if !m.onItem() {
		return slack.Message{}, false
	}
	return m.cur().Message, true
}

func (m *Model) Link() (string, string) {
	if !m.onItem() {
		return "", ""
	}
	return m.st.Link(m.cur().Message), "message"
}

func (m *Model) open() tea.Cmd {
	f := m.cur()
	o := ui.OpenMsg{Channel: f.Channel, TS: f.TS}
	if f.IsReply() {
		o.Thread = f.ThreadTS
	}
	return ui.Emit(o)
}

func (m *Model) run(q string) tea.Cmd {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	m.n++
	n := m.n
	m.query, m.busy, m.err = q, true, nil
	return func() tea.Msg {
		found, total, err := m.st.Slack.Search(q, 50, 1)
		return resultsMsg{n, q, found, total, err}
	}
}

func (m *Model) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case resultsMsg:
		if msg.n != m.n {
			return nil
		}
		m.busy, m.found, m.total, m.err = false, msg.found, msg.total, msg.err
		m.list.Layout(len(m.found), func(int) int { return 3 })
		m.list.Set(0)
		return nil
	case tea.KeyPressMsg:
		if m.in.Focused() {
			switch msg.String() {
			case "enter":
				m.in.Blur()
				return m.run(m.in.Value())
			case "esc":
				m.in.Blur()
				return nil
			}
			var cmd tea.Cmd
			m.in, cmd = m.in.Update(msg)
			return cmd
		}
		cmd, _ := keys.HandleSeq(m, &m.keys, msg, true)
		return cmd
	case tea.PasteMsg:
		if m.in.Focused() {
			var cmd tea.Cmd
			m.in, cmd = m.in.Update(msg)
			return cmd
		}
	case ui.ClickMsg:
		switch msg.Kind {
		case "results":
			m.list.Click(msg.Y)
			if msg.Double && m.onItem() {
				return m.open()
			}
		case "query":
			return m.in.Focus()
		}
		return nil
	case ui.WheelMsg:
		m.list.Wheel(msg.Delta)
		return nil
	}
	if m.in.Focused() {
		var cmd tea.Cmd
		m.in, cmd = m.in.Update(msg)
		return cmd
	}
	return nil
}

func (m *Model) View() *lipgloss.Layer {
	root := ui.Canvas(m.h)
	w := m.w - 2
	label := "search the workspace"
	if m.query != "" && !m.busy {
		label = fmt.Sprintf("%s for %q", ui.Plural(m.total, "result"), m.query)
	}
	root.AddLayers(lipgloss.NewLayer(ui.TextBox(m.in.View(), w, m.in.Focused(), label)).X(1).ID(ui.Zone("query", 0)))
	var body string
	switch {
	case m.busy:
		body = ui.L(ui.Gap(2)).Render(2, nil) + ui.L(ui.Busy("searching")...).Render(w-2, nil)
	case m.err != nil:
		body = ui.Failed(m.err, w)
	case m.query == "":
		body = ui.Empty("type what to find, then enter. Slack's search words work: from:@mira in:#general has:link", w)
	case len(m.found) == 0:
		body = ui.Empty("nothing found", w)
	default:
		body = m.list.View(w, func(i int, sel bool) []string { return m.row(m.found[i], sel, m.list.Inner(w)) })
	}
	return root.AddLayers(lipgloss.NewLayer(body).X(1).Y(4).ID(ui.Zone("results", 0)))
}

func (m *Model) row(f slack.Found, sel bool, w int) []string {
	bg, bar := ui.Selected(sel)
	where := m.st.Title(f.Channel)
	if _, ok := m.st.Conv(f.Channel); !ok && f.ChannelName != "" {
		where = "#" + f.ChannelName
	}
	first := ui.L(bar, ui.Gap(1), ui.S(m.st.Author(f.Message), ui.FgS(chat.NameColor(m.st, f.Message)).Bold(true)), ui.S("  "+where, ui.FgS(ui.Cyan)))
	if f.IsReply() {
		first = append(first, ui.S(" 🧵", ui.Dim))
	}
	lines := ui.Clamp(m.st.Plain(f.Summary()), w-4, 1)
	text := ""
	if len(lines) > 0 {
		text = lines[0]
	}
	return []string{ui.Spread(first, ui.Age(f.Time(), true), w, bg), ui.L(bar, ui.Gap(3), ui.S(text, ui.Plain)).Render(w, bg), ""}
}
