package app

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/ui"
	"github.com/tristanmatthias/slk/internal/update"
)

// The update prompt: at launch, and every few minutes after, a background
// check looks for a newer release; if there is one, its notes open in a
// modal offering to install it and restart where you were.

type (
	updateFoundMsg struct{ rel update.Release }
	updateDoneMsg  struct {
		tag string
		err error
	}
	updateTickMsg struct{}
)

type updatePrompt struct {
	shown      string // the release already offered this run: it isn't offered again
	rel        update.Release
	waiting    bool // found while you were typing or in another box: offered after
	open, busy bool
	scroll     int
}

// updateEvery is how often a running slk looks for a new release.
const updateEvery = 30 * time.Minute

func pollUpdates() tea.Cmd {
	return tea.Tick(updateEvery, func(time.Time) tea.Msg { return updateTickMsg{} })
}

// checkUpdate looks for a newer release. Failures are silent: being offline
// shouldn't get in the way.
func checkUpdate() tea.Msg {
	if r, ok := update.Check(); ok {
		return updateFoundMsg{r}
	}
	return nil
}

// offerUpdate opens a found release's modal once nothing else is in the way:
// it never takes keys from a message you're writing.
func (m *Model) offerUpdate() {
	if u := &m.update; u.waiting && !m.modal() && !m.top().Typing() {
		u.waiting, u.open = false, true
	}
}

func (m *Model) updateKey(msg tea.KeyPressMsg) tea.Cmd {
	u := &m.update
	if u.busy {
		return nil
	}
	switch {
	case ui.K.Update.Upgrade.Matches(msg):
		u.busy = true
		rel := u.rel
		return func() tea.Msg { return updateDoneMsg{rel.Tag, update.Apply(rel)} }
	case ui.K.Update.Skip.Matches(msg):
		u.open = false
		update.Skip(u.rel.Tag)
		return ui.Toast("Won't mention " + u.rel.Tag + " again")
	case ui.K.Update.Later.Matches(msg):
		u.open = false
	case ui.K.Nav.Down.Matches(msg):
		u.scroll++
	case ui.K.Nav.Up.Matches(msg):
		u.scroll = max(0, u.scroll-1)
	}
	return nil
}

func (m *Model) updateDone(msg updateDoneMsg) tea.Cmd {
	m.update.open, m.update.busy = false, false
	if msg.err != nil {
		return ui.Fail(msg.err)
	}
	m.restart = true // main starts the new slk in this terminal
	return tea.Sequence(ui.Toast("Updated to "+msg.tag+": restarting…"), tea.Quit)
}

// Restart is whether an update was installed and slk should start it.
func (m *Model) Restart() bool { return m.restart }

// Page is the page on screen, for a restart to come back to.
func (m *Model) Page() int { return m.page }

// StartOn opens on page i, as a restart asks.
func (m *Model) StartOn(i int) {
	if i >= 0 && i < len(m.pages) {
		m.page = i
		m.stack = []ui.Screen{m.pages[i].Screen}
	}
}

// updateView is the modal: what's new, scrollable, and its keys.
func updateView(u *updatePrompt, w, h int) string {
	md := ui.Modal{Edge: ui.Green, Width: 80,
		Title: ui.L(ui.S("⬆  ", ui.FgS(ui.Green)), ui.S("slk "+u.rel.Tag+" is out", ui.Title), ui.S("  · you have "+update.Version(), ui.Dim)),
		Keys: []ui.Hint{
			{Key: ui.K.Update.Upgrade.Label(), Label: "upgrade & restart"},
			{Key: ui.K.Update.Skip.Label(), Label: "skip this version"},
			{Key: ui.K.Update.Later.Label(), Label: "later"},
		}}
	notes := u.rel.Notes
	if notes == "" {
		notes = "_No release notes._"
	}
	lines := ui.Markdown{Repo: "https://github.com/" + update.Repo}.Lines(notes, md.Inner(w))
	room := max(3, h-14)
	u.scroll = min(u.scroll, max(0, len(lines)-room))
	if len(lines) > room {
		md.Keys = append(md.Keys, ui.Hint{Key: ui.K.Nav.Down.Label() + "/" + ui.K.Nav.Up.Label(), Label: "scroll"})
	}
	md.Body = lines[u.scroll:min(len(lines), u.scroll+room)]
	if u.busy {
		md.Keys = nil
		md.Body = append(md.Body, "", ui.L(ui.S("Installing "+u.rel.Tag+"…", ui.FgS(ui.Yellow))).Render(md.Inner(w), nil))
	}
	return md.Render(w)
}
