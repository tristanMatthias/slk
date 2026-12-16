package ui

import (
	"cmp"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// EditRequest is changing text that's already on GitHub.
type EditRequest struct {
	Title      string
	Label      string // what it is: "comment" if empty
	Text       string // as it is now
	AllowEmpty bool   // it may be cleared
	OneLine    bool   // it's a title: new lines become spaces
	Save       func(text string) error
	Saved      func(text string) tea.Msg // once it has
}

// Edit opens the composer on existing text and saves what it becomes. Text
// left as it was isn't sent, and if saving fails the composer comes back
// with what you wrote, so it's never lost.
func Edit(r EditRequest) tea.Cmd { return r.open(r.Text) }

func (r EditRequest) open(text string) tea.Cmd {
	return Compose(ComposeRequest{
		Title: r.Title, Label: r.Label, Initial: text,
		Actions: []ComposeAction{{Key: K.Write.Send, Label: "save", AllowEmpty: r.AllowEmpty, Do: r.save}},
	})
}

func (r EditRequest) save(text string) tea.Cmd {
	if r.OneLine {
		text = strings.Join(strings.Fields(text), " ")
	}
	if text == strings.TrimSpace(plainLines(r.Text)) {
		return Toast("nothing changed")
	}
	return func() tea.Msg {
		if err := r.Save(text); err != nil {
			return tea.BatchMsg{Emit(ToastMsg{Text: "not saved: " + err.Error(), Err: true}), r.open(text)}
		}
		return r.Saved(text)
	}
}

// Whose names a comment in a title: "your comment", "@sam's comment".
func Whose(yours bool, author, what string) string {
	if yours {
		return "your " + what
	}
	return "@" + cmp.Or(author, "ghost") + "'s " + what
}

// plainLines is text with plain line endings. GitHub's editor saves
// Windows ones, each of which a text box takes for two lines.
func plainLines(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// tabs remembers the lines of a text that have tabs, which a text box
// turns into spaces, to put them back on the lines you didn't touch.
type tabs map[string]string

const tabSpaces = "    " // what the text box makes of a tab

func tabsOf(text string) tabs {
	t := tabs{}
	for l := range strings.SplitSeq(text, "\n") {
		if strings.Contains(l, "\t") {
			t[strings.ReplaceAll(l, "\t", tabSpaces)] = l
		}
	}
	return t
}

func (t tabs) restore(text string) string {
	if len(t) == 0 {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if was, ok := t[l]; ok {
			lines[i] = was
		}
	}
	return strings.Join(lines, "\n")
}
