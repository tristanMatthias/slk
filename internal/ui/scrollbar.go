package ui

import (
	"strings"
)

// Scrollbar is the column beside anything that scrolls: a thumb showing
// which part of total lines the h-line window from off shows. It's empty
// (nil) when everything fits, so nothing scrolls without one.
func Scrollbar(total, off, h int) []string {
	if h <= 0 || total <= h {
		return nil
	}
	thumb := max(1, h*h/total)
	top := 0
	if span := total - h; span > 0 {
		top = min(h-thumb, (off*(h-thumb)+span/2)/span)
	}
	out := make([]string, h)
	for i := range out {
		if i >= top && i < top+thumb {
			out[i] = FgS(Muted).Render("┃")
		} else {
			out[i] = FgS(Border).Render("│")
		}
	}
	return out
}

// Scrolled puts a scrollbar down the right of view, w wide and h tall,
// for total lines seen from off: the view's last column gives way to it.
// Everything that scrolls draws itself through here.
func Scrolled(view string, w, h, total, off int) string {
	bar := Scrollbar(total, off, h)
	if bar == nil {
		return view
	}
	out := strings.Split(FitLines(strings.Split(view, "\n"), w-1, h), "\n")
	for i := range out {
		out[i] += bar[i]
	}
	return strings.Join(out, "\n")
}
