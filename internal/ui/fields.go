package ui

import (
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// Text fields in the palette's colours (bubbles' defaults pick their own).

// TextInput is a one-line field.
// Input is a one-line text field (see TextInput).
type Input = textinput.Model

func TextInput() Input {
	t := textinput.New()
	st := textinput.Styles{Cursor: textinput.CursorStyle{Color: Blue, Shape: tea.CursorBar, Blink: true}}
	for _, s := range []*textinput.StyleState{&st.Focused, &st.Blurred} {
		s.Text, s.Placeholder, s.Suggestion, s.Prompt = Plain, Dim, Dim, Accent
	}
	t.SetStyles(st)
	return t
}

// The terminal's colours, asked for at start: the background, the text
// colour, and the ANSI red, green and blue that tints are mixed from.
// Answers come back as messages for Answer.
var queried = []int{1, 2, 4}

// Query asks the terminal for its colours.
func Query() tea.Cmd {
	var osc strings.Builder
	for _, i := range queried {
		osc.WriteString("\x1b]4;" + strconv.Itoa(i) + ";?\x1b\\") // OSC 4: palette entry i
	}
	return tea.Batch(tea.RequestBackgroundColor, tea.RequestForegroundColor, tea.Raw(osc.String()))
}

// Answer takes in the terminal's reply to Query, reporting whether msg was
// one.
func Answer(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		SetBackground(msg.Color)
	case tea.ForegroundColorMsg:
		SetForeground(msg.Color)
	case uv.UnknownOscEvent: // "ESC ] 4 ; i ; rgb:rrrr/gggg/bbbb ST"
		body := strings.TrimPrefix(string(msg), "\x1b]")
		body = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(body, "\x07"), "\x1b\\"), "\x9c")
		parts := strings.SplitN(body, ";", 3)
		if len(parts) != 3 || parts[0] != "4" {
			return false
		}
		i, err := strconv.Atoi(parts[1])
		c := ansi.XParseColor(parts[2])
		if err != nil || c == nil {
			return false
		}
		SetANSI(i, c)
	default:
		return false
	}
	return true
}
