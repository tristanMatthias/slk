package ui

import (
	"strconv"

	"fmt"
	"image/color"

	tea "charm.land/bubbletea/v2"

	"charm.land/lipgloss/v2"
)

// Tabs is a row of tabs, each with a count: the reviews's, a pull request's,
// the conversation's filters. Clicks come back as a ClickMsg with Kind
// Zone and Index the tab.
//
//	ui.Tabs{Zone: "tab", Active: m.tab, Items: []ui.Tab{{Title: "Mine", Count: 3}}}.Layers(1, 0)
type Tabs struct {
	Items  []Tab
	Active int
	Zone   string
	Accent color.Color // the active tab's colour; Blue if nil
}

type Tab struct {
	Title   string
	Count   int
	NoCount bool // no number after the title
}

func (t Tab) line(active bool) Line {
	title, count := Soft, Dim
	if active {
		title, count = FgS(Bg).Bold(true), FgS(BgRaised)
	}
	l := L(S(" "+t.Title+" ", title))
	if !t.NoCount {
		l = append(l, S(fmt.Sprintf("%d ", t.Count), count))
	}
	return l
}

// Layers places the tabs from x, y, a space apart.
func (t Tabs) Layers(x, y int) []*lipgloss.Layer {
	accent := t.Accent
	if accent == nil {
		accent = Blue
	}
	var out []*lipgloss.Layer
	for i, tab := range t.Items {
		l, bg := tab.line(i == t.Active), color.Color(BgRaised)
		if i == t.Active {
			bg = accent
		}
		out = append(out, lipgloss.NewLayer(l.Render(l.Width(), bg)).X(x).Y(y).Z(1).ID(Zone(t.Zone, i)))
		x += l.Width() + 1
	}
	return out
}

// Width is how far the tabs reach.
func (t Tabs) Width() int {
	w := 0
	for i, tab := range t.Items {
		w += tab.line(i == t.Active).Width() + 1
	}
	return w
}

// TabKeys is the keys every tabbed page shares: ⇥ and ⇤ cycle the tabs,
// 1-9 jump to one. n is how many tabs there are; at and set read and move
// the active one; names says what each number opens, for the docs.
func TabKeys[T any](n int, at func(T) int, set func(T, int), names string) Keymap[T] {
	step := func(d int) func(T) tea.Cmd {
		return func(t T) tea.Cmd { set(t, (at(t)+d+n)%n); return nil }
	}
	return Keymap[T]{
		{Key: K.Tabs.Next, Label: K.Tabs.Next.Label() + "/" + K.Tabs.Prev.Label(), Help: "switch tab", Icon: "🔀", Doc: "Moves to the next tab; `shift+tab` goes back one.", Do: step(1)},
		{Key: K.Tabs.Prev, Hidden: true, Do: step(-1)},
		{Key: K.Tabs.Jump, Label: "1-" + strconv.Itoa(n), Help: "jump to tab", Icon: "🔢", Doc: "Jumps straight to a tab by its number: " + names + ".", Hidden: true,
			DoKey: func(t T, msg tea.KeyPressMsg) tea.Cmd {
				if i := Digit(msg); i >= 0 && i < n {
					set(t, i)
				}
				return nil
			}},
	}
}
