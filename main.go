// slk is a fast, vim-style Slack client for the terminal.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/activity"
	"github.com/tristanmatthias/slk/internal/app"
	"github.com/tristanmatthias/slk/internal/chats"
	"github.com/tristanmatthias/slk/internal/notify"
	"github.com/tristanmatthias/slk/internal/search"
	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/slack/sim"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/todo"
	"github.com/tristanmatthias/slk/internal/ui"
	"github.com/tristanmatthias/slk/internal/update"
)

const usage = `slk: a fast, vim-style Slack client for the terminal

Usage:
  slk            open it
  slk <link>     open it on a Slack message or conversation link
  slk setup      make your Slack app (once), then sign in
  slk login      sign in to Slack in the browser
  slk logout     forget the sign-in
  slk app-token  save the app-level token (xapp-…) for live updates
  slk session    connect Slack's Activity read state (from the Slack app, or a browser sign-in)
  slk update     install the newest release
  slk version    print the version
  slk --demo     try it on a simulated workspace (nothing is sent anywhere)

Press ? anywhere for the keys.
`

func main() {
	update.Cleanup()
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "--demo", "demo":
			demo()
			return
		case "setup":
			setup()
			return
		case "login":
			login()
			return
		case "logout":
			if err := slack.Logout(); err != nil {
				fail(err)
			}
			fmt.Println("signed out")
			return
		case "app-token":
			appToken()
			return
		case "session":
			session()
			return
		case "version", "--version", "-v":
			fmt.Println("slk", update.Version())
			return
		case "update":
			if err := update.Run(os.Stdout); err != nil {
				fail(err)
			}
			return
		case "help", "--help", "-h":
			fmt.Print(usage)
			return
		}
	}
	client, err := slack.New()
	if errors.Is(err, slack.ErrSignedOut) {
		if slack.ClientID() == "" {
			setup()
		} else {
			fmt.Println("You're not signed in to Slack yet: opening the browser to sign in.")
			login()
		}
		client, err = slack.New()
	}
	if err != nil {
		fail(err)
	}
	sess, ok := slack.LoadSession()
	if _, err := os.Stat(sessionTried()); !ok && err != nil { // the first run: try the desktop app, once
		if me, err := client.AuthTest(); err == nil && connectSession(context.Background(), me, false) {
			sess, ok = slack.LoadSession()
		}
	}
	if ok {
		client.UseSession(sess)
	}
	st := store.New(client)
	st.AppToken = slack.AppToken()
	st.Load()
	var start *ui.OpenMsg
	if len(args) > 0 {
		r, ok := slack.ParseLink(args[0])
		if !ok {
			fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", args[0], usage)
			os.Exit(2)
		}
		start = &ui.OpenMsg{Channel: r.Channel, TS: r.TS, Thread: r.Thread}
	}
	run(st, start)
}

func run(st *store.Store, start *ui.OpenMsg) {
	m := app.New(st,
		app.Page{Title: "Chats", Emoji: "💬", Key: ui.K.App.Chats, Screen: chats.New(st)},
		app.Page{Title: "Activity", Emoji: "🔔", Key: ui.K.App.Activity, Screen: activity.New(st)},
		app.Page{Title: "Todo", Emoji: "✅", Key: ui.K.App.Todo, Screen: todo.New(st)},
		app.Page{Title: "Search", Emoji: "🔎", Key: ui.K.App.Search, Screen: search.New(st)},
	)
	m.StartOn(update.ResumePage()) // back where you were, after an update
	p := tea.NewProgram(m)
	notify.Prepare()
	stop := notify.Listen(func(link string) { // a notification was clicked
		if r, ok := slack.ParseLink(link); ok {
			p.Send(ui.OpenMsg{Channel: r.Channel, TS: r.TS, Thread: r.Thread})
		}
	})
	defer stop()
	if start != nil {
		go func() { time.Sleep(50 * time.Millisecond); p.Send(*start) }()
	}
	_, err := p.Run()
	st.Close()
	m.Save()
	if err != nil {
		fail(err)
	}
	if m.Restart() { // an update was installed: carry on in the new version
		stop()
		if err := update.Restart(m.Page()); err != nil {
			fail(fmt.Errorf("restart failed, run slk again: %w", err))
		}
	}
}

// setup makes your Slack app from slk's manifest, keeps its Client ID, and
// signs in. It's once per workspace.
func setup() {
	in := bufio.NewReader(os.Stdin)
	ask := func(prompt string) string {
		fmt.Print(prompt)
		line, err := in.ReadString('\n')
		if err != nil && line == "" {
			fail(err)
		}
		return strings.TrimSpace(line)
	}
	fmt.Print(`slk talks to Slack through a Slack app of your own, in your workspace. It
takes a minute, once:

  1. In the page that opens, pick your workspace, then Next, Next, Create.
     (slk's settings are filled in: it acts as you, nothing else.)
  2. Under Basic Information → App Credentials, copy the Client ID.

`)
	u := slack.ManifestURL()
	if err := ui.OpenInBrowser(u); err != nil {
		fmt.Println("Open this page:\n\n  " + u + "\n")
	}
	for {
		err := slack.SaveClientID(ask("Paste the Client ID: "))
		if err == nil {
			break
		}
		fmt.Println("  " + err.Error())
	}
	fmt.Print(`
For instant updates (optional): under Basic Information → App-Level Tokens,
Generate Token, name it anything, add the connections:write scope, Generate.

`)
	if t := ask("Paste the token (xapp-…), or press enter to skip: "); t != "" {
		if err := slack.SaveAppToken(t); err != nil {
			fmt.Println("  not saved:", err, "(slk app-token to try again)")
		} else {
			fmt.Println("✓ live updates on")
		}
	}
	fmt.Println("\nNow sign in: the browser asks you to allow slk in your workspace.")
	login()
}

func login() {
	if slack.ClientID() == "" {
		fail(slack.ErrNoApp)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	t, err := slack.Login(ctx, ui.OpenInBrowser, func(url string) {
		fmt.Println("If the browser doesn't open, go to:\n\n  " + url + "\n")
	})
	if err != nil {
		fail(err)
	}
	fmt.Printf("✓ signed in to %s\n", t.Team)
	if client, err := slack.New(); err == nil {
		if me, err := client.AuthTest(); err == nil {
			connectSession(ctx, me, true)
		}
	}
}

func demo() {
	dir := filepath.Join(os.TempDir(), "slk-demo")
	_ = os.Setenv("SLK_STATE_DIR", dir)
	w := sim.New()
	w.Latency = 60 * time.Millisecond
	go func() { // the workspace carries on while you watch
		for i := 0; ; i++ {
			time.Sleep(25 * time.Second)
			c := sim.Chatter[i%len(sim.Chatter)]
			w.Say(c.User, c.Channel, "", c.Text)
		}
	}()
	st := store.New(w.Client())
	st.Demo = true
	st.AppToken = "xapp-sim" // the simulated socket: everything arrives as it happens
	run(st, nil)
}

// appToken saves the app-level token Socket Mode needs, read from the
// terminal so it isn't left in your shell history.
func appToken() {
	fmt.Print(`Live updates use Slack's Socket Mode, which slk's app has on. In your app's
settings (api.slack.com/apps), under Basic Information → App-Level Tokens,
Generate Token with the connections:write scope.

Paste the app-level token (xapp-…): `)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		fail(err)
	}
	if err := slack.SaveAppToken(strings.TrimSpace(line)); err != nil {
		fail(err)
	}
	fmt.Println("✓ saved: slk updates live from now on")
}

// session connects Slack's Activity read state: the browser session, from
// the Slack desktop app or a sign-in in a browser window.
func session() {
	client, err := slack.New()
	if err != nil {
		fail(err)
	}
	me, err := client.AuthTest()
	if err != nil {
		fail(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	connectSession(ctx, me, true)
}

// connectSession gets the session, saying what's happening. Interactive
// falls back to a browser window when there's no desktop app.
func connectSession(ctx context.Context, me slack.Me, interactive bool) bool {
	fmt.Println("Connecting Slack's Activity read state (macOS may ask to let slk use \"Slack Safe Storage\": choose Always Allow)…")
	_, how, err := slack.ConnectSession(ctx, me, interactive, func(s string) { fmt.Println(s) })
	_ = os.WriteFile(sessionTried(), nil, 0o600)
	if err != nil {
		fmt.Println("  not connected:", err)
		fmt.Println("  slk works without it; Todo's viewed marks stay on this machine. Try again with: slk session")
		return false
	}
	fmt.Println("✓ connected, from " + how + ": Activity and Todo follow Slack's own read state")
	return true
}

func sessionTried() string { return filepath.Join(slack.ConfigDir(), "session-tried") }

func fail(err error) {
	fmt.Fprintln(os.Stderr, "slk:", err)
	os.Exit(1)
}
