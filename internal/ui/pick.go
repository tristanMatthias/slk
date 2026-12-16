package ui

import (
	tea "charm.land/bubbletea/v2"
)

// PickMsg asks the app to put a list in front of everything to choose
// from: j/k move, enter picks (Do with its index), esc cancels.
type PickMsg struct {
	Title string
	Head  func() []Line // drawn above the choices each time, if set: a person's card
	Items []Line        // one per choice
	At    int           // where the cursor starts
	Do    func(i int) tea.Cmd
	Peek  func(i int) // if set, told of each choice the cursor lands on, and -1 on cancel
	// Numbered shows 1-9 by the first choices, and the digit picks one.
	Numbered bool
	// Copy, if set, is y on a choice: it copies, and the list closes.
	Copy func(i int) tea.Cmd
}

// Pick puts a list of choices in front of everything.
func Pick(title string, items []Line, at int, do func(int) tea.Cmd) tea.Cmd {
	return Emit(PickMsg{Title: title, Items: items, At: at, Do: do})
}

// Picker is a PickMsg on screen.
type Picker struct {
	PickMsg
	list List
}

// pickH is the most choices shown at once: they fit in 24 lines.
const pickH = 16

func NewPicker(p PickMsg) *Picker {
	k := &Picker{PickMsg: p}
	k.list.Layout(len(p.Items), nil)
	k.list.Resize(min(pickH, len(p.Items)))
	k.list.Set(p.At)
	return k
}

// Update takes a key: done is whether the picker closes.
func (p *Picker) Update(msg tea.KeyPressMsg) (cmd tea.Cmd, done bool) {
	was := p.list.Cursor
	defer func() {
		switch {
		case p.Peek == nil:
		case done && cmd == nil && !K.Nav.Enter.Matches(msg):
			p.Peek(-1)
		case !done && p.list.Cursor != was:
			p.Peek(p.list.Cursor)
		}
	}()
	switch {
	case K.Nav.Down.Matches(msg):
		p.list.Set(p.list.Cursor + 1)
	case K.Nav.Up.Matches(msg):
		p.list.Set(p.list.Cursor - 1)
	case K.Nav.Top.Matches(msg):
		p.list.Set(0)
	case K.Nav.Bottom.Matches(msg):
		p.list.Set(len(p.Items) - 1)
	case K.Nav.Enter.Matches(msg):
		return p.Do(p.list.Cursor), true
	case p.Copy != nil && K.App.CopyLink.Matches(msg):
		return p.Copy(p.list.Cursor), true
	case p.Numbered && len(msg.Text) == 1 && msg.Text[0] >= '1' && msg.Text[0] <= '9':
		if i := int(msg.Text[0] - '1'); i < len(p.Items) {
			return p.Do(i), true
		}
	case K.Dialog.No.Matches(msg), K.App.Quit.Matches(msg):
		return nil, true
	}
	return nil, false
}

// View draws it for a screen w wide.
func (p *Picker) View(w int) string {
	keys := []Hint{{"j/k", "move"}, {K.Nav.Enter.Label(), "pick"}}
	if p.Numbered {
		keys = append(keys, Hint{"1-9", "pick that one"})
	}
	if p.Copy != nil {
		keys = append(keys, Hint{K.App.CopyLink.Label(), "copy"})
	}
	m := Modal{Title: L(S(p.Title, Title)), Edge: Blue, Width: 72, Keys: append(keys, Hint{"esc", "cancel"})}
	inner := m.Inner(w)
	rw := p.list.Inner(inner)
	if p.Head != nil {
		for _, l := range p.Head() {
			m.Body = append(m.Body, append(L(Gap(2)), l...).Render(inner, nil))
		}
		m.Body = append(m.Body, "")
	}
	m.Body = append(m.Body, p.list.View(inner, func(i int, sel bool) []string {
		bg, bar := Selected(sel)
		l := L(bar, Gap(1))
		if p.Numbered {
			n := "  "
			if i < 9 {
				n = string(rune('1'+i)) + " "
			}
			l = append(l, S(n, FgS(Blue).Bold(true)))
		}
		return []string{append(l, p.Items[i]...).Render(rw, bg)}
	}))
	return m.Render(w)
}
