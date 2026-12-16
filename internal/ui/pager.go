package ui

import (
	"fmt"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Pager shows long text, already rendered as lines, a window at a time:
// a comment in the reader, a CI log. "/" searches it; n and N step through
// the matches, each marked with a ▌ in the gutter.
//
//	m.pager.SetLines(lines)
//	m.pager.Resize(h)
//	root.AddLayers(lipgloss.NewLayer(m.pager.View(w)))
//
// Keys come from PagerKeys; while Typing, send keys to Update.
type Pager struct {
	lines   []string
	plain   []string // lines without styling, to search
	off, h  int
	search  Search
	matches []int               // lines that match the search
	at      int                 // the match last jumped to
	marks   map[int]color.Color // lines marked in the gutter: a log's errors
	cursor  bool                // a cursor line moves instead of the window
	cur     int
	focused bool // the cursor is drawn
}

// WithCursor gives the pager a cursor line: j/k move it and the window
// follows, so a line can be picked (a log line to link to). It's drawn
// while Focused.
func (p *Pager) WithCursor() { p.cursor = true }

// Focus says whether the pager has the keys: its cursor is drawn then.
func (p *Pager) Focus(on bool) { p.focused = on }

// Cursor is the cursor's line.
func (p *Pager) Cursor() int { return p.cur }

// SetCursor puts the cursor on line i, scrolling it into view with a few
// lines around it.
func (p *Pager) SetCursor(i int) {
	p.cur = max(0, min(i, len(p.lines)-1))
	margin := min(3, p.body()/4)
	if p.cur < p.off+margin {
		p.ScrollTo(p.cur - margin)
	}
	if p.cur >= p.off+p.body()-margin {
		p.ScrollTo(p.cur - p.body() + margin + 1)
	}
}

// move moves the cursor d lines, or scrolls without one.
func (p *Pager) move(d int) {
	if p.cursor {
		p.SetCursor(p.cur + d)
	} else {
		p.ScrollBy(d)
	}
}

func NewPager() Pager { return Pager{search: NewSearch("find", "search this…")} }

// SetLines replaces the text, keeping the scroll and the search.
func (p *Pager) SetLines(lines []string) {
	p.lines, p.plain = lines, make([]string, len(lines))
	for i, l := range lines {
		p.plain[i] = strings.ToLower(ansi.Strip(l))
	}
	p.find(false)
	p.ScrollBy(0)
}

// SetMarks marks lines in the gutter in c (a log's errors), replacing
// any marks before; search matches are drawn over them.
func (p *Pager) SetMarks(lines []int, c color.Color) {
	p.marks = map[int]color.Color{}
	for _, i := range lines {
		p.marks[i] = c
	}
}

// Resize sets the window's height, the search box included.
func (p *Pager) Resize(h int) { p.h = max(1, h); p.ScrollBy(0) }

func (p *Pager) Lines() []string { return p.lines }
func (p *Pager) Offset() int     { return p.off }

// body is the lines shown, after any search box.
func (p *Pager) body() int {
	if p.search.Shown() {
		return max(1, p.h-p.search.Height())
	}
	return p.h
}

func (p *Pager) ScrollBy(d int) { p.ScrollTo(p.off + d) }
func (p *Pager) ScrollTo(line int) {
	p.off = max(0, min(line, len(p.lines)-p.body()))
}
func (p *Pager) Half() int { return max(1, p.body()/2) }

func (p *Pager) Top() {
	p.off = 0
	if p.cursor {
		p.cur = 0
	}
}

func (p *Pager) Bottom() {
	p.ScrollTo(len(p.lines))
	if p.cursor {
		p.SetCursor(len(p.lines) - 1)
	}
}

// Percent is how far through the text the window's bottom is.
func (p *Pager) Percent() int {
	if len(p.lines) == 0 {
		return 100
	}
	return 100 * min(p.off+p.body(), len(p.lines)) / len(p.lines)
}

// Status says where you are: "↓ 42%", and "match 2/5" while searching.
func (p *Pager) Status() Line {
	var l Line
	if len(p.lines) > p.body() {
		l = append(l, S(fmt.Sprintf("↓ %d%%", p.Percent()), Dim))
	}
	if q := p.search.Query(); q != "" {
		if len(l) > 0 {
			l = append(l, S(" · ", Dim))
		}
		if len(p.matches) == 0 {
			l = append(l, S("no match for "+q, FgS(Red)))
		} else {
			l = append(l, S(fmt.Sprintf("match %d/%d", p.at+1, len(p.matches)), FgS(Yellow)))
		}
	}
	return l
}

// Searching is whether a search is open or kept.
func (p *Pager) Searching() bool { return p.search.Query() != "" }
func (p *Pager) Typing() bool    { return p.search.Typing() }
func (p *Pager) Find() tea.Cmd   { cmd := p.search.Open(); p.ScrollBy(0); return cmd }

// ClearSearch drops the search and its marks.
func (p *Pager) ClearSearch() { p.search.Clear(); p.matches = nil; p.ScrollBy(0) }

// Update takes a key while typing the search, jumping to the first match
// as it changes.
func (p *Pager) Update(msg tea.Msg) tea.Cmd {
	cmd, changed := p.search.Update(msg)
	if changed {
		p.find(true)
	}
	p.ScrollBy(0)
	return cmd
}

// find collects the matching lines; jump goes to the first one in view
// or after it.
func (p *Pager) find(jump bool) {
	p.matches, p.at = p.matches[:0], 0
	q := strings.ToLower(p.search.Query())
	if q == "" {
		return
	}
	for i, l := range p.plain {
		if strings.Contains(l, q) {
			p.matches = append(p.matches, i)
		}
	}
	if jump {
		for i, m := range p.matches {
			if m >= p.off {
				p.at = i
				break
			}
		}
		p.show()
	}
}

// Next goes to the next match (d = 1) or the previous one (d = -1),
// wrapping around.
func (p *Pager) Next(d int) {
	if len(p.matches) == 0 {
		return
	}
	p.at = (p.at + d + len(p.matches)) % len(p.matches)
	p.show()
}

// Reveal scrolls line i into view, a third of the way down.
func (p *Pager) Reveal(i int) {
	p.ScrollTo(i - p.body()/3)
	if p.cursor {
		p.cur = max(0, min(i, len(p.lines)-1))
	}
}

// show scrolls the current match into view, a third of the way down.
func (p *Pager) show() {
	if len(p.matches) == 0 {
		return
	}
	if m := p.matches[p.at]; m < p.off || m >= p.off+p.body() {
		p.ScrollTo(m - p.body()/3)
	}
	if p.cursor {
		p.SetCursor(p.matches[p.at])
	}
}

// View is the window: a two-column gutter marking matches, the lines, and the
// search box under them while it's open.
func (p *Pager) View(w int) string {
	hit := map[int]Seg{}
	for i, c := range p.marks {
		hit[i] = Mark(c)
	}
	for i, m := range p.matches {
		hit[m] = Mark(Muted)
		if i == p.at {
			hit[m] = Mark(Yellow)
		}
	}
	end := min(len(p.lines), p.off+p.body())
	out := make([]string, 0, p.h)
	for i := p.off; i < end; i++ {
		g, ok := hit[i]
		if !ok {
			g = Gap(1)
		}
		line := p.search.Paint(p.lines[i])
		if p.cursor && p.focused && i == p.cur {
			out = append(out, L(Mark(Blue)).Render(2, BgSelect)+Highlight(line, BgSelect))
			continue
		}
		out = append(out, L(g).Render(2, nil)+line)
	}
	body := Scrolled(FitLines(out, w, p.body()), w, p.body(), len(p.lines), p.off)
	if p.search.Shown() {
		p.search.SetWidth(w)
		body += "\n" + p.search.View(w)
	}
	return body
}

// PagerKeys is how you read a Pager: j/k a line, ctrl+d/u half a window,
// g/G the ends, / to search and n/N through the matches.
func PagerKeys[T any](pager func(T) *Pager) Keymap[T] {
	do := func(f func(*Pager)) func(T) tea.Cmd { return func(t T) tea.Cmd { f(pager(t)); return nil } }
	searching := func(t T) bool { return pager(t).Searching() }
	return Keymap[T]{
		{Key: K.Nav.Down, Count: true, Label: "j/k", Help: "scroll", Icon: "📜", Doc: "Scrolls a line at a time.", Do: do(func(p *Pager) { p.move(1) })},
		{Key: K.Nav.Up, Count: true, Hidden: true, Do: do(func(p *Pager) { p.move(-1) })},
		{Key: K.Pager.HalfDown, Label: "^d/^u", Help: "page", Icon: "⏬", Doc: "Scrolls half a screen: `space` or `ctrl+d` down, `ctrl+u` up.", Hidden: true, Do: do(func(p *Pager) { p.move(p.Half()) })},
		{Key: K.Nav.HalfUp, Hidden: true, Do: do(func(p *Pager) { p.move(-p.Half()) })},
		{Key: K.Nav.Top, Label: "g/G", Help: "top / bottom", Icon: "⏫", Doc: "Jumps to the start or the end.", Hidden: true, Do: do((*Pager).Top)},
		{Key: K.Nav.Bottom, Hidden: true, Do: do((*Pager).Bottom)},
		{Key: K.List.Search, Help: "find", Icon: "🔎", Doc: "Searches the text as you type, jumping to the first match and marking every one. `n` and `N` step through them; `esc` drops the search.", ShotType: "limit",
			Do: func(t T) tea.Cmd { return pager(t).Find() }},
		{Key: K.Find.Next, Label: "n/N", Help: "next match", Icon: "⏭️", Doc: "Goes to the next match, or with `N` the previous one.", Hidden: true, When: searching, Do: do(func(p *Pager) { p.Next(1) })},
		{Key: K.Find.Prev, Hidden: true, When: searching, Do: do(func(p *Pager) { p.Next(-1) })},
		{Key: K.Nav.Cancel, When: searching, Do: do((*Pager).ClearSearch)},
	}
}
