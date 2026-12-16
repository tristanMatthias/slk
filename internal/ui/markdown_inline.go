package ui

import (
	"bufio"
	"bytes"
	"cmp"
	stdhtml "html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	emojiast "github.com/yuin/goldmark-emoji/ast"
	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"golang.org/x/net/html"
)

// mdInline gathers a block's text as segs; "\n" in one ends a line.
type mdInline struct {
	d    *mdDoc
	segs Line

	// HTML tags that are open, and where the innermost link goes
	bold, italic, strike, code, pre int
	links                           []string
}

func (d *mdDoc) inline() *mdInline { return &mdInline{d: d} }

// text is everything inside n.
func (d *mdDoc) text(n ast.Node, st lipgloss.Style) Line {
	in := d.inline()
	in.children(n, st, "")
	return in.segs
}

var codeStyle = FgS(Cyan).Background(BgRaised)

func (in *mdInline) children(n ast.Node, st lipgloss.Style, link string) {
	src := in.d.src
	var buf []byte // text is split wherever it might have been markup: join it up
	flush := func() {
		if len(buf) > 0 {
			in.prose(unescaped(buf), st, link)
			buf = nil
		}
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); ok {
			buf = append(buf, t.Value(src)...)
			if t.SoftLineBreak() || t.HardLineBreak() { // in a comment a new line is a new line
				flush()
				in.add("\n", st, "")
			}
			continue
		}
		flush()
		switch c := c.(type) {
		case *ast.String:
			in.prose(string(c.Value), st, link)
		case *ast.CodeSpan:
			var b strings.Builder
			for t := c.FirstChild(); t != nil; t = t.NextSibling() {
				if t, ok := t.(*ast.Text); ok {
					b.Write(t.Value(src))
				}
			}
			in.codeSpan(strings.ReplaceAll(b.String(), "\n", " "), st, link)
		case *ast.Emphasis:
			if c.Level == 2 {
				in.children(c, st.Bold(true), link)
			} else {
				in.children(c, st.Italic(true), link)
			}
		case *east.Strikethrough:
			in.children(c, st.Strikethrough(true), link)
		case *ast.Link:
			in.children(c, st, in.d.resolve(string(c.Destination)))
		case *ast.Image:
			alt := in.d.text(c, st).Text()
			in.image(alt, string(c.Destination), link)
		case *ast.AutoLink:
			u := string(c.URL(src))
			if c.AutoLinkType == ast.AutoLinkEmail {
				u = "mailto:" + u
			}
			in.add(in.d.shorten(string(c.Label(src))), st, in.d.resolve(u))
		case *ast.RawHTML:
			in.html(string(c.Segments.Value(src)), st, false)
		case *emojiast.Emoji:
			if c.Value != nil && len(c.Value.Unicode) > 0 {
				in.add(string(c.Value.Unicode), st, link)
			} else { // one of GitHub's own pictures
				in.add(":"+string(c.ShortName)+":", st, link)
			}
		case *east.FootnoteLink:
			in.add("["+strconv.Itoa(c.Index)+"]", FgS(Teal), "")
		case *east.TaskCheckBox, *east.FootnoteBacklink: // the list draws the box
		default:
			in.children(c, st, link)
		}
	}
	flush()
}

// unescaped is text as it reads: \* is *, &amp; is &.
func unescaped(raw []byte) string {
	var b bytes.Buffer
	w := bufio.NewWriter(&b)
	gmhtml.DefaultWriter.Write(w, raw)
	_ = w.Flush()
	return stdhtml.UnescapeString(b.String())
}

// add puts text in a style, linked if link isn't "", and in whatever HTML
// is around it.
func (in *mdInline) add(text string, st lipgloss.Style, link string) {
	if text = printable(text); text == "" {
		return
	}
	if link == "" && len(in.links) > 0 {
		link = in.links[len(in.links)-1]
	}
	if in.bold > 0 {
		st = st.Bold(true)
	}
	if in.italic > 0 {
		st = st.Italic(true)
	}
	if in.strike > 0 {
		st = st.Strikethrough(true)
	}
	if link != "" {
		st = st.Foreground(Blue).Underline(true).Hyperlink(link)
	}
	in.segs = append(in.segs, S(text, st))
}

func (in *mdInline) codeSpan(text string, st lipgloss.Style, link string) {
	cs := codeStyle
	if st.GetStrikethrough() {
		cs = cs.Strikethrough(true)
	}
	if st.GetBold() {
		cs = cs.Bold(true)
	}
	in.add(ExpandTabs(text), cs, link)
}

// image is its name, linked to it: or to where it links, for a badge.
func (in *mdInline) image(alt, src, link string) {
	if link == "" && len(in.links) == 0 {
		link = in.d.resolve(src)
	}
	in.add("🖼 ", Dim, "")
	in.add(cmp.Or(strings.TrimSpace(alt), "image"), FgS(Magenta), link)
}

// ---- references ----

// mdRef is what GitHub links by itself: acme/api#12, #12, @sam or
// @acme/team, and a commit. What's before it can't be part of a word.
var mdRef = regexp.MustCompile(`(^|[^\w/@#.&=-])(?:([\w.-]+/[\w.-]+)?#(\d+)|@([A-Za-z0-9][A-Za-z0-9-]*)(/[\w.-]+)?|([0-9a-f]{7,40}))\b`)

// prose is text whose references are links.
func (in *mdInline) prose(text string, st lipgloss.Style, link string) {
	repo := in.d.Repo
	if link != "" || len(in.links) > 0 || repo == "" || in.code > 0 {
		if in.code > 0 {
			in.codeSpan(text, st, link)
			return
		}
		in.add(text, st, link)
		return
	}
	host := hostOf(repo)
	at := 0
	for at < len(text) {
		m := mdRef.FindStringSubmatchIndex(text[at:])
		if m == nil {
			break
		}
		group := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return text[at+m[2*i] : at+m[2*i+1]]
		}
		ref := FgS(Teal)
		if st.GetBold() {
			ref = ref.Bold(true)
		}
		to := ""
		switch {
		case group(3) != "":
			to = repo
			if r := group(2); r != "" {
				to = host + "/" + r
			}
			to += "/issues/" + group(3) // GitHub sends a pull request's on to it
		case group(5) != "":
			to = host + "/orgs/" + group(4) + "/teams" + group(5)
		case group(4) != "":
			to = host + "/" + group(4)
		case strings.ContainsAny(group(6), "abcdef") && strings.ContainsAny(group(6), "0123456789"): // not a number, nor a word
			to = repo + "/commit/" + group(6)
		}
		start, end := at+m[3], at+m[1]
		in.add(text[at:start], st, "")
		what := text[start:end]
		if to == "" {
			in.add(what, st, "")
		} else {
			if group(6) != "" {
				what = what[:7]
			}
			in.segs = append(in.segs, S(printable(what), ref.Hyperlink(to)))
		}
		at = end
	}
	in.add(text[at:], st, "")
}

func hostOf(repo string) string {
	u, err := url.Parse(repo)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// resolve is where a link goes: "" if it's nowhere a browser should be
// sent.
func (d *mdDoc) resolve(to string) string {
	to = printable(strings.TrimSpace(to))
	u, err := url.Parse(to)
	if err != nil {
		return ""
	}
	switch u.Scheme {
	case "http", "https", "mailto":
		return u.String()
	case "":
	default:
		return ""
	}
	switch {
	case u.Host != "":
		return "https:" + u.String()
	case d.Repo == "" || u.Path == "": // a heading in the text
		return ""
	case strings.HasPrefix(u.Path, "/"):
		return hostOf(d.Repo) + u.String()
	}
	return d.Repo + "/blob/HEAD/" + strings.TrimPrefix(u.String(), "./")
}

var (
	ghNumber = regexp.MustCompile(`^/([\w.-]+/[\w.-]+)/(?:issues|pull|discussions)/(\d+)/?$`)
	ghCommit = regexp.MustCompile(`^/([\w.-]+/[\w.-]+)/commit/([0-9a-f]{7})[0-9a-f]*/?$`)
)

// shorten is how a bare URL reads: acme/api#12 for GitHub's, as it would
// there, and others without their https://.
func (d *mdDoc) shorten(label string) string {
	short := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(label, "https://"), "http://"), "/")
	u, err := url.Parse(label)
	if err != nil || d.Repo == "" || u.Scheme+"://"+u.Host != hostOf(d.Repo) {
		return short
	}
	in := func(repo string) string { // nothing for this one
		if strings.EqualFold(hostOf(d.Repo)+"/"+repo, d.Repo) {
			return ""
		}
		return repo
	}
	if m := ghNumber.FindStringSubmatch(u.Path); m != nil {
		s := in(m[1]) + "#" + m[2]
		if u.Fragment != "" {
			s += " (comment)"
		}
		return s
	}
	if m := ghCommit.FindStringSubmatch(u.Path); m != nil && u.Fragment == "" {
		if r := in(m[1]); r != "" {
			return r + "@" + m[2]
		}
		return m[2]
	}
	return short
}

// ---- HTML ----

// htmlBreaks are the tags that start a line, and a blank one before it.
var htmlBreaks = map[string]int{
	"p": 2, "div": 1, "ul": 1, "ol": 1, "li": 1, "tr": 1, "table": 2, "blockquote": 2, "pre": 2, "hr": 1, "dl": 2, "dt": 1, "dd": 1,
	"h1": 2, "h2": 2, "h3": 2, "h4": 2, "h5": 2, "h6": 2,
}

// html adds the HTML that people write in markdown, the tags GitHub keeps:
// a block of it, or one tag in a paragraph, whose end comes in a later
// call.
func (in *mdInline) html(src string, st lipgloss.Style, block bool) {
	z := html.NewTokenizer(strings.NewReader(src))
	skip := 0 // inside something that isn't text
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			return
		}
		t := z.Token()
		switch kind {
		case html.TextToken:
			if skip > 0 {
				continue
			}
			text := t.Data
			if in.pre == 0 {
				text = squash(text, in.atLineStart())
			}
			if text != "" {
				in.prose(text, st, "")
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			in.tag(t, st, kind == html.StartTagToken, block, &skip)
		case html.EndTagToken:
			in.endTag(t.Data, st, block, &skip)
		}
	}
}

func (in *mdInline) tag(t html.Token, st lipgloss.Style, opens, block bool, skip *int) {
	attr := func(k string) string {
		for _, a := range t.Attr {
			if a.Key == k {
				return a.Val
			}
		}
		return ""
	}
	if block {
		in.breakLine(htmlBreaks[t.Data])
	}
	switch t.Data {
	case "br":
		in.add("\n", st, "")
		return
	case "img":
		in.image(attr("alt"), attr("src"), "")
		return
	case "li":
		in.add("• ", FgS(Blue), "")
	case "hr":
		in.add("───", FgS(Border), "")
	case "td", "th":
		if !in.atLineStart() {
			in.add("  ", st, "")
		}
	}
	if !opens {
		return
	}
	switch t.Data {
	case "script", "style", "template":
		*skip++
	case "a":
		in.links = append(in.links, in.d.resolve(attr("href")))
	}
	if n := in.counter(t.Data); n != nil {
		*n++
	}
}

func (in *mdInline) endTag(name string, st lipgloss.Style, block bool, skip *int) {
	switch name {
	case "script", "style", "template":
		*skip = max(0, *skip-1)
	case "a":
		if len(in.links) > 0 {
			in.links = in.links[:len(in.links)-1]
		}
	}
	if n := in.counter(name); n != nil {
		*n = max(0, *n-1)
	}
	if block {
		in.breakLine(htmlBreaks[name])
	}
}

// counter is how many of a tag's kind are open.
func (in *mdInline) counter(tag string) *int {
	switch tag {
	case "b", "strong", "h1", "h2", "h3", "h4", "h5", "h6", "th", "summary":
		return &in.bold
	case "i", "em", "cite":
		return &in.italic
	case "s", "strike", "del":
		return &in.strike
	case "code", "kbd", "samp", "tt":
		return &in.code
	case "pre":
		return &in.pre
	}
	return nil
}

func (in *mdInline) atLineStart() bool {
	n := len(in.segs)
	return n == 0 || strings.HasSuffix(in.segs[n-1].Text, "\n")
}

// breakLine makes sure n line ends come before what's next.
func (in *mdInline) breakLine(n int) {
	if len(in.segs) == 0 {
		return
	}
	for have := len(in.segs) - 1; n > 0 && have >= 0 && in.segs[have].Text == "\n"; have-- {
		n--
	}
	for range n {
		in.segs = append(in.segs, S("\n", Plain))
	}
}

// squash is HTML's idea of white space: any amount of it is one space, and
// none at the start of a line.
func squash(s string, start bool) string {
	out := strings.Join(strings.Fields(s), " ")
	if out == "" {
		if start || s == "" {
			return ""
		}
		return " "
	}
	if !start && strings.ContainsAny(s[:1], " \t\n") {
		out = " " + out
	}
	if strings.ContainsAny(s[len(s)-1:], " \t\n") {
		out += " "
	}
	return out
}
