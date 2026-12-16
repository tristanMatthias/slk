package ui

import (
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// Panel is a rounded box: a pull request's header card, the inbox
// summary, every modal. Lines go in at Inner(w) wide.
//
//	p := ui.Panel{Fill: ui.BgRaised}
//	p.Render([]string{title.Render(p.Inner(w), ui.BgRaised)}, w)
type Panel struct {
	Edge  color.Color // the border; Border if nil
	Fill  color.Color // the background, border included; none if nil
	PadX  int         // columns inside the border, each side
	PadY  int         // lines inside the border, top and bottom
	Sheen bool        // colours drift round the border, for something special
	Card  bool        // a flat filled card, no border: Edge, if set, is a bar down its left
}

// Inner is the width lines should be, for the panel to be w wide.
func (p Panel) Inner(w int) int { return max(1, w-2-2*p.PadX) }

// Render draws the panel around lines.
func (p Panel) Render(lines []string, w int) string {
	edge := p.Edge
	if edge == nil {
		edge = Border
	}
	st := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(edge).Padding(p.PadY, p.PadX).Width(w)
	if p.Sheen {
		st = sheen(st, w, len(lines)+2+2*p.PadY)
	}
	switch {
	case p.Fill != nil && p.Card: // flat: filled edge to edge, no border; Edge is a bar down the left
		inner := p.Inner(w)
		left := L(Gap(p.PadX + 1))
		if p.Edge != nil {
			left = L(S("▌", FgS(p.Edge)), Gap(p.PadX))
		}
		right := L(Gap(p.PadX + 1))
		blank := left.Render(p.PadX+1, p.Fill) + L().Render(inner, p.Fill) + right.Render(p.PadX+1, p.Fill)
		var out []string
		for range p.PadY {
			out = append(out, blank)
		}
		for _, l := range lines {
			out = append(out, left.Render(p.PadX+1, p.Fill)+l+right.Render(p.PadX+1, p.Fill))
		}
		for range p.PadY {
			out = append(out, blank)
		}
		return strings.Join(out, "\n")
	case p.Fill != nil:
		st = st.BorderBackground(p.Fill).Background(p.Fill)
	}
	return st.Render(strings.Join(lines, "\n"))
}

// Modal is a box in front of everything: a title, a body and its keys.
type Modal struct {
	Title Line
	Right Line     // on the title's line, at the other end
	Body  []string // at Inner width
	Keys  []Hint
	Edge  color.Color
	Sheen bool // as a Panel's
	Width int  // the most it may be; 64 if 0
}

// Hint is a key and what it does, in a modal's or panel's footer.
type Hint struct{ Key, Label string }

// Hints draws key hints: "y yes  n no".
func Hints(hs ...Hint) Line {
	var l Line
	for _, h := range hs {
		l = append(l, S(h.Key, FgS(Blue).Bold(true)), S(" "+h.Label+"  ", Dim))
	}
	return l
}

func (m Modal) panel() Panel { return Panel{Edge: m.Edge, Sheen: m.Sheen, PadX: 2, PadY: 1} }

// Inner is the width body lines should be, on a screen w wide.
func (m Modal) Inner(w int) int { return m.panel().Inner(min(w-4, cmpOr(m.Width, 64)+6)) }

// Render draws the modal for a screen w wide.
func (m Modal) Render(w int) string {
	inner := m.Inner(w)
	lines := []string{Spread(m.Title, m.Right, inner, nil), ""}
	lines = append(lines, m.Body...)
	if len(m.Keys) > 0 {
		lines = append(lines, "", Hints(m.Keys...).Render(inner, nil))
	}
	return m.panel().Render(lines, inner+6)
}

// Center places box in the middle of a w×h screen, in front (z) of the rest.
func Center(box string, w, h, z int, id string) *lipgloss.Layer {
	x := max(0, (w-lipgloss.Width(box))/2)
	y := max(1, (h-lipgloss.Height(box))/2)
	return lipgloss.NewLayer(box).X(x).Y(y).Z(z).ID(id)
}

// Empty is the line a list shows when there's nothing in it.
func Empty(text string, w int) string { return L(S("  "+text, Dim)).Render(w, nil) }

// Failed is the line a screen shows when it couldn't load, with the key
// that reports it.
func Failed(err error, w int) string {
	ShowsError(err.Error())
	return L(S("  ✗ "+err.Error(), FgS(Red))).Render(w, nil)
}

// Divider is a vertical rule h lines tall, between side-by-side panes.
func Divider(h int) string {
	return strings.TrimSuffix(strings.Repeat(FgS(Border).Render("│")+"\n", max(0, h)), "\n")
}

// Rule is a horizontal line across w columns, between a header or footer
// and the page.
func Rule(w int) string { return FgS(Border).Render(strings.Repeat("─", max(0, w))) }

// Split lays out two panes side by side, h high, with a Divider between:
// left is lw wide and right starts after the divider. It returns the left
// pane, the divider and the right pane, for the caller to ID or offset.
func Split(left string, lw int, right string, h int) (l, div, r *lipgloss.Layer) {
	return lipgloss.NewLayer(left), lipgloss.NewLayer(Divider(h)).X(lw), lipgloss.NewLayer(right).X(lw + 1)
}

// Indent is depth levels of tree indentation, two columns each.
func Indent(depth int) string { return strings.Repeat("  ", max(0, depth)) }

// sheen is colours round a border that drift, like light on water.
func sheen(st lipgloss.Style, w, h int) lipgloss.Style {
	KeepAnimating()
	p := palette.Load()
	low, blue, teal, pink := Border.Color(), p.ansi[4], p.ansi[6], p.ansi[5]
	return st.BorderForegroundBlend(blue, teal, low, low, pink, blue, low, low, blue).
		BorderForegroundBlendOffset(int(phase(Now(), 9*time.Second) * float64(2*(w+h))))
}
