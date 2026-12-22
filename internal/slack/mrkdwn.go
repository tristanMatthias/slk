package slack

import (
	"cmp"
	_ "embed"
	"html"
	"regexp"
	"strings"
	"sync"

	"github.com/yuin/goldmark-emoji/definition"
)

// Slack writes messages in mrkdwn, its own dialect: *bold*, _italic_,
// ~strike~, <@U123> mentions, <#C123|name> channels and <url|text> links,
// with &, < and > escaped. The app draws markdown, so messages are turned
// into it to show them, and what you write is turned back.

// Names says who and what IDs are, for mentions.
type Names interface {
	UserName(id string) string
	ChannelName(id string) string
}

// groupName is a user group's @handle, if names knows it.
func groupName(names Names, id string) string {
	if g, ok := names.(interface{ GroupName(string) string }); ok && id != "" {
		if h := g.GroupName(id); h != "" {
			return "@" + h
		}
	}
	return ""
}

// subteam is the group ID in a <!subteam^S123> mention.
func subteam(target string) string {
	id, _, _ := strings.Cut(strings.TrimPrefix(target, "!subteam^"), "^")
	return id
}

var (
	angleRE  = regexp.MustCompile(`<([^<>\s][^<>]*)>`)
	boldRE   = regexp.MustCompile(`(^|[\s(\[{>~_"'])\*([^*\n]+?)\*($|[\s)\]}.,;:!?~_"'])`)
	italicRE = regexp.MustCompile(`(^|[\s(\[{>*~"'])_([^_\n]+?)_($|[\s)\]}.,;:!?*~"'])`)
	strikeRE = regexp.MustCompile(`(^|[\s(\[{>*_"'])~([^~\n]+?)~($|[\s)\]}.,;:!?*_"'])`)
	skinRE   = regexp.MustCompile(`::skin-tone-\d:`)
	// lead are what would start something in markdown at the start of a
	// line that's plain text in Slack: headings, rules, list numbers.
	leadRE = regexp.MustCompile(`^(\s*)(#{1,6}\s|[-=]{3,}\s*$|\+\s)`)
)

// ToMarkdown turns a message's mrkdwn into markdown, with mentions named.
// me is your user ID: mentions of you are marked to stand out.
func ToMarkdown(text string, names Names, me string) string {
	if text == "" {
		return ""
	}
	var out strings.Builder
	// code blocks are left as they are; everything around them is converted
	parts := strings.Split(text, "```")
	for i, p := range parts {
		if i%2 == 1 { // inside ``` … ```
			if i == len(parts)-1 { // never closed: it's just text
				out.WriteString("\\`\\`\\`")
				out.WriteString(inline(p, names, me))
				continue
			}
			out.WriteString("\n```\n")
			out.WriteString(strings.Trim(html.UnescapeString(p), "\n"))
			out.WriteString("\n```\n")
			continue
		}
		out.WriteString(inline(p, names, me))
	}
	return strings.TrimSpace(out.String())
}

// inline converts text outside code blocks, a line at a time so Slack's
// line breaks stay line breaks.
func inline(text string, names Names, me string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = convertLine(l, names, me)
	}
	return strings.Join(lines, "  \n")
}

func convertLine(l string, names Names, me string) string {
	// `code` stays as it is
	segs := codeSplit(l)
	for i := range segs {
		if i%2 == 1 && i < len(segs)-1 {
			segs[i] = html.UnescapeString(segs[i])
			continue
		}
		s := segs[i]
		if i == 0 {
			s = leadRE.ReplaceAllString(s, "$1\\$2")
		}
		s = skinRE.ReplaceAllString(s, ":")
		s = boldRE.ReplaceAllString(s, "$1**$2**$3")
		s = strikeRE.ReplaceAllString(s, "$1~~$2~~$3")
		s = angleRE.ReplaceAllStringFunc(s, func(m string) string { return entity(m[1:len(m)-1], names, me) })
		s = unescape(s)
		segs[i] = s
	}
	return strings.Join(segs, "`")
}

// codeSplit is l split at its backticks, except those inside a <link|`label`>:
// apps like GitHub put code in a link's label, and it's still a link.
func codeSplit(l string) []string {
	if !strings.Contains(l, "<") {
		return strings.Split(l, "`")
	}
	var segs []string
	in, start := false, 0
	for i := 0; i < len(l); i++ {
		switch l[i] {
		case '<':
			in = true
		case '>':
			in = false
		case '`':
			if !in {
				segs = append(segs, l[start:i])
				start = i + 1
			}
		}
	}
	return append(segs, l[start:])
}

// unescape turns Slack's &amp; &lt; &gt; back, escaping < and > for
// markdown so they aren't taken for HTML.
func unescape(s string) string {
	s = strings.ReplaceAll(s, "&lt;", `\<`)
	s = strings.ReplaceAll(s, "&gt;", `>`)
	return strings.ReplaceAll(s, "&amp;", "&")
}

// entity is what's inside <…>: a mention, a channel, a special mention or a
// link.
func entity(e string, names Names, me string) string {
	target, label, _ := strings.Cut(e, "|")
	switch {
	case strings.HasPrefix(target, "@"):
		id := target[1:]
		name := label
		if names != nil {
			if n := names.UserName(id); n != "" {
				name = n
			} else if g := groupName(names, id); g != "" { // a group, written as a person
				return "**" + g + "**"
			}
		}
		if name == "" {
			name = id
		}
		if id == me {
			return "**`@" + name + "`**"
		}
		return "**@" + name + "**"
	case strings.HasPrefix(target, "#"):
		name := label
		if name == "" && names != nil {
			name = names.ChannelName(target[1:])
		}
		if name == "" {
			name = target[1:]
		}
		return "**#" + name + "**"
	case strings.HasPrefix(target, "!subteam^"):
		if label == "" {
			label = cmp.Or(groupName(names, subteam(target)), "@team")
		}
		return "**" + label + "**"
	case strings.HasPrefix(target, "!date^"):
		return label
	case target == "!here" || target == "!channel" || target == "!everyone":
		name := strings.TrimPrefix(target, "!")
		if label != "" {
			name = strings.TrimPrefix(label, "@")
		}
		return "**`@" + name + "`**"
	case strings.HasPrefix(target, "!"): // not Slack's: text that looked like it (<!DOCTYPE html>)
		return `\<` + strings.NewReplacer("*", `\*`, "_", `\_`, "`", "\\`").Replace(target) + `\>`
	case strings.HasPrefix(target, "mailto:"):
		return firstOf(label, strings.TrimPrefix(target, "mailto:"))
	case strings.Contains(target, "://"):
		t := html.UnescapeString(target)
		if label == "" || label == target {
			return "<" + t + ">"
		}
		return "[" + strings.NewReplacer("[", `\[`, "]", `\]`).Replace(unescape(label)) + "](" + strings.ReplaceAll(t, ")", "%29") + ")"
	}
	return "\\<" + e + ">"
}

// Plain is a message as one line of plain text, for lists and excerpts.
func Plain(text string, names Names, me string) string {
	text = strings.ReplaceAll(text, "```", " ")
	text = angleRE.ReplaceAllStringFunc(text, func(m string) string {
		e := m[1 : len(m)-1]
		target, label, _ := strings.Cut(e, "|")
		switch {
		case strings.HasPrefix(target, "@"):
			if names != nil {
				if n := names.UserName(target[1:]); n != "" {
					return "@" + n
				}
				if g := groupName(names, target[1:]); g != "" {
					return g
				}
			}
			return "@" + firstOf(label, target[1:])
		case strings.HasPrefix(target, "#"):
			if label == "" && names != nil {
				label = names.ChannelName(target[1:])
			}
			return "#" + firstOf(label, target[1:])
		case strings.HasPrefix(target, "!subteam^"), strings.HasPrefix(target, "!date^"), target == "!here", target == "!channel", target == "!everyone":
			if label != "" {
				return label
			}
			if g := groupName(names, subteam(target)); strings.HasPrefix(target, "!subteam^") && g != "" {
				return g
			}
			return "@" + strings.TrimPrefix(strings.SplitN(target, "^", 2)[0], "!")
		case strings.HasPrefix(target, "!"):
			return "<" + e + ">"
		}
		return firstOf(label, target)
	})
	for _, re := range []*regexp.Regexp{boldRE, strikeRE, italicRE} { // *bold* is just bold
		text = re.ReplaceAllString(text, "$1$2$3")
	}
	text = html.UnescapeString(text)
	text = EmojiText(text)
	return strings.Join(strings.Fields(text), " ")
}

// ---- writing ----

var (
	mentionRE = regexp.MustCompile(`(^|[\s(])@([\w.\-]+)`)
	channelRE = regexp.MustCompile(`(^|[\s(])#([\w\-]+)`)
)

// Lookup finds IDs for what you've written: someone by handle or display
// name, a channel by name.
type Lookup interface {
	UserID(name string) string
	ChannelID(name string) string
}

// FromMarkdown is what you've written as mrkdwn: **bold** becomes *bold*,
// ~~strike~~ ~strike~, [text](url) <url|text>, and @name and #channel become
// mentions Slack links.
func FromMarkdown(text string, look Lookup) string {
	parts := strings.Split(text, "```")
	for i, p := range parts {
		if i%2 == 1 {
			parts[i] = escape(p)
			continue
		}
		segs := strings.Split(p, "`")
		for j, s := range segs {
			if j%2 == 1 && j < len(segs)-1 {
				segs[j] = escape(s)
				continue
			}
			segs[j] = slackEmojiText(writeLine(s, look))
		}
		parts[i] = strings.Join(segs, "`")
	}
	return strings.Join(parts, "```")
}

var (
	mdBoldRE   = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	mdStrikeRE = regexp.MustCompile(`~~([^~\n]+)~~`)
	mdLinkRE   = regexp.MustCompile(`\[([^\]\n]+)\]\((https?://[^)\s]+)\)`)
)

func writeLine(s string, look Lookup) string {
	type link struct{ text, url string }
	var links []link
	s = mdLinkRE.ReplaceAllStringFunc(s, func(m string) string {
		p := mdLinkRE.FindStringSubmatch(m)
		links = append(links, link{p[1], p[2]})
		return "\x00" + string(rune('a'+len(links)-1)) + "\x00"
	})
	s = escape(s)
	s = mdBoldRE.ReplaceAllString(s, "*$1*")
	s = mdStrikeRE.ReplaceAllString(s, "~$1~")
	if look != nil {
		s = mentionRE.ReplaceAllStringFunc(s, func(m string) string {
			p := mentionRE.FindStringSubmatch(m)
			switch p[2] {
			case "here", "channel", "everyone":
				return p[1] + "<!" + p[2] + ">"
			}
			if id := look.UserID(p[2]); id != "" {
				return p[1] + "<@" + id + ">"
			}
			return m
		})
		s = channelRE.ReplaceAllStringFunc(s, func(m string) string {
			p := channelRE.FindStringSubmatch(m)
			if id := look.ChannelID(p[2]); id != "" {
				return p[1] + "<#" + id + ">"
			}
			return m
		})
	}
	for i, l := range links {
		s = strings.Replace(s, "\x00"+string(rune('a'+i))+"\x00", "<"+l.url+"|"+escape(l.text)+">", 1)
	}
	return s
}

func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// ---- emoji ----

// emojiTSV is Slack's own emoji list (see internal/tools/emoji). Slack
// shows a :name: it doesn't know as text, so slk offers and sends only these.
//
//go:embed emoji.tsv
var emojiTSV string

var (
	emojiOnce sync.Once
	emojiBy   map[string]string // every Slack name → the emoji
	emojiName map[string]string // the emoji → Slack's own name for it
	emojiList []string          // Slack's own names, in its picker's order
	aliases   []string          // its other names
	github    definition.Emojis // GitHub's names, which people write too
	emojiRE   = regexp.MustCompile(`:([a-z0-9_+\-']+):`)
)

func loadEmoji() {
	emojiOnce.Do(func() {
		emojiBy, emojiName = map[string]string{}, map[string]string{}
		for _, l := range strings.Split(emojiTSV, "\n") {
			names, e, ok := strings.Cut(l, "\t")
			if !ok || strings.HasPrefix(l, "#") {
				continue
			}
			for i, n := range strings.Split(names, ",") {
				emojiBy[n] = e
				if i == 0 {
					emojiName[e] = n
					emojiList = append(emojiList, n)
				} else {
					aliases = append(aliases, n)
				}
			}
		}
		github = definition.Github()
	})
}

// Emoji is the emoji a name is for, or "" for one that isn't (a
// workspace's own).
func Emoji(name string) string {
	loadEmoji()
	name, _, _ = strings.Cut(name, "::") // and a skin tone
	if e, ok := emojiBy[name]; ok {
		return e
	}
	for _, n := range []string{name, strings.ReplaceAll(name, "-", "_")} {
		if e, ok := github.Get(n); ok && e.IsUnicode() {
			return string(e.Unicode)
		}
	}
	return ""
}

// SlackEmoji is Slack's name for the emoji name is for: GitHub's
// :vomiting_face: is Slack's :face_vomiting:. A name Slack knows, or one it
// can't be, is as it was.
func SlackEmoji(name string) string {
	loadEmoji()
	base, skin, _ := strings.Cut(name, "::")
	if _, ok := emojiBy[base]; ok {
		return name
	}
	if n, ok := emojiName[Emoji(base)]; ok {
		if skin != "" {
			return n + "::" + skin
		}
		return n
	}
	return name
}

// slackEmojiText is text with each :name: as Slack calls it.
func slackEmojiText(s string) string {
	if !strings.Contains(s, ":") {
		return s
	}
	return emojiRE.ReplaceAllStringFunc(s, func(m string) string { return ":" + SlackEmoji(m[1:len(m)-1]) + ":" })
}

// EmojiText puts emoji in place of :names: in text.
func EmojiText(s string) string {
	if !strings.Contains(s, ":") {
		return s
	}
	s = skinRE.ReplaceAllString(s, ":")
	return emojiRE.ReplaceAllStringFunc(s, func(m string) string {
		if e := Emoji(m[1 : len(m)-1]); e != "" {
			return e
		}
		return m
	})
}

// EmojiNames is Slack's names that start with prefix, for completing one as
// it's typed: the most common first, then in Slack's order.
func EmojiNames(prefix string, limit int) []string {
	loadEmoji()
	var out []string
	seen := map[string]bool{}
	add := func(n string) {
		if !seen[n] && strings.HasPrefix(n, prefix) && len(out) < limit {
			seen[n] = true
			seen[emojiName[emojiBy[n]]] = true // one name each
			out = append(out, n)
		}
	}
	for _, list := range [][]string{Common, emojiList, aliases} {
		for _, n := range list {
			if _, ok := emojiBy[n]; ok {
				add(n)
			}
		}
	}
	return out
}

// Common are the reactions offered first.
var Common = []string{"+1", "white_check_mark", "eyes", "heart", "joy", "tada", "pray", "raised_hands", "fire", "100", "thinking_face", "rocket", "clap", "muscle", "wave", "-1", "x", "warning", "laughing", "slightly_smiling_face"}

// Editable is a message's mrkdwn as you'd write it: mentions as @handle and
// #channel, links as [text](url), **bold** and ~~strike~~. Sending it back
// through FromMarkdown gives the same message.
func Editable(text string, names Names, handle func(id string) string) string {
	parts := strings.Split(text, "```")
	for i, p := range parts {
		if i%2 == 1 {
			parts[i] = html.UnescapeString(p)
			continue
		}
		p = angleRE.ReplaceAllStringFunc(p, func(m string) string {
			target, label, _ := strings.Cut(m[1:len(m)-1], "|")
			switch {
			case strings.HasPrefix(target, "@"):
				if h := handle(target[1:]); h != "" {
					return "@" + h
				}
				return "@" + firstOf(label, target[1:])
			case strings.HasPrefix(target, "#"):
				if label == "" && names != nil {
					label = names.ChannelName(target[1:])
				}
				return "#" + firstOf(label, target[1:])
			case strings.HasPrefix(target, "!subteam^"), strings.HasPrefix(target, "!date^"):
				return label
			case target == "!here", target == "!channel", target == "!everyone":
				return "@" + strings.TrimPrefix(target, "!")
			case strings.HasPrefix(target, "!"):
				return "<" + target + ">"
			case label != "" && label != target:
				return "[" + label + "](" + target + ")"
			}
			return target
		})
		p = boldRE.ReplaceAllString(p, "$1**$2**$3")
		p = strikeRE.ReplaceAllString(p, "$1~~$2~~$3")
		parts[i] = html.UnescapeString(p)
	}
	return strings.Join(parts, "```")
}
