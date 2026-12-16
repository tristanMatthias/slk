package ui

import (
	"math"
	"time"

	"github.com/lucasb-eyer/go-colorful"
)

// How long a swell, and the smaller one riding on it, take to pass a cell.
const (
	mergeSwell  = 1600 * time.Millisecond
	mergeRipple = 2300 * time.Millisecond
)

// The pipes, in rows: how tall it all is, where the top wall ends up, and how
// far below it the inner one is, until it meets its reflection.
const (
	mergeRows = 11
	mergeTop  = 3.5
	mergeBore = 2.3
	mergeMid  = mergeRows / 2.0
)

// Merging is a branch on its way into another, for as long as that takes:
// water running down two glass pipes, one from above and one from below,
// that curve together into a wider one and fade away to the right. Once it's
// merged, gone is how far through leaving it is, 0 to 1: the last of the
// water runs through, green, and the pipes go with it. Eleven lines, w wide.
func Merging(w int, merged bool, gone float64) []Line {
	animating.Store(true)
	pal, now := palette.Load(), Now()
	w = max(24, w)

	// Where the top half's walls are at x, in rows from the top. The bottom
	// half is the same upside down.
	join := 0.46 * float64(w)
	outer := func(x float64) float64 { return 0.1 + (mergeTop-0.1)*math.Sin(math.Pi/2*min(1, x/join)) }
	inner := func(x float64) float64 { return min(mergeMid, outer(x)+mergeBore) }

	// seen is how much of a column is there: it fades to the right, and from
	// the left once the water has gone.
	seen := func(x int) float64 {
		at := float64(x) / float64(w-1)
		v := 1 - smooth((at-0.6)/0.4)
		if merged {
			v *= smooth((at - 1.3*gone + 0.3) / 0.3)
		}
		return v
	}
	shade := func(c colorful.Color, x int) colorful.Color { return pal.bg.BlendLab(c, seen(x)).Clamped() }

	swell, ripple := phase(now, mergeSwell), phase(now, mergeRipple)
	deep, crest := pal.ansi[4], pal.ansi[6]
	if merged {
		deep, crest = pal.ansi[2], pal.ansi[2]
	}
	// water is the glyph on a cell of it, and the colours of that and of the
	// water behind it.
	water := func(x, y int) (string, colorful.Color, colorful.Color) {
		off := float64(y) + 0.5 - mergeMid
		d := float64(x) - 1.5*math.Abs(off)
		if off > 0 { // out of step with the other until they meet
			d += 6 * (1 - smooth(float64(x)/join))
		}
		h := 0.5 + 0.34*math.Sin(2*math.Pi*(d/13-swell)) + 0.16*math.Sin(2*math.Pi*(d/7-ripple))
		glyph := "∼"
		switch {
		case h > 0.66:
			glyph = "≋"
		case h > 0.36:
			glyph = "≈"
		}
		c := deep.BlendLab(pal.bg, 0.45*(1-h)).BlendLab(crest, h).BlendLab(pal.fg, 0.3*h*h)
		return glyph, c, pal.bg.BlendLab(deep, 0.14+0.16*h)
	}

	glass := Border.Color().BlendLab(pal.fg, 0.45)
	out := make([]Line, mergeRows)
	for y := range out {
		for x := range w {
			// The walls are braille: two dots across a cell and four down.
			dots := 0
			for i := range 2 {
				at := float64(x) + 0.25 + 0.5*float64(i)
				walls := []float64{outer(at)}
				if in := inner(at); in < mergeMid {
					walls = append(walls, in)
				}
				for _, v := range walls {
					for _, v := range []float64{v, mergeRows - v} {
						if j := int(math.Floor(v*4)) - 4*y; j >= 0 && j < 4 {
							dots |= brailleDots[j][i]
						}
					}
				}
			}

			// How much of the cell is inside a pipe.
			mid := float64(x) + 0.5
			in := func(top, bottom float64) float64 {
				return max(0, min(float64(y+1), bottom)-max(float64(y), top))
			}
			full := in(outer(mid), inner(mid)) + in(mergeRows-inner(mid), mergeRows-outer(mid))

			glyph, c, body := water(x, y)
			bg := shade(pal.bg.BlendLab(body, min(1, full)), x)
			switch {
			case dots != 0:
				out[y] = append(out[y], S(string(rune(0x2800+dots)), FgS(shade(glass, x)).Background(bg)))
			case full > 0.5:
				out[y] = append(out[y], S(glyph, FgS(shade(c, x)).Background(bg)))
			default:
				out[y] = append(out[y], Gap(1))
			}
		}
	}
	return out
}

// brailleDots is the bit of each dot in a braille glyph, by row and column.
var brailleDots = [4][2]int{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

// smooth eases from 0 to 1 as t does.
func smooth(t float64) float64 {
	t = min(1, max(0, t))
	return t * t * (3 - 2*t)
}
