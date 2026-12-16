package ui

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// excerptRules turn markdown/HTML into plain prose for one-glance previews.
// Applied in order.
var excerptRules = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`(?s)<!--.*?-->`), " "},                                 // html comments (bots love these)
	{regexp.MustCompile(`(?s)<details>.*?</details>`), " "},                     // collapsed bot detail blocks
	{regexp.MustCompile("(?s)```.*?```"), " ⟨code⟩ "},                           // fenced code
	{regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`), " "},                           // images
	{regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`), "$1"},                         // links → text
	{regexp.MustCompile(`<[^>]+>`), " "},                                        // remaining tags
	{regexp.MustCompile(`(?m)^\s*([-*_]\s*){3,}$`), " "},                        // horizontal rules
	{regexp.MustCompile(`(?m)^\s{0,3}(#{1,6}\s+|>\s*|[-*+]\s+|\d+\.\s+)+`), ""}, // headings, quotes, bullets (nested too)
	{regexp.MustCompile(`\[ \]`), "☐"},                                          // task boxes
	{regexp.MustCompile(`\[[xX]\]`), "☑"},
	{regexp.MustCompile(`\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]`), ""}, // GitHub alert markers
	{regexp.MustCompile("\\*\\*|__|`|~~"), ""},                            // emphasis markers
	{regexp.MustCompile(`(^|\s)[_*]([^_*]+)[_*]`), "$1$2"},                // _italic_
}

// Excerpt reduces markdown to a single line of plain text.
func Excerpt(md string) string {
	for _, r := range excerptRules {
		md = r.re.ReplaceAllString(md, r.with)
	}
	return strings.Join(strings.Fields(md), " ")
}

// Clamp word-wraps text to width and keeps at most n lines, ending with an
// ellipsis when something was cut.
func Clamp(text string, width, n int) []string {
	if width <= 0 || n <= 0 {
		return nil
	}
	lines := strings.Split(ansi.Wrap(text, width, ""), "\n")
	if len(lines) > n {
		lines = lines[:n]
		last := lines[n-1]
		if ansi.StringWidth(last) >= width {
			last = ansi.Truncate(last, width-1, "")
		}
		lines[n-1] = last + "…"
	}
	return lines
}
