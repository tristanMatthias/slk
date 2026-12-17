package app_test

import (
	"slices"
	"testing"

	"github.com/tristanmatthias/slk/internal/activity"
	"github.com/tristanmatthias/slk/internal/app"
	"github.com/tristanmatthias/slk/internal/chats"
	"github.com/tristanmatthias/slk/internal/search"
	"github.com/tristanmatthias/slk/internal/slack/sim"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/todo"
	"github.com/tristanmatthias/slk/internal/ui"
	"github.com/tristanmatthias/slk/internal/ui/uitest"
	"github.com/tristanmatthias/slk/internal/update"
)

func startModel(t *testing.T) (*uitest.Driver, *app.Model) {
	t.Helper()
	t.Setenv("SLK_STATE_DIR", t.TempDir())
	t.Setenv("SLK_NOTIFY", "terminal")
	st := store.New(sim.New().Client())
	m := app.New(st,
		app.Page{Title: "Chats", Emoji: "💬", Key: ui.K.App.Chats, Screen: chats.New(st)},
		app.Page{Title: "Activity", Emoji: "🔔", Key: ui.K.App.Activity, Screen: activity.New(st)},
		app.Page{Title: "Todo", Emoji: "✅", Key: ui.K.App.Todo, Screen: todo.New(st)},
		app.Page{Title: "Search", Emoji: "🔎", Key: ui.K.App.Search, Screen: search.New(st)},
	)
	return uitest.NewRoot(t, root{m, &[]string{}}, 160, 50), m
}

var v2 = update.Release{Tag: "v9.0.0", Notes: "## Features\n\n- Threads fold away"}

func TestANewReleaseOpensItsNotes(t *testing.T) {
	d, m := startModel(t)
	d.Send(app.UpdateFound(v2))
	d.Contains("slk v9.0.0 is out", "Threads fold away", "upgrade & restart", "skip this version", "later")
	d.Press("l")
	d.Lacks("slk v9.0.0 is out")
	d.Send(app.UpdateFound(v2)) // the next check: once a run is enough
	d.Lacks("slk v9.0.0 is out")

	d.Send(app.UpdateFound(update.Release{Tag: "v9.1.0"}))
	d.Contains("slk v9.1.0 is out", "No release notes")
	d.Press("s")
	d.Lacks("slk v9.1.0 is out")
	if !slices.Contains(d.Toasts(), "Won't mention v9.1.0 again") {
		t.Fatalf("skipping should say so, toasts %q", d.Toasts())
	}

	d.Send(app.UpdateInstalled("v9.1.0"))
	if !m.Restart() || !d.Quit() {
		t.Fatal("installing should quit for main to start the new slk")
	}
}

func TestAReleaseWaitsForYouToStopTyping(t *testing.T) {
	d, _ := startModel(t)
	d.Press("ctrl+k")
	d.Type("design")
	d.Press("enter")
	d.Press("i")
	d.Send(app.UpdateFound(v2))
	d.Type("uh") // the u isn't "upgrade"
	d.Lacks("slk v9.0.0 is out")
	d.Press("esc")
	d.Contains("slk v9.0.0 is out")
}
