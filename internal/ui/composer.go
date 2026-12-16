package ui

import (
	"cmp"
	"image/color"
	"strings"
	"time"

	bkey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// ComposeAction is one way to submit the composer (e.g. "post now" vs
// "add to review"). Actions are declared by the caller; the composer derives
// its key handling and footer from them.
type ComposeAction struct {
	Key        Key // from K
	Label      string
	AllowEmpty bool
	Do         func(body string) tea.Cmd

	// Run, instead of Do, works in the background with the composer still
	// open: an animation while Busy says what's happening, then Done and
	// what to do next, or the whole error with the text kept to try again.
	Run  func(body string) (done string, then tea.Cmd, err error)
	Busy string
}

// stage is where a composer whose action Runs has got to.
type stage int

const (
	writing stage = iota
	running
	failed
	finished
)

// ranMsg is how composer run's action went.
type ranMsg struct {
	run  int
	done string
	then tea.Cmd
	err  error
}

// closeMsg closes a composer that's finished, once you've seen it has.
type closeMsg struct{ run int }

const finishedFor = 1800 * time.Millisecond

type ComposeRequest struct {
	Title       string
	Context     []string // pre-rendered lines shown above the editor (quoted code, parent comment…)
	Initial     string
	Label       string // the text box's label; "comment" if empty
	Placeholder string // shown while it's empty; a markdown hint if empty
	Actions     []ComposeAction
}

type ComposeMsg ComposeRequest

func Compose(r ComposeRequest) tea.Cmd { return Emit(ComposeMsg(r)) }

type Composer struct {
	req  ComposeRequest
	ta   Area
	tabs tabs // of the text it started with
	Open bool

	stage stage
	run   int       // counts them, to tell a late answer from this one's
	says  string    // while running, and when it's finished
	err   string    // all of it
	since time.Time // it finished
	view  Pager     // of the error
	h     int
}

func (c *Composer) Start(r ComposeRequest, w, h int) tea.Cmd {
	ta := TextArea()
	ta.ShowLineNumbers = false
	ta.Placeholder = cmp.Or(r.Placeholder, "Leave a comment — markdown supported")
	ta.Prompt = ""
	ta.MaxHeight = 0                                                             // no limit on how many lines you can write
	ta.KeyMap.InsertNewline = bkey.NewBinding(bkey.WithKeys(K.Write.Newline...)) // enter sends
	r.Initial = plainLines(r.Initial)
	c.tabs = tabsOf(r.Initial)
	ta.SetValue(r.Initial)
	c.req, c.ta, c.Open, c.stage = r, ta, true, writing
	c.run++
	c.resize(w, h)
	return c.ta.Focus()
}

func (c *Composer) resize(w, h int) {
	c.h = h
	c.ta.SetWidth(c.width(w) - 4 - 4) // the composer's padding, then the text box's
	most := min(12, h/3)
	if strings.Count(c.req.Initial, "\n") >= most { // editing something long: more of it at once
		most = h / 2
	}
	c.ta.SetHeight(max(4, most))
}

func (c *Composer) width(w int) int { return composerW(w) }

func composerW(w int) int { return max(40, min(100, w-8)) }

// ComposerInner is the text width inside the composer for a screen of width w.
func ComposerInner(w int) int { return composerW(w) - 4 }

// Waiting is whether an action is still running, seen or not: its answer
// comes to Update.
func (c *Composer) Waiting() bool { return c.stage == running }

// Failed is whether an action didn't work, and Error is why.
func (c *Composer) Failed() bool  { return c.Open && c.stage == failed }
func (c *Composer) Error() string { return c.err }

// start runs a's action behind the animation.
func (c *Composer) start(a ComposeAction, body string) tea.Cmd {
	c.run++
	c.stage, c.says = running, a.Busy
	run := c.run
	return func() tea.Msg {
		done, then, err := a.Run(body)
		return ranMsg{run, done, then, err}
	}
}

func (c *Composer) ran(msg ranMsg) tea.Cmd {
	if msg.run != c.run { // something else has been opened since
		if msg.err != nil {
			return Fail(msg.err)
		}
		return tea.Batch(Toast(msg.done), msg.then)
	}
	if msg.err != nil {
		c.stage, c.err, c.Open = failed, msg.err.Error(), true // back, if it was closed
		c.view = NewPager()
		return nil
	}
	c.stage, c.says, c.since = finished, msg.done, Now()
	return tea.Batch(Toast(msg.done), msg.then, tea.Tick(finishedFor, func(time.Time) tea.Msg { return closeMsg{msg.run} }))
}

// key is a key while the text isn't being written.
func (c *Composer) key(k tea.KeyPressMsg) tea.Cmd {
	switch {
	case c.stage == finished:
		c.Open, c.stage = false, writing
	case K.Nav.Cancel.Matches(k):
		c.Open = false // what's running carries on
	case c.stage == running:
	case K.Nav.Open.Matches(k):
		c.stage = writing
		return c.ta.Focus()
	case K.App.CopyLink.Matches(k):
		return copyText(c.err, "📋 copied the error")
	default:
		PagerKeys(func(c *Composer) *Pager { return &c.view }).Handle(c, k)
	}
	return nil
}

func (c *Composer) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case ranMsg:
		return c.ran(msg)
	case closeMsg:
		if msg.run == c.run && c.stage == finished {
			c.Open, c.stage = false, writing
		}
		return nil
	case tea.KeyPressMsg:
		if c.stage != writing {
			return c.key(msg)
		}
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case K.Nav.Cancel.Matches(k):
			c.Open = false
			return nil
		default:
			for _, a := range c.req.Actions {
				if a.Key.Matches(k) {
					body := strings.TrimSpace(c.tabs.restore(c.ta.Value()))
					if body == "" && !a.AllowEmpty {
						return Toast(cmp.Or(c.req.Label, "comment") + " is empty")
					}
					if a.Run != nil {
						return c.start(a, body)
					}
					c.Open = false
					return a.Do(body)
				}
			}
		}
	}
	if ws, ok := msg.(tea.WindowSizeMsg); ok {
		c.resize(ws.Width, ws.Height)
	}
	return c.ta.Update(msg)
}

func (c *Composer) View(w int) string {
	inner := c.width(w) - 4
	var parts []string
	parts = append(parts, L(S("✎ ", FgS(Yellow)), S(c.req.Title, Title)).Render(inner, nil), "")
	parts = append(parts, c.req.Context...)
	if len(c.req.Context) > 0 {
		parts = append(parts, "")
	}
	if c.stage != writing {
		edge := map[stage]color.Color{running: Blue, failed: Red, finished: Green}[c.stage]
		return Panel{Edge: edge, PadX: 1}.Render(append(parts, c.progress(inner)...), inner+4)
	}
	parts = append(parts, TextBox(c.ta.View(), inner, c.ta.Focused(), cmp.Or(c.req.Label, "comment")), "")
	var help []HelpItem
	for _, a := range c.req.Actions {
		help = append(help, HelpItem{Key: a.Key.Label(), Desc: a.Label})
	}
	help = append(help, HelpItem{Key: K.Nav.Cancel.Label(), Desc: "cancel"})
	parts = append(parts, HelpLine(help, inner).Render(inner, nil))
	return Panel{Edge: Blue, PadX: 1}.Render(parts, inner+4)
}

// progress is what takes the text box's place once an action is running.
func (c *Composer) progress(w int) []string {
	var parts []string
	put := func(ls ...Line) {
		for _, l := range ls {
			parts = append(parts, l.Render(w, nil))
		}
	}
	// water is the animation with room around it, and what's happening in
	// its top right corner, which the pipes leave empty.
	water := func(pipes []Line, says Line) {
		n := min(says.Width(), w*4/5)
		parts = append(parts, "", pipes[0][:w-n].Render(w-n, nil)+says.Render(n, nil))
		put(pipes[1:]...)
		put(Line{})
	}
	keys := []HelpItem{{Key: K.Nav.Cancel.Label(), Desc: "close"}}
	switch c.stage {
	case running:
		water(Merging(w, false, 0), Busy(c.says))
		keys[0].Desc = "close, and let it carry on"
	case finished:
		water(Merging(w, true, float64(Now().Sub(c.since))/float64(finishedFor)), L(S("✓ "+c.says, FgS(Green).Bold(true))))
	case failed:
		ShowsError(c.err)
		var lines []string
		for _, p := range strings.Split(strings.TrimSpace(c.err), "\n") {
			for _, l := range wrap(L(S(p, Plain)), w-4) { // the pager's gutter and scrollbar
				lines = append(lines, l.Render(w-4, nil))
			}
		}
		put(L(S("✗ That didn't work", FgS(Red).Bold(true))), Line{})
		c.view.SetLines(lines)
		c.view.Resize(min(len(lines), max(4, c.h-len(c.req.Context)-12)))
		parts = append(parts, strings.Split(c.view.View(w), "\n")...)
		keys = append([]HelpItem{{Key: K.Nav.Open.Label(), Desc: "back to it"}, {Key: K.App.CopyLink.Label(), Desc: "copy the error"}}, keys...)
		if c.view.Percent() < 100 || c.view.Offset() > 0 {
			keys = append(keys, HelpItem{Key: "j/k", Desc: "scroll"})
		}
	}
	return append(parts, "", HelpLine(keys, w).Render(w, nil))
}
