package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"charm.land/lipgloss/v2"
)

// HelpItem is one documented key.
type HelpItem struct {
	Key, Desc string
	Bar       bool // also shown in the footer bar
	Off       bool // not available right now (e.g. "resolve" off a thread)
}

// HelpSection is a titled group of keys. Screens describe their keys as
// sections (usually straight from a Keymap); the footer bar and the ? overlay
// are both derived from them.
type HelpSection struct {
	Title string
	Items []HelpItem
}

// Bar is what fits the footer: the sections' bar items that apply right now.
func Bar(sections []HelpSection) []HelpItem {
	var out []HelpItem
	for _, s := range sections {
		for _, it := range s.Items {
			if it.Bar && !it.Off {
				out = append(out, it)
			}
		}
	}
	return out
}

// merge folds sections with the same title together, keeping first-seen order.
func merge(sections []HelpSection) []HelpSection {
	var out []HelpSection
	at := map[string]int{}
	for _, s := range sections {
		if len(s.Items) == 0 {
			continue
		}
		if i, ok := at[s.Title]; ok {
			out[i].Items = append(out[i].Items, s.Items...)
			continue
		}
		at[s.Title] = len(out)
		out = append(out, HelpSection{s.Title, append([]HelpItem(nil), s.Items...)})
	}
	return out
}

// HelpView renders the ? overlay: sections packed into as many columns as
// fit, in a box. Keys that don't apply right now are dimmed.
// Help is the ? overlay: every key the screen knows. "/" filters it as
// you type; esc clears the filter, then closes.
type Help struct {
	Open   bool
	filter Search
}

func NewHelp() Help { return Help{filter: NewSearch("filter", "filter keys…")} }

// Show opens it, unfiltered.
func (h *Help) Show() { h.Open = true; h.filter.Clear() }

// Update takes a key while it's open. It's modal: every key is its own.
func (h *Help) Update(msg tea.KeyPressMsg) tea.Cmd {
	switch {
	case h.filter.Typing():
		cmd, _ := h.filter.Update(msg)
		return cmd
	case K.List.Search.Matches(msg):
		return h.filter.Open()
	case K.Nav.Cancel.Matches(msg) && h.filter.Query() != "":
		h.filter.Clear()
	case K.Help.Close.Matches(msg):
		h.Open = false
	}
	return nil
}

// View is the overlay for the screen called title.
func (h *Help) View(title string, sections []HelpSection, w, ht int) string {
	if q := h.filter.Query(); q != "" {
		var kept []HelpSection
		for _, s := range sections {
			var items []HelpItem
			for _, it := range s.Items {
				if h.filter.Match(it.Key, it.Desc, s.Title) {
					items = append(items, it)
				}
			}
			if len(items) > 0 {
				kept = append(kept, HelpSection{Title: s.Title, Items: items})
			}
		}
		sections = kept
	}
	return HelpView(title, sections, w, ht, &h.filter)
}

func HelpView(title string, sections []HelpSection, w, h int, filter ...*Search) string {
	const gap = 4
	var blocks []string
	for _, s := range merge(sections) {
		kw := 0
		for _, it := range s.Items {
			kw = max(kw, lipgloss.Width(it.Key))
		}
		lines := []string{FgS(Magenta).Bold(true).Render(s.Title)}
		for _, it := range s.Items {
			key, desc := FgS(Blue).Bold(true), Soft
			if it.Off {
				key, desc = Dim, Dim
			}
			pad := strings.Repeat(" ", kw-lipgloss.Width(it.Key))
			line := "  " + pad + key.Render(it.Key) + "  " + desc.Render(it.Desc)
			if len(filter) > 0 && filter[0] != nil {
				line = filter[0].Paint(line)
			}
			lines = append(lines, line)
		}
		blocks = append(blocks, strings.Join(lines, "\n"))
	}

	// pack blocks top-to-bottom into balanced columns (up to 3), never taller
	// than the screen allows
	total, tallest := 0, 0
	for _, b := range blocks {
		total += lipgloss.Height(b) + 1
		tallest = max(tallest, lipgloss.Height(b)+1)
	}
	ncols := min(3, len(blocks))
	maxH := max(tallest, (total+ncols-1)/max(1, ncols))
	if room := h - 8; room > 8 {
		maxH = min(maxH, room)
	}
	var cols [][]string
	colH := 0
	for _, b := range blocks {
		bh := lipgloss.Height(b) + 1
		if len(cols) == 0 || colH+bh > maxH {
			cols, colH = append(cols, nil), 0
		}
		cols[len(cols)-1] = append(cols[len(cols)-1], b)
		colH += bh
	}
	var rendered []string
	for i, c := range cols {
		col := lipgloss.JoinVertical(lipgloss.Left, strings.Join(c, "\n\n"))
		if i > 0 {
			col = lipgloss.NewStyle().PaddingLeft(gap).Render(col)
		}
		rendered = append(rendered, col)
	}
	body := lipgloss.JoinHorizontal(lipgloss.Top, rendered...)
	head := L(S("⌨  ", FgS(Yellow)), S("Keyboard shortcuts", Title), S(" · "+title, Dim))
	if len(blocks) == 0 {
		body = Dim.Render("no keys match")
	}
	key := FgS(Blue).Bold(true)
	foot := L(S("dimmed: not available here", Dim), S("  ·  ", FgS(Border)), S(K.List.Search.Label(), key), S(" filter", Dim), S("  ·  ", FgS(Border)),
		S(K.App.Help.Label(), key), S(" or ", Dim), S(K.Nav.Cancel.Label(), key), S(" close", Dim))
	inner := min(w-6, max(lipgloss.Width(body), head.Width(), foot.Width()))
	lines := []string{head.Render(inner, nil), "", body, ""}
	if len(filter) > 0 && filter[0].Shown() {
		filter[0].SetWidth(inner)
		lines = append(lines, filter[0].View(inner))
	}
	return Panel{Edge: Blue, PadX: 2, PadY: 1}.Render(append(lines, foot.Render(inner, nil)), inner+6)
}

// OffBar is a section that's only in the ? overlay, not the footer: the
// keys of a pane that isn't the one you're in.
func OffBar(s HelpSection) HelpSection {
	items := make([]HelpItem, len(s.Items))
	for i, it := range s.Items {
		it.Bar = false
		items[i] = it
	}
	s.Items = items
	return s
}
