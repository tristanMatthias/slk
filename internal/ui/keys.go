package ui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Key is a key, or the several that do the same thing ("j" and "down").
// A key can be a sequence, its keys separated by spaces ("] u").
type Key []string

func key(ks ...string) Key { return ks }

// Matches is whether msg is one of the keys.
func (k Key) Matches(msg tea.KeyPressMsg) bool { return k.Is(msg.String()) }

// Is is whether s, a key as tea names it, is one of the keys. Modifiers
// match in any order: "super+shift+z" is tea's "shift+super+z".
func (k Key) Is(s string) bool {
	if slices.Contains(k, s) {
		return true
	}
	if !strings.Contains(s, "+") {
		return false
	}
	s = canonKey(s)
	return slices.ContainsFunc(k, func(x string) bool { return canonKey(x) == s })
}

var modOrder = map[string]int{"ctrl": 0, "alt": 1, "shift": 2, "meta": 3, "hyper": 4, "super": 5}

// canonKey puts a key's modifiers in tea's order.
func canonKey(s string) string {
	parts := strings.Split(s, "+")
	if len(parts) < 3 || parts[len(parts)-1] == "" {
		return s
	}
	mods := parts[:len(parts)-1]
	slices.SortStableFunc(mods, func(a, b string) int { return modOrder[a] - modOrder[b] })
	return strings.Join(parts, "+")
}

// Press is the keys to press for it, for screenshots and tests.
func (k Key) Press() []string { return strings.Fields(k[0]) }

// Label is how it's shown: "⏎", "^d", "] u".
func (k Key) Label() string { return PrettyKey(k[0]) }

// Digit is which of 1-9 msg is, from 0, for Tabs.Jump; -1 if none.
func Digit(msg tea.KeyPressMsg) int {
	if s := msg.String(); len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
		return int(s[0] - '1')
	}
	return -1
}

// Global is the keys the app takes on every screen, before the screen
// sees them (unless it's typing).
func Global() []Key {
	return []Key{K.App.Help, K.App.CopyLink, K.App.Open, K.App.OpenSlack, K.App.GoTo, K.App.Chats, K.App.Activity, K.App.Todo, K.App.Search, K.App.Notifications, K.App.ForceQuit}
}

// K is every key slk uses, by what it does. Bindings refer to keys here,
// never to strings, so a key means the same thing on every page and changes
// in one place.
//
//	{Key: ui.K.Write.Reply, Help: "reply", Do: …}
//	if ui.K.Dialog.Yes.Matches(msg) { … }
var K = struct {
	// App works everywhere.
	App struct{ Help, Quit, ForceQuit, CopyLink, Open, OpenSlack, GoTo, Back, Chats, Activity, Todo, Search, Notifications Key }
	// Nav moves around lists and panes.
	Nav struct {
		Down, Up, HalfDown, HalfUp, Top, Bottom Key
		Open, Enter, Into, Left, Right, Cancel  Key
		NextGroup, PrevGroup                    Key
	}
	// Tabs switches a page's tabs: next, previous, or 1-9 straight to one.
	Tabs struct{ Next, Prev, Jump Key }
	// Find steps through a search's matches; Pager pages through text.
	Find  struct{ Next, Prev Key }
	Pager struct{ HalfDown Key }
	// Filter cycles filter chips.
	Filter struct{ Next, Prev Key }
	// List acts on a list.
	List struct{ Search, Fold, FoldAll, Refresh Key }
	// Mark is your todo marks: viewed (Slack read state) and done (your ✅).
	Mark struct{ Viewed, AllViewed, Done, AllDone, ShowDone, PickDown, PickUp, ByTime, Undo, Redo Key }
	// Write is messages and replies, and editing your own.
	Write struct{ Insert, Append, Reply, Edit, Delete, React, Send, Newline, Discard, ToChannel, Paste Key }
	// Edit is undo and redo while writing, in any text box.
	Edit struct{ Undo, Redo Key }
	// Format is markdown while writing, in any text box.
	Format struct{ Bold, Italic, Strike, Code, CodeBlock, Quote, Bullets, Numbers, Link Key }
	// Chat is the conversations page's own.
	Chat struct{ NextUnread, PrevUnread, MarkRead, MarkAllRead, Thread, Older, Members, Star, Broadcast, Unfold, Sidebar, Person Key }
	// Thread is the thread screen's own.
	Thread struct{ Close Key }
	// Field is typing into a one-line field: Accept keeps what's typed,
	// Leave goes back to the list keeping it, Erase is backspace.
	Field struct{ Accept, Cancel, Leave, Erase Key }
	// Panes moves between a screen's side-by-side panes: Switch flips,
	// Left and Right go to one.
	Panes struct{ Switch, Left, Right Key }
	// Dialog answers a question.
	Dialog struct{ Yes, No Key }
	// Help closes the ? overlay.
	Help struct{ Close Key }
	// Update answers the new-release modal.
	Update struct{ Upgrade, Skip, Later Key }
	// PR is kept for the markdown view's merge hint, which slk doesn't use.
	PR struct{ Merge Key }
}{
	App: struct{ Help, Quit, ForceQuit, CopyLink, Open, OpenSlack, GoTo, Back, Chats, Activity, Todo, Search, Notifications Key }{
		Help: key("?"), Quit: key("q"), ForceQuit: key("ctrl+c"), CopyLink: key("y"), Open: key("o"), OpenSlack: key("O"), GoTo: key("ctrl+k", "ctrl+p"), Back: key("esc", "q"),
		Chats: key("C"), Activity: key("A"), Todo: key("T"), Search: key("S"), Notifications: key("Z"),
	},
	Nav: struct {
		Down, Up, HalfDown, HalfUp, Top, Bottom Key
		Open, Enter, Into, Left, Right, Cancel  Key
		NextGroup, PrevGroup                    Key
	}{
		Down: key("j", "down"), Up: key("k", "up"), HalfDown: key("ctrl+d", "pgdown"), HalfUp: key("ctrl+u", "pgup"),
		Top: key("g g", "home"), Bottom: key("G", "end"),
		Open: key("enter", "l"), Enter: key("enter"), Into: key("enter", "l", "right"),
		Left: key("h", "left"), Right: key("l", "right"), Cancel: key("esc"),
		NextGroup: key("]"), PrevGroup: key("["),
	},
	Tabs:   struct{ Next, Prev, Jump Key }{Next: key("tab"), Prev: key("shift+tab"), Jump: key("1", "2", "3", "4", "5", "6", "7", "8", "9")},
	Find:   struct{ Next, Prev Key }{Next: key("n"), Prev: key("N")},
	Pager:  struct{ HalfDown Key }{HalfDown: key("space", "ctrl+d", "pgdown")},
	Filter: struct{ Next, Prev Key }{Next: key("f"), Prev: key("F")},
	List: struct{ Search, Fold, FoldAll, Refresh Key }{
		Search: key("/"), Fold: key("space"), FoldAll: key("z"), Refresh: key("R"),
	},
	Mark: struct{ Viewed, AllViewed, Done, AllDone, ShowDone, PickDown, PickUp, ByTime, Undo, Redo Key }{
		Viewed: key("v"), AllViewed: key("V"), Undo: key("u", "ctrl+z", "super+z"), Redo: key("ctrl+r", "ctrl+y", "ctrl+shift+z", "super+shift+z"), Done: key("x"), AllDone: key("X"), ShowDone: key("H"), PickDown: key("J", "shift+down"), PickUp: key("K", "shift+up"), ByTime: key("t"),
	},
	Write: struct{ Insert, Append, Reply, Edit, Delete, React, Send, Newline, Discard, ToChannel, Paste Key }{
		Insert: key("i"), Append: key("a"), Reply: key("r"), Edit: key("e"), Delete: key("d d"), React: key("+"),
		Send: key("enter"), Newline: key("shift+enter", "alt+enter", "ctrl+j"), Discard: key("ctrl+x"), ToChannel: key("alt+s"), Paste: key("ctrl+v", "super+v"),
	},
	Edit: struct{ Undo, Redo Key }{
		Undo: key("ctrl+z", "super+z"), Redo: key("ctrl+y", "ctrl+shift+z", "super+shift+z"),
	},
	Format: struct{ Bold, Italic, Strike, Code, CodeBlock, Quote, Bullets, Numbers, Link Key }{
		// ⌘ only reaches a terminal app with the kitty keyboard protocol, so
		// each has a ctrl or alt key too (ctrl+i is tab, so italic is alt+i).
		Bold: key("ctrl+b", "super+b"), Italic: key("alt+i", "super+i"), Strike: key("ctrl+s", "super+shift+x"),
		Code: key("alt+c", "alt+`", "super+shift+c"), CodeBlock: key("alt+shift+c", "alt+C", "super+alt+shift+c"),
		Quote: key("alt+q", "super+shift+9"), Bullets: key("alt+8", "alt+-", "super+shift+8"), Numbers: key("alt+7", "super+shift+7"),
		Link: key("alt+k", "super+shift+u"),
	},
	Chat: struct{ NextUnread, PrevUnread, MarkRead, MarkAllRead, Thread, Older, Members, Star, Broadcast, Unfold, Sidebar, Person Key }{
		NextUnread: key("u"), PrevUnread: key("U"), MarkRead: key("m"), MarkAllRead: key("M"), Thread: key("enter", "l"), Older: key("ctrl+o"), Members: key("w"), Star: key("*"),
		Broadcast: key("b"), Unfold: key("space"), Sidebar: key("ctrl+b", "\\"), Person: key("p"),
	},
	Thread: struct{ Close Key }{Close: key("esc", "h", "left", "q")},
	Field:  struct{ Accept, Cancel, Leave, Erase Key }{Accept: key("enter"), Cancel: key("esc"), Leave: key("enter", "down", "up"), Erase: key("backspace")},
	Panes:  struct{ Switch, Left, Right Key }{Switch: key("tab", "ctrl+w"), Left: key("ctrl+h"), Right: key("ctrl+l")},
	Dialog: struct{ Yes, No Key }{Yes: key("y", "enter"), No: key("n", "esc")},
	Help:   struct{ Close Key }{Close: key("?", "esc", "q")},
	Update: struct{ Upgrade, Skip, Later Key }{Upgrade: key("u", "enter"), Skip: key("s"), Later: key("esc", "q", "l")},
	PR:     struct{ Merge Key }{Merge: key("M")},
}
