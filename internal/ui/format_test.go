package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// at is text with | for the cursor, or [ ] around a selection.
func run(t *testing.T, at string, f format) string {
	t.Helper()
	var a, b int
	if i := strings.Index(at, "|"); i >= 0 {
		a = len([]rune(at[:i]))
		b = a
		at = at[:i] + at[i+1:]
	} else {
		i, j := strings.Index(at, "["), strings.Index(at, "]")
		a, b = len([]rune(at[:i])), len([]rune(at[:j]))-1
		at = at[:i] + at[i+1:j] + at[j+1:]
	}
	out, cur := applyFormat([]rune(at), a, b, f)
	return string(out[:cur]) + "|" + string(out[cur:])
}

func TestFormat(t *testing.T) {
	for _, c := range []struct {
		in   string
		f    format
		want string
	}{
		{"say [hi] there", fBold, "say **hi**| there"},
		{"say [**hi**] there", fBold, "say hi| there"},
		{"say **[hi]** there", fBold, "say hi| there"},
		{"say h|i there", fBold, "say **hi**| there"},
		{"say |", fBold, "say **|**"},
		{"say **hi|**", fBold, "say **hi**|"},
		{"say h|i", fItalic, "say _hi_|"},
		{"[gone]", fStrike, "~~gone~~|"},
		{"run |", fCode, "run `|`"},
		{"a\n[b\nc]", fQuote, "a\n> b\n> c|"},
		{"> b|", fQuote, "b|"},
		{"one|\ntwo", fBullets, "- one|\ntwo"},
		{"[one\ntwo]", fNumbers, "1. one\n2. two|"},
		{"- [one\n- two]", fNumbers, "1. one\n2. two|"},
		{"|", fCodeBlock, "```\n|\n```"},
		{"[x := 1]", fCodeBlock, "```\nx := 1\n```|"},
		{"see [docs]", fLink, "see [docs](|)"},
		{"see https://x.dev/|a", fLink, "see [|](https://x.dev/a)"},
	} {
		if got := run(t, c.in, c.f); got != c.want {
			t.Errorf("%q (%d): got %q, want %q", c.in, c.f, got, c.want)
		}
	}
}

func TestFormatKeyMovesCursor(t *testing.T) {
	ta := TextArea()
	ta.SetWidth(40)
	ta.Focus()
	ta.SetValue("first line\nsecond")
	ta.Update(uiKey("ctrl+b"))
	if ta.Value() != "first line\n**second**" || ta.Line() != 1 || ta.Column() != 10 {
		t.Fatalf("got %q at %d:%d", ta.Value(), ta.Line(), ta.Column())
	}
}

func uiKey(s string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: rune(s[len(s)-1]), Mod: tea.ModCtrl}
}

func typeIn(a *Area, s string) {
	for _, r := range s {
		a.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestUndoRedo(t *testing.T) {
	a := TextArea()
	a.SetWidth(40)
	a.Focus()
	typeIn(&a, "hello big world")
	a.Update(uiKey("ctrl+b")) // **world**
	undo := func() { a.Update(uiKey("ctrl+z")) }
	redo := func() { a.Update(uiKey("ctrl+y")) }
	for _, want := range []string{"hello big world", "hello big ", "hello ", ""} {
		undo()
		if a.Value() != want {
			t.Fatalf("undo: got %q, want %q", a.Value(), want)
		}
	}
	undo() // nothing more
	redo()
	redo()
	if a.Value() != "hello big " || a.Column() != 10 {
		t.Fatalf("redo: got %q at %d", a.Value(), a.Column())
	}
	typeIn(&a, "x") // a new change drops what could be redone
	redo()
	if a.Value() != "hello big x" {
		t.Fatalf("redo after a change: got %q", a.Value())
	}
}

func TestSelectToLineEnds(t *testing.T) {
	a := TextArea()
	a.SetWidth(40)
	a.Focus()
	a.SetValue("one two\nthree four")
	a.MoveCursor(1, 6)
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnd, Mod: tea.ModShift})
	if got := a.SelectedText(); got != "four" {
		t.Fatalf("shift+end selected %q", got)
	}
	a.MoveCursor(1, 6)
	a.Update(tea.KeyPressMsg{Code: tea.KeyHome, Mod: tea.ModShift})
	if got := a.SelectedText(); got != "three " {
		t.Fatalf("shift+home selected %q", got)
	}
	a.MoveCursor(1, 6)
	a.Update(tea.KeyPressMsg{Code: tea.KeyHome, Mod: tea.ModShift | tea.ModCtrl})
	if got := a.SelectedText(); got != "one two\nthree " {
		t.Fatalf("ctrl+shift+home selected %q", got)
	}
	a.Update(uiKey("ctrl+b"))
	if a.Value() != "**one two\nthree** four" {
		t.Fatalf("bold over the selection: %q", a.Value())
	}
}

func TestKeyModifierOrder(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{
		{Code: 'z', Mod: tea.ModSuper | tea.ModShift},
		{Code: 'z', Mod: tea.ModCtrl | tea.ModShift},
	} {
		if !K.Edit.Redo.Matches(k) {
			t.Errorf("%s should redo", k)
		}
	}
	if !K.Format.Strike.Matches(tea.KeyPressMsg{Code: 'x', Mod: tea.ModSuper | tea.ModShift}) {
		t.Error("⌘⇧x should strike")
	}
}
