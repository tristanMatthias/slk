package ui

import (
	"image/color"
	"slices"

	tea "charm.land/bubbletea/v2"
)

// List is a cursor over rows, each one or more lines tall, seen through a
// window. Every list in the app (reviews, inbox, conversation, file tree,
// checks) is one: they all move, scroll, wheel and click alike.
//
//	m.list.Layout(len(rows), nil)                 // rows one line each
//	m.list.Layout(len(rows), func(i int) int {…}) // or of varying height
//	m.list.Resize(h)                              // the window, on SetSize
//	view := m.list.View(w, func(i int, sel bool) []string { … }) // rows m.list.Inner(w) wide
//
// with ListKeys for j/k, ctrl+d/u and g/G, and Click/Wheel for the mouse.
type List struct {
	Cursor int
	off    int   // first line in the window
	starts []int // the line each row starts on
	total  int   // lines in all
	h      int   // window height
}

// Layout sets the rows: n of them, height(i) lines each (nil: one line).
// Call it whenever they change; the cursor stays put, clamped.
func (l *List) Layout(n int, height func(int) int) {
	l.starts, l.total = l.starts[:0], 0
	for i := range n {
		l.starts = append(l.starts, l.total)
		if height == nil {
			l.total++
		} else {
			l.total += max(1, height(i))
		}
	}
	l.Set(l.Cursor)
}

// Resize sets the window's height.
func (l *List) Resize(h int) { l.h = max(1, h); l.follow() }

func (l *List) Len() int    { return len(l.starts) }
func (l *List) Height() int { return l.h }
func (l *List) Empty() bool { return len(l.starts) == 0 }

// Move moves the cursor d rows; Set puts it on row i. Both scroll it into view.
func (l *List) Move(d int) { l.Set(l.Cursor + d) }
func (l *List) Set(i int) {
	l.Cursor = max(0, min(i, len(l.starts)-1))
	l.follow()
}

// Page is about half the window's worth of rows, for ctrl+d/u.
func (l *List) Page() int {
	if len(l.starts) == 0 {
		return 1
	}
	return max(1, l.h/2*len(l.starts)/max(1, l.total))
}

func (l *List) height(i int) int {
	if i+1 < len(l.starts) {
		return l.starts[i+1] - l.starts[i]
	}
	return l.total - l.starts[i]
}

// follow scrolls so the cursor's row is in view, with a little context
// around it when rows are single lines.
func (l *List) follow() {
	if len(l.starts) == 0 {
		l.off = 0
		return
	}
	margin := 0
	if l.total == len(l.starts) {
		margin = min(3, l.h/4)
	}
	top, bottom := l.starts[l.Cursor]-margin, l.starts[l.Cursor]+l.height(l.Cursor)+margin
	if top < l.off {
		l.off = top
	}
	if bottom > l.off+l.h {
		l.off = bottom - l.h
	}
	l.clamp()
}

func (l *List) clamp() { l.off = max(0, min(l.off, l.total-l.h)) }

// ScrollBy scrolls the window d lines and leaves the cursor where it is,
// for a list whose selection lives elsewhere (the diff's file tree).
func (l *List) ScrollBy(d int) { l.off += d; l.clamp() }

// Offset is the first line in the window; ScrollTo moves the window to
// start at line off, leaving the cursor (vim's zt, zb and zz).
func (l *List) Offset() int      { return l.off }
func (l *List) ScrollTo(off int) { l.off = off; l.clamp() }

// Sync lays out n one-line rows in a window h high, only when either
// changed, so a scroll set by ScrollTo isn't undone.
func (l *List) Sync(n, h int) *List {
	if len(l.starts) != n || l.total != n {
		l.Layout(n, nil)
	}
	if l.h != max(1, h) {
		l.Resize(h)
	}
	return l
}

// Top scrolls back to the start, cursor and all.
func (l *List) Top() { l.Cursor, l.off = 0, 0 }

// At is the row under line y of the window.
func (l *List) At(y int) int {
	i, ok := slices.BinarySearch(l.starts, l.off+y)
	if !ok {
		i--
	}
	return max(0, min(i, len(l.starts)-1))
}

// Click puts the cursor on the row under line y of the window, and says which.
func (l *List) Click(y int) int {
	l.Cursor = l.At(y)
	return l.Cursor
}

// Wheel scrolls by lines, taking the cursor along only if it leaves view.
func (l *List) Wheel(d int) {
	l.off += d
	l.clamp()
	for l.Cursor < len(l.starts)-1 && l.starts[l.Cursor] < l.off {
		l.Cursor++
	}
	for l.Cursor > 0 && l.starts[l.Cursor]+l.height(l.Cursor) > l.off+l.h {
		l.Cursor--
	}
}

// Visible is the rows in the window, [from, to).
func (l *List) Visible() (from, to int) {
	if len(l.starts) == 0 {
		return 0, 0
	}
	from, to = l.At(0), l.At(l.h-1)+1
	return from, to
}

// View draws the window w wide: render gives each visible row's lines.
func (l *List) View(w int, render func(i int, selected bool) []string) string {
	var lines []string
	from, to := l.Visible()
	for i := from; i < to; i++ {
		lines = append(lines, render(i, i == l.Cursor)...)
	}
	if from < len(l.starts) {
		lines = lines[min(len(lines), l.off-l.starts[from]):]
	}
	return Scrolled(FitLines(lines, w, l.h), w, l.h, l.total, l.off)
}

// Inner is the width to render rows at in a window w wide: a column
// less when there's a scrollbar.
func (l *List) Inner(w int) int {
	if l.total > l.h {
		return w - 1
	}
	return w
}

// Bar puts the list's scrollbar beside view (w wide), for a list drawn
// by hand rather than through View.
func (l *List) Bar(view string, w int) string { return Scrolled(view, w, l.h, l.total, l.off) }

// ListKeys are a list's movement keys, documented for the noun it lists
// ("pull requests"). after, if given, runs after every move.
func ListKeys[T any](list func(T) *List, noun string, after ...func(T)) Keymap[T] {
	move := func(d func(*List) int) func(T) tea.Cmd {
		return func(t T) tea.Cmd {
			l := list(t)
			l.Move(d(l))
			for _, f := range after {
				f(t)
			}
			return nil
		}
	}
	return Keymap[T]{
		{Key: K.Nav.Down, Label: "j/k", Help: "move", Icon: "↕️", Doc: "Moves through the " + noun + ". The arrow keys work too.", Do: move(func(*List) int { return 1 })},
		{Key: K.Nav.Up, Hidden: true, Do: move(func(*List) int { return -1 })},
		{Key: K.Nav.HalfDown, Label: "^d/^u", Help: "half page", Icon: "⏬", Hidden: true, Doc: "Moves half a screen at a time. `ctrl+u` goes back up.", Do: move((*List).Page)},
		{Key: K.Nav.HalfUp, Hidden: true, Do: move(func(l *List) int { return -l.Page() })},
		{Key: K.Nav.Top, Label: "g/G", Help: "top / bottom", Icon: "⏫", Hidden: true, Doc: "Jumps to the top of the " + noun + " with `g`, or the bottom with `G`.", Do: move(func(*List) int { return -1 << 30 })},
		{Key: K.Nav.Bottom, Hidden: true, Do: move(func(*List) int { return 1 << 30 })},
	}
}

// Selected is how a list row shows the cursor: its background, and the
// bar at its left edge ("▌" when selected, blank otherwise).
// Mark is the "▌" that marks a row: the cursor's (blue), or a picked one.
func Mark(c color.Color) Seg { return S("▌", FgS(c)) }

func Selected(sel bool) (color.Color, Seg) {
	if sel {
		return BgSelect, Mark(Blue)
	}
	return nil, Gap(1)
}

// Seek moves the cursor to the next row (d = 1) or previous one (d = -1)
// that is, say a group's header, for ] and [. It says whether it found one.
func (l *List) Seek(d int, is func(i int) bool) bool {
	for i := l.Cursor + d; i >= 0 && i < len(l.starts); i += d {
		if is(i) {
			l.Set(i)
			return true
		}
	}
	return false
}

// Land puts the cursor on the first row that is, say the header of what
// was just folded; it stays put if there's none.
func (l *List) Land(is func(i int) bool) {
	for i := range l.starts {
		if is(i) {
			l.Set(i)
			return
		}
	}
}
