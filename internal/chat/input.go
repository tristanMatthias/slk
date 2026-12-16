package chat

import (
	"cmp"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/clip"
	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/ui"
)

// Input is the box at the bottom of a conversation, vim-style: i (or a)
// goes into it, esc comes out with what you've written kept, enter sends,
// shift+enter (or alt+enter, ctrl+j) starts a new line. Tab completes the
// @person, #channel or :emoji: being typed; ↑ in an empty box edits your
// last message.
type Input struct {
	st    *store.Store
	ta    ui.Area
	label string
	w     int

	sugg      []suggestion // completions of the word being typed
	pick      int
	closedFor string // the word they were closed (esc) for: they stay closed while it's typed
	channel   string // where it writes to

	check   string // a checkbox in the bottom edge, if there's one: what it says
	checked bool

	files []slack.Upload // pasted or dropped in, to go with the message
}

// maxUpload is the most slk will attach: Slack's own limit is far above it,
// but this is a terminal.
const maxUpload = 50 << 20

// Files is what's attached; TakeFiles hands them over (when sending) and
// clears them.
func (in *Input) Files() []slack.Upload { return in.files }
func (in *Input) TakeFiles() []slack.Upload {
	f := in.files
	in.files = nil
	return f
}

// attach adds a file to go with the message.
func (in *Input) attach(name string, data []byte) tea.Cmd {
	if len(data) > maxUpload {
		return ui.Toast("that's too big to attach from here")
	}
	in.files = append(in.files, slack.Upload{Name: name, Data: data})
	return ui.Toast("📎 attached " + name)
}

// pasteImage attaches the clipboard's image, reporting whether there was one.
func (in *Input) pasteImage() (tea.Cmd, bool) {
	img, err := clip.Image()
	if err != nil {
		return nil, false
	}
	name := fmt.Sprintf("pasted-%s.png", time.Now().Format("2006-01-02-150405"))
	return in.attach(name, img), true
}

// suggestion is a completion: text goes in, the rest is how it's shown.
type suggestion struct {
	text, icon, name, detail string
	color                    color.Color
}

// Event is what the box asks of the screen it's on.
type Event int

const (
	None     Event = iota
	Sent           // Text was sent
	EditLast       // ↑ in an empty box
	Left           // esc: back to the messages
)

func NewInput(st *store.Store, label string) *Input {
	ta := ui.TextArea()
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.MaxHeight = 0
	ta.SetHeight(1)
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys(ui.K.Write.Newline...))
	return &Input{st: st, ta: ta, label: label}
}

// Focus goes into the box; Blur comes out, keeping what's written.
func (in *Input) Focus() tea.Cmd { return in.ta.Focus() }
func (in *Input) Blur()          { in.ta.Blur(); in.sugg = nil }

// Suggesting is whether the completions are open.
func (in *Input) Suggesting() bool { return len(in.sugg) > 0 }
func (in *Input) Focused() bool    { return in.ta.Focused() }

// Value is what's written; Set replaces it.
func (in *Input) Value() string { return in.ta.Value() }
func (in *Input) Set(text string) {
	in.files = nil // attachments don't follow you to another conversation
	in.ta.SetValue(text)
	in.ta.MoveToEnd()
	in.ta.ClearHistory()
	in.fit()
}

// SetLabel says where it sends to, in its top edge.
func (in *Input) SetLabel(l string) { in.label = l }

// SetPlaceholder is what's shown while it's empty.
func (in *Input) SetPlaceholder(p string) { in.ta.Placeholder = p }

// Resize sets its width.
func (in *Input) Resize(w int) {
	in.w = w
	in.ta.SetWidth(max(4, w-4))
	in.fit()
}

// fit grows the box with what's written, up to a point.
func (in *Input) fit() {
	lines := 0
	inner := max(1, in.w-4)
	for _, l := range strings.Split(in.ta.Value(), "\n") {
		lines += 1 + len([]rune(l))/inner
	}
	in.ta.SetHeight(max(1, min(8, lines)))
}

// Height is how many lines it takes, with its frame. The completions float
// above it (Popup) without moving anything.
func (in *Input) Height() int {
	h := in.ta.Height() + ui.TextBoxH
	if len(in.files) > 0 {
		h++ // the attachments' line
	}
	return h
}

// SetChannel is the conversation it's writing to: whose people come first
// when you @ someone.
func (in *Input) SetChannel(id string) { in.channel = id }

const maxSugg = 8

// Update takes a message while the box has focus.
func (in *Input) Update(msg tea.Msg) (tea.Cmd, Event, string) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		open := len(in.sugg) > 0
		switch s := k.String(); {
		case s == "esc" && open:
			in.closedFor, in.sugg = in.word(), nil // until the word changes
			return nil, None, ""
		case s == "esc":
			in.Blur()
			return nil, Left, ""
		case open && (s == "down" || s == "ctrl+n" || s == "tab"):
			in.pick = (in.pick + 1) % len(in.sugg)
			return nil, None, ""
		case open && (s == "up" || s == "ctrl+p" || s == "shift+tab"):
			in.pick = (in.pick - 1 + len(in.sugg)) % len(in.sugg)
			return nil, None, ""
		case open && ui.K.Write.Send.Is(s):
			in.accept()
			return nil, None, ""
		case in.check != "" && ui.K.Write.ToChannel.Is(s):
			in.checked = !in.checked
			return nil, None, ""
		case s == "tab": // ask for them, for a word that doesn't open them by itself
			in.closedFor = ""
			in.suggest(true)
			if len(in.sugg) == 1 {
				in.accept()
			}
			return nil, None, ""
		case ui.K.Write.Paste.Is(s): // an image on the clipboard, else its text
			if cmd, ok := in.pasteImage(); ok {
				return cmd, None, ""
			}
		case s == "backspace" && in.ta.Value() == "" && len(in.files) > 0:
			gone := in.files[len(in.files)-1]
			in.files = in.files[:len(in.files)-1]
			return ui.Toast("removed " + gone.Name), None, ""
		case ui.K.Write.Send.Is(s):
			text := strings.TrimSpace(in.ta.Value())
			if text == "" && len(in.files) == 0 {
				return nil, None, ""
			}
			in.ta.Reset()
			in.ta.ClearHistory()
			in.fit()
			in.sugg = nil
			return nil, Sent, text
		case s == "up" && strings.TrimSpace(in.ta.Value()) == "":
			return nil, EditLast, ""
		}
	}
	if p, ok := msg.(tea.PasteMsg); ok {
		if strings.TrimSpace(p.Content) == "" { // the terminal had no text to paste: maybe an image
			if cmd, ok := in.pasteImage(); ok {
				return cmd, None, ""
			}
		}
		if path, ok := clip.PastedPath(p.Content); ok { // a file dropped on the terminal
			data, err := os.ReadFile(path)
			if err != nil {
				return ui.Toast("couldn't read " + filepath.Base(path)), None, ""
			}
			return in.attach(filepath.Base(path), data), None, ""
		}
	}
	var cmd tea.Cmd
	before, at := in.ta.Value(), in.ta.Column()
	cmd = in.ta.Update(msg)
	if in.ta.Value() != before || in.ta.Column() != at {
		in.fit()
		in.suggest(false)
	}
	return cmd, None, ""
}

// word is the word the cursor is at the end of.
func (in *Input) word() string {
	lines := strings.Split(in.ta.Value(), "\n")
	row := min(in.ta.Line(), len(lines)-1)
	line := []rune(lines[row])
	upto := string(line[:min(in.ta.Column(), len(line))])
	i := strings.LastIndexAny(upto, " \t(")
	return upto[i+1:]
}

// suggest finds completions of the word at the cursor: as soon as it starts
// with @ or #, or is two letters into an :emoji:, or (asked) at all.
func (in *Input) suggest(asked bool) {
	w := in.word()
	was := ""
	if len(in.sugg) > 0 {
		was = in.sugg[in.pick].text
	}
	in.sugg, in.pick = nil, 0
	if w == "" || w == in.closedFor {
		return
	}
	in.closedFor = ""
	q := strings.ToLower(w[1:])
	switch w[0] {
	case '@':
		in.sugg = in.people(q)
	case '#':
		in.sugg = in.channels(q)
	case ':':
		if len(q) < 2 && !asked || strings.HasSuffix(q, ":") {
			return
		}
		for _, n := range slack.EmojiNames(q, 30) {
			in.sugg = append(in.sugg, suggestion{text: ":" + n + ":", icon: slack.Emoji(n), name: ":" + n + ":"})
		}
	}
	for i, sg := range in.sugg { // keep your place as you type
		if sg.text == was {
			in.pick = i
		}
	}
}

// people are who @q could be, best first: a handle or name that starts
// with it, then a word of their name that does, then one that has it
// anywhere. Ties go to who's been talking here lately, then alphabetically.
func (in *Input) people(q string) []suggestion {
	here := map[string]int{} // how recently each spoke here: higher is more recent
	if in.channel != "" {
		for i, m := range in.st.Channel(in.channel).Msgs {
			here[m.User] = i + 1
		}
	}
	type hit struct {
		u     slack.User
		score int
	}
	var hits []hit
	for _, u := range in.st.People() {
		if u.Bot || u.Deleted || u.ID == in.st.Me.Data.UserID && q == "" {
			continue
		}
		score, ok := matchPerson(q, u)
		if !ok {
			continue
		}
		hits = append(hits, hit{u, score})
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		return cmp.Or(cmp.Compare(a.score, b.score), cmp.Compare(here[b.u.ID], here[a.u.ID]))
	})
	var out []suggestion
	for i, h := range hits[:min(len(hits), 40)] {
		u := h.u
		name := cmp.Or(u.RealName, u.Display, u.Name)
		detail := "@" + u.Name
		if i < 8 { // the ones you can see: asking keeps it fresh
			if active, known := in.st.Presence(u.ID); known {
				detail = map[bool]string{true: "● active", false: "○ away"}[active] + " · " + detail
			}
		}
		if u.Title != "" {
			detail += " · " + u.Title
		}
		if here[u.ID] > 0 {
			detail += " · here"
		}
		icon := "●"
		if u.Status != "" {
			if e, _, _ := strings.Cut(u.Status, " "); e != "" {
				icon = slack.EmojiText(e)
			}
		}
		out = append(out, suggestion{text: "@" + u.Name, icon: icon, name: name, detail: detail, color: NameColor(in.st, slack.Message{User: u.ID})})
	}
	for _, special := range []struct{ name, what string }{{"here", "everyone online here"}, {"channel", "everyone in the conversation"}} {
		if strings.HasPrefix(special.name, q) {
			out = append(out, suggestion{text: "@" + special.name, icon: "📣", name: "@" + special.name, detail: special.what})
		}
	}
	return out
}

// matchPerson scores how well q picks someone out: lower is better.
func matchPerson(q string, u slack.User) (int, bool) {
	if q == "" {
		return 5, true
	}
	names := []string{strings.ToLower(u.Name), strings.ToLower(u.Display), strings.ToLower(u.RealName)}
	for _, n := range names {
		if n == q {
			return 0, true
		}
	}
	for _, n := range names {
		if n != "" && strings.HasPrefix(n, q) {
			return 1, true
		}
	}
	for _, n := range names {
		for _, part := range strings.FieldsFunc(n, func(r rune) bool { return r == ' ' || r == '.' || r == '_' || r == '-' }) {
			if strings.HasPrefix(part, q) {
				return 2, true
			}
		}
	}
	for _, n := range names {
		if strings.Contains(n, q) {
			return 3, true
		}
	}
	if _, ok := ui.Fuzzy(q, strings.Join(names, " ")); ok && len(q) > 2 {
		return 4, true
	}
	return 0, false
}

// channels are the conversations #q could be.
func (in *Input) channels(q string) []suggestion {
	var out []suggestion
	for _, c := range in.st.Convs.Data {
		if c.IsDM() || c.Archived {
			continue
		}
		if strings.HasPrefix(c.Name, q) || len(q) > 1 && strings.Contains(c.Name, q) {
			icon := "#"
			if c.Kind == slack.KindPrivate {
				icon = "🔒"
			}
			out = append(out, suggestion{text: "#" + c.Name, icon: icon, name: c.Name, detail: ui.Truncate(in.st.Plain(c.Topic), 40)})
		}
	}
	slices.SortStableFunc(out, func(a, b suggestion) int {
		ap, bp := strings.HasPrefix(a.name, q), strings.HasPrefix(b.name, q)
		if ap != bp {
			if ap {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.name, b.name)
	})
	return out[:min(len(out), 40)]
}

// accept puts the chosen completion in place of the word at the cursor.
func (in *Input) accept() {
	if len(in.sugg) == 0 {
		return
	}
	text := in.sugg[in.pick].text
	for range []rune(in.word()) {
		in.ta.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	in.ta.InsertString(text + " ")
	in.sugg = nil
	in.fit()
}

// Popup is the completions, to float just above the box: what to draw, and
// how tall it is (0 for nothing).
func (in *Input) Popup() (string, int) {
	if len(in.sugg) == 0 || !in.Focused() {
		return "", 0
	}
	w := min(in.w, 72)
	inner := w - 2
	from := max(0, min(in.pick-maxSugg+1, len(in.sugg)-maxSugg))
	var rows []string
	for i := from; i < min(len(in.sugg), from+maxSugg); i++ {
		sg := in.sugg[i]
		bg, bar := ui.Selected(i == in.pick)
		name := ui.Title
		if sg.color != nil {
			name = lipgloss.NewStyle().Foreground(sg.color).Bold(true)
		}
		l := ui.L(bar, ui.Raw(" "+sg.icon+" "), ui.S(sg.name, name))
		if sg.detail != "" {
			l = append(l, ui.S("  "+sg.detail, ui.Dim))
		}
		rows = append(rows, l.Render(inner, bg))
	}
	more := ""
	if len(in.sugg) > maxSugg {
		more = fmt.Sprintf("%d of %d · ", in.pick+1, len(in.sugg))
	}
	rows = append(rows, ui.L(ui.S(" "+more+"↑↓ choose · ⏎/⇥ put in · esc close", ui.Dim)).Render(inner, nil))
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ui.Border).Render(strings.Join(rows, "\n"))
	return box, len(rows) + 2
}

// View draws it w wide.
func (in *Input) View() string {
	label := in.label
	if in.Focused() {
		label = "-- INSERT -- " + label
	}
	content := in.ta.View()
	if len(in.files) > 0 {
		var chips []ui.Seg
		for _, f := range in.files {
			chips = append(chips, ui.S("📎 "+f.Name, ui.FgS(ui.Blue)), ui.S(" "+size(int64(len(f.Data)))+"  ", ui.Dim))
		}
		chips = append(chips, ui.S("⌫ on an empty box removes", ui.Dim))
		content = ui.L(chips...).Render(max(1, in.w-4), nil) + "\n" + content
	}
	if in.check == "" {
		return ui.TextBox(content, in.w, in.Focused(), label)
	}
	box, style := "[ ]", ui.Dim
	if in.checked {
		box, style = "[x]", ui.FgS(ui.Blue).Bold(true)
	}
	foot := style.Render(box+" "+in.check) + ui.Dim.Render(" "+ui.K.Write.ToChannel.Label())
	return ui.TextBoxFoot(content, in.w, in.Focused(), label, foot)
}

// SetCheck puts a checkbox saying label in the box's bottom edge, which
// K.Write.ToChannel ticks while typing (or ToggleCheck, from a key or a
// click outside it).
func (in *Input) SetCheck(label string) { in.check = label }

// Checked is whether the checkbox is ticked; ToggleCheck ticks it or not.
func (in *Input) Checked() bool { return in.checked }
func (in *Input) ToggleCheck()  { in.checked = !in.checked }

// InputHelp is the writing keys, for the ? overlay of a screen with a box.
var InputHelp = ui.HelpSection{Title: "Writing", Items: []ui.HelpItem{
	{Key: "⏎", Desc: "send"}, {Key: "⇧⏎ / ^j", Desc: "new line"},
	{Key: "@ # :", Desc: "pick a person, channel or emoji (↑↓ ⏎/⇥, esc)"},
	{Key: "↑", Desc: "edit your last message (box empty)"}, {Key: "esc", Desc: "back to the messages, keeping it"},
	{Key: ui.K.Edit.Undo.Label() + " / " + ui.K.Edit.Redo.Label(), Desc: "undo / redo"},
	{Key: "home/end", Desc: "line start / end (^home/^end: top / bottom)"},
	{Key: "⇧ + move", Desc: "select (⇧←→↑↓, ⇧home/end, ^⇧home/end, ⌥⇧←→ words, ^g all)"},
	{Key: ui.K.Format.Bold.Label(), Desc: "bold"}, {Key: ui.K.Format.Italic.Label(), Desc: "italic"},
	{Key: ui.K.Format.Strike.Label(), Desc: "strikethrough"}, {Key: ui.K.Format.Code.Label(), Desc: "code"},
	{Key: ui.PrettyKey("alt+shift+c"), Desc: "code block"}, {Key: ui.K.Format.Quote.Label(), Desc: "quote"},
	{Key: ui.K.Format.Bullets.Label(), Desc: "bullets"}, {Key: ui.K.Format.Numbers.Label(), Desc: "numbered list"},
	{Key: ui.K.Format.Link.Label(), Desc: "link"},
}}
