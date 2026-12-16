package ui

import (
	"reflect"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Shot is a state of the app worth a screenshot. Shots are declared next to
// what they show (a key binding's Shot field, a tab's, a filter's), and the
// screenshot tool (internal/tools/docs) walks them all: it opens the
// screen, moves the cursor until Ready, presses Keys, types Type, and
// captures the frame. Before is pressed first, e.g. to reach a pane. Opening a new screen is followed, so its own shots are
// found too.
type Shot struct {
	Name     string      // file name, e.g. "reviews-filter"; unique across the app
	Title    string      // short name of the feature, e.g. "filter"
	Doc      string      // the feature's documentation (markdown)
	Icon     string      // its emoji in the docs
	Featured string      // a one-line pitch, for the home page; empty for most
	Auto     bool        // named by default, not by a Shot tag: may not change the screen (quit, refresh)
	KeyLabel string      // the key as shown in help, e.g. "/" or "1-5"
	Pkg      string      // the package declaring it, e.g. "pullrequest/diff": where its docs go
	Before   []string    // pressed first, from the screen's resting state
	Ready    func() bool // nil, or the state Keys need; the cursor moves down until it holds
	Keys     []string    // then pressed
	Type     string      // then typed (a filter, a comment)
	Msg      tea.Msg     // sent instead of keys, for states no key reaches
}

// PkgOf is the package that declares v's type, relative to internal/, e.g.
// "pullrequest/diff". Docs are filed by it, so they mirror the code.
func PkgOf(v any) string {
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	_, rel, _ := strings.Cut(t.PkgPath(), "/internal/")
	return rel
}

// Slug makes a shot name from words: "Diff top / bottom" → "diff-top-bottom".
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
	}
	return b.String()
}

// Named returns shots with prefix added to their default names, for a
// second keymap in the same package (e.g. the conversation's reader).
func Named(shots []Shot, prefix string) []Shot {
	out := make([]Shot, len(shots))
	for i, s := range shots {
		if s.Auto {
			pkg := s.Pkg[strings.LastIndex(s.Pkg, "/")+1:]
			s.Name = Slug(pkg + " " + prefix + " " + s.Name[len(pkg)+1:])
		}
		out[i] = s
	}
	return out
}

// Shooter is a screen (or pane) that declares shots.
type Shooter interface{ Shots() []Shot }

// Prefixed returns shots with keys prepended, for a pane reached through
// its parent (e.g. a tab key).
func Prefixed(shots []Shot, keys ...string) []Shot {
	out := make([]Shot, len(shots))
	for i, s := range shots {
		s.Before = append(append([]string(nil), keys...), s.Before...)
		out[i] = s
	}
	return out
}

// Repeat is key pressed n times.
func Repeat(key string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = key
	}
	return out
}
