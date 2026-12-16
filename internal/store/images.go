package store

import (
	"bytes"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/kitty"
	"github.com/tristanmatthias/slk/internal/slack"
)

// Images in messages, shown in the terminal where it can (kitty.Supported):
// each fetched once (with the token, like Slack's own), made small, sent to
// the terminal, then drawn by placeholders wherever the message is.

// ImageCols and ImageRows are the most an image takes in a message.
const (
	ImageCols = 48
	ImageRows = 14
	imagePx   = 960 // wide, at most: plenty for 48 cells
	imageMax  = 25 << 20
)

// Pic is an image as a message shows it.
type Pic struct {
	ID         uint32
	Cols, Rows int
	Ready      bool
	Failed     bool
}

type picMsg struct {
	key  string
	png  []byte
	w, h int
	err  error
}

// Images is whether messages show their images.
func (s *Store) Images() bool { return s.images }

type asyncMsg struct{ msg tea.Msg }

// waitAsync brings what's been fetched in the background (images, asked
// for while drawing, which can't start anything itself) to Update.
func (s *Store) waitAsync() tea.Cmd {
	return func() tea.Msg { return asyncMsg{<-s.async} }
}

// drainAsync takes in whatever's finished, without waiting.
func (s *Store) drainAsync() tea.Cmd {
	var cmds []tea.Cmd
	for {
		select {
		case m := <-s.async:
			c, _ := s.Update(m)
			cmds = append(cmds, c)
		default:
			if len(cmds) == 0 {
				return nil
			}
			return tea.Batch(cmds...)
		}
	}
}

// Pic is how f shows: ready once it's been fetched and sent to the
// terminal. Asking starts the fetch, in the background.
func (s *Store) Pic(f slack.File) Pic {
	if !s.images || !f.IsImage() {
		return Pic{Failed: true}
	}
	key := f.ID
	if key == "" {
		key = f.Private
	}
	if p, ok := s.pics[key]; ok {
		return p
	}
	cols, rows := kitty.Fit(f.W, f.H, ImageCols, ImageRows)
	p := Pic{ID: kitty.ID(key), Cols: cols, Rows: rows}
	s.pics[key] = p
	src := f.Thumb720
	for _, u := range []string{f.Thumb960, f.Thumb720, f.Thumb480, f.Private} {
		if u != "" {
			src = u
			break
		}
	}
	go func() {
		s.picSlots <- struct{}{}
		defer func() { <-s.picSlots }()
		b, err := s.Slack.Download(src, imageMax)
		if err != nil {
			s.async <- picMsg{key: key, err: err}
			return
		}
		out, w, h, err := shrink(b, imagePx)
		s.async <- picMsg{key, out, w, h, err}
	}()
	return p
}

func (s *Store) gotPic(m picMsg) tea.Cmd {
	p := s.pics[m.key]
	if m.err != nil {
		p.Failed = true
		s.pics[m.key] = p
		return changed()
	}
	p.Cols, p.Rows = kitty.Fit(m.w, m.h, ImageCols, ImageRows)
	p.Ready = true
	s.pics[m.key] = p
	return tea.Batch(tea.Raw(kitty.Transmit(p.ID, m.png, p.Cols, p.Rows)), changed())
}

// PicSig changes when a message's images become ready, for what draws them.
func (s *Store) PicSig(m slack.Message) string {
	if !s.images {
		return ""
	}
	sig := ""
	for _, f := range m.Files {
		key := f.ID
		if key == "" {
			key = f.Private
		}
		if p, ok := s.pics[key]; ok && p.Ready {
			sig += "r"
		} else if ok && p.Failed {
			sig += "f"
		} else {
			sig += "-"
		}
	}
	return sig
}

// shrink decodes an image and gives it back as a PNG at most px wide.
func shrink(b []byte, px int) ([]byte, int, int, error) {
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, 0, 0, err
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w > px {
		nh := max(1, h*px/w)
		img = scale(img, px, nh)
		w, h = px, nh
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, 0, 0, err
	}
	return out.Bytes(), w, h, nil
}

// scale makes img w×h, averaging the pixels each new one covers.
func scale(img image.Image, w, h int) image.Image {
	src := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	sw, sh := src.Dx(), src.Dy()
	for y := range h {
		y0, y1 := src.Min.Y+y*sh/h, src.Min.Y+max((y+1)*sh/h, y*sh/h+1)
		for x := range w {
			x0, x1 := src.Min.X+x*sw/w, src.Min.X+max((x+1)*sw/w, x*sw/w+1)
			var r, g, b, a, n uint64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					cr, cg, cb, ca := img.At(xx, yy).RGBA()
					r, g, b, a, n = r+uint64(cr), g+uint64(cg), b+uint64(cb), a+uint64(ca), n+1
				}
			}
			out.Set(x, y, color.RGBA64{uint16(r / n), uint16(g / n), uint16(b / n), uint16(a / n)})
		}
	}
	return out
}
