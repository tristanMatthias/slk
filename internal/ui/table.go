package ui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

// Table lays rows of T out in columns: the reviews, the checks. Declare the
// columns once; widths, the header, every row and the loading skeleton
// follow from them.
//
//	t := ui.Table[gh.PullRequest]{Columns: []ui.Column[gh.PullRequest]{
//		{Title: "#", Width: 6, Align: lipgloss.Right, Cell: …},
//		{Title: "TITLE", Cell: …}, // Width 0: takes what's left
//	}}
//	ws := t.Widths(w); t.Header(ws); t.Row(ws, pr, bg)
type Table[T any] struct {
	Columns []Column[T]
	Gap     int // between columns; 2 if 0
	MinFlex int // the flex column's least width before columns are shed; 36 if 0
}

type Column[T any] struct {
	Title string
	Width int // 0: flex, takes the space left over
	Align lipgloss.Position
	Shed  int // when it's narrow, columns go in Shed order (1 first); 0 never goes
	Cell  func(T) Line
}

func (t Table[T]) gap() int { return cmpOr(t.Gap, 2) }

func cmpOr(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}

// Widths fits the columns to w: fixed ones as declared, flex ones share
// the rest; a hidden column is -1.
func (t Table[T]) Widths(w int) []int {
	out := make([]int, len(t.Columns))
	used, flex := 0, 0
	for i, c := range t.Columns {
		out[i] = c.Width
		used += c.Width + t.gap()
		if c.Width == 0 {
			flex++
		}
	}
	for shed := 1; w-used < cmpOr(t.MinFlex, 36); shed++ {
		found := false
		for i, c := range t.Columns {
			if c.Shed == shed && out[i] > 0 {
				used -= out[i] + t.gap()
				out[i], found = -1, true
			}
		}
		if !found && shed > len(t.Columns) {
			break
		}
	}
	for i, c := range t.Columns {
		if c.Width == 0 {
			out[i] = max(8, (w-used)/max(1, flex))
		}
	}
	return out
}

// Header is the column titles.
func (t Table[T]) Header(ws []int) string {
	return t.line(ws, func(c Column[T]) Line { return L(S(c.Title, Dim.Bold(true))) }, nil)
}

// Row is one row, on bg.
func (t Table[T]) Row(ws []int, v T, bg color.Color) string {
	return t.line(ws, func(c Column[T]) Line {
		if c.Cell == nil {
			return nil
		}
		return c.Cell(v)
	}, bg)
}

// Skeleton is n placeholder rows while the table loads.
func (t Table[T]) Skeleton(ws []int, n, y int) []string { return SkelTable(ws, t.gap(), n, y) }

// At is the title of the column under x (from the table's left edge)
// when it's w wide, or "" in a gap.
func (t Table[T]) At(x, w int) string {
	at := 0
	for i, ws := range t.Widths(w) {
		if ws < 0 {
			continue
		}
		if x >= at && x < at+ws {
			return t.Columns[i].Title
		}
		at += ws + t.gap()
	}
	return ""
}

func (t Table[T]) line(ws []int, cell func(Column[T]) Line, bg color.Color) string {
	var b strings.Builder
	gap := L(Gap(t.gap())).Render(t.gap(), bg)
	for i, c := range t.Columns {
		if ws[i] < 0 {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(gap)
		}
		b.WriteString(cell(c).RenderAligned(ws[i], bg, c.Align))
	}
	return b.String()
}
