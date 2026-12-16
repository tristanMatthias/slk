package ui

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"charm.land/lipgloss/v2"
)

// Canvas is a screen's empty base layer, h lines tall, for its parts to be
// placed on.
func Canvas(h int) *lipgloss.Layer { return lipgloss.NewLayer(strings.Repeat("\n", max(0, h-1))) }

// Raw is text with no style of its own: emoji, spacing.
func Raw(text string) Seg { return S(text, lipgloss.NewStyle()) }

// Plural is "1 message", "3 messages".
func Plural(n int, noun string) string {
	if n != 1 {
		switch {
		case strings.HasSuffix(noun, "y") && !strings.HasSuffix(noun, "ey"):
			noun = noun[:len(noun)-1] + "ie"
		case strings.HasSuffix(noun, "ch"), strings.HasSuffix(noun, "sh"), strings.HasSuffix(noun, "s"), strings.HasSuffix(noun, "x"):
			noun += "e"
		}
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

// OpenInBrowser is replaced in tests.
var OpenInBrowser = func(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
	return exec.Command("xdg-open", url).Start()
}

func openInBrowser(url string) error { return OpenInBrowser(url) }
