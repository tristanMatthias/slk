package ui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Seg is a run of text with one style. Lines are built from segs so that a
// background (selection, diff add/remove) can be applied uniformly afterwards
// without fighting embedded ANSI resets.
type Seg struct {
	Text  string
	Style lipgloss.Style
}

// Now is the clock relative times are measured against. Demos and
// screenshots pin it to the simulated world's time.
var Now = time.Now

func S(text string, st lipgloss.Style) Seg { return Seg{text, st} }

type Line []Seg

func L(segs ...Seg) Line { return segs }

// Text is the line without its styles.
func (l Line) Text() string {
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.Text)
	}
	return b.String()
}

// Mark restyles every occurrence of q (found in lower case when fold is
// set) with hl applied over the text's own style, for search matches.
func (l Line) Mark(q string, fold bool, hl func(lipgloss.Style) lipgloss.Style) Line {
	text := l.Text()
	hay := text
	if fold {
		hay = strings.ToLower(text)
	}
	if q == "" || len(hay) != len(text) || !strings.Contains(hay, q) {
		return l
	}
	in := make([]bool, len(text)) // bytes inside a match
	for i := 0; ; {
		j := strings.Index(hay[i:], q)
		if j < 0 {
			break
		}
		for k := i + j; k < i+j+len(q); k++ {
			in[k] = true
		}
		i += j + len(q)
	}
	var out Line
	at := 0
	for _, s := range l {
		for start := 0; start < len(s.Text); {
			end := start
			for end < len(s.Text) && in[at+end] == in[at+start] {
				end++
			}
			st := s.Style
			if in[at+start] {
				st = hl(st)
			}
			out = append(out, Seg{s.Text[start:end], st})
			start = end
		}
		at += len(s.Text)
	}
	return out
}

func (l Line) Width() (w int) {
	for _, s := range l {
		w += ansi.StringWidth(s.Text)
	}
	return
}

// Render paints the line into exactly width cells, truncating with an ellipsis
// and padding with bg. A nil bg leaves the terminal background alone.
func (l Line) Render(width int, bg color.Color) string {
	return l.RenderAligned(width, bg, lipgloss.Left)
}

func (l Line) RenderAligned(width int, bg color.Color, align lipgloss.Position) string {
	if width <= 0 {
		return ""
	}
	// paint applies the line background, unless a seg brings its own (pills).
	paint := func(st lipgloss.Style) lipgloss.Style {
		if _, unset := st.GetBackground().(lipgloss.NoColor); bg != nil && unset {
			return st.Background(bg)
		}
		return st
	}
	var b strings.Builder
	used, total := 0, l.Width()
	pad := max(0, width-total)
	if align == lipgloss.Right && pad > 0 {
		b.WriteString(paint(lipgloss.NewStyle()).Render(strings.Repeat(" ", pad)))
		used = pad
	}
	for _, s := range l {
		if used >= width {
			break
		}
		text := s.Text
		if w := ansi.StringWidth(text); used+w > width {
			text = ansi.Truncate(text, width-used, "…")
		}
		b.WriteString(paint(s.Style).Render(text))
		used += ansi.StringWidth(text)
	}
	if used < width {
		b.WriteString(paint(lipgloss.NewStyle()).Render(strings.Repeat(" ", width-used)))
	}
	return b.String()
}

func Gap(n int) Seg { return S(strings.Repeat(" ", max(0, n)), lipgloss.NewStyle()) }

// Ago renders a compact relative time: 5m, 3h, 2d, 6w.
func Ago(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := Now().Sub(t)
	for _, u := range []struct {
		d time.Duration
		s string
	}{{7 * 24 * time.Hour, "w"}, {24 * time.Hour, "d"}, {time.Hour, "h"}, {time.Minute, "m"}} {
		if d >= u.d {
			return fmt.Sprintf("%d%s", d/u.d, u.s)
		}
	}
	return "now"
}

// FitLines makes s exactly h lines tall (each padded to w).
func FitLines(lines []string, w, h int) string {
	out := make([]string, h)
	for i := range out {
		if i < len(lines) {
			out[i] = lines[i]
			if lw := ansi.StringWidth(out[i]); lw < w {
				out[i] += strings.Repeat(" ", w-lw)
			} else if lw > w {
				out[i] = ansi.Truncate(out[i], w, "")
			}
		} else {
			out[i] = strings.Repeat(" ", w)
		}
	}
	return strings.Join(out, "\n")
}

// Spread renders left and right into exactly width cells, right flush to the
// edge. The left side is truncated first when they don't both fit.
func Spread(left, right Line, width int, bg color.Color) string {
	rw := min(right.Width(), width)
	return left.Render(width-rw, bg) + right.RenderAligned(rw, bg, lipgloss.Right)
}

// Spread3 is Spread with mid centred on the whole width, left out if it
// would touch either side.
func Spread3(left, mid, right Line, width int, bg color.Color) string {
	at := (width - mid.Width()) / 2
	if at <= left.Width() || at+mid.Width() >= width-right.Width() {
		return Spread(left, right, width, bg)
	}
	return Spread(append(append(left[:len(left):len(left)], Gap(at-left.Width())), mid...), right, width, bg)
}

// Byline is the "@author · 3h" header used on every comment.
func Byline(author string, at time.Time) Line { return BylineIn(author, at, Magenta) }

// BylineIn is a Byline with the author in a given colour.
func BylineIn(author string, at time.Time, c color.Color) Line {
	return L(S("@"+author, FgS(c).Bold(true)), S(" · "+Ago(at), Dim))
}

// Drop removes the first n cells (horizontal scroll).
func (l Line) Drop(n int) Line {
	if n <= 0 {
		return l
	}
	var out Line
	for _, s := range l {
		w := ansi.StringWidth(s.Text)
		if n >= w {
			n -= w
			continue
		}
		out = append(out, S(ansi.Cut(s.Text, n, w), s.Style))
		n = 0
	}
	return out
}

// Highlight paints bg behind an already-styled line, through its resets,
// so a row of mixed colours reads as selected.
func Highlight(line string, bg color.Color) string {
	on := lipgloss.NewStyle().Background(bg).Render("·")
	on = on[:strings.Index(on, "·")]
	line = strings.ReplaceAll(strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+on), "\x1b[m", "\x1b[m"+on)
	return on + line + "\x1b[0m"
}

// Truncate cuts plain text to w cells, with an ellipsis if it's cut.
func Truncate(s string, w int) string { return ansi.Truncate(s, max(0, w), "…") }

// Hyperlink is text that opens url when clicked, in terminals that know
// OSC 8 links; elsewhere it's just the text.
func Hyperlink(text, url string, st lipgloss.Style) string { return st.Hyperlink(url).Render(text) }
