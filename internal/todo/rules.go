package todo

import (
	"image/color"

	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/ui"
)

// reason explains why a message is on your list. Rules are checked in
// order; the first match wins.
type reason struct {
	Key, Emoji, Label string
	Color             color.Color
	Match             func(it item) bool
}

var reasons = []reason{
	{Key: "mention", Emoji: "🔔", Label: "mentioned you", Color: ui.Yellow,
		Match: func(it item) bool { return it.from && it.kind == store.KindMention }},
	{Key: "reply", Emoji: "🧵", Label: "replied in your thread", Color: ui.Cyan,
		Match: func(it item) bool { return it.from && it.kind == store.KindReply }},
	{Key: "dm", Emoji: "💬", Label: "messaged you", Color: ui.Blue,
		Match: func(it item) bool { return it.from && it.kind == store.KindDM }},
	{Key: "saved", Emoji: "📌", Label: "you kept it", Color: ui.Magenta,
		Match: func(item) bool { return true }},
}

func why(it item) *reason {
	for i := range reasons {
		if reasons[i].Match(it) {
			return &reasons[i]
		}
	}
	return &reasons[len(reasons)-1]
}
