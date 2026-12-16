package slack

import (
	"html"
	"net/url"
	"strings"
)

// LinkKind is what a link in a message goes to.
type LinkKind int

const (
	LinkURL     LinkKind = iota // a web page
	LinkSlack                   // a Slack message or conversation (Ref)
	LinkChannel                 // a #channel mentioned (ID)
	LinkFile                    // a file on the message (URL is its page)
	LinkPerson                  // an @person mentioned (ID)
)

// Link is one thing in a message that goes somewhere.
type Link struct {
	Kind  LinkKind
	URL   string // for LinkURL, LinkSlack and LinkFile
	Label string // the text it's shown as, if not the URL itself
	ID    string // the channel's or the person's
	Ref   Ref    // for LinkSlack
}

// Links is everything in m that goes somewhere, in the order it's shown:
// the text's links and mentions, then link previews and attachments, then
// files. Each is there once.
func Links(m Message) []Link {
	var out []Link
	seen := map[string]bool{}
	add := func(l Link) {
		k := l.URL + "|" + l.ID
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, l)
	}
	addURL := func(u, label string) {
		u = html.UnescapeString(strings.TrimSpace(u))
		if u == "" {
			return
		}
		if label == u {
			label = ""
		}
		if r, ok := ParseLink(u); ok {
			add(Link{Kind: LinkSlack, URL: u, Label: label, Ref: r})
			return
		}
		add(Link{Kind: LinkURL, URL: u, Label: label})
	}
	fromText := func(text string) {
		for _, e := range angleRE.FindAllStringSubmatch(text, -1) {
			target, label, _ := strings.Cut(e[1], "|")
			label = html.UnescapeString(label)
			switch {
			case strings.HasPrefix(target, "@"):
				add(Link{Kind: LinkPerson, ID: target[1:], Label: label})
			case strings.HasPrefix(target, "#"):
				add(Link{Kind: LinkChannel, ID: target[1:], Label: label})
			case strings.HasPrefix(target, "mailto:"), strings.Contains(target, "://"):
				addURL(target, label)
			}
		}
	}
	fromText(m.Text)
	for _, a := range m.Attachments {
		if a.Link != "" {
			addURL(a.Link, a.Title)
		}
		fromText(a.Pretext)
		fromText(a.Text)
	}
	for _, f := range m.Files {
		if f.URL != "" {
			add(Link{Kind: LinkFile, URL: f.URL, Label: f.Name})
		}
	}
	return out
}

// Host is where a web link goes, without the www: "github.com".
func Host(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		if strings.HasPrefix(link, "mailto:") {
			return strings.TrimPrefix(link, "mailto:")
		}
		return link
	}
	return strings.TrimPrefix(u.Host, "www.")
}
