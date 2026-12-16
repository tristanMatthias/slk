package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// TextBox frames a text field in a rounded border: blue while it has focus,
// dim otherwise, with its label set into the top edge. Everywhere you type
// (the reviews filter, every comment and reply) uses it, so they all look
// and behave alike. w is the box's full width; content is the field's view.
func TextBox(content string, w int, focused bool, label string) string {
	return TextBoxFoot(content, w, focused, label, "")
}

// TextBoxFoot is a TextBox with foot (styled already) at the right of its
// bottom edge.
func TextBoxFoot(content string, w int, focused bool, label, foot string) string {
	edge := FgS(Border)
	if focused {
		edge = FgS(Blue)
	}
	inner := max(1, w-4)
	top := "╭─"
	if label != "" {
		top += " " + ansi.Truncate(label, inner-2, "…") + " "
	}
	fill := max(0, w-1-lipgloss.Width(top))
	var b strings.Builder
	b.WriteString(edge.Render(top+strings.Repeat("─", fill)+"╮") + "\n")
	for line := range strings.SplitSeq(content, "\n") {
		line = ansi.Truncate(line, inner, "")
		pad := strings.Repeat(" ", max(0, inner-lipgloss.Width(line)))
		b.WriteString(edge.Render("│") + " " + line + pad + " " + edge.Render("│") + "\n")
	}
	if foot != "" && lipgloss.Width(foot)+6 <= w {
		fw := lipgloss.Width(foot)
		b.WriteString(edge.Render("╰"+strings.Repeat("─", max(0, w-fw-5))) + " " + foot + " " + edge.Render("─╯"))
	} else {
		b.WriteString(edge.Render("╰" + strings.Repeat("─", max(0, w-2)) + "╯"))
	}
	return b.String()
}

// TextBoxH is how many rows a TextBox adds around its content.
const TextBoxH = 2
