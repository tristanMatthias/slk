package ui

import (
	tea "charm.land/bubbletea/v2"
)

// AskMsg asks the app to put a one-line field in front of everything.
// enter runs Do with what's typed; if that's an error it's shown and the
// field stays. esc cancels.
type AskMsg struct {
	Title, Label, Placeholder string
	Verb                      string // what enter does: "open"
	Do                        func(text string) (tea.Cmd, error)
	OnPaste                   bool // pasting is enough, if Do takes it
}

// Ask puts a one-line field in front of everything.
func Ask(a AskMsg) tea.Cmd { return Emit(a) }

// Asker is an AskMsg on screen.
type Asker struct {
	AskMsg
	in  Input
	err error
}

func NewAsker(a AskMsg) (*Asker, tea.Cmd) {
	in := TextInput()
	in.Prompt = ""
	in.Placeholder = a.Placeholder
	k := &Asker{AskMsg: a, in: in}
	return k, k.in.Focus()
}

// Update takes a key, a paste or the cursor's blink: done is whether the
// field closes.
func (a *Asker) Update(msg tea.Msg) (cmd tea.Cmd, done bool) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case K.Field.Cancel.Matches(k):
			return nil, true
		case K.Field.Accept.Matches(k):
			cmd, a.err = a.Do(a.in.Value())
			return cmd, a.err == nil
		}
		a.err = nil
	}
	a.in, cmd = a.in.Update(msg)
	if _, ok := msg.(tea.PasteMsg); ok && a.OnPaste {
		if do, err := a.Do(a.in.Value()); err == nil {
			return do, true
		}
	}
	return cmd, false
}

// View draws it for a screen w wide.
func (a *Asker) View(w int) string {
	m := Modal{Title: L(S(a.Title, Title)), Edge: Blue, Width: 76,
		Keys: []Hint{{K.Field.Accept.Label(), a.Verb}, {K.Field.Cancel.Label(), "cancel"}}}
	inner := m.Inner(w)
	a.in.SetWidth(max(1, inner-5))
	m.Body = []string{TextBox(a.in.View(), inner, true, a.Label)}
	if a.err != nil {
		m.Body = append(m.Body, L(S(a.err.Error(), FgS(Red))).Render(inner, nil))
	}
	return m.Render(w)
}
