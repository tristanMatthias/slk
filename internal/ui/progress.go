package ui

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"
)

// Part is a share of a progress bar: n of the total, in a colour.
type Part struct {
	N     int
	Color color.Color
	Label string
}

// Progress is a bar w wide split between parts in order; the last part is
// what's left, drawn lighter.
func Progress(parts []Part, w int) Line {
	total := 0
	for _, p := range parts {
		total += p.N
	}
	var l Line
	at, sum := 0, 0
	for i, p := range parts {
		sum += p.N
		end := w
		if total > 0 && i < len(parts)-1 {
			end = (w*sum + total/2) / total
		}
		glyph := "█"
		if i == len(parts)-1 {
			glyph = "░"
		}
		l = append(l, S(strings.Repeat(glyph, max(0, end-at)), FgS(p.Color)))
		at = max(at, end)
	}
	return l
}

// ProgressRule is a Rule that fills, a little heavier, as work gets done.
// For a moment after Moved it grows from From to Done with a glint running
// along it: a file finished, a milestone.
type ProgressRule struct {
	Done, Total int
	From        int
	Moved       time.Time
}

const (
	ruleGrows = 700 * time.Millisecond
	ruleGlint = 1500 * time.Millisecond
)

// Render draws the bar w wide.
func (p ProgressRule) Render(w int) string {
	w = max(0, w)
	if p.Total <= 0 {
		return Rule(w)
	}
	cells := func(done int) int { // something done always shows, and only everything done fills it
		switch {
		case done <= 0:
			return 0
		case done >= p.Total:
			return w
		}
		return min(max(1, w*done/p.Total), max(0, w-1))
	}
	n := cells(p.Done)
	gone := Now().Sub(p.Moved)
	moving := gone >= 0 && gone < ruleGlint
	if moving {
		animating.Store(true)
		left := 1 - min(1, float64(gone)/float64(ruleGrows))
		from := cells(p.From)
		n = from + int(math.Round(float64(n-from)*(1-left*left*left))) // quick, then settling
	}
	var b strings.Builder
	const glint = 16.0
	at := float64(gone)/float64(ruleGlint)*(float64(n)+2*glint) - glint
	run, last := 0, -1
	flush := func() {
		if run > 0 {
			c := EdgeGreen.Color().BlendLab(palette.Load().ansi[10], float64(last)/4).Clamped()
			b.WriteString(FgS(c).Render(strings.Repeat("━", run)))
		}
		run = 0
	}
	for x := range n {
		lit := 0 // in a few steps, so neighbours share a style
		if moving && p.Done >= p.From {
			lit = int(math.Round(4 * max(0, 1-abs(float64(x)-at)/glint)))
		}
		if lit != last {
			flush()
			last = lit
		}
		run++
	}
	flush()
	return b.String() + Rule(w-n)
}

// Legend names a bar's parts: "● 3 to do   ● 5 viewed".
func Legend(parts []Part) Line {
	var l Line
	for i, p := range parts {
		if i > 0 {
			l = append(l, S("   ", Dim))
		}
		l = append(l, S("● ", FgS(p.Color)), S(fmt.Sprint(p.N), Bold), S(" "+p.Label, Soft))
	}
	return l
}

// Metric is a number in a coloured block, over what it counts: the
// inbox's "13 to do", the checks' "2 failing".
type Metric struct {
	Value, Label string
	Color        color.Color
}

func (m Metric) Width() int { return max(len([]rune(m.Value)), len([]rune(m.Label))) + 4 }

// Lines is the block, two lines tall.
func (m Metric) Lines() [2]string {
	w := m.Width()
	centre := func(t string, st Line) string {
		pad := (w - st.Width()) / 2
		return append(L(Gap(pad)), st...).Render(w, m.Color)
	}
	return [2]string{
		centre(m.Value, L(S(m.Value, FgS(Bg).Bold(true)))),
		centre(m.Label, L(S(m.Label, FgS(Bg)))),
	}
}
