package ui

import (
	tea "charm.land/bubbletea/v2"
)

// ConfirmMsg asks the app to put a yes/no question in front of everything:
// y or enter runs Do, n or esc cancels.
type ConfirmMsg struct {
	Title, Body string
	Do          tea.Cmd
}

func Confirm(title, body string, do tea.Cmd) tea.Cmd { return Emit(ConfirmMsg{title, body, do}) }

// ConfirmView draws the question.
func ConfirmView(c ConfirmMsg, w int) string {
	m := Modal{Title: L(S(c.Title, Title)), Edge: Yellow, Keys: []Hint{{K.Dialog.Yes.Label(), "yes"}, {K.Dialog.No.Label(), "no"}}}
	for _, l := range Clamp(c.Body, m.Inner(w), 6) {
		m.Body = append(m.Body, L(S(l, Soft)).Render(m.Inner(w), nil))
	}
	return m.Render(w)
}
