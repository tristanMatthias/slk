package slack

import (
	"html"
	"reflect"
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
			label = "@team"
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
			segs[j] = writeLine(s, look)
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

var (
	emojiOnce sync.Once
	emojis    definition.Emojis
	emojiRE   = regexp.MustCompile(`:([a-z0-9_+\-']+):`)
)

// slackNames are Slack's names for emoji GitHub calls something else.
var slackNames = map[string]string{
	"thumbsup": "+1", "thumbsdown": "-1", "simple_smile": "slightly_smiling_face", "white_frowning_face": "frowning_face",
	"slightly_smiling_face": "slightly_smiling_face", "party_parrot": "tada", "heavy_check_mark": "heavy_check_mark",
	"face_with_rolling_eyes": "roll_eyes", "hugging_face": "hugs", "upside_down_face": "upside_down_face",
	"face_palm": "facepalm", "thinking_face": "thinking", "the_horns": "metal", "sign_of_the_horns": "metal",
	"sweat_smile": "sweat_smile", "slightly_frowning_face": "slightly_frowning_face", "raised_hands": "raised_hands",
	"robot_face": "robot", "male-technologist": "man_technologist", "female-technologist": "woman_technologist",
	"grinning_face_with_star_eyes": "star_struck", "zany_face": "zany_face", "shushing_face": "shushing_face",
	"exploding_head": "exploding_head", "pray": "pray", "heart_eyes": "heart_eyes", "ok": "ok", "eyes": "eyes",
	"white_check_mark": "white_check_mark", "x": "x", "warning": "warning", "rocket": "rocket", "fire": "fire",
	"joy": "joy", "100": "100", "clap": "clap", "muscle": "muscle", "wave": "wave", "tada": "tada",
	"smile": "smile", "laughing": "laughing", "grin": "grin", "rolling_on_the_floor_laughing": "rofl",
	"man-shrugging": "man_shrugging", "woman-shrugging": "woman_shrugging", "shrug": "shrug",
	"man-facepalming": "man_facepalming", "woman-facepalming": "woman_facepalming",
	"large_green_circle": "green_circle", "large_yellow_circle": "yellow_circle", "large_red_circle": "red_circle",
	"large_orange_circle": "orange_circle", "large_purple_circle": "purple_circle",
	"heavy_plus_sign": "heavy_plus_sign", "speech_balloon": "speech_balloon", "memo": "memo",
}

// Emoji is the emoji Slack's name is for, or "" for one it isn't (a
// workspace's own).
func Emoji(name string) string {
	emojiOnce.Do(func() { emojis = definition.Github() })
	name, _, _ = strings.Cut(name, "::")
	if n, ok := slackNames[name]; ok {
		name = n
	}
	if e, ok := emojis.Get(name); ok && e.IsUnicode() {
		return string(e.Unicode)
	}
	if e, ok := emojis.Get(strings.ReplaceAll(name, "-", "_")); ok && e.IsUnicode() {
		return string(e.Unicode)
	}
	return ""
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

// EmojiNames is every emoji name that starts with prefix, for completing
// one as it's typed, the most common first.
func EmojiNames(prefix string, limit int) []string {
	var out []string
	seen := map[string]bool{}
	add := func(n string) {
		if !seen[n] && strings.HasPrefix(n, prefix) && Emoji(n) != "" && len(out) < limit {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, n := range Common {
		add(n)
	}
	emojiOnce.Do(func() { emojis = definition.Github() })
	for _, n := range githubNames() {
		add(n)
	}
	return out
}

// Common are the reactions offered first.
var Common = []string{"+1", "white_check_mark", "eyes", "heart", "joy", "tada", "pray", "raised_hands", "fire", "100", "thinking_face", "rocket", "clap", "muscle", "wave", "-1", "x", "warning", "laughing", "slightly_smiling_face"}

var namesOnce sync.Once
var allNames []string

func githubNames() []string {
	namesOnce.Do(func() {
		// the collection keeps its list to itself: read it all the same
		v := reflect.ValueOf(definition.Github())
		for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
			v = v.Elem()
		}
		list := v.FieldByName("list")
		if !list.IsValid() {
			allNames = Common
			return
		}
		for i := range list.Len() {
			names := list.Index(i).FieldByName("ShortNames")
			for j := range names.Len() {
				allNames = append(allNames, names.Index(j).String())
			}
		}
	})
	return allNames
}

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
