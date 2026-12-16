package ui

import (
	"regexp"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
)

// Markdown shortcuts for every text box (K.Format): bold, italic, strike
// and code wrap what's selected (shift+arrows select), else the word the
// cursor is in, else start an empty pair to type into, which pressing the
// key again steps out of. Pressing one on text that already has it takes it
// off. Quote, bullets and numbers go on (or come off) the start of each
// line touched; a code block fences the selection or the line; a link
// makes [text](url) and leaves the cursor where the missing half goes.

// FormatKey applies the markdown shortcut k is, if it's one.
func FormatKey(ta *Area, k tea.KeyPressMsg) bool {
	f, ok := formatFor(k.String())
	if !ok {
		return false
	}
	text := []rune(ta.Value())
	start, end, sel := ta.Selection()
	a, b := offset(text, start), offset(text, end)
	if !sel || a == b {
		a = offset(text, textarea.Position{Row: ta.Line(), Col: ta.Column()})
		b = a
	}
	out, cur := applyFormat(text, a, b, f)
	ta.ClearSelection()
	ta.SetValue(string(out))
	at := position(out, cur)
	ta.MoveCursor(at.Row, at.Col)
	return true
}

type format int

const (
	fBold format = iota
	fItalic
	fStrike
	fCode
	fCodeBlock
	fQuote
	fBullets
	fNumbers
	fLink
)

func formatFor(s string) (format, bool) {
	f := K.Format
	for i, k := range []Key{f.Bold, f.Italic, f.Strike, f.Code, f.CodeBlock, f.Quote, f.Bullets, f.Numbers, f.Link} {
		if k.Is(s) {
			return format(i), true
		}
	}
	return 0, false
}

// marks are what the inline formats wrap text in: the markdown slk's
// sender turns into Slack's own.
var marks = map[format]string{fBold: "**", fItalic: "_", fStrike: "~~", fCode: "`"}

// applyFormat formats text[a:b] (or, if a == b, around the cursor at a),
// giving the new text and where the cursor goes.
func applyFormat(text []rune, a, b int, f format) ([]rune, int) {
	switch f {
	case fBold, fItalic, fStrike, fCode:
		return inline(text, a, b, []rune(marks[f]))
	case fQuote, fBullets, fNumbers:
		return linePrefix(text, a, b, f)
	case fCodeBlock:
		return codeBlock(text, a, b)
	case fLink:
		return link(text, a, b)
	}
	return text, a
}

func inline(text []rune, a, b int, m []rune) ([]rune, int) {
	n := len(m)
	if a == b {
		line0, line1 := lineAround(text, a)
		// Stepping out of a pair being typed into: "**bold|**".
		if hasAt(text, a, m) && strings.Count(string(text[line0:a]), string(m))%2 == 1 {
			return text, a + n
		}
		// In a word (or just after one): that word.
		w0, w1 := a, a
		for w0 > line0 && !isSpace(text[w0-1]) {
			w0--
		}
		for w1 < line1 && !isSpace(text[w1]) {
			w1++
		}
		if w0 == w1 {
			return splice(text, a, a, string(m)+string(m)), a + n
		}
		a, b = w0, w1
	}
	for a < b && isSpace(text[a]) { // markdown doesn't take "** it **"
		a++
	}
	for b > a && isSpace(text[b-1]) {
		b--
	}
	sel := text[a:b]
	switch {
	case len(sel) >= 2*n && hasAt(sel, 0, m) && hasAt(sel, len(sel)-n, m): // **it** selected
		inner := string(sel[n : len(sel)-n])
		return splice(text, a, b, inner), a + len([]rune(inner))
	case a >= n && hasAt(text, a-n, m) && hasAt(text, b, m): // it, inside **…**
		return splice(text, a-n, b+n, string(sel)), b - n
	}
	return splice(text, a, b, string(m)+string(sel)+string(m)), b + 2*n
}

var (
	quoteRE  = regexp.MustCompile(`^> ?`)
	bulletRE = regexp.MustCompile(`^[-*•] `)
	numberRE = regexp.MustCompile(`^\d+[.)] `)
)

// linePrefix puts a quote, bullet or number on each line from a's to b's,
// or takes it off if they all have it already.
func linePrefix(text []rune, a, b int, f format) ([]rune, int) {
	start, _ := lineAround(text, a)
	_, end := lineAround(text, b)
	lines := strings.Split(string(text[start:end]), "\n")
	re := map[format]*regexp.Regexp{fQuote: quoteRE, fBullets: bulletRE, fNumbers: numberRE}[f]
	all := true
	for _, l := range lines {
		all = all && re.MatchString(l)
	}
	cur, delta := a-start, 0 // where the cursor is in the block, and how it moves
	pos := 0
	for i, l := range lines {
		before := len([]rune(l))
		if all {
			l = re.ReplaceAllString(l, "")
		} else {
			if f != fQuote { // a list replaces the other kind of list
				l = bulletRE.ReplaceAllString(numberRE.ReplaceAllString(l, ""), "")
			}
			if !re.MatchString(l) {
				l = map[format]string{fQuote: "> ", fBullets: "- ", fNumbers: itoa(i+1) + ". "}[f] + l
			}
		}
		if cur >= pos && cur <= pos+before {
			delta = len([]rune(l)) - before
		}
		pos += before + 1
		lines[i] = l
	}
	block := strings.Join(lines, "\n")
	out := splice(text, start, end, block)
	if a != b { // after what was selected
		return out, start + len([]rune(block)) - (end - b)
	}
	return out, max(start, a+delta)
}

func codeBlock(text []rune, a, b int) ([]rune, int) {
	if a == b {
		l0, l1 := lineAround(text, a)
		if l0 == l1 { // an empty line: a block to type into
			return splice(text, a, a, "```\n\n```"), a + 4
		}
		a, b = l0, l1
	}
	sel := string(text[a:b])
	if strings.HasPrefix(sel, "```") && strings.HasSuffix(sel, "```") && len(sel) >= 6 {
		inner := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSuffix(strings.TrimPrefix(sel, "```"), "```"), "\n"), "\n")
		return splice(text, a, b, inner), a + len([]rune(inner))
	}
	block := "```\n" + sel + "\n```"
	return splice(text, a, b, block), a + len([]rune(block))
}

func link(text []rune, a, b int) ([]rune, int) {
	if a == b { // a URL the cursor's in is linked as it is
		l0, l1 := lineAround(text, a)
		w0, w1 := a, a
		for w0 > l0 && !isSpace(text[w0-1]) {
			w0--
		}
		for w1 < l1 && !isSpace(text[w1]) {
			w1++
		}
		if isURL(string(text[w0:w1])) {
			a, b = w0, w1
		}
	}
	sel := string(text[a:b])
	if isURL(sel) { // [|](url)
		return splice(text, a, b, "[]("+sel+")"), a + 1
	}
	return splice(text, a, b, "["+sel+"]()"), a + len([]rune(sel)) + 3 // [text](|)
}

func isURL(s string) bool { return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") }

// The text as runes, and positions in it.

func splice(text []rune, a, b int, with string) []rune {
	out := make([]rune, 0, len(text)-(b-a)+len(with))
	out = append(out, text[:a]...)
	out = append(out, []rune(with)...)
	return append(out, text[b:]...)
}

func hasAt(text []rune, i int, m []rune) bool {
	if i < 0 || i+len(m) > len(text) {
		return false
	}
	return string(text[i:i+len(m)]) == string(m)
}

func isSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' }

// lineAround is where the line holding i starts and ends.
func lineAround(text []rune, i int) (int, int) {
	s, e := i, i
	for s > 0 && text[s-1] != '\n' {
		s--
	}
	for e < len(text) && text[e] != '\n' {
		e++
	}
	return s, e
}

func offset(text []rune, p textarea.Position) int {
	i := 0
	for row := 0; row < p.Row && i < len(text); i++ {
		if text[i] == '\n' {
			row++
		}
	}
	return min(i+p.Col, len(text))
}

func position(text []rune, i int) textarea.Position {
	var p textarea.Position
	for _, r := range text[:min(i, len(text))] {
		if r == '\n' {
			p.Row++
			p.Col = 0
		} else {
			p.Col++
		}
	}
	return p
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
