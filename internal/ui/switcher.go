package ui

import (
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// SwitchMsg asks the app for a list to jump through in front of everything:
// typing narrows it (the letters in order, as in fuzzy finders), ctrl+n/p
// or the arrows move, enter picks (Do with the choice's index), esc cancels.
type SwitchMsg struct {
	Title       string
	Placeholder string
	Items       []Choice
	Do          func(i int) tea.Cmd
}

// Choice is one thing in a Switcher: how it's shown, the words it's found
// by, and how much it's wanted (higher comes first when they match as well).
type Choice struct {
	Line   Line
	Words  string
	Weight int
}

// Switch puts a list to jump through in front of everything.
func Switch(m SwitchMsg) tea.Cmd { return Emit(m) }

// Switcher is a SwitchMsg on screen.
type Switcher struct {
	SwitchMsg
	in    Input
	shown []int // indexes into Items, best first
	list  List
}

const switchH = 14

func NewSwitcher(m SwitchMsg) (*Switcher, tea.Cmd) {
	s := &Switcher{SwitchMsg: m, in: TextInput()}
	s.in.Prompt = "› "
	s.in.Placeholder = m.Placeholder
	s.filter()
	return s, s.in.Focus()
}

// Update takes a message: done is whether the switcher closes.
func (s *Switcher) Update(msg tea.Msg) (cmd tea.Cmd, done bool) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "esc", "ctrl+c":
			return nil, true
		case "enter":
			if len(s.shown) == 0 {
				return nil, true
			}
			return s.Do(s.shown[s.list.Cursor]), true
		case "down", "ctrl+n", "ctrl+j", "tab":
			s.list.Move(1)
			return nil, false
		case "up", "ctrl+p", "ctrl+k", "shift+tab":
			s.list.Move(-1)
			return nil, false
		}
	}
	before := s.in.Value()
	s.in, cmd = s.in.Update(msg)
	if s.in.Value() != before {
		s.filter()
	}
	return cmd, false
}

// filter shows the choices the query is in, the best matches first.
func (s *Switcher) filter() {
	q := strings.ToLower(strings.TrimSpace(s.in.Value()))
	type scored struct{ i, score int }
	var out []scored
	for i, c := range s.Items {
		if q == "" {
			out = append(out, scored{i, c.Weight})
			continue
		}
		if sc, ok := Fuzzy(q, strings.ToLower(c.Words)); ok {
			out = append(out, scored{i, sc*1000 + c.Weight})
		}
	}
	slices.SortStableFunc(out, func(a, b scored) int { return b.score - a.score })
	s.shown = s.shown[:0]
	for _, x := range out {
		s.shown = append(s.shown, x.i)
	}
	s.list.Layout(len(s.shown), nil)
	s.list.Resize(switchH)
	s.list.Set(0)
}

// Fuzzy is whether q's letters are all in s in order, and how well: a run
// of them together, or at the start of a word, counts for more.
func Fuzzy(q, s string) (int, bool) {
	if q == "" {
		return 0, true
	}
	if i := strings.Index(s, q); i >= 0 { // the whole of it: best of all
		score := 500 - i
		if i == 0 || !unicode.IsLetter(rune(s[i-1])) {
			score += 300
		}
		return score, true
	}
	score, j, run := 0, 0, 0
	qr := []rune(q)
	prev := ' '
	for _, r := range s {
		if j < len(qr) && r == qr[j] {
			j++
			run++
			score += run * 2
			if !unicode.IsLetter(prev) {
				score += 5
			}
		} else {
			run = 0
		}
		prev = r
	}
	return score, j == len(qr)
}

// View draws it for a screen w wide.
func (s *Switcher) View(w int) string {
	m := Modal{Title: L(S(s.Title, Title)), Right: L(S(Plural(len(s.shown), "match"), Dim)), Edge: Blue, Width: 72,
		Keys: []Hint{{"type", "to narrow"}, {"↑/↓", "move"}, {K.Nav.Enter.Label(), "go"}, {"esc", "cancel"}}}
	inner := m.Inner(w)
	s.in.SetWidth(inner - 6)
	body := []string{TextBox(s.in.View(), inner, true, ""), ""}
	rw := s.list.Inner(inner)
	if len(s.shown) == 0 {
		body = append(body, Empty("nothing matches", inner))
	} else {
		lines := s.list.View(inner, func(i int, sel bool) []string {
			bg, bar := Selected(sel)
			return []string{append(L(bar, Gap(1)), s.Items[s.shown[i]].Line...).Render(rw, bg)}
		})
		body = append(body, lines)
		for range switchH - min(switchH, len(s.shown)) { // the same height whatever matches
			body = append(body, "")
		}
	}
	m.Body = body
	return m.Render(w)
}
