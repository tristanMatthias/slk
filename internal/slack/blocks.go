package slack

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Block Kit: apps like Sentry and GitHub put what they say in blocks, and
// Slack shows the blocks, not the text (which is then only what a
// notification says). slk turns them into mrkdwn, which it already draws.

type textObj struct {
	Type string `json:"type"` // mrkdwn or plain_text
	Text string `json:"text"`
}

type block struct {
	Type     string            `json:"type"`
	Text     *textObj          `json:"text"`
	Fields   []textObj         `json:"fields"`
	Elements []json.RawMessage `json:"elements"`
	AltText  string            `json:"alt_text"`
	Title    *textObj          `json:"title"`
}

// blocksText is what blocks say, as mrkdwn, or "" when that's just text:
// a message's rich text (what people type) says what its text does, so the
// text stands in for it, and blocks around it (an app's "Sent using …")
// are added. text is the message's own, "" for an attachment's.
func blocksText(raw []json.RawMessage, text string) string {
	hasText := strings.TrimSpace(text) != ""
	var parts []string
	other, used := false, false
	for _, r := range raw {
		var b block
		if json.Unmarshal(r, &b) != nil {
			continue
		}
		if b.Type == "rich_text" && hasText {
			if !used {
				parts, used = append(parts, text), true
			}
			continue
		}
		if s := b.mrkdwn(hasText); s != "" {
			parts, other = append(parts, s), true
		}
	}
	if !other && hasText {
		return "" // nothing but what the text says
	}
	return strings.Join(parts, "\n")
}

func (b block) mrkdwn(hasText bool) string {
	switch b.Type {
	case "header":
		if b.Text != nil && b.Text.Text != "" {
			return "*" + strings.TrimSpace(b.Text.text()) + "*"
		}
	case "section":
		var out []string
		if b.Text != nil && b.Text.Text != "" {
			out = append(out, b.Text.text())
		}
		for _, f := range b.Fields {
			if f.Text != "" {
				out = append(out, f.text())
			}
		}
		return strings.Join(out, "\n")
	case "context":
		var out []string
		for _, e := range b.Elements {
			var t textObj
			if json.Unmarshal(e, &t) == nil && (t.Type == "mrkdwn" || t.Type == "plain_text") && t.Text != "" {
				out = append(out, t.text())
			}
		}
		return strings.Join(out, " · ")
	case "image":
		if b.Title != nil && b.Title.Text != "" {
			return "_" + b.Title.Text + "_"
		}
	case "rich_text":
		if !hasText {
			return richText(b.Elements)
		}
	}
	return "" // dividers, buttons and the like
}

// text is a text object as mrkdwn: plain text has its own *, _ and ~ kept.
func (t textObj) text() string {
	if t.Type == "plain_text" {
		return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(t.Text)
	}
	return t.Text
}

type richEl struct {
	Type     string            `json:"type"`
	Text     string            `json:"text"`
	URL      string            `json:"url"`
	UserID   string            `json:"user_id"`
	Channel  string            `json:"channel_id"`
	Name     string            `json:"name"`
	Range    string            `json:"range"`
	Style    json.RawMessage   `json:"style"` // a list's "ordered", or a text's bold and so on
	Elements []json.RawMessage `json:"elements"`
}

// richText is rich text's sections, lists, quotes and code as mrkdwn.
func richText(els []json.RawMessage) string {
	var out []string
	for _, r := range els {
		var e richEl
		if json.Unmarshal(r, &e) != nil {
			continue
		}
		switch e.Type {
		case "rich_text_section":
			out = append(out, richInline(e.Elements))
		case "rich_text_preformatted":
			out = append(out, "```"+richInline(e.Elements)+"```")
		case "rich_text_quote":
			out = append(out, "> "+strings.ReplaceAll(richInline(e.Elements), "\n", "\n> "))
		case "rich_text_list":
			for i, item := range e.Elements {
				var it richEl
				_ = json.Unmarshal(item, &it)
				mark := "• "
				if string(e.Style) == `"ordered"` {
					mark = strconv.Itoa(i+1) + ". "
				}
				out = append(out, mark+richInline(it.Elements))
			}
		}
	}
	return strings.Join(out, "\n")
}

func richInline(els []json.RawMessage) string {
	var b strings.Builder
	for _, r := range els {
		var e richEl
		_ = json.Unmarshal(r, &e)
		switch e.Type {
		case "text":
			t := e.Text
			var s struct{ Bold, Italic, Strike, Code bool }
			if json.Unmarshal(e.Style, &s) == nil && strings.TrimSpace(t) != "" {
				for _, w := range []struct {
					on   bool
					mark string
				}{{s.Code, "`"}, {s.Bold, "*"}, {s.Italic, "_"}, {s.Strike, "~"}} {
					if w.on {
						t = w.mark + t + w.mark
					}
				}
			}
			b.WriteString(t)
		case "link":
			if e.Text != "" {
				b.WriteString("<" + e.URL + "|" + e.Text + ">")
			} else {
				b.WriteString("<" + e.URL + ">")
			}
		case "user":
			b.WriteString("<@" + e.UserID + ">")
		case "channel":
			b.WriteString("<#" + e.Channel + ">")
		case "emoji":
			b.WriteString(":" + e.Name + ":")
		case "broadcast":
			b.WriteString("<!" + e.Range + ">")
		}
	}
	return b.String()
}
