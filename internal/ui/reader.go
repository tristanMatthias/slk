package ui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Reader is a markdown text in a modal: one you scroll, search, tick tasks
// in and close. Make it at once, with its title, and Show the text when
// it's loaded.
//
//	r := ui.NewReader(title, byline, ui.Markdown{Repo: url})
//	r.SetSize(w, h) // the screen's
//	cmd, done := r.Update(key)
//	ui.Center(r.View(), w, h, 12, "reader")
type Reader struct {
	Title Line
	By    Line // under the title

	pager MarkdownPager
	text  *MarkdownView
	ready bool
	err   error
	drawn [3]int // what the lines were laid out for
	turn  int    // goes up when they need laying out again
	w, h  int    // the screen's
}

// readerTop is the lines of the modal above the text: its border and
// padding, the title and the line under it, each with a gap after.
const readerTop = 6

func NewReader(title, by Line, md Markdown) *Reader {
	return &Reader{Title: title, By: by, pager: MarkdownPager{Pager: NewPager()}, text: &MarkdownView{Markdown: md}}
}

// Show puts a text in it; tick sets a task, nil if they can't be.
func (r *Reader) Show(text string, tick func(p MarkdownPart, on bool) tea.Cmd) {
	r.text.Text, r.text.Tick, r.ready, r.err = text, tick, true, nil
	r.turn++
}

// Fail says why there's no text.
func (r *Reader) Fail(err error) { r.err = err }

// Text is what it shows.
func (r *Reader) Text() string { return r.text.Text }

// SetText changes what it shows.
func (r *Reader) SetText(text string) { r.text.Text = text; r.turn++ }

var readerKeys = slices.Concat(
	MarkdownKeys(func(r *Reader) *MarkdownPager { return &r.pager }, func(r *Reader) { r.turn++ }),
	PagerKeys(func(r *Reader) *Pager { return &r.pager.Pager }))

// Update takes a key: done is whether the reader closes.
func (r *Reader) Update(msg tea.KeyPressMsg) (cmd tea.Cmd, done bool) {
	if r.pager.Typing() {
		return r.pager.Update(msg), false
	}
	r.layout()
	if cmd, ok := readerKeys.Handle(r, msg); ok {
		return cmd, false
	}
	return nil, K.App.Back.Matches(msg)
}

// SetSize is the screen's it's in front of.
func (r *Reader) SetSize(w, h int) { r.w, r.h = w, h }

func (r *Reader) modal() Modal { return Modal{Title: r.Title, Edge: Blue, Width: 100} }

// layout draws the text's lines again if anything has changed them.
func (r *Reader) layout() {
	if !r.ready {
		return
	}
	inner := r.modal().Inner(r.w)
	if key := [3]int{inner, r.turn, int(ThemeVersion.Load())}; key != r.drawn {
		r.drawn = key
		r.pager.SetTexts(r.text.Lines(inner-4), []PlacedText{{View: r.text}}) // less the pager's gutter and scrollbar
	}
	lines := len(r.pager.Lines())
	if r.pager.search.Shown() {
		lines = max(lines, 10) + r.pager.search.Height()
	}
	r.pager.Resize(max(3, min(r.h-readerTop-6, lines)))
}

// Wheel scrolls it; Click ticks or opens what's at line y of the modal.
func (r *Reader) Wheel(d int) { r.pager.ScrollBy(d) }
func (r *Reader) Click(y int) tea.Cmd {
	cmd := r.pager.Click(y - readerTop)
	r.turn++
	return cmd
}

// View draws it, as tall as its text if that fits.
func (r *Reader) View() string {
	r.layout()
	m := r.modal()
	inner := m.Inner(r.w)
	m.Body = []string{r.By.Render(inner, nil), ""}
	switch {
	case r.err != nil:
		m.Body = append(m.Body, Failed(r.err, inner))
	case !r.ready:
		m.Body = append(m.Body, SkelLines(inner, 5, 1)...)
	case strings.TrimSpace(r.text.Text) == "":
		m.Body = append(m.Body, Empty("no description", inner))
	default:
		m.Body = append(m.Body, strings.Split(r.pager.View(inner), "\n")...)
	}
	m.Keys = []Hint{{K.App.Back.Label(), "close"}}
	if r.ready && r.err == nil {
		m.Keys = append([]Hint{{"j/k", "scroll"}, {K.List.Search.Label(), "find"}}, m.Keys...)
		if r.pager.HasParts() {
			m.Keys = append([]Hint{{"]/[", "task · section"}, {K.List.Fold.Label(), "tick · fold"}}, m.Keys...)
		}
	}
	return m.Render(r.w)
}
