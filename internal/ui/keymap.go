package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Binding declares a key → action. The same table drives dispatch,
// enablement, the footer bar and the ? help overlay: there is no second
// source of truth.
//
//   - Help is the description; bindings without one are aliases (e.g. the
//     "k" half of a "j/k" pair) and stay out of the help.
//   - Label overrides how the keys are shown ("j/k", "1-5").
//   - Hidden keeps it out of the footer bar; it's still in the ? overlay.
//   - A binding with no Do only documents keys handled elsewhere.
//   - Shot names the screenshot of the state this key leads to (see Shot);
//     ShotType is typed after pressing it, e.g. a comment in the composer.
//   - Every binding with Help is a feature, and gets a page in the docs with
//     a screenshot and an animation (see Shot). Doc explains it, Icon is its
//     emoji in the docs' menu. Shot names the screenshot (default: the
//     package and Help, e.g. "diff-resolve"); ShotSetup is pressed first
//     to reach a state where the key applies (say, opening a filter so
//     "clear filter" can be shown); ShotThen is pressed after it and
//     ShotType typed, to show it in use (a range selected, then commented).
//     Featured is a one-line pitch: the feature is shown on the home page.
//
// A key can be a sequence, its keys separated by spaces ("] c", "z z"), and
// a binding with Count repeats when a count is typed first ("10j"); see
// HandleSeq.
type Binding[T any] struct {
	Key    Key // from K
	Count  bool
	Help   string
	Label  string
	Hidden bool
	When   func(T) bool
	Do     func(T) tea.Cmd
	// DoKey is Do for a binding that needs the key pressed (which of
	// K.Tabs.Jump's digits, say).
	DoKey     func(T, tea.KeyPressMsg) tea.Cmd
	Shot      string
	ShotSetup []string
	ShotThen  []string
	ShotType  string
	Doc       string
	Icon      string
	Featured  string
}

type Keymap[T any] []Binding[T]

func (k Keymap[T]) Handle(t T, msg tea.KeyPressMsg) (tea.Cmd, bool) {
	key := msg.String()
	for _, b := range k {
		if b.acts() && b.Key.Is(key) && b.enabled(t) {
			return b.run(t, msg), true
		}
	}
	return nil, false
}

// KeyState is what's been typed towards the next binding: a count (vim's
// "10" in "10j") and the first keys of a sequence ("]" of "] c"). N is the
// count the running binding was given, 0 if none: for bindings that use
// it themselves, like "42G" for line 42.
type KeyState struct {
	Count, N int
	Seq      []string
}

// Pending is what's been typed so far, for a status line ("10]").
func (st *KeyState) Pending() string {
	if st.Count == 0 && len(st.Seq) == 0 {
		return ""
	}
	s := strings.Join(st.Seq, "")
	if st.Count > 0 {
		s = strconv.Itoa(st.Count) + s
	}
	return s
}

func (st *KeyState) Reset() { st.Count, st.Seq = 0, nil }

// HandleSeq is Handle with counts (when counts is set, digits build one)
// and key sequences. A key that starts a sequence waits for the rest; one
// that fits nothing drops what was pending.
func (k Keymap[T]) HandleSeq(t T, st *KeyState, msg tea.KeyPressMsg, counts bool) (tea.Cmd, bool) {
	key := msg.String()
	if counts && len(st.Seq) == 0 && len(key) == 1 && key[0] >= '0' && key[0] <= '9' && (key != "0" || st.Count > 0) {
		st.Count = min(st.Count*10+int(key[0]-'0'), 99999)
		return nil, true
	}
	seq := append(slices.Clone(st.Seq), key)
	prefix := false
	for _, b := range k {
		if !b.acts() || !b.enabled(t) {
			continue
		}
		for _, bk := range b.Key {
			parts := strings.Fields(bk)
			if bk == " " {
				parts = []string{" "}
			}
			switch {
			case slices.Equal(parts, seq):
				n := st.Count
				st.Reset()
				st.N = n
				defer func() { st.N = 0 }()
				if !b.Count || n <= 1 {
					return b.run(t, msg), true
				}
				var cmds []tea.Cmd
				for range n {
					cmds = append(cmds, b.run(t, msg))
				}
				return tea.Batch(cmds...), true
			case len(parts) > len(seq) && slices.Equal(parts[:len(seq)], seq):
				prefix = true
			}
		}
	}
	if prefix {
		st.Seq = seq
		return nil, true
	}
	if len(st.Seq) > 0 { // a sequence that went nowhere: try the key on its own
		st.Reset()
		return k.HandleSeq(t, st, msg, counts)
	}
	had := st.Count > 0
	st.Reset()
	return nil, had
}

// Section registers the keymap's documented bindings as one help section.
func (k Keymap[T]) Section(t T, title string) HelpSection {
	s := HelpSection{Title: title}
	for _, b := range k {
		if b.Help == "" {
			continue
		}
		label := b.Label
		if label == "" {
			label = b.Key.Label()
		}
		s.Items = append(s.Items, HelpItem{Key: label, Desc: b.Help, Bar: !b.Hidden, Off: !b.enabled(t)})
	}
	return s
}

// Shots lists every documented binding (one with Help) as a shot, bound
// to t.
func (k Keymap[T]) Shots(t T) []Shot {
	var out []Shot
	pkg := PkgOf(t)
	for _, b := range k {
		if b.Help == "" {
			continue
		}
		name := b.Shot
		if name == "" {
			name = Slug(pkg[strings.LastIndex(pkg, "/")+1:] + " " + b.Help)
		}
		label := b.Label
		if label == "" {
			label = b.Key.Label()
		}
		s := Shot{Name: name, Title: b.Help, Doc: b.Doc, Icon: b.Icon, KeyLabel: label, Pkg: pkg,
			Before: b.ShotSetup, Keys: append(b.Key.Press(), b.ShotThen...), Type: b.ShotType, Auto: b.Shot == "", Featured: b.Featured}
		if b.When != nil {
			s.Ready = func() bool { return b.When(t) }
		}
		out = append(out, s)
	}
	return out
}

func (b Binding[T]) acts() bool { return b.Do != nil || b.DoKey != nil }

func (b Binding[T]) run(t T, msg tea.KeyPressMsg) tea.Cmd {
	if b.DoKey != nil {
		return b.DoKey(t, msg)
	}
	return b.Do(t)
}

func (b Binding[T]) enabled(t T) bool { return b.When == nil || b.When(t) }

var keyGlyphs = map[string]string{
	"up": "↑", "down": "↓", "left": "←", "right": "→", "enter": "⏎",
	"esc": "esc", "tab": "⇥", "shift+tab": "⇤", "space": "space", "pgup": "⇞", "pgdown": "⇟",
}

func PrettyKey(k string) string {
	if g, ok := keyGlyphs[k]; ok {
		return g
	}
	return strings.NewReplacer(" ", "", "ctrl+", "^", "alt+", "⌥", "super+", "⌘", "shift+", "⇧").Replace(k)
}

// HelpLine renders as many help items as fit in width.
func HelpLine(items []HelpItem, width int) Line {
	var l Line
	used := 0
	for i, it := range items {
		w := len([]rune(it.Key)) + len([]rune(it.Desc)) + 3
		if used+w > width {
			break
		}
		if i > 0 {
			l = append(l, S(" · ", FgS(Border)))
		}
		l = append(l, S(it.Key, FgS(Blue).Bold(true)), S(" "+it.Desc, Dim))
		used += w
	}
	return l
}

// Claims is the keys this keymap always takes: those of bindings that act
// and have no When. Whatever comes after it never sees them.
func (k Keymap[T]) Claims() []Key {
	var out []Key
	for _, b := range k {
		if b.acts() && b.When == nil {
			out = append(out, b.Key)
		}
	}
	return out
}

// Dead lists bindings that can never run: every one of their keys is
// taken first, by an earlier binding that always acts or by taken (keys
// handled before this keymap: the app's own, a pane's).
func (k Keymap[T]) Dead(taken ...Key) []string {
	claimed := map[string]bool{}
	for _, t := range taken {
		for _, s := range t {
			claimed[s] = true
		}
	}
	var dead []string
	for _, b := range k {
		if !b.acts() {
			continue
		}
		live := false
		for _, s := range b.Key {
			live = live || !claimed[s]
		}
		if !live {
			dead = append(dead, fmt.Sprintf("%v (%s)", []string(b.Key), cmp.Or(b.Help, b.Label, "alias")))
		}
		if b.When == nil {
			for _, s := range b.Key {
				claimed[s] = true
			}
		}
	}
	return dead
}
