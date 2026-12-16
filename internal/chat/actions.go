package chat

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/ui"
)

// What you can do to a message, the same wherever it is: the conversations
// page, a thread, activity and todo all use these.

// ReactPicker offers emoji to react with: yours first (to take them off),
// then the usual ones, then any you type the name of.
func ReactPicker(st *store.Store, m slack.Message) tea.Cmd {
	if store.Sending(m) {
		return ui.Toast("that's still being sent")
	}
	var names []string
	seen := map[string]bool{}
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, r := range m.Reactions {
		add(r.Name)
	}
	for _, n := range slack.Common {
		add(n)
	}
	for _, n := range slack.EmojiNames("", 2000) {
		add(n)
	}
	me := st.Me.Data.UserID
	items := make([]ui.Choice, len(names))
	for i, n := range names {
		e := slack.Emoji(n)
		if e == "" {
			e = "▫️"
		}
		l := ui.L(ui.Raw(e+"  "), ui.S(":"+n+":", ui.Plain))
		weight := len(names) - i
		if who := reactors(st, m, n); who != "" {
			l = append(l, ui.S("  "+who, ui.Soft))
			if m.Reacted(n, me) {
				l = append(l, ui.S(" · ⏎ takes yours off", ui.Dim))
			}
		}
		items[i] = ui.Choice{Line: l, Words: n, Weight: weight}
	}
	return ui.Switch(ui.SwitchMsg{Title: "React with…", Placeholder: "an emoji's name: thumbs, tada, eyes", Items: items,
		Do: func(i int) tea.Cmd { return st.Toggle(m, names[i]) }})
}

// reactors is who's reacted to m with name: "3 · you, mira, sam", the
// first few by name.
func reactors(st *store.Store, m slack.Message, name string) string {
	for _, r := range m.Reactions {
		if r.Name != name {
			continue
		}
		const show = 4
		var names []string
		for _, u := range r.Users {
			if len(names) == show {
				break
			}
			if u == st.Me.Data.UserID {
				names = append([]string{"you"}, names...)
			} else {
				names = append(names, st.User(u).Label())
			}
		}
		out := strings.Join(names, ", ")
		if more := max(r.Count, len(r.Users)) - len(names); more > 0 {
			out += fmt.Sprintf(" +%d", more)
		}
		return fmt.Sprintf("%d · %s", max(r.Count, len(r.Users)), out)
	}
	return ""
}

// EditMessage opens the composer on one of your messages.
func EditMessage(st *store.Store, m slack.Message) tea.Cmd {
	if !st.Mine(m) {
		return ui.Toast("you can only edit your own messages")
	}
	text := slack.Editable(m.Text, st, func(id string) string { return st.User(id).Name })
	return ui.Compose(ui.ComposeRequest{
		Title: "Edit your message in " + st.Title(m.Channel), Label: "message", Initial: text,
		Placeholder: "your message",
		Actions: []ui.ComposeAction{{Key: ui.K.Write.Send, Label: "save", Do: func(body string) tea.Cmd {
			if strings.TrimSpace(body) == strings.TrimSpace(text) {
				return ui.Toast("nothing changed")
			}
			return st.Edit(m, body)
		}}},
	})
}

// DeleteMessage deletes one of your messages, once you've said yes.
func DeleteMessage(st *store.Store, m slack.Message) tea.Cmd {
	if !st.Mine(m) {
		return ui.Toast("you can only delete your own messages")
	}
	return ui.Confirm("Delete this message?", st.Plain(m.Text), st.Do(func() tea.Cmd { return st.Delete(m) }))
}

// Reply opens the composer to reply to a message in its thread, from a list
// (activity, todo) rather than the thread itself.
func Reply(st *store.Store, m slack.Message, w int) tea.Cmd {
	cw := ui.ComposerInner(w)
	ctx := []string{Header(st, m, Opts{Context: true}).Render(cw, nil)}
	for _, l := range ui.Clamp(st.Plain(m.Text), cw-2, 4) {
		ctx = append(ctx, ui.FgS(ui.Border).Render("│ ")+ui.Soft.Render(l))
	}
	conv, _ := st.Conv(m.Channel)
	title, thread := "Reply in thread · "+st.Title(m.Channel), m.Root()
	if conv.IsDM() && !m.IsReply() && m.ReplyCount == 0 { // a DM: just answer
		title, thread = "Reply to "+st.Title(m.Channel), ""
	}
	return ui.Compose(ui.ComposeRequest{
		Title: title, Context: ctx, Label: "reply", Placeholder: "your reply",
		Actions: []ui.ComposeAction{{Key: ui.K.Write.Send, Label: "send", Do: func(body string) tea.Cmd {
			return tea.Batch(st.Send(m.Channel, thread, body, false), ui.Toast("✓ sent"))
		}}},
	})
}

// Keep puts a message on your todo list as viewed, or takes it off. Nothing
// shows on Slack but the read line moving: no reaction.
func Keep(st *store.Store, m slack.Message) tea.Cmd {
	if st.IsSaved(m) || m.Reacted(store.MarkViewed, st.Me.Data.UserID) {
		cmds := []tea.Cmd{st.SetSaved(false, m), ui.Toast("off your todo list")}
		if m.Reacted(store.MarkViewed, st.Me.Data.UserID) { // from before: tidy it away
			cmds = append(cmds, st.React(m, store.MarkViewed, false))
		}
		return tea.Batch(cmds...)
	}
	return tea.Batch(st.SetSaved(true, m), st.SetViewed(true, m), ui.Toast("on your todo list, viewed"))
}
