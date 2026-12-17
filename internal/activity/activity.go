// Package activity is what's happened that's for you, newest first: your
// mentions, replies in threads you're in, and DMs. New ones are marked ● until
// you've viewed them (v), and then they're off the list unless you're showing
// all your activity. u undoes, ctrl+r redoes. On a wide terminal the message
// is shown in full beside the list. f cycles what's shown: what's new, or new
// mentions, threads or DMs only, or all of it.
package activity

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/slk/internal/chat"
	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/state"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/ui"
)

// filter is a chip over the list: which activity it shows.
type filter struct {
	Label, Emoji string
	Match        func(it store.Item) bool
	All          bool // what you've viewed too
}

var filters = []filter{
	{Label: "New", Emoji: "●", Match: func(store.Item) bool { return true }},
	{Label: "Mentions", Emoji: "🔔", Match: func(it store.Item) bool { return it.Kind == store.KindMention }},
	{Label: "Threads", Emoji: "🧵", Match: func(it store.Item) bool { return it.Kind == store.KindReply }},
	{Label: "DMs", Emoji: "💬", Match: func(it store.Item) bool { return it.Kind == store.KindDM }},
	{Label: "All", Emoji: "📣", Match: func(store.Item) bool { return true }, All: true},
}

// kinds is how each kind of activity looks.
var kinds = map[store.Kind]ui.Badge{
	store.KindMention: {Glyph: "@", Label: "mentioned you", Color: ui.Yellow, Emoji: "🔔"},
	store.KindReply:   {Glyph: "↩", Label: "replied in a thread", Color: ui.Cyan, Emoji: "🧵"},
	store.KindDM:      {Glyph: "✉", Label: "messaged you", Color: ui.Blue, Emoji: "💬"},
}

type Model struct {
	st     *store.Store
	items  []store.Item
	list   ui.List
	filter int
	search ui.Search
	keys   ui.KeyState
	w, h   int
	want   string // the item to put the cursor on when it's there (after an undo)
}

var filterSetting = state.Setting[int]{Key: "activity.show"}

func New(st *store.Store) *Model {
	f := filterSetting.Get(0)
	if f < 0 || f >= len(filters) {
		f = 0
	}
	return &Model{st: st, filter: f, search: ui.NewSearch("search", "messages, people and conversations")}
}

var keys = ui.Keymap[*Model]{
	{Key: ui.K.Nav.Down, Label: "j/k", Help: "move", Icon: "↕️", Count: true, Doc: "Moves through your activity.", Do: func(m *Model) tea.Cmd { m.list.Move(1); return nil }},
	{Key: ui.K.Nav.Up, Hidden: true, Count: true, Do: func(m *Model) tea.Cmd { m.list.Move(-1); return nil }},
	{Key: ui.K.Nav.HalfDown, Label: "^d/^u", Help: "half page", Hidden: true, Icon: "⏬", Doc: "Half a screen at a time.", Do: func(m *Model) tea.Cmd { m.list.Move(m.list.Page()); return nil }},
	{Key: ui.K.Nav.HalfUp, Hidden: true, Do: func(m *Model) tea.Cmd { m.list.Move(-m.list.Page()); return nil }},
	{Key: ui.K.Nav.Top, Label: "gg/G", Help: "newest / oldest", Hidden: true, Icon: "⏫", Doc: "The newest or the oldest.", Do: func(m *Model) tea.Cmd { m.list.Set(0); return nil }},
	{Key: ui.K.Nav.Bottom, Hidden: true, Do: func(m *Model) tea.Cmd { m.list.Set(len(m.items)); return nil }},
	{Key: ui.K.Nav.Open, Label: "⏎", Help: "open", Icon: "📂", When: (*Model).onItem, Doc: "Opens it where it was said: the thread, or the conversation, on the message.", Do: (*Model).open},
	{Key: ui.K.Write.Reply, Help: "reply", Icon: "↩️", When: (*Model).onItem, Doc: "Replies without leaving: in the thread, or the DM. `enter` sends.", Do: func(m *Model) tea.Cmd {
		it := m.cur()
		return chat.Reply(m.st, it.Message, m.w)
	}},
	{Key: ui.K.Chat.Person, Help: "who", Icon: "👤", Hidden: true, When: (*Model).onItem, Doc: "Their card: who they are, whether they're active, their status and local time, and a DM with them.", Do: func(m *Model) tea.Cmd { return chat.Card(m.st, m.cur().User) }},
	{Key: ui.K.Write.React, Help: "react", Icon: "😀", When: (*Model).onItem, Doc: "Adds an emoji.", Do: func(m *Model) tea.Cmd { return chat.ReactPicker(m.st, m.cur().Message) }},
	{Key: ui.K.Mark.Viewed, Help: "viewed", Icon: "👁", When: (*Model).onItem, Doc: "Marks just this message viewed, and it's off the list (unless you're showing all your activity). `v` on a viewed one takes it back; `u` undoes. A mention is marked read in Slack's Activity; a thread or DM is once you've viewed all of it that's here. No reactions.", Do: func(m *Model) tea.Cmd {
		it := m.cur()
		on := !m.st.Viewed(it.Message)
		return tea.Batch(m.st.SetViewed(on, it.Message), ui.Toast(map[bool]string{true: "👁 viewed · u undoes", false: "not viewed"}[on]))
	}},
	{Key: ui.K.Mark.AllViewed, Help: "all viewed", Icon: "🧹", When: (*Model).onItem, Doc: "Marks everything on the list viewed (just what matches, while searching). `u` undoes it in one go.", Do: func(m *Model) tea.Cmd {
		var ms []slack.Message
		for _, it := range m.items {
			if !m.st.Viewed(it.Message) {
				ms = append(ms, it.Message)
			}
		}
		if len(ms) == 0 {
			return ui.Toast("all viewed already")
		}
		return tea.Batch(m.st.SetViewed(true, ms...), ui.Toast(fmt.Sprintf("👁 %d viewed · u undoes", len(ms))))
	}},
	{Key: ui.K.Mark.Undo, Help: "undo", Icon: "↶", Doc: "Undoes the last viewed mark, or `V`; again for the one before. `ctrl+r` redoes.", Do: func(m *Model) tea.Cmd {
		cmd, key := m.st.UndoViewed()
		m.want = key
		return cmd
	}},
	{Key: ui.K.Mark.Redo, Hidden: true, Do: func(m *Model) tea.Cmd {
		cmd, key := m.st.RedoViewed()
		m.want = key
		return cmd
	}},
	{Key: ui.K.Mark.Done, Help: "✅", Icon: "✅", When: (*Model).onItem, Doc: "Your ✅ on it: done.", Do: func(m *Model) tea.Cmd {
		return m.st.Toggle(m.cur().Message, store.MarkDone)
	}},
	{Key: ui.K.Filter.Next, Label: "f/F", Help: "show", Icon: "🔎", Doc: "Cycles what's shown: what's new (not viewed), just new mentions, threads or DMs, or all your activity, viewed too. slk remembers.", Do: func(m *Model) tea.Cmd { return m.cycle(1) }},
	{Key: ui.K.Filter.Prev, Hidden: true, Do: func(m *Model) tea.Cmd { return m.cycle(-1) }},
	{Key: ui.K.List.Search, Help: "search", Icon: "🔎", Doc: "Narrows the list as you type.", Do: func(m *Model) tea.Cmd { cmd := m.search.Open(); m.resize(); return cmd }},
	{Key: ui.K.Nav.Cancel, Hidden: true, When: func(m *Model) bool { return m.search.Query() != "" }, Do: func(m *Model) tea.Cmd {
		m.search.Clear()
		m.resize()
		m.build()
		return nil
	}},
	{Key: ui.K.List.Refresh, Help: "refresh", Icon: "🔄", Doc: "Loads your activity again now. New things also arrive by themselves.", Do: func(m *Model) tea.Cmd { return m.st.Activity.Refresh() }},
	{Key: ui.K.App.Quit, Help: "quit", Hidden: true, Icon: "🚪", Doc: "Quits slk.", Do: func(*Model) tea.Cmd { return tea.Quit }},
}

func (m *Model) Init() tea.Cmd { return m.st.Activity.Use() }

func (m *Model) cycle(d int) tea.Cmd {
	m.filter = (m.filter + d + len(filters)) % len(filters)
	filterSetting.Set(m.filter)
	m.build()
	m.list.Set(0)
	return nil
}

func (f filter) has(st *store.Store, it store.Item) bool {
	return f.Match(it) && (f.All || !st.Viewed(it.Message))
}

func (m *Model) shown(it store.Item) bool {
	return filters[m.filter].has(m.st, it) && m.search.Match(m.st.Author(it.Message), m.st.Plain(it.Summary()), m.st.Title(it.Channel))
}

// build lists what's shown, keeping the cursor on its item, or where it was
// if that's gone (you viewed it: the next one's there).
func (m *Model) build() {
	keep, at := m.want, m.list.Cursor
	if keep == "" && m.onItem() {
		keep = m.cur().Key()
	}
	m.items = m.items[:0]
	for _, it := range m.st.Activity.Data {
		if m.shown(it) {
			m.items = append(m.items, it)
		}
	}
	m.list.Layout(len(m.items), func(int) int { return rowH })
	m.list.Set(at)
	for i, it := range m.items {
		if it.Key() == keep {
			m.list.Set(i)
		}
	}
	m.want = ""
}

// rowH is the lines each item takes: who and where, then what was said.
const rowH = 3

func (m *Model) onItem() bool    { return m.list.Cursor < len(m.items) }
func (m *Model) cur() store.Item { return m.items[m.list.Cursor] }

func (m *Model) open() tea.Cmd {
	it := m.cur()
	o := ui.OpenMsg{Channel: it.Channel, TS: it.TS}
	if it.IsReply() {
		o.Thread = it.ThreadTS
	}
	return ui.Emit(o)
}

func (m *Model) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case store.ChangedMsg:
		m.build()
		return nil
	case tea.KeyPressMsg:
		if m.search.Typing() {
			cmd, changed := m.search.Update(msg)
			m.resize()
			if changed {
				m.build()
			}
			return cmd
		}
		cmd, _ := keys.HandleSeq(m, &m.keys, msg, true)
		return tea.Batch(cmd, m.context())
	case ui.ClickMsg:
		switch msg.Kind {
		case "act":
			m.list.Click(msg.Y)
			if msg.Double {
				return m.open()
			}
		case "chip":
			m.filter = msg.Index
			filterSetting.Set(m.filter)
			m.build()
		}
		return nil
	case ui.WheelMsg:
		m.list.Wheel(msg.Delta)
		return nil
	}
	if m.search.Typing() {
		cmd, _ := m.search.Update(msg)
		return cmd
	}
	return nil
}

// Badge is the count on the page's tab: what you haven't viewed.
func (m *Model) Badge() string {
	if n := m.st.Unviewed(); n > 0 {
		return fmt.Sprint(n)
	}
	return ""
}

func (m *Model) Crumb() string          { return "activity" }
func (m *Model) Typing() bool           { return m.search.Typing() }
func (m *Model) Help() []ui.HelpSection { return []ui.HelpSection{keys.Section(m, "Activity")} }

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

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h; m.resize() }

// previewW is the narrowest the screen can be with the message beside the
// list.
const previewW = 110

func (m *Model) listW() int {
	if m.w >= previewW {
		return m.w * 11 / 20
	}
	return m.w - 1
}

func (m *Model) top() int {
	if m.search.Shown() {
		return 2 + m.search.Height()
	}
	return 2
}

func (m *Model) resize() {
	m.search.SetWidth(m.listW() - 1)
	m.list.Resize(m.h - m.top())
}

func (m *Model) View() *lipgloss.Layer {
	root := ui.Canvas(m.h)
	lw := m.listW()
	root.AddLayers(m.chips(lw)...)
	if m.search.Shown() {
		root.AddLayers(lipgloss.NewLayer(m.search.View(lw - 1)).X(1).Y(2))
	}
	var body string
	switch {
	case m.st.Activity.Err != nil && !m.st.Activity.Has:
		body = ui.Failed(m.st.Activity.Err, lw)
	case !m.st.Activity.Has:
		body = strings.Join(ui.SkelList(lw-2, min(m.list.Height(), 18), 3), "\n")
	case len(m.items) == 0:
		body = "\n" + ui.Empty("nothing here ✨", lw)
	default:
		body = m.list.View(lw-1, func(i int, sel bool) []string { return m.row(m.items[i], sel, m.list.Inner(lw-1)) })
	}
	root.AddLayers(lipgloss.NewLayer(body).X(1).Y(m.top()).ID(ui.Zone("act", 0)))
	if m.w >= previewW {
		pw := m.w - lw - 3
		root.AddLayers(lipgloss.NewLayer(strings.TrimSuffix(strings.Repeat(ui.FgS(ui.Border).Render("│")+"\n", m.h), "\n")).X(lw + 1))
		root.AddLayers(lipgloss.NewLayer(m.preview(pw)).X(lw + 3).Y(1))
	}
	return root
}

func (m *Model) chips(w int) []*lipgloss.Layer {
	var out []*lipgloss.Layer
	x := 1
	counts := make([]int, len(filters))
	for _, it := range m.st.Activity.Data {
		for i, f := range filters {
			if f.has(m.st, it) {
				counts[i]++
			}
		}
	}
	for i, f := range filters {
		st := ui.Soft.Background(ui.BgRaised)
		if i == m.filter {
			st = ui.FgS(ui.Bg).Background(ui.Blue).Bold(true)
		}
		label := fmt.Sprintf(" %s %s %d ", f.Emoji, f.Label, counts[i])
		chip := ui.L(ui.S(label, st))
		out = append(out, lipgloss.NewLayer(chip.Render(chip.Width(), nil)).X(x).ID(ui.Zone("chip", i)))
		x += chip.Width() + 1
	}
	hint := ui.L(ui.S("f/F", ui.FgS(ui.Blue).Bold(true)), ui.S(" show", ui.Dim))
	if m.st.Activity.Loading() && m.st.Activity.Has {
		hint = append(ui.Busy("refreshing"), ui.Gap(1))
	}
	if x+hint.Width() < w {
		out = append(out, lipgloss.NewLayer(hint.Render(hint.Width(), nil)).X(w-hint.Width()))
	}
	return out
}

func (m *Model) row(it store.Item, sel bool, w int) []string {
	bg, bar := ui.Selected(sel)
	k := kinds[it.Kind]
	seen := m.st.Viewed(it.Message)
	dot := ui.S("● ", ui.FgS(ui.Blue))
	name := ui.S(m.st.Author(it.Message), ui.FgS(chat.NameColor(m.st, it.Message)).Bold(true))
	if seen {
		dot, name = ui.Raw("👁 "), ui.S(m.st.Author(it.Message), ui.Soft.Bold(true))
	}
	first := ui.L(bar, dot, ui.Raw(k.Emoji+" "), name, ui.S(" "+k.Label, ui.Dim), ui.S(" in ", ui.Dim), ui.S(m.st.Title(it.Channel), ui.FgS(ui.Cyan)))
	text := ui.Plain
	if seen {
		text = ui.Soft
	}
	lines := ui.Clamp(m.st.Plain(it.Summary()), w-6, 1)
	excerpt := ""
	if len(lines) > 0 {
		excerpt = lines[0]
	}
	second := ui.L(bar, ui.Gap(5), ui.S(excerpt, text))
	return []string{
		ui.Spread(first, ui.Age(it.Time(), true), w, bg),
		second.Render(w, bg),
		"",
	}
}

// preview is the selected message in full, with the thread it's in.
func (m *Model) preview(w int) string {
	if !m.onItem() {
		return ""
	}
	it := m.cur()
	var lines []string
	lines = append(lines, ui.L(ui.S(kinds[it.Kind].Emoji+" "+kinds[it.Kind].Label, ui.FgS(kinds[it.Kind].Color).Bold(true)),
		ui.S("  in "+m.st.Title(it.Channel), ui.FgS(ui.Cyan))).Render(w, nil), "")
	if it.IsReply() {
		if root, ok := m.rootOf(it); ok {
			for _, l := range ui.Clamp(m.st.Author(root)+": "+m.st.Plain(root.Summary()), w-2, 3) {
				lines = append(lines, ui.FgS(ui.Border).Render("│ ")+ui.Dim.Render(l))
			}
			lines = append(lines, "")
		}
	}
	lines = append(lines, chat.Lines(m.st, it.Message, w, chat.Opts{})...)
	lines = append(lines, "", ui.HelpLine([]ui.HelpItem{{Key: "⏎", Desc: "open"}, {Key: "r", Desc: "reply"}, {Key: "+", Desc: "react"}, {Key: "v", Desc: "viewed"}, {Key: "u", Desc: "undo"}, {Key: "x", Desc: "✅"}}, w).Render(w, nil))
	return strings.Join(lines[:min(len(lines), m.h-2)], "\n")
}

// context loads the thread the selected reply is in, for the preview.
func (m *Model) context() tea.Cmd {
	if m.w < previewW || !m.onItem() || !m.cur().IsReply() {
		return nil
	}
	return m.st.UseThread(m.cur().Channel, m.cur().ThreadTS)
}

func (m *Model) rootOf(it store.Item) (slack.Message, bool) {
	t := m.st.Thread(it.Channel, it.ThreadTS)
	if len(t.Msgs) > 0 {
		return t.Msgs[0], true
	}
	return m.st.Message(it.Channel, it.ThreadTS)
}
