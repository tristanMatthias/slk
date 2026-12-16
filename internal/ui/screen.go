package ui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Screen is a full-body view on the navigation stack.
type Screen interface {
	Init() tea.Cmd
	Update(tea.Msg) tea.Cmd
	SetSize(w, h int)
	// View returns the body as a layer tree. Layers tagged with Zone IDs
	// become mouse targets; the root resolves hits and sends ClickMsg/WheelMsg.
	View() *lipgloss.Layer
	Help() []HelpSection
	Crumb() string
	Typing() bool // a text field has focus: don't steal global keys
}

// Immersive is a Screen that can have the whole terminal to itself: while
// Zen is true the app draws none of its own header and footer, and the
// screen is sized to match.
type Immersive interface{ Zen() bool }

// Hoverer is a Screen with something that follows the mouse. While Hovers
// is true it's told which of its cells the mouse is over. That doesn't
// redraw it: it's for what's already moving.
type Hoverer interface {
	Hovers() bool
	Hover(x, y int)
}

// Router is a Screen that says where in it you are, like its open tab.
// Route has the rest.
type Router interface{ Route() string }

// Route is where you are: the package of what's on screen, like "chats".
func Route(s Screen) string {
	if r, ok := s.(Router); ok {
		return r.Route()
	}
	return PkgOf(s)
}

// OpenMsg asks the app to show a message where it was said: its
// conversation on the conversations page, or its thread if Thread is set.
// Without TS it's the conversation.
type OpenMsg struct{ Channel, TS, Thread string }

type (
	PushMsg  struct{ Screen Screen }
	PopMsg   struct{}
	ToastMsg struct {
		Text string
		Err  bool
	}
)

func Push(s Screen) tea.Cmd { return Emit(PushMsg{s}) }
func Pop() tea.Cmd          { return Emit(PopMsg{}) }
func Toast(text string) tea.Cmd {
	return Emit(ToastMsg{Text: text})
}
func Fail(err error) tea.Cmd   { return Emit(ToastMsg{Text: err.Error(), Err: true}) }
func Emit(msg tea.Msg) tea.Cmd { return func() tea.Msg { return msg } }

// ---- mouse zones ----

// Zone builds a hit-test ID like "row#12".
func Zone(kind string, idx int) string { return kind + "#" + strconv.Itoa(idx) }

func ParseZone(id string) (string, int) {
	kind, n, _ := strings.Cut(id, "#")
	i, _ := strconv.Atoi(n)
	return kind, i
}

// ClickMsg / WheelMsg are mouse events already resolved to a zone. X/Y are
// relative to the zone's top-left corner.
type ClickMsg struct {
	Kind   string
	Index  int
	X, Y   int
	Double bool
}

type WheelMsg struct {
	Kind  string
	Index int
	X, Y  int
	Delta int // +down / -up
}
