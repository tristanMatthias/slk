package ui

import (
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Area is the multi-line text box every writing screen uses: bubbles'
// textarea, plus undo and redo (K.Edit), markdown keys (K.Format), and the
// selecting moves a text editor has (shift+home/end, to the top or bottom,
// ⌘a).
type Area struct {
	textarea.Model
	undo, redo []snapshot
	typing     bool // the last change was typing, which the next key joins…
	lastSpace  bool // …unless it starts a new word after a space
}

type snapshot struct {
	text     string
	row, col int
}

const maxUndo = 500

// TextArea is a multi-line field in the palette's colours.
func TextArea() Area {
	t := textarea.New()
	st := textarea.Styles{Cursor: textarea.CursorStyle{Color: Blue, Shape: tea.CursorBar, Blink: true}}
	for _, s := range []*textarea.StyleState{&st.Focused, &st.Blurred} {
		s.Text, s.Placeholder, s.LineNumber, s.CursorLineNumber, s.EndOfBuffer = Plain, Dim, Dim, Soft, Dim
		s.Prompt, s.Selection = Accent, lipgloss.NewStyle().Background(BgSelect)
	}
	t.SetStyles(st)
	return Area{Model: t}
}

// Update takes a message while it has focus.
func (a *Area) Update(msg tea.Msg) tea.Cmd {
	k, isKey := msg.(tea.KeyPressMsg)
	if isKey {
		s := k.String()
		switch {
		case K.Edit.Undo.Is(s):
			a.step(&a.undo, &a.redo)
			return nil
		case K.Edit.Redo.Is(s):
			a.step(&a.redo, &a.undo)
			return nil
		case a.navigate(s):
			return nil
		}
	}
	before := a.snap()
	if isKey && FormatKey(a, k) {
		a.changed(before, "")
		return nil
	}
	var cmd tea.Cmd
	a.Model, cmd = a.Model.Update(msg)
	if a.Value() != before.text {
		typed := ""
		if isKey {
			typed = k.Text
		}
		a.changed(before, typed)
	} else if a.Line() != before.row || a.Column() != before.col {
		a.typing = false // moved: what's typed next is a change of its own
	}
	return cmd
}

// ClearHistory forgets what can be undone: for text that's been sent, or
// put in from somewhere else.
func (a *Area) ClearHistory() { a.undo, a.redo, a.typing = nil, nil, false }

func (a *Area) snap() snapshot { return snapshot{a.Value(), a.Line(), a.Column()} }

// changed records a change from before, joining a run of typing into one
// step a word at a time.
func (a *Area) changed(before snapshot, typed string) {
	space := typed == " " || typed == "\t"
	join := typed != "" && a.typing && !(a.lastSpace && !space)
	if !join {
		a.undo = append(a.undo, before)
		if len(a.undo) > maxUndo {
			a.undo = a.undo[len(a.undo)-maxUndo:]
		}
	}
	a.redo = nil
	a.typing, a.lastSpace = typed != "", space
}

// step undoes (from undo to redo) or redoes (the other way).
func (a *Area) step(from, to *[]snapshot) {
	if len(*from) == 0 {
		return
	}
	*to = append(*to, a.snap())
	s := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	a.ClearSelection()
	a.SetValue(s.text)
	a.MoveCursor(s.row, s.col)
	a.typing = false
}

// MoveCursor puts the cursor at row, col of the text.
func (a *Area) MoveCursor(row, col int) {
	a.MoveToBegin()
	for i := 0; a.Line() < row && i < 10000; i++ {
		a.CursorDown()
	}
	a.SetCursorColumn(col)
}

// navigate does the moves bubbles' textarea lacks, reporting whether s
// was one.
func (a *Area) navigate(s string) bool {
	switch s {
	case "super+left":
		a.press(tea.KeyHome, 0)
	case "super+right":
		a.press(tea.KeyEnd, 0)
	case "super+up":
		a.press(tea.KeyHome, tea.ModCtrl)
	case "super+down":
		a.press(tea.KeyEnd, tea.ModCtrl)
	case "super+a":
		a.SelectAll()
	case "shift+home", "super+shift+left": // select to the start of the line
		a.selectWhile(tea.KeyLeft, func() bool { return a.Column() > 0 })
	case "shift+end", "super+shift+right":
		a.selectWhile(tea.KeyRight, func() bool { return a.Column() < a.lineLen() })
	case "ctrl+shift+home", "super+shift+up", "shift+pgup": // to the top
		a.selectWhile(tea.KeyUp, func() bool { return a.Line() > 0 })
		a.selectWhile(tea.KeyLeft, func() bool { return a.Column() > 0 })
	case "ctrl+shift+end", "super+shift+down", "shift+pgdown":
		a.selectWhile(tea.KeyDown, func() bool { return a.Line() < a.LineCount()-1 })
		a.selectWhile(tea.KeyRight, func() bool { return a.Column() < a.lineLen() })
	default:
		return false
	}
	a.typing = false
	return true
}

func (a *Area) press(code rune, mod tea.KeyMod) {
	a.Model, _ = a.Model.Update(tea.KeyPressMsg{Code: code, Mod: mod})
}

// selectWhile extends the selection a key at a time while more is true.
func (a *Area) selectWhile(code rune, more func() bool) {
	for i := 0; more() && i < 100000; i++ {
		row, col := a.Line(), a.Column()
		a.press(code, tea.ModShift)
		if a.Line() == row && a.Column() == col {
			return // stuck
		}
	}
}

func (a *Area) lineLen() int {
	lines := strings.Split(a.Value(), "\n")
	return len([]rune(lines[min(a.Line(), len(lines)-1)]))
}
