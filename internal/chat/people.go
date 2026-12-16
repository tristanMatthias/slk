package chat

import (
	"cmp"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/ui"
)

// Dot is someone's presence, as Slack shows it: a green dot while they're
// active, a hollow one while they're away, a faint one until it's known.
func Dot(st *store.Store, id string) ui.Seg {
	active, known := st.Presence(id)
	switch {
	case active:
		return ui.S("● ", ui.FgS(ui.Green))
	case known:
		return ui.S("○ ", ui.Dim)
	}
	return ui.S("• ", ui.Dim)
}

// PresenceWord is "active" or "away", and its colour; "" until it's known.
func PresenceWord(st *store.Store, id string) ui.Seg {
	active, known := st.Presence(id)
	switch {
	case active:
		return ui.S("● active", ui.FgS(ui.Green))
	case known:
		return ui.S("○ away", ui.Dim)
	}
	return ui.S("", ui.Dim)
}

// LocalTime is the time where someone is, if it's not the same as here:
// "4:05 PM their time".
func LocalTime(u slack.User, now time.Time) string {
	if u.TZ == "" {
		return ""
	}
	loc, err := time.LoadLocation(u.TZ)
	if err != nil {
		return ""
	}
	there := now.In(loc)
	_, theirs := there.Zone()
	if _, ours := now.Zone(); theirs == ours {
		return ""
	}
	return there.Format("3:04 PM") + " their time"
}

// Card is someone's profile in front of everything: who they are, whether
// they're around, their status and their time, and a DM with them.
func Card(st *store.Store, id string) tea.Cmd {
	u := st.User(id)
	if u.ID == "" || id == "" {
		return nil
	}
	items := []ui.Line{ui.L(ui.Raw("💬 "), ui.S("Message "+u.Label(), ui.Plain))}
	do := []func() tea.Cmd{func() tea.Cmd { return OpenDM(st, id) }}
	items = append(items, ui.L(ui.Raw("📋 "), ui.S("Copy @"+u.Name, ui.Plain)))
	do = append(do, func() tea.Cmd { return ui.Copy("@"+u.Name, "copied @"+u.Name) })
	if id == st.Me.Data.UserID {
		items, do = items[1:], do[1:]
	}
	return tea.Batch(st.LookPresence(id), ui.Emit(ui.PickMsg{Title: "👤 " + u.Label(), Head: func() []ui.Line { return cardHead(st, st.User(id)) }, Items: items, Do: func(i int) tea.Cmd { return do[i]() }}))
}

func cardHead(st *store.Store, u slack.User) []ui.Line {
	id := u.ID
	name := cmp.Or(u.RealName, u.Label())
	head := []ui.Line{ui.L(ui.S(name, ui.FgS(NameColor(st, slack.Message{User: id})).Bold(true)), ui.Gap(2), PresenceWord(st, id))}
	who := ui.L(ui.S("@"+cmp.Or(u.Name, u.Display), ui.Soft))
	if u.Title != "" {
		who = append(who, ui.S(" · "+u.Title, ui.Dim))
	}
	if u.Bot {
		who = append(who, ui.S(" · app", ui.Dim))
	}
	head = append(head, who)
	if u.Status != "" {
		head = append(head, ui.L(ui.S(slack.EmojiText(u.Status), ui.Plain)))
	}
	if t := LocalTime(u, time.Now()); t != "" {
		head = append(head, ui.L(ui.S("🕐 "+t, ui.Soft)))
	}
	return head
}

// OpenDM goes to the DM with someone, starting it if there isn't one.
func OpenDM(st *store.Store, id string) tea.Cmd {
	for _, c := range st.Convs.Data {
		if c.Kind == slack.KindDM && c.User == id {
			return ui.Emit(ui.OpenMsg{Channel: c.ID})
		}
	}
	return func() tea.Msg {
		ch, err := st.Slack.OpenDM(id)
		if err != nil {
			return ui.ToastMsg{Text: err.Error(), Err: true}
		}
		return tea.BatchMsg{st.Convs.Refresh(), ui.Emit(ui.OpenMsg{Channel: ch})}
	}
}
