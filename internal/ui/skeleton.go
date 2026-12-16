package ui

import (
	"image/color"
	"math"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lucasb-eyer/go-colorful"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Skeletons are the grey shapes drawn where content is still loading, with
// a shimmer sweeping across them. Each takes a width and y, the line it's
// drawn on (so stacked skeletons shimmer as one diagonal sweep), and
// returns rendered text ready to place:
//
//	SkelBar(w, y)       a solid bar: progress bars, pills, badges
//	SkelText(w, y)      a line of words
//	SkelLines(w, n, y)  a paragraph of n lines, the last one shorter
//	SkelTree(w, n, y)   n rows of a nested list or file tree
//	SkelList(w, n, y)   n rows of a list, one item per line
//	SkelTable(ws, gap, n, y)  n rows of a table: a block in each column
//	                          ws wide (hidden if < 0), gap apart
//
// Drawing one is all it takes: the app keeps the shimmer moving while any
// skeleton is on screen, and stops once none are.

var (
	frame     atomic.Int64 // how far the shimmer has swept
	animating atomic.Bool  // a skeleton was drawn in the last frame
)

// FrameMsg advances the shimmer.
type FrameMsg struct{}

const frameEvery = 60 * time.Millisecond

// NextFrame schedules the next shimmer frame.
func NextFrame() tea.Cmd {
	return tea.Tick(frameEvery, func(time.Time) tea.Msg { return FrameMsg{} })
}

// Advance moves the shimmer on a step (on FrameMsg).
func Advance() { frame.Add(1) }

// BeginFrame starts a render; Animating then says whether it drew any
// skeleton, so needs more frames.
func BeginFrame()     { animating.Store(false); onScreen.Store(nil) }
func Animating() bool { return animating.Load() }

// KeepAnimating asks for another frame after this one.
func KeepAnimating() { animating.Store(true) }

// shimmer is the colour of a skeleton cell: the raised tone, brightening
// toward the border tone as the sweep passes.
// shimmerOn is shimmer on a background of its own (a tinted card): a
// little lighter than it, brightening as the sweep passes.
func shimmerOn(x, y int, bg color.Color) color.Color {
	const band, speed, period = 10.0, 2, 160
	centre := float64(int(frame.Load())*speed%period) - band
	d := math.Abs(float64(x+y*2)-centre) / band
	t := math.Max(0, 1-d)
	t = math.Round(t*4) / 4 // a few steps: runs of cells share a style
	if bg != nil {
		base, _ := colorful.MakeColor(bg)
		fg := palette.Load().fg
		return base.BlendLab(fg, 0.10+t*0.14).Clamped()
	}
	if t == 0 {
		return BgRaised
	}
	return BgRaised.Color().BlendLab(Border.Color(), t*0.9).Clamped()
}

// block is a skeleton cell: short of the full line, so stacked lines keep
// a gap between them, like lines of text.
const block = "▆"

// cells renders a skeleton from a mask: true cells are filled.
func cells(mask []bool, y int) string { return cellsOn(mask, y, nil) }

// cellsOn is cells on bg: gaps and all, so nothing shows through.
func cellsOn(mask []bool, y int, bg color.Color) string {
	animating.Store(true)
	var b strings.Builder
	var run strings.Builder
	var cur color.Color
	var on bool
	flush := func() {
		if run.Len() == 0 {
			return
		}
		st := lipgloss.NewStyle()
		if bg != nil {
			st = st.Background(bg)
		}
		if on {
			b.WriteString(st.Foreground(cur).Render(run.String()))
		} else if bg != nil {
			b.WriteString(st.Render(run.String()))
		} else {
			b.WriteString(run.String())
		}
		run.Reset()
	}
	for x, fill := range mask {
		var c color.Color
		if fill {
			c = shimmerOn(x, y, bg)
		}
		if fill != on || (fill && c != cur) {
			flush()
			on, cur = fill, c
		}
		if fill {
			run.WriteString(block)
		} else {
			run.WriteByte(' ')
		}
	}
	flush()
	return b.String()
}

// noise is a steady pseudo-random number for a place, so skeletons keep
// their shape from frame to frame.
func noise(seed int) int {
	x := uint32(seed)*2654435761 + 0x9e3779b9
	x ^= x >> 15
	x *= 2246822519
	x ^= x >> 13
	return int(x & 0x7fffffff)
}

// SkelBar is a solid bar w wide.
func SkelBar(w, y int) string {
	mask := make([]bool, max(0, w))
	for i := range mask {
		mask[i] = true
	}
	return cells(mask, y)
}

// SkelText is a line of words filling most of w.
func SkelText(w, y int) string { return skelWords(w, y, 55+noise(y)%40) }

// SkelTextOn and SkelBarOn are SkelText and SkelBar on a background of
// their own, such as a tinted card's, shimmering in its colour.
func SkelTextOn(w, y int, bg color.Color) string {
	return cellsOn(wordMask(w, y, 55+noise(y)%40), y, bg)
}

func SkelBarOn(w, y int, bg color.Color) string {
	mask := make([]bool, max(0, w))
	for i := range mask {
		mask[i] = true
	}
	return cellsOn(mask, y, bg)
}

func skelWords(w, y, pct int) string { return cells(wordMask(w, y, pct), y) }

func wordMask(w, y, pct int) []bool {
	mask := make([]bool, max(0, w))
	end := w * pct / 100
	for x, i := 0, 0; x < end; i++ {
		n := 3 + noise(y*31+i)%8
		for j := 0; j < n && x < end; j++ {
			mask[x] = true
			x++
		}
		x++ // the gap between words
	}
	return mask
}

// SkelLines is a paragraph: n lines of text, the last one shorter.
func SkelLines(w, n, y int) []string {
	out := make([]string, n)
	for i := range out {
		pct := 80 + noise(y+i)%20
		if i == n-1 {
			pct = 30 + noise(y+i)%30
		}
		out[i] = skelWords(w, y+i, pct)
	}
	return out
}

// SkelTree is n rows of a nested list: folders, and items under them.
func SkelTree(w, n, y int) []string {
	out := make([]string, n)
	depth := 0
	for i := range out {
		r := noise(y + i)
		switch {
		case i == 0:
			depth = 0
		case r%5 == 0:
			depth = max(0, depth-1)
		case r%3 == 0:
			depth = min(2, depth+1)
		}
		indent := 1 + depth*2
		marker := Dim.Render(map[bool]string{true: "▾ ", false: "  "}[i == 0 || r%3 == 0])
		out[i] = strings.Repeat(" ", indent) + marker + skelWords(max(0, w-indent-2), y+i, 30+r%45)
	}
	return out
}

// SkelList is n rows of a list or table: one short and one long block
// each, like a name and a description.
func SkelList(w, n, y int) []string {
	out := make([]string, n)
	for i := range out {
		r := noise(y + i)
		mask := make([]bool, max(0, w))
		lead := min(w, 8+r%10)
		for x := 1; x < lead; x++ {
			mask[x] = true
		}
		for x := lead + 2; x < min(w, lead+2+w*(30+r%40)/100); x++ {
			mask[x] = true
		}
		out[i] = cells(mask, y+i)
	}
	return out
}

// SkelTable is n rows of a table with columns ws wide, gap apart (a
// column under 0 wide is hidden): a block in each, of varying length.
func SkelTable(ws []int, gap, n, y int) []string {
	out := make([]string, n)
	for i := range out {
		var mask []bool
		for c, w := range ws {
			if w < 0 {
				continue
			}
			if len(mask) > 0 {
				mask = append(mask, make([]bool, gap)...)
			}
			fill := max(1, w*(40+noise(y*7+i*13+c)%55)/100)
			for x := range w {
				mask = append(mask, x < fill && x < w-1)
			}
		}
		out[i] = cells(mask, y+i)
	}
	return out
}

var spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Busy is a spinner and what's going on ("refreshing"), for a page that's
// fetching what it already shows. Like the skeletons, it keeps itself
// turning while it's on screen.
func Busy(label string) Line {
	return L(Spinner(Blue), S(" "+label, Dim))
}

// Spinner is Busy's turning glyph alone, in c: a job that's running.
func Spinner(c color.Color) Seg {
	animating.Store(true)
	return S(spinFrames[int(frame.Load()/2)%len(spinFrames)], FgS(c))
}
