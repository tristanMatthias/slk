package ui

import (
	"image/color"
	"math"
	"sync/atomic"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/lucasb-eyer/go-colorful"
)

// The palette comes from the terminal, so slk looks at home in any
// theme, light or dark. Nothing here is a colour of our choosing:
//
//   - accents are the terminal's own ANSI colours (red, green, blue…), and
//     text is its default foreground;
//   - greys and tinted backgrounds (selection, added and deleted lines) are
//     mixed from the terminal's background, foreground and ANSI colours,
//     which are asked for at start (see Query).
//
// Until the terminal answers, or if it never does, the colours to mix from
// are a stand-in (fallback below); a terminal that doesn't answer is drawn
// with its own ANSI colours all the same, only the tints are guessed.
var (
	Fg      color.Color = lipgloss.NoColor{}
	Blue                = lipgloss.Blue
	Cyan                = lipgloss.Cyan
	Magenta             = lipgloss.Magenta
	Yellow              = lipgloss.Yellow
	Green               = lipgloss.Green
	Red                 = lipgloss.Red
	Teal                = lipgloss.Cyan
	Orange              = lipgloss.BrightRed

	Bg       = tone(0, -1)     // the background itself, for text on coloured badges
	BgDark   = tone(-0.03, -1) // bars: a step away from the text colour
	BgRaised = tone(0.05, -1)  // headers, the cursor line
	BgSelect = tone(0.18, 4)   // the selected item: towards the terminal's blue
	BgCursor = tone(0.25, 4)
	FgDim    = tone(0.85, -1).readable() // secondary text
	Muted    = tone(0.68, -1).readable() // tertiary text
	Border   = tone(0.25, -1)

	AddBg     = tone(0.13, 2) // towards the terminal's green
	AddGutter = tone(0.24, 2)
	DelBg     = tone(0.13, 1) // towards its red
	DelGutter = tone(0.24, 1)
	HunkBg    = tone(0.12, 4)

	// Tints are card backgrounds, a wash of a colour; Edges their borders.
	TintRed, EdgeRed         = tone(0.09, 1), tone(0.45, 1)
	TintGreen, EdgeGreen     = tone(0.09, 2), tone(0.45, 2)
	TintYellow, EdgeYellow   = tone(0.09, 3), tone(0.45, 3)
	TintBlue, EdgeBlue       = tone(0.09, 4), tone(0.45, 4)
	TintMagenta, EdgeMagenta = tone(0.09, 5), tone(0.45, 5)
	TintCyan, EdgeCyan       = tone(0.09, 6), tone(0.45, 6)
	// Glows are a selected card's: a stronger wash.
	GlowRed, GlowGreen, GlowYellow  = tone(0.16, 1), tone(0.16, 2), tone(0.16, 3)
	GlowBlue, GlowMagenta, GlowCyan = tone(0.16, 4), tone(0.16, 5), tone(0.16, 6)
)

// A Tone is a colour mixed from the terminal's background: towards one of
// its ANSI colours (ansi ≥ 0) or its text colour (-1) by Mix. It is worked
// out each time it's drawn, so styles made before the terminal answered
// still follow it. Negative Mix goes the other way, away from the text.
type Tone struct {
	Mix  float64
	ansi int
	text bool // text: mixed further towards the text colour if need be, to stay readable

	cache atomic.Pointer[toneCache]
}

type toneCache struct {
	version int64
	c       colorful.Color
}

func tone(mix float64, ansi int) *Tone { return &Tone{Mix: mix, ansi: ansi} }

// readable marks a tone used for text: however faint the terminal's own
// text colour, it's kept at 4.5:1 against the background where the text
// colour itself allows (WCAG AA).
func (t *Tone) readable() *Tone { t.text = true; return t }

func (t *Tone) RGBA() (r, g, b, a uint32) { return t.Color().RGBA() }

// Color is the tone against the current palette.
func (t *Tone) Color() colorful.Color {
	v := ThemeVersion.Load()
	if c := t.cache.Load(); c != nil && c.version == v {
		return c.c
	}
	c := t.mix(t.Mix)
	if t.text {
		for m := t.Mix; m < 1 && contrast(c, palette.Load().bg) < 4.5; m += 0.02 {
			c = t.mix(min(m+0.02, 1))
		}
	}
	t.cache.Store(&toneCache{v, c})
	return c
}

func (t *Tone) mix(mix float64) colorful.Color {
	p := palette.Load()
	to := p.fg
	if t.ansi >= 0 {
		to = p.ansi[t.ansi]
	}
	if t.Mix < 0 { // the opposite of the text colour, mirrored through the background
		to = colorful.Color{R: 2*p.bg.R - p.fg.R, G: 2*p.bg.G - p.fg.G, B: 2*p.bg.B - p.fg.B}.Clamped()
	}
	return p.bg.BlendRgb(to, abs(mix)).Clamped()
}

// contrast is the WCAG contrast ratio of two colours.
func contrast(a, b colorful.Color) float64 {
	lum := func(c colorful.Color) float64 {
		f := func(x float64) float64 {
			if x <= 0.03928 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
	}
	x, y := lum(a), lum(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// pal is what the terminal told us about its colours.
type pal struct {
	bg, fg colorful.Color
	ansi   [16]colorful.Color
	dark   bool
}

var palette atomic.Pointer[pal]

// ThemeVersion changes whenever the palette does, for caches of rendered text.
var ThemeVersion atomic.Int64

// fallback stands in for a terminal that hasn't said what its colours are:
// Tokyo Night, as the screenshots are drawn.
var fallback = func() pal {
	p := pal{bg: hex("#1a1b26"), fg: hex("#c0caf5"), dark: true}
	for i, h := range []string{"#15161e", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6",
		"#414868", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#c0caf5"} {
		p.ansi[i] = hex(h)
	}
	return p
}()

func init() { palette.Store(&fallback); ThemeVersion.Add(1) }

// learned is set as the terminal answers, so a light background with no
// foreground reported yet still gets dark text to mix greys from.
var learned struct{ fg, bg atomic.Bool }

func update(f func(p *pal)) {
	p := *palette.Load()
	f(&p)
	_, _, l := p.bg.Hsl()
	p.dark = l < 0.5
	if !learned.fg.Load() && p.dark != fallback.dark { // the stand-in text colour would vanish: use its opposite
		p.fg = colorful.Color{R: 1 - fallback.fg.R, G: 1 - fallback.fg.G, B: 1 - fallback.fg.B}
	}
	palette.Store(&p)
	ThemeVersion.Add(1)
}

// SetBackground is the terminal's background colour.
func SetBackground(c color.Color) {
	if bg, ok := colorful.MakeColor(c); ok {
		learned.bg.Store(true)
		update(func(p *pal) { p.bg = bg })
	}
}

// SetForeground is the terminal's default text colour.
func SetForeground(c color.Color) {
	if fg, ok := colorful.MakeColor(c); ok {
		learned.fg.Store(true)
		update(func(p *pal) { p.fg = fg })
	}
}

// SetANSI is one of the terminal's 16 ANSI colours.
func SetANSI(i int, c color.Color) {
	if col, ok := colorful.MakeColor(c); ok && i >= 0 && i < 16 {
		update(func(p *pal) { p.ansi[i] = col })
	}
}

// started is when the app began, for Settled.
var started = time.Now()

// Settled reports whether the terminal has said what its background is,
// or has had long enough to: until then colours are the stand-in's, and
// anything mixed from the background would flash when it changes.
func Settled() bool { return learned.bg.Load() || time.Since(started) > 400*time.Millisecond }

// TerminalColors are the terminal's background, text and ANSI colours, for
// what mixes its own.
func TerminalColors() (bg, fg colorful.Color, ansi [16]colorful.Color) {
	p := palette.Load()
	return p.bg, p.fg, p.ansi
}

// SetTerminalColors is what TerminalColors gave, in another process.
func SetTerminalColors(bg, fg colorful.Color, ansi [16]colorful.Color) {
	learned.bg.Store(true)
	learned.fg.Store(true)
	update(func(p *pal) { p.bg, p.fg, p.ansi = bg, fg, ansi })
}

// Dark reports whether the terminal's background is dark.
func Dark() bool { return palette.Load().dark }

func hex(s string) colorful.Color { c, _ := colorful.Hex(s); return c }

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func FgS(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

var (
	Plain  = FgS(Fg)
	Dim    = FgS(Muted)
	Soft   = FgS(FgDim)
	Bold   = Plain.Bold(true)
	Accent = FgS(Blue).Bold(true)
	Title  = FgS(Fg).Bold(true)
)
