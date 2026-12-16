// Package kitty shows images with the kitty graphics protocol's Unicode
// placeholders: the image is sent to the terminal once, then drawn by
// ordinary (if odd) characters, which a cell-based UI can lay out, move,
// scroll and redraw like any text. Kitty, Ghostty and Rex speak it.
package kitty

import (
	"encoding/base64"
	"fmt"
	"hash/fnv"
	"os"
	"strings"
)

// Supported is whether the terminal can show images this way. SLK_IMAGES
// (on or off) overrides the guess.
func Supported() bool {
	switch strings.ToLower(os.Getenv("SLK_IMAGES")) {
	case "on", "1", "yes", "true":
		return true
	case "off", "0", "no", "false":
		return false
	}
	if os.Getenv("KITTY_WINDOW_ID") != "" || strings.Contains(os.Getenv("TERM"), "kitty") {
		return true
	}
	switch strings.ToLower(os.Getenv("TERM_PROGRAM")) {
	case "ghostty", "rex":
		return true
	}
	return os.Getenv("GHOSTTY_RESOURCES_DIR") != ""
}

// ID is an image's number, from a name for it: stable, never 0, and in 24
// bits (it's sent as a colour).
func ID(name string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(name))
	id := h.Sum32() & 0xffffff
	if id == 0 {
		id = 1
	}
	return id
}

const most = 297 // rows or columns a placeholder can say

// Transmit is what sends a PNG to the terminal as image id, to show over
// cols×rows cells wherever its placeholders are.
func Transmit(id uint32, png []byte, cols, rows int) string {
	data := base64.StdEncoding.EncodeToString(png)
	var b strings.Builder
	for i := 0; i < len(data); i += 4096 {
		chunk := data[i:min(i+4096, len(data))]
		more := 0
		if i+4096 < len(data) {
			more = 1
		}
		if i == 0 {
			fmt.Fprintf(&b, "\x1b_Ga=t,f=100,t=d,i=%d,q=2,m=%d;%s\x1b\\", id, more, chunk)
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d,q=2;%s\x1b\\", more, chunk)
		}
	}
	fmt.Fprintf(&b, "\x1b_Ga=p,U=1,i=%d,c=%d,r=%d,q=2\x1b\\", id, min(cols, most), min(rows, most))
	return b.String()
}

// Delete is what frees image id in the terminal.
func Delete(id uint32) string { return fmt.Sprintf("\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id) }

// Placeholder is the lines that draw image id over cols×rows cells.
func Placeholder(id uint32, cols, rows int) []string {
	cols, rows = min(cols, most), min(rows, most)
	fg := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", id>>16&0xff, id>>8&0xff, id&0xff)
	out := make([]string, rows)
	for r := range rows {
		var b strings.Builder
		b.WriteString(fg)
		for c := range cols {
			b.WriteRune(0x10EEEE)
			b.WriteRune(diacritics[r])
			b.WriteRune(diacritics[c])
		}
		b.WriteString("\x1b[39m")
		out[r] = b.String()
	}
	return out
}

// Fit is the cells an image w×h pixels takes, at most cols×rows, keeping its
// shape (a cell is about twice as tall as it is wide).
func Fit(w, h, cols, rows int) (int, int) {
	if w <= 0 || h <= 0 {
		return cols, rows
	}
	c := min(cols, max(1, w/10)) // small images stay small
	r := max(1, int(float64(c)*float64(h)/float64(w)/2+0.5))
	if r > rows {
		r = rows
		c = max(1, int(float64(r)*2*float64(w)/float64(h)+0.5))
	}
	return c, r
}
