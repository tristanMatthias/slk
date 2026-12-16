package ui

import (
	"unicode/utf8"

	"strings"

	"github.com/charmbracelet/x/ansi"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// Search is a field that narrows a list as you type: / opens it, enter
// keeps what's typed, esc clears it. Pages bind "/" to Open, send keys to
// Update while it's Typing, and filter with Match.
//
//	if m.search.Typing() { if cmd, changed := m.search.Update(msg); changed { m.apply() } }
type Search struct {
	in    textinput.Model
	label string
}

func NewSearch(label, placeholder string) Search {
	in := TextInput()
	in.Prompt = ""
	in.Placeholder = placeholder
	return Search{in: in, label: label}
}

func (s *Search) Open() tea.Cmd     { s.in.CursorEnd(); return s.in.Focus() }
func (s *Search) Typing() bool      { return s.in.Focused() }
func (s *Search) Query() string     { return s.in.Value() }
func (s *Search) Shown() bool       { return s.Typing() || s.Query() != "" }
func (s *Search) Clear()            { s.in.SetValue(""); s.in.Blur() }
func (s *Search) SetWidth(w int)    { s.in.SetWidth(max(1, w-4)) }
func (s *Search) Set(q string)      { s.in.SetValue(q) }
func (s *Search) Height() int       { return 1 + TextBoxH }
func (s *Search) View(w int) string { return TextBox(s.in.View(), w, s.Typing(), s.label) }

// Update takes a key while typing; changed is whether the query did.
func (s *Search) Update(msg tea.Msg) (cmd tea.Cmd, changed bool) {
	before := s.Query()
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case K.Field.Cancel.Matches(k):
			s.Clear()
			return nil, before != ""
		case K.Field.Leave.Matches(k):
			s.in.Blur()
			return nil, false
		}
	}
	s.in, cmd = s.in.Update(msg)
	return cmd, s.Query() != before
}

// Match is whether any of the fields contains the query, ignoring case.
func (s *Search) Match(fields ...string) bool {
	q := strings.ToLower(s.Query())
	return q == "" || strings.Contains(strings.ToLower(strings.Join(fields, "\x00")), q)
}

// Paint marks the query in an already-styled line, in reverse video as
// the diff does, ignoring case. Every screen with a search paints its
// rows with it, so a match looks the same everywhere.
func (s *Search) Paint(line string) string { return PaintMatches(line, s.Query()) }

// PaintMatches marks every case-insensitive q in a styled line.
func PaintMatches(line, q string) string {
	q = strings.ToLower(q)
	if q == "" {
		return line
	}
	plain := []rune(strings.ToLower(ansi.Strip(line)))
	qr := []rune(q)
	in := make([]bool, len(plain))
	any := false
	for i := 0; i+len(qr) <= len(plain); i++ {
		if string(plain[i:i+len(qr)]) == q {
			for k := i; k < i+len(qr); k++ {
				in[k] = true
			}
			any = true
		}
	}
	if !any {
		return line
	}
	var b strings.Builder
	at, on := 0, false
	for i := 0; i < len(line); {
		if line[i] == 0x1b { // a style: copy it, then turn reverse back on
			j := i + 1
			if j < len(line) && line[j] == '[' {
				for j++; j < len(line) && (line[j] < 0x40 || line[j] > 0x7e); j++ {
				}
				j++
			} else if j < len(line) && line[j] == ']' { // a link: up to its terminator
				for j < len(line) && line[j] != 0x07 && !(line[j] == 0x1b && j+1 < len(line) && line[j+1] == '\\') {
					j++
				}
				if j < len(line) && line[j] == 0x1b {
					j++
				}
				j++
			}
			j = min(j, len(line))
			b.WriteString(line[i:j])
			if on {
				b.WriteString("\x1b[7m")
			}
			i = j
			continue
		}
		r, n := utf8.DecodeRuneInString(line[i:])
		want := at < len(in) && in[at]
		if want != on {
			b.WriteString(map[bool]string{true: "\x1b[7m", false: "\x1b[27m"}[want])
			on = want
		}
		b.WriteRune(r)
		i += n
		at++
	}
	if on {
		b.WriteString("\x1b[27m")
	}
	return b.String()
}
