package ui

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"
)

// Drawer is a list or panel over the left of a screen, with the rest
// dimmed behind it: for what's wanted now and then, and not worth a pane.
//
//	d := ui.Drawer{Head: head, Keys: keys, Zone: "tree"}
//	d.Layer(behind, m.renderTree(d.Width(m.w)), m.w, m.h)
//
// The body, at Width(w) by BodyH(h), takes the mouse as Zone. A click
// beside the drawer arrives as DrawerShade, to close it.
type Drawer struct {
	Head string // a line, at Width(w)
	Keys []HelpItem
	Zone string
	Max  int // the widest it gets; 46 if 0
}

// DrawerShade is the zone beside an open drawer.
const DrawerShade = "shade"

// drawerTop and drawerFoot are the lines above and below the body: the
// head and the keys, each with a gap.
const drawerTop, drawerFoot = 2, 2

// Width is how wide the drawer is on a screen w wide: a third, within reason.
func (d Drawer) Width(w int) int { return min(w, max(32, min(cmpOr(d.Max, 46), w/3))) }

// BodyH is the body's height on a screen h high.
func (d Drawer) BodyH(h int) int { return max(1, h-drawerTop-drawerFoot) }

// Layer is the drawer holding body, in front of behind, on a w×h screen.
func (d Drawer) Layer(behind *lipgloss.Layer, body string, w, h int) *lipgloss.Layer {
	dw := d.Width(w)
	foot := append(L(Gap(1)), HelpLine(d.Keys, dw-1)...).Render(dw, nil)
	const frame = "drawer" // takes clicks, so they don't reach the shade
	return Canvas(h).AddLayers(
		lipgloss.NewLayer(Dimmed(behind, w, h)).ID(Zone(DrawerShade, 0)),
		lipgloss.NewLayer(FitLines([]string{d.Head}, dw, drawerTop)).Z(1).ID(Zone(frame, 0)),
		lipgloss.NewLayer(body).Y(drawerTop).Z(1).ID(Zone(d.Zone, 0)),
		lipgloss.NewLayer(FitLines([]string{"", foot}, dw, drawerFoot)).Y(h-drawerFoot).Z(1).ID(Zone(frame, 1)),
		lipgloss.NewLayer(Divider(h)).X(dw).Z(1))
}

// Dimmed is layer drawn w×h with every colour most of the way to the
// background, for what's behind a drawer.
func Dimmed(layer *lipgloss.Layer, w, h int) string {
	c := lipgloss.NewCanvas(w, h).Compose(lipgloss.NewCompositor(layer))
	p := palette.Load()
	seen := map[color.Color]color.Color{}
	dim := func(col color.Color, none colorful.Color) color.Color {
		if col == nil {
			return none.BlendRgb(p.bg, dimBy).Clamped()
		}
		if d, ok := seen[col]; ok {
			return d
		}
		from, ok := colorful.MakeColor(col)
		if i, basic := col.(ansi.BasicColor); basic { // the terminal's own
			from, ok = p.ansi[i&15], true
		}
		if !ok {
			from = none
		}
		d := from.BlendRgb(p.bg, dimBy).Clamped()
		seen[col] = d
		return d
	}
	for y := range h {
		for x := range w {
			cell := c.CellAt(x, y)
			if cell == nil {
				continue
			}
			cell.Style.Fg = dim(cell.Style.Fg, p.fg)
			if cell.Style.Bg != nil {
				cell.Style.Bg = dim(cell.Style.Bg, p.bg)
			}
		}
	}
	return c.Render()
}

const dimBy = 0.65
