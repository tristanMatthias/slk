package app

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/notify"
	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/state"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/ui"
)

var (
	desktopSetting = state.Setting[bool]{Key: "notify.desktop"}
	bellSetting    = state.Setting[bool]{Key: "notify.bell"}
	pausedSetting  = state.Setting[time.Time]{Key: "notify.pausedUntil"}
)

// Whether the terminal has focus, as it reports it. Until it says, slk
// can't tell, and notifies as if you're away.
const (
	focusUnknown = iota
	focused
	away
)

// conversationer is a screen showing a conversation: what the
// notifications menu offers to mute.
type conversationer interface{ Conversation() string }

// now is replaced in tests.
var now = time.Now

func (m *Model) paused() bool { return now().Before(m.pausedUntil) }

// notify tells you about something for you that's arrived: a toast, and a
// desktop notification (or the bell) when you might not be looking.
func (m *Model) notify(it store.Item) tea.Cmd {
	st := m.store
	if st.Muted(it.Channel) && it.Kind != store.KindMention {
		return nil
	}
	what := map[store.Kind]string{store.KindMention: "🔔", store.KindReply: "🧵", store.KindDM: "💬"}[it.Kind]
	author := st.Author(it.Message)
	text := what + " " + author
	c, _ := st.Conv(it.Channel)
	if !c.IsDM() {
		text += " in " + st.Title(it.Channel)
	}
	body := st.Plain(it.Summary())
	cmds := []tea.Cmd{ui.Toast(text + ": " + body)}
	if m.paused() {
		return cmds[0]
	}
	if m.focus != focused && m.Desktop != notify.Off {
		n := notify.Note{Title: st.Title(it.Channel), Body: body, Group: it.Channel, Link: st.Link(it.Message)}
		if c.Kind == slack.KindDM {
			n.Title = author
		} else {
			n.Subtitle = author
		}
		if it.IsReply() {
			n.Subtitle = strings.TrimSpace(n.Subtitle + " in a thread")
		}
		cmds = append(cmds, notify.Send(n, m.Desktop))
	} else if m.Bell {
		cmds = append(cmds, tea.Raw("\a"))
	}
	return tea.Batch(cmds...)
}

// focusChanged is the terminal gaining or losing focus.
func (m *Model) focusChanged(in bool) tea.Cmd {
	m.focus = map[bool]int{true: focused, false: away}[in]
	m.store.Away = !in
	if in {
		return ui.Emit(store.ChangedMsg{}) // what's on screen can be marked read now
	}
	return nil
}

// notifications is the menu: pause (Slack's snooze too, so your phone
// stays quiet), desktop notifications and the bell, muting what's on screen.
func (m *Model) notifications() tea.Cmd {
	st := m.store
	type choice struct {
		line ui.Line
		do   func() tea.Cmd
	}
	var cs []choice
	add := func(icon, label, note string, do func() tea.Cmd) {
		l := ui.L(ui.Raw(icon+"  "), ui.S(label, ui.Title))
		if note != "" {
			l = append(l, ui.S("  "+note, ui.Dim))
		}
		cs = append(cs, choice{l, do})
	}
	if m.paused() {
		add("🔔", "Resume notifications", "paused until "+clock(m.pausedUntil), m.resume)
	}
	for _, d := range []time.Duration{30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour} {
		add("💤", "Pause for "+span(d), "until "+clock(now().Add(d)), func() tea.Cmd { return m.pause(now().Add(d)) })
	}
	t := now()
	morning := time.Date(t.Year(), t.Month(), t.Day()+1, 9, 0, 0, 0, t.Location())
	add("🌙", "Pause until tomorrow", "9:00 AM", func() tea.Cmd { return m.pause(morning) })
	if s, ok := m.top().(conversationer); ok && s.Conversation() != "" {
		id := s.Conversation()
		if st.Muted(id) {
			add("🔔", "Unmute "+st.Title(id), "", func() tea.Cmd {
				st.SetMuted(id, false)
				return tea.Batch(ui.Toast("🔔 unmuted "+st.Title(id)), ui.Emit(store.ChangedMsg{}))
			})
		} else {
			add("🔕", "Mute "+st.Title(id), "only mentions of you", func() tea.Cmd {
				st.SetMuted(id, true)
				return tea.Batch(ui.Toast("🔕 muted "+st.Title(id)), ui.Emit(store.ChangedMsg{}))
			})
		}
	}
	if m.Desktop == notify.Off {
		add("💻", "Turn desktop notifications on", "", func() tea.Cmd { return m.setDesktop(true) })
	} else {
		add("💻", "Turn desktop notifications off", "via "+m.Desktop, func() tea.Cmd { return m.setDesktop(false) })
	}
	add("📣", map[bool]string{true: "Turn the bell off", false: "Turn the bell on"}[m.Bell], "while you're looking", func() tea.Cmd {
		m.Bell = !m.Bell
		bellSetting.Set(m.Bell)
		return ui.Toast(map[bool]string{true: "📣 bell on", false: "bell off"}[m.Bell])
	})
	add("🧪", "Send a test notification", "", func() tea.Cmd {
		how := m.Desktop
		if how == notify.Off {
			how = notify.Method()
		}
		return tea.Batch(notify.Send(notify.Note{Title: "slk", Body: "Notifications work 🎉", Group: "test"}, how), ui.Toast("sent a test notification via "+how))
	})
	lines := make([]ui.Line, len(cs))
	for i, c := range cs {
		lines[i] = c.line
	}
	return ui.Pick("Notifications", lines, 0, func(i int) tea.Cmd { return cs[i].do() })
}

func (m *Model) setDesktop(on bool) tea.Cmd {
	desktopSetting.Set(on)
	if !on {
		m.Desktop = notify.Off
		return ui.Toast("desktop notifications off")
	}
	m.Desktop = notify.Method()
	return ui.Toast("desktop notifications on, via " + m.Desktop)
}

func (m *Model) pause(until time.Time) tea.Cmd {
	m.pausedUntil = until
	pausedSetting.Set(until)
	minutes := int(time.Until(until).Round(time.Minute) / time.Minute)
	sl := m.store.Slack
	return tea.Batch(ui.Toast("💤 notifications paused until "+clock(until)), func() tea.Msg {
		if err := sl.Snooze(max(1, minutes)); err != nil {
			return ui.ToastMsg{Text: "paused here, but Slack's snooze failed: " + err.Error()}
		}
		return nil
	})
}

func (m *Model) resume() tea.Cmd {
	m.pausedUntil = time.Time{}
	pausedSetting.Set(time.Time{})
	sl := m.store.Slack
	return tea.Batch(ui.Toast("🔔 notifications on"), func() tea.Msg {
		if err := sl.EndSnooze(); err != nil {
			return ui.ToastMsg{Text: "resumed here, but Slack's snooze didn't end: " + err.Error()}
		}
		return nil
	})
}

// pausedLabel is for the header while paused.
func (m *Model) pausedLabel() string {
	if !m.paused() {
		return ""
	}
	return "🔕 " + clock(m.pausedUntil)
}

func clock(t time.Time) string {
	if t.YearDay() != now().YearDay() {
		return t.Format("Mon 3:04 PM")
	}
	return t.Format("3:04 PM")
}

func span(d time.Duration) string {
	if d < time.Hour {
		return fmt.Sprintf("%d minutes", int(d.Minutes()))
	}
	return ui.Plural(int(d.Hours()), "hour")
}
