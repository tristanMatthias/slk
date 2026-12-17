// Package app is the root of the program: top-level pages, each the root of
// a stack of screens, the chrome around them (page tabs, breadcrumbs, the
// key bar, toasts), what comes up in front (help, the composer, questions,
// the switcher), and mouse routing.
package app

import (
	"cmp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/slk/internal/chat"
	"github.com/tristanmatthias/slk/internal/notify"
	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/thread"
	"github.com/tristanmatthias/slk/internal/ui"
)

const (
	toastFor    = 4 * time.Second
	doubleClick = 400 * time.Millisecond
)

type toastClearMsg struct{ id int }

// Page is a top-level screen with its own tab in the header and a global key.
type Page struct {
	Title, Emoji string
	Key          ui.Key // from ui.K.App
	Screen       ui.Screen
	stack        []ui.Screen
}

// Optional page behaviours.
type (
	activator interface{ Activate() tea.Cmd }
	badger    interface{ Badge() string }
	// opener is the page that shows conversations, for OpenMsg.
	opener interface {
		Open(channel, ts string) tea.Cmd
	}
)

type Model struct {
	store    *store.Store
	pages    []Page
	page     int
	stack    []ui.Screen
	composer ui.Composer
	confirm  *ui.ConfirmMsg
	pick     *ui.Picker
	ask      *ui.Asker
	switcher *ui.Switcher
	help     ui.Help
	update   updatePrompt
	restart  bool
	toast    ui.ToastMsg
	toastID  int
	comp     *lipgloss.Compositor
	click    struct {
		zone string
		y    int
		at   time.Time
	}
	shimmering bool
	// Bell rings the terminal's bell for a mention or DM that isn't on screen
	// while you're looking; Desktop is how a notification goes up while
	// you're not (notify.Off for never).
	Bell        bool
	Desktop     string
	focus       int
	pausedUntil time.Time
	w, h        int
}

func New(st *store.Store, pages ...Page) *Model {
	m := &Model{store: st, pages: pages, stack: []ui.Screen{pages[0].Screen}, help: ui.NewHelp(),
		Bell: bellSetting.Get(true), Desktop: notify.Off, pausedUntil: pausedSetting.Get(time.Time{})}
	if desktopSetting.Get(true) {
		m.Desktop = notify.Method()
	}
	return m
}

func (m *Model) top() ui.Screen { return m.stack[len(m.stack)-1] }

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.store.Start(), ui.Query(), checkUpdate, pollUpdates()}
	for _, p := range m.pages {
		cmds = append(cmds, p.Screen.Init())
	}
	return tea.Batch(append(cmds, m.activate())...)
}

// switchTo shows page i as you left it. Pressing the current page's key
// goes back to the page itself.
func (m *Model) switchTo(i int) tea.Cmd {
	if i == m.page {
		m.stack = m.stack[:1]
		return m.activate()
	}
	m.pages[m.page].stack = m.stack
	m.page, m.stack = i, m.pages[i].stack
	if len(m.stack) == 0 {
		m.stack = []ui.Screen{m.pages[i].Screen}
	}
	return m.activate()
}

// activate tells what's on top that it's back on screen.
func (m *Model) activate() tea.Cmd {
	if a, ok := m.top().(activator); ok {
		return a.Activate()
	}
	if a, ok := m.pages[m.page].Screen.(activator); ok && len(m.stack) == 1 {
		return a.Activate()
	}
	return m.store.Watch("", "")
}

// screens is everything that receives broadcasts.
func (m *Model) screens() []ui.Screen {
	out := make([]ui.Screen, 0, len(m.pages)+len(m.stack))
	for i, p := range m.pages {
		out = append(out, p.Screen)
		stack := p.stack
		if i == m.page {
			stack = m.stack
		}
		if len(stack) > 1 {
			out = append(out, stack[1:]...)
		}
	}
	return out
}

func (m *Model) pageKey(msg tea.KeyPressMsg) (int, bool) {
	for i, p := range m.pages {
		if p.Key.Matches(msg) {
			return i, true
		}
	}
	return 0, false
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(ui.FrameMsg); ok {
		ui.Advance()
		if m.shimmering = ui.Animating(); m.shimmering {
			return m, ui.NextFrame()
		}
		return m, nil
	}
	cmd := m.handle(msg)
	m.offerUpdate()
	if !m.shimmering && ui.Animating() {
		m.shimmering = true
		cmd = tea.Batch(cmd, ui.NextFrame())
	}
	return m, cmd
}

func (m *Model) handle(msg tea.Msg) tea.Cmd {
	if ui.Answer(msg) {
		return nil
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseWheelMsg, tea.FocusMsg: // you're here: show as active
		if c := m.store.Active(); c != nil {
			return tea.Batch(c, m.handle(msg))
		}
	}
	sc, ok := m.store.Update(msg)
	if ok {
		return sc
	}
	return tea.Batch(sc, m.route(msg)) // the store may have had something come in meanwhile
}

// route is a message that isn't the store's, to where it goes.
func (m *Model) route(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.resize()
		return nil
	case ui.PushMsg:
		msg.Screen.SetSize(m.w, m.bodyH())
		m.stack = append(m.stack, msg.Screen)
		return msg.Screen.Init()
	case ui.PopMsg:
		if len(m.stack) == 1 {
			return tea.Quit
		}
		m.stack = m.stack[:len(m.stack)-1]
		return m.activate()
	case ui.ConfirmMsg:
		m.confirm = &msg
		return nil
	case ui.PickMsg:
		m.pick = ui.NewPicker(msg)
		return nil
	case ui.SwitchMsg:
		var cmd tea.Cmd
		m.switcher, cmd = ui.NewSwitcher(msg)
		return cmd
	case ui.AskMsg:
		var cmd tea.Cmd
		m.ask, cmd = ui.NewAsker(msg)
		return cmd
	case ui.OpenMsg:
		return m.open(msg)
	case store.NewMsg:
		return m.notify(msg.Item)
	case tea.FocusMsg:
		return m.focusChanged(true)
	case tea.BlurMsg:
		return m.focusChanged(false)
	case tea.PasteMsg:
		if m.switcher != nil {
			cmd, _ := m.switcher.Update(msg)
			return cmd
		}
		if m.ask != nil {
			return m.askUpdate(msg)
		}
		if r, ok := slack.ParseLink(msg.Content); ok && !m.modal() && !m.top().Typing() { // just paste a link
			return m.open(ui.OpenMsg{Channel: r.Channel, TS: r.TS, Thread: r.Thread})
		}
	case ui.ComposeMsg:
		return m.composer.Start(ui.ComposeRequest(msg), m.w, m.h)
	case ui.ToastMsg:
		if msg.Text == "" {
			return nil
		}
		m.toast, m.toastID = msg, m.toastID+1
		id := m.toastID
		return tea.Tick(toastFor, func(time.Time) tea.Msg { return toastClearMsg{id} })
	case toastClearMsg:
		if msg.id == m.toastID {
			m.toast = ui.ToastMsg{}
		}
		return nil
	case tea.KeyPressMsg:
		return m.key(msg)
	case updateTickMsg:
		if m.update.open {
			return pollUpdates()
		}
		return tea.Batch(checkUpdate, pollUpdates())
	case updateFoundMsg:
		if m.update.shown != msg.rel.Tag && !m.update.open {
			m.update = updatePrompt{shown: msg.rel.Tag, rel: msg.rel, waiting: true}
		}
		return nil
	case updateDoneMsg:
		return m.updateDone(msg)
	case tea.MouseClickMsg:
		if m.modal() && !m.help.Open || msg.Button != tea.MouseLeft {
			return nil
		}
		if m.help.Open {
			m.help.Open = false
			return nil
		}
		return m.routeMouse(msg.X, msg.Y, 0)
	case tea.MouseWheelMsg:
		delta := map[tea.MouseButton]int{tea.MouseWheelUp: -3, tea.MouseWheelDown: 3}[msg.Button]
		if delta == 0 || m.modal() {
			return nil
		}
		return m.routeMouse(msg.X, msg.Y, delta)
	}

	// Everything else (loads, ticks, cursor blinks) goes to whatever might
	// want it; each ignores what isn't its own.
	var cmds []tea.Cmd
	if m.composer.Open || m.composer.Waiting() {
		cmds = append(cmds, m.composer.Update(msg))
	}
	if m.ask != nil {
		cmds = append(cmds, m.askUpdate(msg))
	}
	if m.switcher != nil {
		cmd, _ := m.switcher.Update(msg)
		cmds = append(cmds, cmd)
	}
	for _, s := range m.screens() {
		cmds = append(cmds, s.Update(msg))
	}
	return tea.Batch(cmds...)
}

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	if ui.K.App.ForceQuit.Matches(msg) && !m.top().Typing() && m.switcher == nil && !m.composer.Open {
		return tea.Quit
	}
	if m.update.open {
		return m.updateKey(msg)
	}
	if c := m.confirm; c != nil {
		m.confirm = nil
		if ui.K.Dialog.Yes.Matches(msg) {
			return c.Do
		}
		return nil
	}
	if m.composer.Open {
		return m.composer.Update(msg)
	}
	if s := m.switcher; s != nil {
		cmd, done := s.Update(msg)
		if done {
			m.switcher = nil
		}
		return cmd
	}
	if p := m.pick; p != nil {
		cmd, done := p.Update(msg)
		if done {
			m.pick = nil
		}
		return cmd
	}
	if m.ask != nil {
		return m.askUpdate(msg)
	}
	if m.help.Open {
		return m.help.Update(msg)
	}
	if ui.K.App.GoTo.Matches(msg) { // even while typing: it's how you get anywhere
		return m.goTo()
	}
	if m.top().Typing() {
		return m.top().Update(msg)
	}
	if ui.K.App.Help.Matches(msg) {
		m.help.Show()
		return nil
	}
	if ui.K.App.Notifications.Matches(msg) {
		return m.notifications()
	}
	if i, ok := m.pageKey(msg); ok {
		return m.switchTo(i)
	}
	if ui.K.App.Open.Matches(msg) {
		if mm, ok := m.top().(Messager); ok {
			if msg, ok := mm.CurMessage(); ok {
				return chat.OpenLinks(m.store, msg) // what's in it, or it in Slack
			}
		}
	}
	if l, ok := m.top().(ui.Linker); ok {
		switch {
		case ui.K.App.CopyLink.Matches(msg):
			return ui.CopyLink(l.Link())
		case ui.K.App.Open.Matches(msg), ui.K.App.OpenSlack.Matches(msg):
			return ui.OpenLink(l.Link())
		}
	}
	return m.top().Update(msg)
}

// Messager is a screen with a message selected, for o to open what's in it.
type Messager interface {
	CurMessage() (slack.Message, bool)
}

func (m *Model) modal() bool {
	return m.composer.Open || m.confirm != nil || m.pick != nil || m.ask != nil || m.switcher != nil || m.help.Open || m.update.open
}

func (m *Model) askUpdate(msg tea.Msg) tea.Cmd {
	cmd, done := m.ask.Update(msg)
	if done {
		m.ask = nil
	}
	return cmd
}

// ---- going places ----

// open shows a message where it was said: on the conversations page, and
// in its thread if it's in one.
func (m *Model) open(o ui.OpenMsg) tea.Cmd {
	for i, p := range m.pages {
		op, ok := p.Screen.(opener)
		if !ok {
			continue
		}
		var cmds []tea.Cmd
		if i != m.page {
			cmds = append(cmds, m.switchTo(i))
		}
		m.stack = m.stack[:1]
		at := o.TS
		if o.Thread != "" {
			at = o.Thread
		}
		cmds = append(cmds, op.Open(o.Channel, at))
		if o.Thread != "" {
			cmds = append(cmds, ui.Push(thread.New(m.store, o.Channel, o.Thread, false).At(o.TS)))
		}
		return tea.Batch(cmds...)
	}
	return nil
}

// goTo is the switcher: every conversation and person, to jump to.
func (m *Model) goTo() tea.Cmd {
	st := m.store
	type target struct{ channel, user string }
	var targets []target
	var items []ui.Choice
	dm := map[string]bool{}
	for _, c := range st.Convs.Data {
		if c.Archived {
			continue
		}
		title := st.Title(c.ID)
		icon := map[slack.Kind]string{slack.KindChannel: "   ", slack.KindPrivate: "🔒 ", slack.KindDM: "•  ", slack.KindGroup: "👥 "}[c.Kind]
		l := ui.L(ui.S(icon, ui.Dim), ui.S(title, ui.Title))
		words := title + " " + c.Name
		if c.Kind == slack.KindDM {
			dm[c.User] = true
			u := st.User(c.User)
			if !u.Bot {
				l = ui.L(chat.Dot(st, c.User), ui.Gap(1), ui.S(title, ui.Title))
			}
			words += " " + u.Name + " " + u.RealName
			if u.Title != "" {
				l = append(l, ui.S("  "+u.Title, ui.Dim))
			}
		} else if c.Topic != "" {
			l = append(l, ui.S("  "+ui.Truncate(st.Plain(c.Topic), 40), ui.Dim))
		}
		weight := 0
		if st.Unread(c.ID) {
			weight += 50
			l = append(l, ui.S("  ●", ui.FgS(ui.Blue)))
		}
		if n := st.Mentions(c.ID); n > 0 {
			weight += 100
		}
		for i, id := range st.Opened() { // the ones you've been in lately
			if id == c.ID {
				weight += 20 + i
			}
		}
		targets = append(targets, target{channel: c.ID})
		items = append(items, ui.Choice{Line: l, Words: words, Weight: weight})
	}
	for _, u := range st.People() { // people you've no DM with yet
		if dm[u.ID] || u.Bot || u.ID == st.Me.Data.UserID {
			continue
		}
		targets = append(targets, target{user: u.ID})
		items = append(items, ui.Choice{Line: ui.L(ui.S("+ ", ui.Dim), ui.S(u.Label(), ui.Soft), ui.S("  "+cmp.Or(u.Title, u.RealName), ui.Dim)),
			Words: u.Label() + " " + u.Name + " " + u.RealName, Weight: -10})
	}
	return ui.Switch(ui.SwitchMsg{Title: "Jump to…", Placeholder: "a channel or a person", Items: items, Do: func(i int) tea.Cmd {
		t := targets[i]
		if t.channel != "" {
			return m.open(ui.OpenMsg{Channel: t.channel})
		}
		return func() tea.Msg { // a new DM: Slack makes it, then it's opened
			id, err := st.Slack.OpenDM(t.user)
			if err != nil {
				return ui.ToastMsg{Text: err.Error(), Err: true}
			}
			return tea.BatchMsg{st.Convs.Refresh(), ui.Emit(ui.OpenMsg{Channel: id})}
		}
	}})
}

// ---- mouse ----

func (m *Model) routeMouse(x, y, wheel int) tea.Cmd {
	if m.comp == nil {
		return nil
	}
	hit := m.comp.Hit(x, y)
	if hit.ID() == "" {
		return nil
	}
	kind, idx := ui.ParseZone(hit.ID())
	b := hit.Bounds()
	lx, ly := x-b.Min.X, y-b.Min.Y
	if wheel != 0 {
		return m.top().Update(ui.WheelMsg{Kind: kind, Index: idx, X: lx, Y: ly, Delta: wheel})
	}
	switch {
	case hit.ID() == "crumb":
		return ui.Pop()
	case kind == "page":
		return m.switchTo(idx)
	}
	now := time.Now()
	double := m.click.zone == hit.ID() && m.click.y == y && now.Sub(m.click.at) < doubleClick
	m.click.zone, m.click.y, m.click.at = hit.ID(), y, now
	if double {
		m.click.at = time.Time{}
	}
	return m.top().Update(ui.ClickMsg{Kind: kind, Index: idx, X: lx, Y: ly, Double: double})
}

// ---- view ----

// bodyH is everything but the header line, the footer rule and the footer.
func (m *Model) bodyH() int { return max(1, m.h-3) }

func (m *Model) resize() {
	for _, s := range m.screens() {
		s.SetSize(m.w, m.bodyH())
	}
}

func (m *Model) View() tea.View {
	ui.BeginFrame()
	if m.w == 0 {
		return tea.NewView("")
	}
	layers := []*lipgloss.Layer{
		lipgloss.NewLayer(m.header()),
		lipgloss.NewLayer("", m.top().View()).Y(1),
		lipgloss.NewLayer(ui.Rule(m.w)).Y(m.h - 2),
		lipgloss.NewLayer(m.footer()).Y(m.h - 1),
	}
	layers = append(layers, m.pageTabs()...)
	if len(m.stack) > 1 {
		layers = append(layers, lipgloss.NewLayer(ui.L(ui.S(" ‹ back ", ui.FgS(ui.Blue))).Render(8, ui.BgRaised)).X(m.w-8).Z(1).ID("crumb"))
	}
	if m.help.Open {
		layers = append(layers, ui.Center(m.help.View(m.top().Crumb(), m.helpSections(), m.w, m.h), m.w, m.h, 20, "help"))
	}
	if m.ask != nil {
		layers = append(layers, ui.Center(m.ask.View(m.w), m.w, m.h, 15, "ask"))
	}
	if m.pick != nil {
		layers = append(layers, ui.Center(m.pick.View(m.w), m.w, m.h, 15, "pick"))
	}
	if m.switcher != nil {
		layers = append(layers, ui.Center(m.switcher.View(m.w), m.w, m.h, 16, "switcher"))
	}
	if m.confirm != nil {
		layers = append(layers, ui.Center(ui.ConfirmView(*m.confirm, m.w), m.w, m.h, 17, "confirm"))
	}
	if m.composer.Open {
		layers = append(layers, ui.Center(m.composer.View(m.w), m.w, m.h, 10, "composer"))
	}
	if m.update.open {
		layers = append(layers, ui.Center(updateView(&m.update, m.w, m.h), m.w, m.h, 18, "update"))
	}
	m.comp = lipgloss.NewCompositor(layers...)
	canvas := lipgloss.NewCanvas(m.w, m.h).Compose(m.comp)
	v := tea.NewView(canvas.Render())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.ReportFocus = true
	v.WindowTitle = "slk · " + m.top().Crumb()
	return v
}

var brand = ui.S(" ◆ slk ", ui.FgS(ui.Bg).Background(ui.Magenta).Bold(true))

func (m *Model) header() string {
	var who, status ui.Line // who you are goes first when there's no room; what's going on stays
	if me := m.store.Me.Data; me.Team != "" {
		who = ui.L(chat.Dot(m.store, me.UserID), ui.S(m.store.UserName(me.UserID), ui.FgS(ui.Blue)), ui.S(" · "+me.Team, ui.Dim), ui.Gap(1))
	}
	if p := m.pausedLabel(); p != "" {
		status = append(status, ui.S(p, ui.FgS(ui.Yellow)), ui.Gap(2))
	}
	if m.store.Live() {
		status = append(status, ui.S("⚡", ui.FgS(ui.Yellow)), ui.Gap(1))
	}
	l := append(ui.L(brand, ui.Gap(1)), ui.Gap(m.tabsWidth()))
	for i, s := range m.stack[1:] {
		st := ui.Soft
		if i == len(m.stack)-2 {
			st = ui.Title
		}
		l = append(l, ui.S(" › ", ui.Dim), ui.S(s.Crumb(), st))
	}
	crumb := 0
	if len(m.stack) > 1 {
		crumb = 8
	}
	right := append(status, who...)
	if l.Width()+right.Width()+crumb > m.w {
		right = status
	}
	if len(right) > 0 && crumb > 0 {
		right = append(right, ui.Gap(crumb))
	}
	rw := min(right.Width(), m.w/3)
	return l.Render(m.w-rw, ui.BgDark) + right.RenderAligned(rw, ui.BgDark, lipgloss.Right)
}

func (m *Model) tab(i int) ui.Line {
	p := m.pages[i]
	l := ui.L(ui.Raw(" "+p.Emoji+" "), ui.S(p.Title, ui.Soft))
	if i == m.page {
		l[1] = ui.S(p.Title, ui.Title)
	}
	l = append(l, ui.S(" "+p.Key.Label()+" ", ui.Dim))
	if b, ok := p.Screen.(badger); ok && b.Badge() != "" {
		l = append(l, ui.S(" "+b.Badge()+" ", ui.FgS(ui.Bg).Background(ui.Orange).Bold(true)), ui.Gap(1))
	}
	return l
}

func (m *Model) tabsWidth() int {
	w := 0
	for i := range m.pages {
		w += m.tab(i).Width()
	}
	return w
}

func (m *Model) pageTabs() []*lipgloss.Layer {
	var out []*lipgloss.Layer
	x := ui.L(brand).Width() + 1
	for i := range m.pages {
		t := m.tab(i)
		bg := ui.BgDark
		if i == m.page {
			bg = ui.BgRaised
		}
		out = append(out, lipgloss.NewLayer(t.Render(t.Width(), bg)).X(x).Z(1).ID(ui.Zone("page", i)))
		x += t.Width()
	}
	return out
}

func (m *Model) toastLine() ui.Line {
	if m.toast.Text == "" {
		return nil
	}
	if m.toast.Err {
		return ui.L(ui.S(oneLine(m.toast.Text)+" ", ui.FgS(ui.Red)))
	}
	return ui.L(ui.S(oneLine(m.toast.Text)+" ", ui.FgS(ui.Green)))
}

func (m *Model) footer() string {
	right := m.toastLine()
	rw := min(right.Width(), m.w*3/5)
	items := []ui.HelpItem{{Key: ui.K.App.Help.Label(), Desc: "help"}, {Key: "^k", Desc: "jump"}}
	if mm, ok := m.top().(Messager); ok {
		if msg, ok := mm.CurMessage(); ok {
			if h := chat.LinkHint(msg); h != "" {
				items = append(items, ui.HelpItem{Key: ui.K.App.Open.Label(), Desc: h})
			}
		}
	}
	help := ui.HelpLine(append(items, ui.Bar(m.top().Help())...), m.w-rw-2)
	left := append(ui.L(ui.Gap(1)), help...)
	if len(right) == 0 {
		return left.Render(m.w, ui.BgDark)
	}
	return left.Render(m.w-rw, ui.BgDark) + ui.L(ui.S(ui.Truncate(right.Text(), rw), right[0].Style)).Render(rw, ui.BgDark)
}

func (m *Model) helpSections() []ui.HelpSection {
	global := ui.HelpSection{Title: "Everywhere"}
	for i, p := range m.pages {
		global.Items = append(global.Items, ui.HelpItem{Key: p.Key.Label(), Desc: p.Emoji + " " + p.Title, Off: i == m.page && len(m.stack) == 1})
	}
	global.Items = append(global.Items,
		ui.HelpItem{Key: ui.K.App.GoTo.Label(), Desc: "jump to a conversation or person"},
		ui.HelpItem{Key: ui.K.App.Notifications.Label(), Desc: "notifications: pause, mute, desktop"},
		ui.HelpItem{Key: "paste", Desc: "paste a Slack link to open it"},
		ui.HelpItem{Key: ui.K.App.CopyLink.Label(), Desc: "copy link"},
		ui.HelpItem{Key: ui.K.App.Open.Label(), Desc: "open: the link in a message, a list if there are several, else it in Slack"},
		ui.HelpItem{Key: ui.K.App.OpenSlack.Label(), Desc: "open in Slack"},
		ui.HelpItem{Key: ui.K.App.Help.Label(), Desc: "this help"},
		ui.HelpItem{Key: ui.K.App.ForceQuit.Label(), Desc: "quit"},
	)
	mouse := ui.HelpSection{Title: "Mouse", Items: []ui.HelpItem{
		{Key: "click", Desc: "select · tabs · filters"},
		{Key: "double-click", Desc: "open"},
		{Key: "wheel", Desc: "scroll the pane under it"},
	}}
	return append(m.top().Help(), global, mouse)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Save keeps what's loaded for next time; call it once the program's done.
func (m *Model) Save() { m.store.Save() }
