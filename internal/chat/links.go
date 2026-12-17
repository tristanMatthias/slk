package chat

import (
	"cmp"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/ui"
)

// Opening what's in a message (o): with nothing in it, the message in
// Slack; with one link, that; with more, a list of them to pick from (1-9,
// or y to copy), the message in Slack last. People mentioned are in the
// list, but don't count: a message with one link and a mention opens the
// link. Slack links, #channels and @people stay in slk.

// Links is what o would choose from in m: people mentioned last.
func Links(m slack.Message) []slack.Link {
	all := slack.Links(m)
	var out, people []slack.Link
	for _, l := range all {
		if l.Kind == slack.LinkPerson {
			people = append(people, l)
		} else {
			out = append(out, l)
		}
	}
	return append(out, people...)
}

// LinkHint is what o does on m, for the bar: "link", "3 links", or "" for
// just the message in Slack.
func LinkHint(m slack.Message) string {
	n := 0
	for _, l := range slack.Links(m) {
		if l.Kind != slack.LinkPerson {
			n++
		}
	}
	switch n {
	case 0:
		return ""
	case 1:
		return "open link"
	}
	return fmt.Sprintf("%d links", n)
}

// OpenLinks is o on m.
func OpenLinks(st *store.Store, m slack.Message) tea.Cmd {
	if store.Sending(m) {
		return ui.Toast("that's still being sent")
	}
	ls := Links(m)
	counted := 0
	for _, l := range ls {
		if l.Kind != slack.LinkPerson {
			counted++
		}
	}
	inSlack := func() tea.Cmd { return ui.OpenLink(st.Link(m), "the message in Slack") }
	switch counted {
	case 0:
		return inSlack()
	case 1:
		return Follow(st, ls[0]) // people come last
	}
	items := make([]ui.Line, 0, len(ls)+1)
	for _, l := range ls {
		items = append(items, linkLine(st, l))
	}
	items = append(items, ui.L(ui.Raw("🌐 "), ui.S("The message in Slack", ui.Soft)))
	return ui.Emit(ui.PickMsg{Title: "🔗 Open…", Items: items, Numbered: true,
		Do: func(i int) tea.Cmd {
			if i == len(ls) {
				return inSlack()
			}
			return Follow(st, ls[i])
		},
		Copy: func(i int) tea.Cmd {
			if i == len(ls) {
				return ui.CopyLink(st.Link(m), "message")
			}
			return copyLink(st, ls[i])
		}})
}

// Follow goes where a link goes: in slk if it's Slack's, else the browser.
func Follow(st *store.Store, l slack.Link) tea.Cmd {
	switch l.Kind {
	case slack.LinkSlack:
		if _, known := st.Conv(l.Ref.Channel); known {
			return ui.Emit(ui.OpenMsg{Channel: l.Ref.Channel, TS: l.Ref.TS, Thread: l.Ref.Thread})
		}
		return ui.OpenLink(l.URL, "the Slack link") // somewhere you're not: Slack will say
	case slack.LinkChannel:
		if _, known := st.Conv(l.ID); known {
			return ui.Emit(ui.OpenMsg{Channel: l.ID})
		}
		return ui.OpenLink(st.Link(slack.Message{Channel: l.ID}), "the channel in Slack")
	case slack.LinkPerson:
		return Card(st, l.ID)
	case slack.LinkFile:
		return ui.OpenLink(l.URL, cmp.Or(l.Label, "the file"))
	}
	return ui.OpenLink(l.URL, slack.Host(l.URL))
}

func copyLink(st *store.Store, l slack.Link) tea.Cmd {
	switch l.Kind {
	case slack.LinkChannel:
		return ui.CopyLink(st.Link(slack.Message{Channel: l.ID}), "channel")
	case slack.LinkPerson:
		u := st.User(l.ID)
		return ui.Copy("@"+cmp.Or(u.Name, l.ID), "copied @"+cmp.Or(u.Name, l.ID))
	}
	return ui.CopyLink(l.URL, "link")
}

// linkLine is a link as the list shows it.
func linkLine(st *store.Store, l slack.Link) ui.Line {
	switch l.Kind {
	case slack.LinkSlack:
		where := st.Title(l.Ref.Channel)
		what := "conversation"
		switch {
		case l.Ref.Thread != "" && l.Ref.Thread != l.Ref.TS:
			what = "reply"
		case l.Ref.TS != "":
			what = "message"
		}
		line := ui.L(ui.Raw("💬 "), ui.S("a "+what+" in "+where, ui.Plain))
		if m, ok := st.Message(l.Ref.Channel, l.Ref.TS); ok && l.Ref.TS != "" {
			line = append(line, ui.S("  "+st.Author(m)+": "+ui.Truncate(st.Plain(m.Summary()), 40), ui.Dim))
		}
		return line
	case slack.LinkChannel:
		name := st.Title(l.ID)
		if name == l.ID && l.Label != "" {
			name = "#" + l.Label
		}
		return ui.L(ui.S("#  ", ui.Dim), ui.S(strings.TrimPrefix(name, "#"), ui.FgS(ui.Cyan)))
	case slack.LinkPerson:
		u := st.User(l.ID)
		return ui.L(ui.Raw("👤 "), ui.S(cmp.Or(u.Label(), l.Label, l.ID), ui.Plain), ui.S("  their card", ui.Dim))
	case slack.LinkFile:
		return ui.L(ui.Raw("📎 "), ui.S(cmp.Or(l.Label, "a file"), ui.Plain))
	}
	host := slack.Host(l.URL)
	if l.Label != "" {
		return ui.L(ui.Raw("🔗 "), ui.S(ui.Truncate(l.Label, 40), ui.Plain), ui.S("  "+host, ui.Dim))
	}
	rest := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(l.URL, "https://"), "http://"), "www.")
	return ui.L(ui.Raw("🔗 "), ui.S(ui.Truncate(rest, 60), ui.Plain))
}
