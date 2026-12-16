// Command icon draws slk's icon: a # made of ASCII, shaded like a lit 3D
// shape (each character's density is how much light falls there), green on
// black like an old terminal. It writes the art as text, an SVG, and the
// PNGs the README and notifications use.
//
//	go run ./internal/tools/icon        # or: make icon
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// The art is cols×rows characters. A terminal cell is twice as tall as it is
// wide, so 44×22 is square on screen.
const (
	cols, rows = 44, 22
	size       = 22.0 // the shape's square, in rows
)

// ramp is darkest to brightest: how much ink each character has.
const ramp = " .,:;~=+*xo%#&@"

// bar is a rounded bar from a to b, in the shape's square.
type bar struct{ ax, ay, bx, by float64 }

// The #: two leaning uprights and two crossbars.
var bars = []bar{
	{8.6, 1.9, 6.2, 20.1},
	{16.0, 1.9, 13.6, 20.1},
	{1.9, 7.0, 20.1, 7.0},
	{1.9, 15.0, 20.1, 15.0},
}

const radius = 1.9 // each bar's half-thickness

// light comes from the top left, a little in front.
var light = unit(-0.55, -0.65, 0.52)

// Cell is one character of the art and how lit it is (0 to 1).
type Cell struct {
	Ch  byte
	Lit float64
}

// Art is the shaded #, row by row.
func Art() [][]Cell {
	out := make([][]Cell, rows)
	for y := range rows {
		out[y] = make([]Cell, cols)
		for x := range cols {
			px, py := float64(x)/2+0.25, float64(y)+0.5
			best := -1.0
			for _, b := range bars {
				d, vx, vy := segment(px, py, b)
				if d >= radius {
					continue
				}
				h := math.Sqrt(1 - (d/radius)*(d/radius)) // the bar's rounded surface
				nx, ny, nz := vx/radius, vy/radius, h
				lit := math.Max(0, nx*light[0]+ny*light[1]+nz*light[2])
				best = math.Max(best, math.Min(1, lit*0.85+math.Pow(lit, 12)*0.5))
			}
			c := Cell{Ch: ' ', Lit: best}
			if best >= 0 {
				i := int(best*float64(len(ramp)-1) + 0.5)
				c.Ch = ramp[max(1, min(len(ramp)-1, i))]
			}
			out[y][x] = c
		}
	}
	return out
}

// segment is how far (px, py) is from b, and the direction from it.
func segment(px, py float64, b bar) (d, vx, vy float64) {
	dx, dy := b.bx-b.ax, b.by-b.ay
	t := math.Max(0, math.Min(1, ((px-b.ax)*dx+(py-b.ay)*dy)/(dx*dx+dy*dy)))
	vx, vy = px-(b.ax+t*dx), py-(b.ay+t*dy)
	return math.Hypot(vx, vy), vx, vy
}

func unit(x, y, z float64) [3]float64 {
	n := math.Sqrt(x*x + y*y + z*z)
	return [3]float64{x / n, y / n, z / n}
}

// Text is the art as plain text.
func Text(art [][]Cell) string {
	var b strings.Builder
	for _, row := range art {
		var l strings.Builder
		for _, c := range row {
			l.WriteByte(c.Ch)
		}
		b.WriteString(strings.TrimRight(l.String(), " ") + "\n")
	}
	return b.String()
}

// ---- colour: green phosphor on black ----

var (
	black  = color.RGBA{0x02, 0x06, 0x03, 0xff}
	edge   = color.RGBA{0x06, 0x1c, 0x0c, 0xff} // the tile's rim
	stops  = []color.RGBA{{0x0b, 0x4a, 0x1c, 0xff}, {0x12, 0x9e, 0x3a, 0xff}, {0x39, 0xff, 0x6a, 0xff}, {0xd8, 0xff, 0xe0, 0xff}}
	cursor = color.RGBA{0x39, 0xff, 0x6a, 0xff}
)

// ink is the green a cell of light lit is: deep in shadow, phosphor bright
// in the light, nearly white where it shines.
func ink(lit float64) color.RGBA {
	t := math.Max(0, math.Min(1, lit)) * float64(len(stops)-1)
	i := min(int(t), len(stops)-2)
	f := t - float64(i)
	a, b := stops[i], stops[i+1]
	mix := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*f + 0.5) }
	return color.RGBA{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), 0xff}
}

func hex(c color.RGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// ---- the SVG ----

// SVG is the icon, each character placed on its own so a font's width
// doesn't matter. The cursor blinks.
func SVG(art [][]Cell) string {
	const (
		s      = 512.0
		cw, ch = 9.5, 19.0 // a cell
	)
	ox, oy := (s-cols*cw)/2, (s-rows*ch)/2
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512" width="512" height="512">
  <title>slk</title>
  <defs>
    <radialGradient id="halo" cx="0.5" cy="0.5" r="0.55"><stop offset="0" stop-color="#39ff6a" stop-opacity="0.16"/><stop offset="1" stop-color="#39ff6a" stop-opacity="0"/></radialGradient>
    <filter id="glow" x="-10%%" y="-10%%" width="120%%" height="120%%"><feGaussianBlur stdDeviation="3.2" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>
    <pattern id="scan" width="512" height="4" patternUnits="userSpaceOnUse"><rect width="512" height="1.4" fill="#000" opacity="0.35"/></pattern>
    <clipPath id="tile"><rect width="512" height="512" rx="112"/></clipPath>
  </defs>
  <g clip-path="url(#tile)">
    <rect width="512" height="512" fill="%s"/>
    <circle cx="256" cy="256" r="260" fill="url(#halo)"/>
    <g filter="url(#glow)" font-family="'Go Mono', 'JetBrains Mono', Menlo, 'DejaVu Sans Mono', monospace" font-weight="700" font-size="17" text-anchor="middle">
`, hex(black))
	for y, row := range art {
		for x, c := range row {
			if c.Ch == ' ' {
				continue
			}
			fmt.Fprintf(&b, `      <text x="%.1f" y="%.1f" fill="%s">%s</text>`+"\n",
				ox+(float64(x)+0.5)*cw, oy+float64(y)*ch+ch*0.78, hex(ink(c.Lit)), escape(c.Ch))
		}
	}
	fmt.Fprintf(&b, `    </g>
    <rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s" filter="url(#glow)">
      <animate attributeName="opacity" values="1;1;0;0" keyTimes="0;0.5;0.5;1" dur="1.1s" repeatCount="indefinite"/>
    </rect>
    <rect width="512" height="512" fill="url(#scan)"/>
  </g>
  <rect x="2" y="2" width="508" height="508" rx="110" fill="none" stroke="%s" stroke-width="4"/>
</svg>
`, ox+(cols-4)*cw, oy+(rows-1)*ch+2, cw, ch-4, hex(cursor), hex(edge))
	return b.String()
}

func escape(c byte) string {
	switch c {
	case '&':
		return "&amp;"
	case '<':
		return "&lt;"
	}
	return string(c)
}

// ---- the PNG ----

// PNG draws the icon at px×px with Go Mono, so it's the same everywhere.
func PNG(art [][]Cell, px int) ([]byte, error) {
	k := float64(px) / 512
	cw, ch := 9.5*k, 19.0*k
	ox, oy := (float64(px)-cols*cw)/2, (float64(px)-rows*ch)/2

	f, err := opentype.Parse(gomonobold.TTF)
	if err != nil {
		return nil, err
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 17 * k, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return nil, err
	}
	defer func() { _ = face.Close() }()

	// the characters on their own, to glow
	glyphs := image.NewRGBA(image.Rect(0, 0, px, px))
	d := &font.Drawer{Dst: glyphs, Face: face}
	for y, row := range art {
		for x, c := range row {
			if c.Ch == ' ' {
				continue
			}
			d.Src = image.NewUniform(ink(c.Lit))
			w := d.MeasureString(string(c.Ch))
			d.Dot = fixed.Point26_6{
				X: fixed.Int26_6((ox+(float64(x)+0.5)*cw)*64) - w/2,
				Y: fixed.Int26_6((oy + float64(y)*ch + ch*0.78) * 64),
			}
			d.DrawString(string(c.Ch))
		}
	}
	cur := image.Rect(int(ox+(cols-4)*cw), int(oy+(rows-1)*ch+2*k), int(ox+(cols-3)*cw), int(oy+float64(rows)*ch-2*k))
	draw.Draw(glyphs, cur, image.NewUniform(cursor), image.Point{}, draw.Over)

	img := image.NewRGBA(image.Rect(0, 0, px, px))
	r := float64(px) * 112 / 512
	for y := range px {
		for x := range px {
			if !inTile(float64(x)+0.5, float64(y)+0.5, float64(px), r) {
				continue
			}
			c := black
			// a soft green halo behind the middle
			dx, dy := float64(x)/float64(px)-0.5, float64(y)/float64(px)-0.5
			h := math.Max(0, 1-math.Hypot(dx, dy)/0.55) * 0.16
			c = over(c, color.RGBA{0x39, 0xff, 0x6a, 0xff}, h)
			img.SetRGBA(x, y, c)
		}
	}
	glow := blur(glyphs, max(1, int(3.2*k)))
	add(img, glow, 0.9)
	draw.Draw(img, img.Bounds(), glyphs, image.Point{}, draw.Over)
	// scanlines and the rim
	for y := range px {
		if int(float64(y)/k)%4 != 0 {
			continue
		}
		for x := range px {
			if inTile(float64(x)+0.5, float64(y)+0.5, float64(px), r) {
				img.SetRGBA(x, y, over(img.RGBAAt(x, y), color.RGBA{A: 0xff}, 0.35))
			}
		}
	}
	for y := range px {
		for x := range px {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			if inTile(fx, fy, float64(px), r) && !inTile(fx, fy, float64(px)-8*k, r-4*k, 4*k) {
				img.SetRGBA(x, y, edge)
			}
		}
	}
	var buf bytes.Buffer
	err = png.Encode(&buf, img)
	return buf.Bytes(), err
}

// inTile is whether (x, y) is inside the rounded square s wide with corners
// r, inset by in.
func inTile(x, y, s, r float64, in ...float64) bool {
	o := 0.0
	if len(in) > 0 {
		o = in[0]
	}
	x, y = x-o, y-o
	if x < 0 || y < 0 || x > s || y > s {
		return false
	}
	cx, cy := math.Max(r, math.Min(s-r, x)), math.Max(r, math.Min(s-r, y))
	return math.Hypot(x-cx, y-cy) <= r
}

func over(a, b color.RGBA, t float64) color.RGBA {
	m := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t + 0.5) }
	return color.RGBA{m(a.R, b.R), m(a.G, b.G), m(a.B, b.B), 0xff}
}

// add brightens dst by src, like light.
func add(dst, src *image.RGBA, k float64) {
	for i := 0; i < len(dst.Pix); i += 4 {
		for c := range 3 {
			v := float64(dst.Pix[i+c]) + float64(src.Pix[i+c])*k
			dst.Pix[i+c] = uint8(math.Min(255, v))
		}
	}
}

// blur is a box blur, three times over: near enough a Gaussian.
func blur(src *image.RGBA, r int) *image.RGBA {
	out := image.NewRGBA(src.Bounds())
	copy(out.Pix, src.Pix)
	tmp := image.NewRGBA(src.Bounds())
	for range 3 {
		pass(out, tmp, r, true)
		pass(tmp, out, r, false)
	}
	return out
}

// pass blurs one way: along each row, or down each column.
func pass(src, dst *image.RGBA, r int, horizontal bool) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	lines, length := h, w
	if !horizontal {
		lines, length = w, h
	}
	n := float64(2*r + 1)
	for o := range lines {
		at := func(i int) int {
			i = max(0, min(length-1, i))
			if horizontal {
				return o*src.Stride + i*4
			}
			return i*src.Stride + o*4
		}
		var sum [4]float64
		for i := -r; i <= r; i++ {
			p := at(i)
			for c := range 4 {
				sum[c] += float64(src.Pix[p+c])
			}
		}
		for i := range length {
			q := at(i)
			for c := range 4 {
				dst.Pix[q+c] = uint8(sum[c] / n)
			}
			in, out := at(i+r+1), at(i-r)
			for c := range 4 {
				sum[c] += float64(src.Pix[in+c]) - float64(src.Pix[out+c])
			}
		}
	}
}

func main() {
	out := flag.String("out", "assets", "where the icon goes")
	notify := flag.String("notify", "internal/notify/icon.png", "the PNG notifications use")
	flag.Parse()
	art := Art()
	write := func(name string, b []byte) {
		if err := os.WriteFile(name, b, 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Println("wrote", name)
	}
	write(filepath.Join(*out, "icon.txt"), []byte(Text(art)))
	write(filepath.Join(*out, "icon.svg"), []byte(SVG(art)))
	big, err := PNG(art, 1024)
	if err != nil {
		log.Fatal(err)
	}
	write(filepath.Join(*out, "icon.png"), big)
	if *notify != "" {
		write(*notify, big)
	}
}
