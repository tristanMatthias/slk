package ui

import "image/color"

// Badge is the visual vocabulary for a status value.
type Badge struct {
	Glyph, Label string
	Color        color.Color
	Emoji        string // optional, for emoji-first layouts
}

func (b Badge) Seg() Seg  { return S(b.Glyph, FgS(b.Color)) }
func (b Badge) Long() Seg { return S(b.Glyph+" "+b.Label, FgS(b.Color)) }
func (b Badge) Pill() Seg {
	return S(" "+b.Glyph+" "+b.Label+" ", FgS(Bg).Background(b.Color).Bold(true))
}
func (b Badge) String() string { return b.Long().Style.Render(b.Long().Text) }

// FallbackBadge is what Lookup gives for a value no table knows.
var FallbackBadge = Badge{"?", "unknown", Muted, "❔"}

// Lookup reads a status table with a safe fallback.
func Lookup[K comparable](table map[K]Badge, k K) Badge {
	if b, ok := table[k]; ok {
		return b
	}
	return FallbackBadge
}
