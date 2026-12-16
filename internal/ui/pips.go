package ui

import (
	"math"
	"runtime"
	"time"

	"github.com/lucasb-eyer/go-colorful"
)

// Pips is a level as a row of circles: "●  ●  ◑  ○  ○". They share a
// colour that changes as it climbs, and the next fills in quarters on the
// way. A new level runs along the row as a wave: each circle in turn
// shrinks to nothing and springs back in the new colour, flashing white.
// The highest pulses through the rainbow for as long as it lasts.
type Pips struct {
	Level, Of int
	Next      float64   // how far to the next level, 0–1
	Up        time.Time // when Level last rose, for the wave
}

const (
	pipCycle = 2400 * time.Millisecond // once round the rainbow
	pipPulse = 1200 * time.Millisecond // a breath

	pipStep    = 60 * time.Millisecond // one size to the next
	pipStagger = 2                     // steps between one circle's turn and the next's
)

// pipSettling is between ⬤ and ●. Only macOS is sure to draw it as plain
// text; elsewhere it may be an emoji, so the largest stays a step longer.
var pipSettling = map[bool]string{true: "⏺", false: "⬤"}[runtime.GOOS == "darwin"]

// pipSpring is a circle's turn in the wave: its size at each step, and how
// white it is. It's full size before and after.
var pipSpring = []struct {
	glyph string
	white float64
}{{"●", 0}, {"•", 0}, {"·", 0}, {" ", 0}, {"•", 0.4}, {"⬤", 1}, {pipSettling, 0.5}}

// pipBack is the step a circle comes back at, in its new colour.
const pipBack = 4

// The terminal's own colours: the levels on the way up, and the rainbow.
var (
	pipLevels  = []int{4, 6, 2, 3, 1} // blue, cyan, green, yellow, red
	pipRainbow = []int{1, 3, 2, 6, 4, 5}
)

// waving is how many steps into its wave a new level is; false once it's over.
func (p Pips) waving(now time.Time) (int, bool) {
	gone := now.Sub(p.Up)
	last := (p.Level-1)*pipStagger + len(pipSpring)
	return int(gone / pipStep), gone >= 0 && gone < time.Duration(last)*pipStep
}

// Line is the circles, with room between for one to spring.
func (p Pips) Line() Line {
	pal, now := palette.Load(), Now()
	level := func(n int) colorful.Color { return pal.ansi[pipLevels[min(max(0, n-1), len(pipLevels)-1)]] }
	top := p.Level >= p.Of
	step, wave := p.waving(now)
	if top || wave {
		animating.Store(true)
	}
	won := func(i int) colorful.Color { // a circle of this level, at rest
		if !top {
			return level(p.Level)
		}
		c := rainbow(pal, phase(now, pipCycle)-float64(i)/float64(p.Of+1))
		if wave { // the pulse waits for the last to land
			return c
		}
		breath := 0.5 + 0.5*math.Sin(2*math.Pi*(phase(now, pipPulse)-float64(i)/float64(2*p.Of)))
		return c.BlendLab(pal.bg, 0.2*(1-breath)).Clamped()
	}
	var l Line
	for i := range p.Of {
		if i > 0 {
			l = append(l, Gap(2))
		}
		switch at := step - i*pipStagger; {
		case i < p.Level && wave && at < len(pipSpring): // its turn, or before it
			s := pipSpring[max(0, at)]
			c := won(i)
			if at < pipBack {
				c = level(p.Level - 1)
			}
			if at <= 0 && i == p.Level-1 { // still just short of full
				s.glyph = "◕"
			}
			l = append(l, S(s.glyph, FgS(c.BlendLab(pal.fg, s.white).Clamped()).Bold(s.white > 0)))
		case i < p.Level:
			l = append(l, S("●", FgS(won(i)).Bold(top)))
		case i == p.Level && p.Next >= 0.25:
			l = append(l, S([]string{"◔", "◑", "◕"}[min(2, int(p.Next*4)-1)], FgS(level(p.Level))))
		default:
			l = append(l, S("○", Dim))
		}
	}
	return l
}

// phase is how far through a cycle now is, 0–1.
func phase(now time.Time, every time.Duration) float64 {
	return float64(now.UnixNano()%int64(every)) / float64(every)
}

// rainbow is the colour t of the way round, any t.
func rainbow(p *pal, t float64) colorful.Color {
	t = (t - math.Floor(t)) * float64(len(pipRainbow))
	i := int(t) % len(pipRainbow)
	return p.ansi[pipRainbow[i]].BlendHcl(p.ansi[pipRainbow[(i+1)%len(pipRainbow)]], t-math.Floor(t)).Clamped()
}
