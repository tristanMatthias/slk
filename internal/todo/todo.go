// Package todo is your todo list: every message that's waiting on you (a
// mention, a DM, a reply in a thread you're in) and everything you've kept
// (v in a conversation), grouped by conversation, each one to do, viewed or
// done.
//
// Viewed is a mark on the one message, kept here (Slack's API only has a
// read line for a whole conversation, and a reaction would tell everyone).
// Done is your ✅ on Slack. Answering a message, after it,
// counts as done too; a new message is a new item.
package todo

import (
	"cmp"
	"fmt"
	"image/color"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/slk/internal/chat"
	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/state"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/ui"
)

type (
	allDoneMsg []string // item keys, once you've said yes
)

// status is where a message stands on your list.
type status int

const (
	todo status = iota
	viewed
	done
)

// item is one message on the list.
type item struct {
	slack.Message
	kind   store.Kind
	from   bool // it came from your activity, not only from keeping it
	why    *reason
	status status
}

// group is a conversation and its messages, newest first.
type group struct {
	channel string
	items   []item
	latest  string // its newest message still to do
}

// row is a line of the list: a conversation (item -1) or one of its items.
type row struct {
	group, item int
	flat        bool // by time: on its own, so it says where it is
}

type Model struct {
	st       *store.Store
	groups   []group
	rows     []row
	folded   ui.Folds
	showDone bool
	byTime   bool
	list     ui.List
	keys     ui.KeyState

	sel    map[string]bool
	base   map[string]bool
	anchor int

	search ui.Search
	w, h   int
}

var (
	showDoneSetting = state.Setting[bool]{Key: "todo.showDone"}
	byTimeSetting   = state.Setting[bool]{Key: "todo.byTime"}
)

func New(st *store.Store) *Model {
	return &Model{st: st, folded: ui.Folds{}, sel: map[string]bool{}, anchor: -1,
		search:   ui.NewSearch("search", "messages, people and conversations"),
		showDone: showDoneSetting.Get(false), byTime: byTimeSetting.Get(false)}
}

var keys = ui.Keymap[*Model]{
	{Key: ui.K.Nav.Down, Label: "j/k", Help: "move", Icon: "↕️", Count: true, Doc: "Moves through the list, conversations and messages alike.", Do: func(m *Model) tea.Cmd { m.list.Move(1); m.clearSel(); return nil }},
	{Key: ui.K.Nav.Up, Hidden: true, Count: true, Do: func(m *Model) tea.Cmd { m.list.Move(-1); m.clearSel(); return nil }},
	{Key: ui.K.Nav.HalfDown, Label: "^d/^u", Help: "half page", Hidden: true, Icon: "⏬", Doc: "Half a screen at a time.", Do: func(m *Model) tea.Cmd { m.list.Move(m.list.Page()); return nil }},
	{Key: ui.K.Nav.HalfUp, Hidden: true, Do: func(m *Model) tea.Cmd { m.list.Move(-m.list.Page()); return nil }},
	{Key: ui.K.Nav.Top, Label: "gg/G", Help: "top / bottom", Hidden: true, Icon: "⏫", Doc: "The top or bottom of the list.", Do: func(m *Model) tea.Cmd { m.list.Set(0); return nil }},
	{Key: ui.K.Nav.Bottom, Hidden: true, Do: func(m *Model) tea.Cmd { m.list.Set(len(m.rows)); return nil }},
	{Key: ui.K.Mark.PickDown, Label: "J/K", Help: "select", Icon: "☑️", Doc: "Picks a run of messages, so `v` and `x` mark them all at once. Moving without shift, or `esc`, lets go.",
		Do: func(m *Model) tea.Cmd { m.extend(1); return nil }},
	{Key: ui.K.Mark.PickUp, Hidden: true, Do: func(m *Model) tea.Cmd { m.extend(-1); return nil }},
	{Key: ui.K.Nav.NextGroup, Label: "]/[", Help: "next conversation", Hidden: true, Icon: "⏭️", When: (*Model).grouped, Doc: "Jumps to the next conversation.", Do: func(m *Model) tea.Cmd { m.nextGroup(1); return nil }},
	{Key: ui.K.Nav.PrevGroup, Hidden: true, When: (*Model).grouped, Do: func(m *Model) tea.Cmd { m.nextGroup(-1); return nil }},
	{Key: ui.K.Mark.Viewed, Help: "viewed", Icon: "👁", When: (*Model).hasSelection, Do: (*Model).toggleViewed,
		Doc: "Marks it viewed: you've seen it and it's yours to deal with. Only that message: a mention is marked read in Slack's Activity, a thread or DM once you've viewed all of it; nobody's told. `v` again takes it back, `u` undoes. On a conversation's line, it marks all its messages; with messages picked (`J`/`K`), all of those."},
	{Key: ui.K.Mark.Undo, Help: "undo", Icon: "↶", Doc: "Undoes the last viewed mark; again for the one before. `ctrl+r` redoes.", Do: func(m *Model) tea.Cmd { cmd, _ := m.st.UndoViewed(); return cmd }},
	{Key: ui.K.Mark.Redo, Hidden: true, Do: func(m *Model) tea.Cmd { cmd, _ := m.st.RedoViewed(); return cmd }},
	{Key: ui.K.Mark.Done, Help: "done", Icon: "✅", When: (*Model).hasSelection, Do: (*Model).toggleDone,
		Doc: "Marks it done and takes it off the list: a ✅ reaction on Slack. `x` again puts it back."},
	{Key: ui.K.Mark.AllDone, Help: "all done", Icon: "🧹", Do: (*Model).allDone, Doc: "Marks everything on the list done (just what matches, while searching), after asking."},
	{Key: ui.K.Mark.ShowDone, Help: "show done", Icon: "🙈", Do: func(m *Model) tea.Cmd {
		m.showDone = !m.showDone
		showDoneSetting.Set(m.showDone)
		m.layout(m.curKey())
		return ui.Toast(map[bool]string{true: "showing done", false: "done hidden"}[m.showDone])
	}, Doc: "Shows what's done as well, struck through, or hides it again."},
	{Key: ui.K.Mark.ByTime, Help: "by time", Icon: "🕐", Do: func(m *Model) tea.Cmd {
		m.byTime = !m.byTime
		byTimeSetting.Set(m.byTime)
		m.clearSel()
		m.layout(m.curKey())
		return ui.Toast(map[bool]string{true: "newest first", false: "by conversation"}[m.byTime])
	}, Doc: "One list, newest first, each saying where it is; `t` again groups them by conversation."},
	{Key: ui.K.List.Fold, Help: "fold", Icon: "📁", When: func(m *Model) bool { return m.hasSelection() && m.grouped() }, Do: (*Model).toggleFold, Doc: "Folds a conversation's messages away."},
	{Key: ui.K.List.Search, Help: "search", Icon: "🔎", Do: func(m *Model) tea.Cmd { cmd := m.search.Open(); m.resize(); return cmd }, Doc: "Narrows the list as you type."},
	{Key: ui.K.Nav.Cancel, Hidden: true, When: func(m *Model) bool { return len(m.sel) > 0 || m.search.Query() != "" }, Do: func(m *Model) tea.Cmd {
		if len(m.sel) > 0 {
			m.clearSel()
		} else {
			m.search.Clear()
			m.resize()
			m.layout(m.curKey())
		}
		return nil
	}},
	{Key: ui.K.Nav.Open, Label: "⏎", Help: "open", Icon: "📂", When: (*Model).hasSelection, Do: (*Model).open, Doc: "Opens it where it was said: the conversation, or the thread, on the message."},
	{Key: ui.K.Write.Reply, Help: "reply", Icon: "↩️", When: (*Model).onItem, Do: func(m *Model) tea.Cmd { return chat.Reply(m.st, m.curItem().Message, m.w) },
		Doc: "Replies without leaving the list: in the thread, or in the DM. `enter` sends."},
	{Key: ui.K.Chat.Person, Help: "who", Icon: "👤", Hidden: true, When: (*Model).onItem, Doc: "Their card: who they are, whether they're active, their status and local time, and a DM with them.", Do: func(m *Model) tea.Cmd { return chat.Card(m.st, m.curItem().User) }},
	{Key: ui.K.Write.React, Help: "react", Icon: "😀", When: (*Model).onItem, Do: func(m *Model) tea.Cmd { return chat.ReactPicker(m.st, m.curItem().Message) }, Doc: "Adds an emoji."},
	{Key: ui.K.Write.Edit, Help: "edit", Icon: "📝", When: func(m *Model) bool { return m.onItem() && m.st.Mine(m.curItem().Message) },
		Do: func(m *Model) tea.Cmd { return chat.EditMessage(m.st, m.curItem().Message) }, Doc: "Edits it, if it's yours."},
	{Key: ui.K.List.Refresh, Help: "refresh", Icon: "🔄", Doc: "Loads the list again now. It also does by itself.", Do: func(m *Model) tea.Cmd { return tea.Batch(m.st.Activity.Refresh(), m.st.Reacted.Refresh()) }},
	{Key: ui.K.App.Quit, Help: "quit", Hidden: true, Icon: "🚪", Doc: "Quits slk.", Do: func(*Model) tea.Cmd { return tea.Quit }},
}

func (m *Model) Init() tea.Cmd { return tea.Batch(m.st.Activity.Use(), m.st.Reacted.Use()) }

func (m *Model) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case store.ChangedMsg:
		m.build()
		return nil
	case allDoneMsg:
		var ts []*item
		for _, k := range msg {
			if it := m.find(k); it != nil {
				ts = append(ts, it)
			}
		}
		cmds := m.mark(ts, store.MarkDone, true)
		return tea.Batch(append(cmds, ui.Toast(ui.Plural(len(ts), "message")+" done ✓"))...)
	case tea.KeyPressMsg:
		if m.search.Typing() {
			cmd, changed := m.search.Update(msg)
			m.resize()
			if changed {
				m.layout(m.curKey())
			}
			return cmd
		}
		cmd, _ := keys.HandleSeq(m, &m.keys, msg, true)
		return cmd
	case ui.ClickMsg:
		if msg.Kind == "todo" {
			m.clearSel()
			m.list.Click(msg.Y)
			if msg.Double {
				return m.open()
			}
		}
	case ui.WheelMsg:
		m.list.Wheel(msg.Delta)
	}
	if m.search.Typing() {
		cmd, _ := m.search.Update(msg)
		return cmd
	}
	return nil
}

// ---- state ----

// build gathers the list: your activity, what you've kept, and what you've
// ✅'d (or, from before, 👀'd).
func (m *Model) build() {
	keep := m.curKey()
	me := m.st.Me.Data.UserID
	byKey := map[string]item{}
	var order []string
	for _, a := range m.st.Activity.Data {
		if _, ok := byKey[a.Key()]; !ok {
			order = append(order, a.Key())
		}
		byKey[a.Key()] = item{Message: a.Message, kind: a.Kind, from: true}
	}
	for _, r := range m.st.Saved() {
		if _, ok := byKey[r.Key()]; !ok {
			order = append(order, r.Key())
			byKey[r.Key()] = item{Message: r}
		}
	}
	for _, r := range m.st.Reacted.Data {
		if !r.Reacted(store.MarkViewed, me) && !r.Reacted(store.MarkDone, me) {
			continue
		}
		it, ok := byKey[r.Key()]
		if !ok {
			order = append(order, r.Key())
			it = item{Message: r}
		} else {
			it.Message.Reactions = r.Reactions // the newer marks
		}
		byKey[r.Key()] = it
	}
	groups := map[string]*group{}
	var gorder []string
	for _, k := range order {
		it := byKey[k]
		if it.Channel == "" {
			continue
		}
		it.why = why(it)
		g := groups[it.Channel]
		if g == nil {
			g = &group{channel: it.Channel}
			groups[it.Channel] = g
			gorder = append(gorder, it.Channel)
		}
		g.items = append(g.items, it)
	}
	m.groups = m.groups[:0]
	for _, ch := range gorder {
		g := groups[ch]
		slices.SortFunc(g.items, func(a, b item) int { return slack.CmpTS(b.TS, a.TS) })
		m.groups = append(m.groups, *g)
	}
	m.arrange(keep)
}

// statusOf reads a message's marks: done with your ✅, or once you've
// answered after it; viewed once it's read.
func (m *Model) statusOf(it item) status {
	me := m.st.Me.Data.UserID
	switch {
	case it.Reacted(store.MarkDone, me), m.answered(it):
		return done
	case m.st.Viewed(it.Message):
		return viewed
	}
	return todo
}

// answered is whether you've written after the message where a reply to it
// would go: its thread, or the DM. Only what's loaded is known.
func (m *Model) answered(it item) bool {
	if !it.from {
		return false
	}
	newer := func(ms []slack.Message) bool {
		for _, x := range ms {
			if m.st.Mine(x) && !store.Sending(x) && slack.CmpTS(x.TS, it.TS) > 0 {
				return true
			}
		}
		return false
	}
	if it.IsReply() || it.ReplyCount > 0 {
		return newer(m.st.Thread(it.Channel, it.Root()).Msgs)
	}
	if c, _ := m.st.Conv(it.Channel); c.IsDM() {
		return newer(m.st.Channel(it.Channel).Msgs)
	}
	return false
}

func (m *Model) arrange(keep string) {
	for gi := range m.groups {
		g := &m.groups[gi]
		g.latest = ""
		for i := range g.items {
			it := &g.items[i]
			it.status = m.statusOf(*it)
			if it.status != done && slack.CmpTS(it.TS, g.latest) > 0 {
				g.latest = it.TS
			}
		}
	}
	slices.SortStableFunc(m.groups, func(a, b group) int {
		return cmp.Or(slack.CmpTS(b.latest, a.latest), slack.CmpTS(b.items[0].TS, a.items[0].TS))
	})
	m.layout(keep)
}

func (m *Model) matches(it item) bool {
	return m.search.Match(m.st.Author(it.Message), m.st.Plain(it.Summary()), m.st.Title(it.Channel))
}

func (m *Model) layout(keep string) {
	was := m.list.Cursor
	m.anchor = -1
	m.rows = m.rows[:0]
	for gi, g := range m.groups {
		all := m.search.Match(m.st.Title(g.channel))
		var rows []row
		for i, it := range g.items {
			if (m.showDone || it.status != done) && (all || m.matches(it)) {
				rows = append(rows, row{group: gi, item: i, flat: m.byTime})
			}
		}
		if len(rows) == 0 {
			continue
		}
		if m.byTime {
			m.rows = append(m.rows, rows...)
			continue
		}
		m.rows = append(m.rows, row{group: gi, item: -1})
		if !m.folded[g.channel] {
			m.rows = append(m.rows, rows...)
		}
	}
	if m.byTime {
		ts := func(r row) string { return m.groups[r.group].items[r.item].TS }
		slices.SortStableFunc(m.rows, func(a, b row) int { return slack.CmpTS(ts(b), ts(a)) })
	}
	cursor := min(was, max(0, len(m.rows)-1))
	for i, r := range m.rows {
		if m.keyOf(r) == keep {
			cursor = i
		}
	}
	m.list.Layout(len(m.rows), nil)
	m.list.Set(cursor)
}

func (m *Model) keyOf(r row) string {
	if r.item < 0 {
		return "conv:" + m.groups[r.group].channel
	}
	return m.groups[r.group].items[r.item].Key()
}

func (m *Model) curKey() string {
	if !m.hasSelection() {
		return ""
	}
	return m.keyOf(m.rows[m.list.Cursor])
}

func (m *Model) grouped() bool      { return !m.byTime }
func (m *Model) hasSelection() bool { return m.list.Cursor < len(m.rows) }
func (m *Model) cur() row           { return m.rows[m.list.Cursor] }
func (m *Model) onItem() bool       { return m.hasSelection() && m.cur().item >= 0 }
func (m *Model) curItem() *item {
	r := m.cur()
	return &m.groups[r.group].items[r.item]
}

func (m *Model) nextGroup(d int) {
	m.clearSel()
	m.list.Seek(d, func(i int) bool { return m.rows[i].item < 0 })
}

func (m *Model) extend(d int) {
	if m.anchor < 0 {
		m.base = maps.Clone(m.sel)
		m.anchor = m.list.Cursor
	}
	for i := m.list.Cursor + d; i >= 0 && i < len(m.rows); i += d {
		if m.rows[i].item >= 0 {
			m.list.Set(i)
			break
		}
	}
	m.sel = maps.Clone(m.base)
	lo, hi := min(m.anchor, m.list.Cursor), max(m.anchor, m.list.Cursor)
	for i := lo; i <= hi; i++ {
		if r := m.rows[i]; r.item >= 0 {
			m.sel[m.keyOf(r)] = true
		}
	}
}

func (m *Model) clearSel() {
	clear(m.sel)
	m.anchor = -1
}

func (m *Model) toggleFold() tea.Cmd {
	id := m.groups[m.cur().group].channel
	m.folded.Toggle(id)
	m.layout("conv:" + id)
	return nil
}

// Badge is the count on the page's tab: what's still to do.
func (m *Model) Badge() string {
	if n := m.count()[todo]; n > 0 {
		return fmt.Sprint(n)
	}
	return ""
}

func (m *Model) count() (n [3]int) {
	for _, g := range m.groups {
		for _, it := range g.items {
			n[it.status]++
		}
	}
	return n
}

// ---- marks ----

func (m *Model) targets(least status) []*item {
	var out []*item
	if len(m.sel) > 0 {
		for gi := range m.groups {
			for i := range m.groups[gi].items {
				if it := &m.groups[gi].items[i]; m.sel[it.Key()] {
					out = append(out, it)
				}
			}
		}
		return out
	}
	r := m.cur()
	g := &m.groups[r.group]
	if r.item >= 0 {
		return []*item{&g.items[r.item]}
	}
	for i := range g.items {
		if it := &g.items[i]; it.status < least {
			out = append(out, it)
		}
	}
	return out
}

func (m *Model) mark(ts []*item, name string, on bool) []tea.Cmd {
	me := m.st.Me.Data.UserID
	var cmds []tea.Cmd
	for _, it := range ts {
		if it.Reacted(name, me) != on {
			cmds = append(cmds, m.st.React(it.Message, name, on))
		}
	}
	return cmds
}

func (m *Model) toggleViewed() tea.Cmd {
	ts := m.targets(viewed)
	if len(ts) == 0 {
		return ui.Toast("nothing left to view here")
	}
	on := slices.ContainsFunc(ts, func(it *item) bool { return !m.st.Viewed(it.Message) })
	msgs := make([]slack.Message, len(ts))
	for i, it := range ts {
		msgs[i] = it.Message
	}
	m.clearSel()
	return tea.Batch(m.st.SetViewed(on, msgs...), ui.Toast(map[bool]string{true: "viewed", false: "not viewed"}[on]))
}

func (m *Model) toggleDone() tea.Cmd {
	ts := m.targets(done)
	if len(ts) == 0 {
		return ui.Toast("all done here")
	}
	on := slices.ContainsFunc(ts, func(it *item) bool { return it.status != done })
	var cmds []tea.Cmd
	if on {
		cmds = m.mark(ts, store.MarkDone, true)
	} else { // undone: the ✅ off, and it can't be answered away
		cmds = m.mark(ts, store.MarkDone, false)
	}
	m.clearSel()
	return tea.Batch(append(cmds, ui.Toast(map[bool]string{true: "✅ done", false: "back on your list"}[on]))...)
}

func (m *Model) allDone() tea.Cmd {
	var keys []string
	convs := map[string]bool{}
	for _, r := range m.rows {
		if r.item < 0 {
			continue
		}
		it := m.groups[r.group].items[r.item]
		if it.status != done {
			keys = append(keys, it.Key())
			convs[it.Channel] = true
		}
	}
	if len(keys) == 0 {
		return ui.Toast("nothing left to do ✨")
	}
	return ui.Confirm(fmt.Sprintf("Mark all %d done?", len(keys)),
		fmt.Sprintf("Each gets your ✅ on Slack, across %s. Whoever wrote them will see it.", ui.Plural(len(convs), "conversation")),
		func() tea.Msg { return allDoneMsg(keys) })
}

func (m *Model) find(key string) *item {
	for gi := range m.groups {
		for i := range m.groups[gi].items {
			if m.groups[gi].items[i].Key() == key {
				return &m.groups[gi].items[i]
			}
		}
	}
	return nil
}

func (m *Model) open() tea.Cmd {
	r := m.cur()
	if r.item < 0 {
		return ui.Emit(ui.OpenMsg{Channel: m.groups[r.group].channel})
	}
	it := m.curItem()
	o := ui.OpenMsg{Channel: it.Channel, TS: it.TS}
	if it.IsReply() {
		o.Thread = it.ThreadTS
	}
	return ui.Emit(o)
}

// ---- view ----

func (m *Model) Crumb() string { return "todo" }

func (m *Model) Typing() bool           { return m.search.Typing() }
func (m *Model) Help() []ui.HelpSection { return []ui.HelpSection{keys.Section(m, "Todo")} }

const headerH = 4

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h; m.search.SetWidth(w - 2); m.resize() }

func (m *Model) resize() { m.list.Resize(m.h - m.listTop()) }

func (m *Model) listTop() int {
	if m.search.Shown() {
		return headerH + m.search.Height()
	}
	return headerH
}

func (m *Model) loading() bool { return m.st.Activity.Loading() && !m.st.Activity.Has }

func (m *Model) View() *lipgloss.Layer {
	root := ui.Canvas(m.h)
	w := m.w - 2
	root.AddLayers(lipgloss.NewLayer(m.header(w)).X(1))
	if m.search.Shown() {
		root.AddLayers(lipgloss.NewLayer(m.search.View(w)).X(1).Y(headerH))
	}
	var body string
	switch {
	case m.st.Activity.Err != nil && !m.st.Activity.Has:
		body = ui.Failed(m.st.Activity.Err, w)
	case m.loading() && len(m.groups) == 0:
		body = strings.Join(ui.SkelTree(w, min(m.list.Height(), 16), m.listTop()), "\n")
	case len(m.rows) == 0 && m.search.Query() != "":
		body = "\n" + ui.Empty("nothing matches", w)
	case len(m.rows) == 0:
		body = "\n" + ui.Empty("all done ✨  nothing waiting on you", w)
	default:
		body = m.list.View(w, func(i int, sel bool) []string {
			return []string{m.search.Paint(m.line(m.rows[i], sel, m.list.Inner(w)))}
		})
	}
	return root.AddLayers(lipgloss.NewLayer(body).X(1).Y(m.listTop()).ID(ui.Zone("todo", 0)))
}

func (m *Model) header(w int) string {
	n := m.count()
	total := n[todo] + n[viewed] + n[done]
	panel := ui.Panel{PadX: 1}
	inner := panel.Inner(w)
	metric := ui.Metric{Value: fmt.Sprint(n[todo]), Label: "to do", Color: ui.Blue}
	if n[todo] == 0 {
		metric = ui.Metric{Value: "✓", Label: "all done", Color: ui.Green}
	}
	mw, block := metric.Width(), metric.Lines()
	rw := inner - mw - 2
	pct := 0
	if total > 0 {
		pct = n[done] * 100 / total
	}
	parts := []ui.Part{{N: n[done], Color: ui.Green, Label: "done"}, {N: n[viewed], Color: ui.Yellow, Label: "viewed"}, {N: n[todo], Color: ui.Blue, Label: "to do"}}
	if total == 0 {
		parts[0].N = 1
	}
	label := ui.L(ui.S(fmt.Sprintf(" %3d%%", pct), ui.Bold), ui.S(" done", ui.Dim))
	bar := ui.Progress(parts, max(4, rw-label.Width()))
	legend := append(ui.Legend([]ui.Part{parts[2], parts[1], {N: n[done], Color: ui.Green, Label: "done"}}),
		ui.S(fmt.Sprintf("   · %s in %s", ui.Plural(total, "message"), ui.Plural(len(m.groups), "conversation")), ui.Dim))
	right := ui.L(ui.S(map[bool]string{true: "t by conversation", false: "t by time"}[m.byTime]+" · "+map[bool]string{true: "H hide done", false: "H show done"}[m.showDone], ui.Dim))
	if m.st.Activity.Loading() && len(m.groups) > 0 {
		right = append(append(ui.Busy("refreshing"), ui.Gap(2)), right...)
	}
	if len(m.sel) > 0 {
		right = ui.L(ui.S(ui.Plural(len(m.sel), "message")+" picked", ui.FgS(ui.Magenta).Bold(true)), ui.S(" · v / x marks them", ui.Dim))
	}
	if m.loading() && len(m.groups) == 0 {
		block = [2]string{ui.SkelBar(mw, 1), ui.SkelBar(mw, 2)}
		bar, label = ui.L(ui.Raw(ui.SkelBar(rw, 1))), nil
		legend, right = ui.L(ui.Raw(ui.SkelText(rw*2/3, 2))), nil
	}
	return panel.Render([]string{
		block[0] + "  " + ui.Spread(bar, label, rw, nil),
		block[1] + "  " + ui.Spread(legend, right, rw, nil),
	}, w)
}

var marks = map[status]ui.Seg{
	todo:   ui.S("○ ", ui.FgS(ui.Blue)),
	viewed: ui.Raw("👁 "),
	done:   ui.S("✓ ", ui.FgS(ui.Green)),
}

func (m *Model) line(r row, cursor bool, w int) string {
	bg, bar := ui.Selected(cursor)
	picked := r.item >= 0 && m.sel[m.keyOf(r)]
	if !cursor && picked {
		bg, bar = ui.BgRaised, ui.Mark(ui.Magenta)
	}
	g := m.groups[r.group]
	if r.item < 0 {
		return m.convLine(g, bar, bg, w)
	}
	it := g.items[r.item]
	who, text := ui.FgS(it.why.Color).Bold(true), ui.Plain
	mark := marks[it.status]
	switch it.status {
	case viewed:
		who, text = ui.Soft.Bold(true), ui.Dim
	case done:
		who, text = ui.Dim.Strikethrough(true), ui.Dim.Strikethrough(true)
	}
	if picked {
		mark = ui.S("◆ ", ui.FgS(ui.Magenta))
	}
	l := ui.L(bar, ui.Gap(3))
	if r.flat {
		l = ui.L(bar, ui.Gap(1))
	}
	l = append(l, mark, ui.Raw(" "+it.why.Emoji+" "), ui.S(m.st.Author(it.Message), who))
	if it.status == todo {
		l = append(l, ui.S(" "+it.why.Label, ui.Dim))
	}
	l = append(l, ui.Gap(2))
	if r.flat {
		l = append(l, ui.S(m.st.Title(it.Channel)+" ", ui.FgS(ui.Cyan)))
	}
	if it.IsReply() {
		l = append(l, ui.S("🧵 ", ui.Dim))
	}
	l = append(l, ui.S(m.st.Plain(it.Summary()), text))
	return ui.Spread(l, ui.Age(it.Time(), true), w, bg)
}

func (m *Model) convLine(g group, bar ui.Seg, bg color.Color, w int) string {
	fold := "▾ "
	if m.folded[g.channel] {
		fold = "▸ "
	}
	var n [3]int
	for _, it := range g.items {
		n[it.status]++
	}
	l := ui.L(bar, ui.S(fold, ui.Dim), ui.S(m.st.Title(g.channel), ui.FgS(ui.Cyan).Bold(true)))
	var right ui.Line
	if n[todo] > 0 {
		right = append(right, ui.S(fmt.Sprintf("%d to do", n[todo]), ui.FgS(ui.Blue).Bold(true)))
	}
	if n[viewed] > 0 {
		if len(right) > 0 {
			right = append(right, ui.S(" · ", ui.Dim))
		}
		right = append(right, ui.S(fmt.Sprintf("%d viewed", n[viewed]), ui.Soft))
	}
	if len(right) == 0 {
		right = ui.L(ui.S("✓ all done", ui.FgS(ui.Green)))
	}
	right = append(right, ui.Gap(1))
	if bg == nil {
		bg = ui.BgRaised
	}
	return ui.Spread(l, right, w, bg)
}

// Link is the selected message's, for y and o.
// CurMessage is the message selected.
func (m *Model) CurMessage() (slack.Message, bool) {
	if !m.onItem() {
		return slack.Message{}, false
	}
	return m.curItem().Message, true
}

func (m *Model) Link() (string, string) {
	if !m.onItem() {
		return "", ""
	}
	return m.st.Link(m.curItem().Message), "message"
}
