package ui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// MarkdownView is a text you can act on: its sections fold, and its tasks
// tick if Tick is set. It remembers what's open and what's selected; draw
// it wherever you like with Lines.
//
//	v := &ui.MarkdownView{Markdown: ui.Markdown{Repo: url}, Text: body, Tick: save}
//	lines := v.Lines(w)
type MarkdownView struct {
	Markdown
	Text string
	// Tick sets a task, and is nil if they can't be. SetTask makes the
	// change to a text.
	Tick func(p MarkdownPart, on bool) tea.Cmd

	parts []MarkdownPart
	drawn string // the Text the parts are of
}

// Lines is the text at width w.
func (v *MarkdownView) Lines(w int) []string {
	if v.Folds == nil {
		v.Folds = Folds{}
	}
	if v.Text != v.drawn {
		if v.drawn != "" {
			v.follow()
		}
		v.drawn = v.Text
	}
	t := v.Render(v.Text, w)
	v.parts = t.Parts
	if v.Tick == nil {
		v.parts = slices.DeleteFunc(slices.Clone(t.Parts), func(p MarkdownPart) bool { return p.Task })
	}
	return t.Lines
}

// follow keeps what's selected and folded on the same lines when others have
// been added or taken away around them. Acting on whatever is on that line now
// could tick someone else's task.
func (v *MarkdownView) follow() {
	was, now := strings.Split(v.drawn, "\n"), strings.Split(v.Text, "\n")
	if len(was) == len(now) {
		return // at most a line changed, like a task ticked
	}
	top := 0
	for top < min(len(was), len(now)) && was[top] == now[top] {
		top++
	}
	end := 0
	for end < min(len(was), len(now))-top && was[len(was)-1-end] == now[len(now)-1-end] {
		end++
	}
	line := func(src int) int { // where line src (from 1) has gone; 0 if it's among what changed
		switch {
		case src <= top:
			return src
		case src > len(was)-end:
			return src + len(now) - len(was)
		}
		return 0
	}
	folds := Folds{}
	for _, p := range v.parts {
		if on, ok := v.Folds[p.Key()]; ok && !p.Task {
			folds[foldID(line(p.Src))] = on
		}
	}
	v.Focus, v.Folds = line(v.Focus), folds
}

// Parts is what can be acted on, as last drawn.
func (v *MarkdownView) Parts() []MarkdownPart { return v.parts }

// Act ticks a task, or opens or closes a section.
func (v *MarkdownView) Act(p MarkdownPart) tea.Cmd {
	if p.Task {
		return v.Tick(p, !p.On)
	}
	v.Folds.Toggle(p.Key())
	return nil
}

// MarkdownPager is a Pager that has texts in it: one you scroll through,
// stepping between the things in it to act on.
//
//	m.reader.SetTexts(lines, texts)
type MarkdownPager struct {
	Pager
	texts []PlacedText
}

// PlacedText is a text in a pager, from line At.
type PlacedText struct {
	At   int
	View *MarkdownView
}

// SetTexts replaces the lines, and says which texts are where in them.
func (p *MarkdownPager) SetTexts(lines []string, texts []PlacedText) {
	p.texts = texts
	p.SetLines(lines)
}

type placedPart struct {
	MarkdownPart
	view *MarkdownView
	at   int // its line in the pager
}

func (p *MarkdownPager) parts() []placedPart {
	var out []placedPart
	for _, t := range p.texts {
		for _, part := range t.View.parts {
			out = append(out, placedPart{part, t.View, t.At + part.Line})
		}
	}
	return out
}

func (p *MarkdownPager) focused() int {
	return slices.IndexFunc(p.parts(), func(q placedPart) bool { return q.view.Focus == q.Src })
}

// HasParts is whether there's anything to act on, Focused whether
// something is selected.
func (p *MarkdownPager) HasParts() bool { return len(p.parts()) > 0 }
func (p *MarkdownPager) Focused() bool  { return p.focused() >= 0 }

// Blur selects nothing.
func (p *MarkdownPager) Blur() {
	for _, t := range p.texts {
		t.View.Focus = 0
	}
}

// Step selects the next part (d = 1) or the one before (d = -1), from the
// one selected or else from what's on screen, scrolling to it.
func (p *MarkdownPager) Step(d int) {
	parts := p.parts()
	if len(parts) == 0 {
		return
	}
	i := p.focused()
	switch {
	case i >= 0:
		i = (i + d + len(parts)) % len(parts)
	case d > 0:
		i = max(0, slices.IndexFunc(parts, func(q placedPart) bool { return q.at >= p.off }))
	default:
		i = len(parts) - 1
		for i > 0 && parts[i].at >= p.off+p.body() {
			i--
		}
	}
	p.Blur()
	parts[i].view.Focus = parts[i].Src
	if at := parts[i].at; at < p.off || at >= p.off+p.body() {
		p.Reveal(at)
	}
}

// Act acts on the part that's selected.
func (p *MarkdownPager) Act() tea.Cmd {
	if i := p.focused(); i >= 0 {
		q := p.parts()[i]
		return q.view.Act(q.MarkdownPart)
	}
	return nil
}

// Click acts on the part at line y of the window, if there's one there.
func (p *MarkdownPager) Click(y int) tea.Cmd {
	for _, q := range p.parts() {
		if y < p.body() && q.at == p.off+y {
			p.Blur()
			q.view.Focus = q.Src
			return p.Act()
		}
	}
	return nil
}

// MarkdownKeys is a MarkdownPager's keys, over those of any Pager: ] and [
// step through tasks and sections, space ticks or folds. changed is called
// after each, to draw the texts again.
func MarkdownKeys[T any](pager func(T) *MarkdownPager, changed func(T)) Keymap[T] {
	do := func(f func(*MarkdownPager) tea.Cmd) func(T) tea.Cmd {
		return func(t T) tea.Cmd {
			cmd := f(pager(t))
			changed(t)
			return cmd
		}
	}
	has := func(t T) bool { return pager(t).HasParts() }
	focused := func(t T) bool { return pager(t).Focused() }
	return Keymap[T]{
		{Key: K.List.Fold, Help: "tick · fold", Icon: "☑️", When: focused, ShotSetup: []string{K.Nav.NextGroup[0]}, Do: do((*MarkdownPager).Act), Featured: "Tick a task right in the description: it's saved to GitHub.",
			Doc: "Ticks the selected task, or unticks it, and saves it to GitHub straight away: only that box changes, whatever else has been edited since. On a folded section, opens or closes it. Clicking one does the same."},
		{Key: K.Nav.NextGroup, Label: "]/[", Help: "task · section", Icon: "🎯", When: has, Do: do(func(p *MarkdownPager) tea.Cmd { p.Step(1); return nil }),
			Doc: "Selects the next task or folded section in the text; `[` the one before. `space` then ticks, opens or closes it, and `esc` lets go."},
		{Key: K.Nav.PrevGroup, Hidden: true, When: has, Do: do(func(p *MarkdownPager) tea.Cmd { p.Step(-1); return nil })},
		{Key: K.Nav.Cancel, When: focused, Do: do(func(p *MarkdownPager) tea.Cmd { p.Blur(); return nil })},
	}
}
