package ui

import (
	"fmt"
	"image/color"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	emoji "github.com/yuin/goldmark-emoji"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// Markdown draws GitHub's markdown as lines, in the palette: headings,
// lists, tasks and how many are done, tables, alerts, highlighted code,
// suggested changes as a diff, and links you can click. It knows nothing
// about where it's shown: anything with a width can use it.
//
//	ui.Markdown{Repo: pr.RepoURL()}.Lines(comment.Body, w)
//
// For text whose sections fold and tasks tick, see MarkdownView.
type Markdown struct {
	// Repo is the repository's URL (https://github.com/acme/api), which
	// #12, commits and relative links are in. They're plain text without.
	Repo string
	// Path is the file the text is about, if any, and Was its lines there
	// now: a suggested change is shown as a diff between them and it.
	Path string
	Was  []string
	// Folds is which <details> you've flipped from how they start, by
	// MarkdownPart.Key. Nil draws them all open, where nothing could open
	// one.
	Folds Folds
	// Focus is the Src of the part that's selected, 0 for none.
	Focus int
}

// A MarkdownPart is something in a text that can be acted on: a task to
// tick, or a section to open.
type MarkdownPart struct {
	Task  bool   // a task; else a <details>
	On    bool   // ticked, or open
	Line  int    // where it was drawn
	Src   int    // the line of the source it's on, from 1
	Label string // a task's text, as written
}

// Key names the part, for Folds.
func (p MarkdownPart) Key() string { return foldID(p.Src) }

func foldID(src int) string { return "details:" + strconv.Itoa(src) }

// MarkdownText is a text as drawn.
type MarkdownText struct {
	Lines []string
	Parts []MarkdownPart
}

// Lines is the text at width w: none if there's nothing to see in it.
func (m Markdown) Lines(src string, w int) []string { return m.Render(src, w).Lines }

type markdownKey struct {
	src, repo, path, was, folds string
	w, focus                    int
	static                      bool
	theme                       int64
}

// drawn remembers texts: they're asked for on every frame.
var drawn = struct {
	sync.Mutex
	texts map[markdownKey]MarkdownText
}{texts: map[markdownKey]MarkdownText{}}

// Render is the text at width w, and its parts.
func (m Markdown) Render(src string, w int) MarkdownText {
	w = max(w, 12)
	var folds []string
	for _, k := range slices.Sorted(maps.Keys(m.Folds)) {
		if m.Folds[k] {
			folds = append(folds, k)
		}
	}
	key := markdownKey{src, m.Repo, m.Path, strings.Join(m.Was, "\n"), strings.Join(folds, " "), w, m.Focus, m.Folds == nil, ThemeVersion.Load()}
	drawn.Lock()
	defer drawn.Unlock()
	if t, ok := drawn.texts[key]; ok {
		return t
	}
	if len(drawn.texts) > 1000 {
		clear(drawn.texts)
	}
	d := &mdDoc{Markdown: m}
	var out MarkdownText
	for _, l := range d.render(src, w) {
		var bg color.Color
		if l.part != nil {
			p := *l.part
			p.Line = len(out.Lines)
			out.Parts = append(out.Parts, p)
			if p.Src == m.Focus {
				bg = BgSelect
			}
		}
		out.Lines = append(out.Lines, l.Render(w, bg))
	}
	drawn.texts[key] = out
	return out
}

// ---- sections ----

// mdDeepest is how far anything is nested before the rest is left out:
// past it there'd be no room, and a text could be made to take forever.
const mdDeepest = 12

// mdSection is a run of markdown, or a <details>. They're split before
// parsing: to markdown a <details> is two scraps of HTML with nothing to
// say that what's between them belongs to it.
type mdSection struct {
	text    string
	line    int // the source line it starts on, from 0
	details bool
	open    bool
	summary string
	body    []mdSection
}

var (
	detailsTag = regexp.MustCompile(`(?i)<details\b[^>]*>|</details\s*>`)
	detailsIs  = regexp.MustCompile(`(?i)^<details\b[^>]*\sopen\b`)
	summaryTag = regexp.MustCompile(`(?is)^\s*<summary\b[^>]*>(.*?)</summary\s*>`)
	hidden     = regexp.MustCompile("(?s)<!--.*?-->|`[^`\n]+`")
	fenceLine  = regexp.MustCompile("^[ \t>]*(```+|~~~+)(.*)$")
)

// masked is src with its code and comments blanked out, byte for byte, for
// finding tags that are tags.
func masked(src string) string {
	blank := func(s string) string { return strings.Repeat("x", len(s)) }
	lines := strings.Split(src, "\n")
	open := "" // the fence we're inside
	for i, l := range lines {
		f := fenceLine.FindStringSubmatch(l)
		switch {
		case open == "" && f != nil && !strings.Contains(f[2], "`"):
			open = f[1]
		case open == "":
			continue
		case f != nil && strings.HasPrefix(f[1], open) && strings.TrimSpace(f[2]) == "":
			open = ""
		}
		lines[i] = blank(l)
	}
	return hidden.ReplaceAllStringFunc(strings.Join(lines, "\n"), func(s string) string {
		parts := strings.Split(s, "\n") // lines stay lines
		for i := range parts {
			parts[i] = blank(parts[i])
		}
		return strings.Join(parts, "\n")
	})
}

// sections splits a text into its <details> and what's around them.
func sections(src string) []mdSection {
	type frame struct {
		out    []mdSection
		indent int
		mdSection
	}
	stack := []frame{{}}
	top := func() *frame { return &stack[len(stack)-1] }
	mask, at := masked(src), 0
	add := func(to int) {
		f := top()
		if s := dedent(src[at:to], f.indent); strings.TrimSpace(s) != "" {
			f.out = append(f.out, mdSection{text: s, line: strings.Count(src[:at], "\n")})
		}
	}
	shut := func() {
		f := *top()
		f.body = f.out
		stack = stack[:len(stack)-1]
		top().out = append(top().out, f.mdSection)
	}
	deep := 0 // open ones that are nested too far to draw
	for _, t := range detailsTag.FindAllStringIndex(mask, -1) {
		tag := src[t[0]:t[1]]
		if t[0] < at {
			continue
		}
		if strings.HasPrefix(tag, "</") {
			if deep > 0 {
				deep--
			} else if len(stack) > 1 {
				add(t[0])
				at = t[1]
				shut()
			}
			continue
		}
		before := src[strings.LastIndexByte(src[:t[0]], '\n')+1 : t[0]]
		if s := strings.TrimSpace(before); s != "" && !strings.HasSuffix(s, ">") || strings.HasPrefix(s, ">") {
			continue // in the middle of a line, or in a quote
		}
		if len(stack) > mdDeepest {
			deep++
			continue
		}
		add(t[0])
		at = t[1]
		f := frame{indent: len(before) - len(strings.TrimLeft(before, " ")), mdSection: mdSection{
			details: true, open: detailsIs.MatchString(tag), line: strings.Count(src[:t[0]], "\n"), summary: "Details",
		}}
		if s := summaryTag.FindStringSubmatchIndex(src[at:]); s != nil {
			f.summary = src[at+s[2] : at+s[3]]
			at += s[1]
		}
		stack = append(stack, f)
	}
	add(len(src))
	at = len(src)
	for len(stack) > 1 { // never closed
		shut()
	}
	return stack[0].out
}

// dedent takes up to n spaces off the start of each line.
func dedent(s string, n int) string {
	if n == 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = l[min(n, len(l)-len(strings.TrimLeft(l, " "))):]
	}
	return strings.Join(lines, "\n")
}

// ---- tasks ----

var taskLine = regexp.MustCompile(`^((?:[ \t>]|[-*+][ \t]|\d+[.)][ \t])*\[)([ xX])(\][ \t]+)(.*)$`)

// SetTask ticks a task in a text, or unticks it, changing nothing else. The
// task is the one on the line it was on; if the text has changed since, the
// one line that reads the same. It's false if there's no telling.
func SetTask(src string, p MarkdownPart, on bool) (string, bool) {
	lines := strings.Split(src, "\n")
	var same []int // lines that read as it did
	for i, l := range lines {
		if m := taskLine.FindStringSubmatch(strings.TrimRight(l, "\r")); m != nil && strings.TrimSpace(m[4]) == p.Label {
			same = append(same, i)
		}
	}
	at := p.Src - 1
	if !slices.Contains(same, at) {
		if len(same) != 1 {
			return src, false
		}
		at = same[0]
	}
	mark := map[bool]string{true: "x", false: " "}[on]
	lines[at] = taskLine.ReplaceAllString(lines[at], "${1}"+mark+"${3}${4}")
	return strings.Join(lines, "\n"), true
}

// ---- blocks ----

// mdParser reads GitHub's flavour.
var mdParser = goldmark.New(goldmark.WithExtensions(extension.GFM, extension.Footnote, emoji.Emoji)).Parser()

// mdLine is a line, and the part that's on it.
type mdLine struct {
	Line
	part *MarkdownPart
}

func plainMD(ls []Line) []mdLine {
	out := make([]mdLine, len(ls))
	for i, l := range ls {
		out[i] = mdLine{Line: l}
	}
	return out
}

// prefix puts first before the first line and rest before the others.
func prefix(ls []mdLine, first, rest Line) []mdLine {
	for i := range ls {
		p := rest
		if i == 0 {
			p = first
		}
		ls[i].Line = append(slices.Clone(p), ls[i].Line...)
	}
	return ls
}

// mdDoc draws one text.
type mdDoc struct {
	Markdown
	source      []string // as written
	done, tasks int
	counted     bool // the progress bar has been drawn

	src  []byte // of the section being drawn
	line int    // where that starts
	deep int    // how far into its blocks
}

func (d *mdDoc) render(src string, w int) []mdLine {
	d.source = strings.Split(src, "\n")
	src = printable(strings.ReplaceAll(src, "\r\n", "\n"))
	secs := sections(src)

	// links are defined anywhere in the text, and used in any section
	var refs []parser.Reference
	if len(secs) > 1 || len(secs) == 1 && secs[0].details {
		ctx := parser.NewContext()
		mdParser.Parse(text.NewReader([]byte(src)), parser.WithContext(ctx))
		refs = ctx.References()
	}
	type parsed struct {
		mdSection
		node ast.Node
		in   []parsed
	}
	var parse func([]mdSection) []parsed
	parse = func(secs []mdSection) (out []parsed) {
		for _, s := range secs {
			p := parsed{mdSection: s}
			if s.details {
				p.in = parse(s.body)
			} else {
				ctx := parser.NewContext()
				for _, r := range refs {
					ctx.AddReference(r)
				}
				p.node = mdParser.Parse(text.NewReader([]byte(s.text)), parser.WithContext(ctx))
				_ = ast.Walk(p.node, func(n ast.Node, in bool) (ast.WalkStatus, error) {
					if t, ok := n.(*east.TaskCheckBox); ok && in {
						d.tasks++
						if t.IsChecked {
							d.done++
						}
					}
					return ast.WalkContinue, nil
				})
			}
			out = append(out, p)
		}
		return out
	}
	var draw func([]parsed, int) []mdLine
	draw = func(secs []parsed, w int) []mdLine {
		var out [][]mdLine
		for _, s := range secs {
			if !s.details {
				d.src, d.line = []byte(s.text), s.line
				out = append(out, d.children(s.node, w, Plain)...)
				continue
			}
			p := &MarkdownPart{Src: s.line + 1}
			p.On = d.Folds == nil || s.open != d.Folds[p.Key()]
			sum := d.inline()
			sum.html(s.summary, Bold, false)
			if len(sum.segs) == 0 {
				sum.add("Details", Bold, "")
			}
			head := prefix(plainMD(wrap(sum.segs, w-2)), L(Fold(!p.On)), L(Gap(2)))
			if d.Folds != nil {
				head[0].part = p
			}
			if p.On {
				if body := draw(s.in, w-2); len(body) > 0 {
					head = append(append(head, mdLine{}), prefix(body, L(Gap(2)), L(Gap(2)))...)
				}
			}
			out = append(out, head)
		}
		return spaced(out)
	}
	return draw(parse(secs), w)
}

// spaced joins blocks with a blank line between them.
func spaced(blocks [][]mdLine) []mdLine {
	var out []mdLine
	for _, b := range blocks {
		if len(b) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, mdLine{})
		}
		out = append(out, b...)
	}
	return out
}

func (d *mdDoc) children(n ast.Node, w int, st lipgloss.Style) [][]mdLine {
	var out [][]mdLine
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		out = append(out, d.block(c, w, st))
	}
	return out
}

func (d *mdDoc) block(n ast.Node, w int, st lipgloss.Style) []mdLine {
	if d.deep >= mdDeepest {
		return plainMD([]Line{L(S("…", Dim))})
	}
	d.deep++
	defer func() { d.deep-- }()
	w = max(w, 8)
	switch n := n.(type) {
	case *ast.Heading:
		return d.heading(n, w)
	case *ast.Paragraph, *ast.TextBlock:
		return plainMD(wrap(d.text(n, st), w))
	case *ast.ThematicBreak:
		return plainMD([]Line{L(S(strings.Repeat("─", w), FgS(Border)))})
	case *ast.List:
		return d.list(n, w, st)
	case *ast.Blockquote:
		return d.quote(n, w)
	case *ast.FencedCodeBlock:
		info := ""
		if n.Info != nil {
			info = string(n.Info.Value(d.src))
		}
		return plainMD(d.code(info, string(n.Lines().Value(d.src)), w))
	case *ast.CodeBlock:
		return plainMD(d.code("", string(n.Lines().Value(d.src)), w))
	case *ast.HTMLBlock:
		raw := string(n.Lines().Value(d.src))
		if n.HasClosure() {
			raw += string(n.ClosureLine.Value(d.src))
		}
		in := d.inline()
		in.html(raw, st, true)
		return plainMD(wrap(in.segs, w))
	case *east.Table:
		return plainMD(d.table(n, w, st))
	case *east.FootnoteList:
		var out []mdLine
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if f, ok := c.(*east.Footnote); ok {
				mark := L(S(fmt.Sprintf("[%d] ", f.Index), FgS(Teal)))
				out = append(out, prefix(spaced(d.children(f, w-mark.Width(), Soft)), mark, L(Gap(mark.Width())))...)
			}
		}
		return out
	}
	return spaced(d.children(n, w, st))
}

// heading runs a rule out from the top two levels, heavier for the first.
func (d *mdDoc) heading(n *ast.Heading, w int) []mdLine {
	st, rule := Accent, ""
	switch {
	case n.Level == 1:
		rule = "━"
	case n.Level == 2:
		rule = "─"
	case n.Level > 3:
		st = Bold
	}
	ls := wrap(d.text(n, st), w)
	if len(ls) == 0 {
		return nil
	}
	last := len(ls) - 1
	if room := w - ls[last].Width() - 1; rule != "" && room > 0 {
		ls[last] = append(ls[last], S(" "+strings.Repeat(rule, room), FgS(Border)))
	}
	return plainMD(ls)
}

var bullets = []string{"•", "◦", "▪"}

func (d *mdDoc) list(n *ast.List, w int, st lipgloss.Style) []mdLine {
	depth := 0
	for p := n.Parent(); p != nil; p = p.Parent() {
		if _, ok := p.(*ast.List); ok {
			depth++
		}
	}
	numW := len(strconv.Itoa(n.Start + n.ChildCount() - 1))
	var items [][]mdLine
	tasks, num := false, n.Start
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		mark := L(S(bullets[min(depth, len(bullets)-1)]+" ", FgS(Blue)))
		if n.IsOrdered() {
			mark = L(S(fmt.Sprintf("%*d. ", numW, num), FgS(Blue)))
			num++
		}
		ist := st
		part, isTask := d.task(c)
		if isTask {
			tasks = true
			mark = L(S("☐ ", Soft))
			if part.On {
				mark, ist = L(S("☑ ", FgS(Green))), Dim
			}
		}
		ls := d.item(c, w-mark.Width(), st, ist)
		if len(ls) == 0 {
			ls = []mdLine{{}}
		}
		if isTask && part.Src > 0 {
			ls[0].part = part
		}
		items = append(items, prefix(ls, mark, L(Gap(mark.Width()))))
	}
	var out []mdLine
	if tasks && !d.counted && d.tasks > 1 {
		d.counted = true
		bar := Progress([]Part{{N: d.done, Color: Green}, {N: d.tasks - d.done, Color: Border}}, min(20, max(4, w-14)))
		out = append(out, mdLine{Line: append(bar, S(fmt.Sprintf("  %d of %d done", d.done, d.tasks), Dim))})
	}
	if !n.IsTight {
		return append(out, spaced(items)...)
	}
	return append(out, slices.Concat(items...)...)
}

// item is a list item's blocks: its own text in first, a done task's
// faded, and what's under it as usual. A list in it follows straight on.
func (d *mdDoc) item(n ast.Node, w int, st, first lipgloss.Style) []mdLine {
	var out []mdLine
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		is := st
		if c == n.FirstChild() {
			is = first
		}
		b := d.block(c, w, is)
		if _, list := c.(*ast.List); len(b) > 0 && len(out) > 0 && !list {
			out = append(out, mdLine{})
		}
		out = append(out, b...)
	}
	return out
}

// task is whether a list item is one. Its Src is 0 if it can't be ticked.
func (d *mdDoc) task(item ast.Node) (*MarkdownPart, bool) {
	t := item.FirstChild()
	if t == nil {
		return nil, false
	}
	box, ok := t.FirstChild().(*east.TaskCheckBox)
	if !ok || t.Lines().Len() == 0 {
		return nil, false
	}
	p := &MarkdownPart{Task: true, On: box.IsChecked}
	at := d.line + strings.Count(string(d.src[:t.Lines().At(0).Start]), "\n")
	if at < len(d.source) {
		if m := taskLine.FindStringSubmatch(strings.TrimRight(d.source[at], "\r")); m != nil {
			p.Src, p.Label = at+1, strings.TrimSpace(m[4])
		}
	}
	return p, true
}

// alerts are GitHub's coloured quotes: > [!NOTE].
var alerts = map[string]struct {
	icon, title string
	color       color.Color
}{
	"[!NOTE]":      {"ℹ", "Note", Blue},
	"[!TIP]":       {"✦", "Tip", Green},
	"[!IMPORTANT]": {"!", "Important", Magenta},
	"[!WARNING]":   {"⚠", "Warning", Yellow},
	"[!CAUTION]":   {"⚠", "Caution", Red},
}

func (d *mdDoc) quote(n *ast.Blockquote, w int) []mdLine {
	p, ok := n.FirstChild().(*ast.Paragraph)
	if ok && p.Lines().Len() > 0 {
		l := p.Lines().At(0)
		if a, ok := alerts[strings.ToUpper(strings.TrimSpace(string(l.Value(d.src))))]; ok {
			for c := p.FirstChild(); c != nil; { // its first line is the title
				next := c.NextSibling()
				t, is := c.(*ast.Text)
				p.RemoveChild(p, c)
				if is && (t.SoftLineBreak() || t.HardLineBreak()) {
					break
				}
				c = next
			}
			bar := L(S("▌ ", FgS(a.color)))
			out := []mdLine{{Line: L(S(a.icon+" "+a.title, FgS(a.color).Bold(true)))}}
			return prefix(append(out, spaced(d.children(n, w-2, Plain))...), bar, bar)
		}
	}
	bar := L(S("│ ", FgS(Border)))
	return prefix(spaced(d.children(n, w-2, Soft)), bar, bar)
}

// code is a block of it on a panel, highlighted, its language in the
// corner. Lines too long for it carry on underneath.
func (d *mdDoc) code(info, src string, w int) []Line {
	name, _, _ := strings.Cut(strings.TrimSpace(info), " ")
	name = strings.ToLower(strings.Trim(name, "{}."))
	lines := strings.Split(strings.TrimRight(src, "\n"), "\n")
	if name == "suggestion" {
		return d.suggestion(lines, strings.TrimRight(src, "\n") == "", w)
	}
	on := func(l Line, bg color.Color) Line { return filled(append(L(Gap(1)), l...), w, bg) }
	var out []Line
	painted := LanguageNamed(name).Lines(lines)
	tag := S(Truncate(name, w-2), Dim)
	corner := func(l Line) Line { return append(slices.Clone(l), Gap(w-2-l.Width()-L(tag).Width()), tag) }
	if name != "" {
		if painted[0].Width()+2+L(tag).Width() <= w-2 {
			painted[0] = corner(painted[0])
		} else { // no room beside the first line
			out = append(out, on(corner(nil), BgRaised))
		}
	}
	for i, l := range painted {
		var bg color.Color = BgRaised
		if name == "diff" || name == "patch" {
			switch {
			case strings.HasPrefix(lines[i], "+"):
				bg = AddBg
			case strings.HasPrefix(lines[i], "-"):
				bg = DelBg
			}
		}
		for _, part := range chop(l, w-2) {
			out = append(out, on(part, bg))
		}
	}
	return out
}

// suggestion is a suggested change, as a diff against the lines it's on.
func (d *mdDoc) suggestion(lines []string, drop bool, w int) []Line {
	lang := LanguageOf(d.Path)
	out := []Line{filled(L(S(" ± Suggested change", FgS(FgDim).Bold(true))), w, BgRaised)}
	side := func(src []string, mark string, fg, bg color.Color) {
		for _, l := range lang.Lines(src) {
			for i, part := range chop(l, w-4) {
				gutter := mark
				if i > 0 {
					gutter = " "
				}
				out = append(out, filled(append(L(S(" "+gutter+" ", FgS(fg))), part...), w, bg))
			}
		}
	}
	side(d.Was, "-", Red, DelBg)
	if !drop { // an empty one takes the lines out
		side(lines, "+", Green, AddBg)
	}
	return out
}

// filled is a line w wide on bg.
func filled(l Line, w int, bg color.Color) Line {
	l = append(slices.Clone(l), Gap(w-l.Width()))
	for i := range l {
		l[i].Style = l[i].Style.Background(bg)
	}
	return l
}

// ---- tables ----

func (d *mdDoc) table(n *east.Table, w int, st lipgloss.Style) []Line {
	var rows [][]Line
	cols := len(n.Alignments)
	if cols == 0 {
		return nil
	}
	for r := n.FirstChild(); r != nil; r = r.NextSibling() {
		is := st
		if _, head := r.(*east.TableHeader); head {
			is = Bold
		}
		row := make([]Line, cols)
		i := 0
		for c := r.FirstChild(); c != nil && i < cols; c = c.NextSibling() {
			row[i] = d.text(c, is)
			i++
		}
		rows = append(rows, row)
	}
	// each column as wide as its longest cell, the widest giving way until
	// they fit
	widths, total := make([]int, cols), 3*(cols-1)
	for i := range widths {
		widths[i] = 1
		for _, r := range rows {
			widths[i] = max(widths[i], natural(r[i]))
		}
		total += widths[i]
	}
	for i, n := range widths { // no need to count down from a novel
		if n > w {
			total -= n - w
			widths[i] = w
		}
	}
	for total > w {
		widest := slices.Index(widths, slices.Max(widths))
		if widths[widest] <= 3 {
			break
		}
		widths[widest]--
		total--
	}
	edge := FgS(Border)
	var out []Line
	for n0, r := range rows {
		cells, tall := make([][]Line, cols), 1
		for i := range cells {
			cells[i] = wrap(r[i], widths[i])
			tall = max(tall, len(cells[i]))
		}
		for y := range tall {
			var l Line
			for i := range cells {
				if i > 0 {
					l = append(l, S(" │ ", edge))
				}
				var c Line
				if y < len(cells[i]) {
					c = cells[i][y]
				}
				pad := max(0, widths[i]-c.Width())
				left := 0
				switch n.Alignments[i] {
				case east.AlignRight:
					left = pad
				case east.AlignCenter:
					left = pad / 2
				}
				l = append(append(append(l, Gap(left)), c...), Gap(pad-left))
			}
			out = append(out, l)
		}
		if n0 == 0 {
			bars := make([]string, cols)
			for i := range bars {
				bars[i] = strings.Repeat("─", widths[i])
			}
			out = append(out, L(S(strings.Join(bars, "─┼─"), edge)))
		}
	}
	return out
}

// ---- wrapping ----

// wrap lays text out in lines at most w wide, broken between words; a word
// longer than a line is broken anywhere. "\n" in it ends a line.
func wrap(text Line, w int) []Line {
	var out []Line
	var line, gap, word Line
	place := func() {
		if len(word) == 0 {
			return
		}
		if len(line) > 0 && line.Width()+gap.Width()+word.Width() > w {
			out = append(out, line)
			line, gap = nil, nil
		}
		if len(line) > 0 {
			line = append(line, gap...)
		}
		parts := chop(word, w)
		if len(line) == 0 && len(parts) > 1 {
			out = append(out, parts[:len(parts)-1]...)
			line = parts[len(parts)-1]
		} else {
			line = append(line, word...)
		}
		gap, word = nil, nil
	}
	end := func() {
		place()
		if len(line) > 0 || len(out) > 0 && len(out[len(out)-1]) > 0 {
			out = append(out, line)
		}
		line, gap = nil, nil
	}
	for _, s := range text {
		for rest := s.Text; rest != ""; {
			i := strings.IndexAny(rest, " \t\n")
			if i != 0 {
				if i < 0 {
					i = len(rest)
				}
				word = append(word, S(rest[:i], s.Style))
				rest = rest[i:]
				continue
			}
			if rest[0] == '\n' {
				end()
			} else {
				place()
				gap = append(gap, S(" ", s.Style))
			}
			rest = rest[1:]
		}
	}
	end()
	for len(out) > 0 && len(out[len(out)-1]) == 0 {
		out = out[:len(out)-1]
	}
	return out
}

// natural is how wide text is if it's never wrapped.
func natural(text Line) int {
	widest, w := 0, 0
	for _, s := range text {
		for i, part := range strings.Split(s.Text, "\n") {
			if i > 0 {
				w = 0
			}
			w += ansi.StringWidth(part)
			widest = max(widest, w)
		}
	}
	return widest
}

// chop cuts a line into pieces at most w wide, wherever that falls.
func chop(l Line, w int) []Line {
	w = max(w, 2) // room for the widest character
	var out []Line
	var cur Line
	used := 0
	for _, s := range l {
		for rest := s.Text; rest != ""; {
			// only as much of it as could fit: it may be very long
			near := rest
			if most := 32 * w; len(near) > most {
				for !utf8.RuneStart(near[most]) {
					most--
				}
				near = near[:most]
			}
			head := ansi.Truncate(near, w-used, "")
			if head == "" {
				out, cur, used = append(out, cur), nil, 0
				continue
			}
			cur = append(cur, S(head, s.Style))
			used += ansi.StringWidth(head)
			rest = rest[len(head):]
		}
	}
	return append(out, cur)
}

// printable drops control characters, and the invisible ones that reorder
// text: text from other people has no business moving the cursor, or
// reading as what it isn't. The two that join emoji and letters stay.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.In(r, unicode.Cc, unicode.Cf) && r != 0x200c && r != 0x200d {
			return -1
		}
		return r
	}, s)
}
