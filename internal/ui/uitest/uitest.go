// Package uitest drives screens in tests: it runs their commands
// synchronously, feeds the results back, sends keys, and renders plain text.
package uitest

import (
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tristanmatthias/slk/internal/ui"
)

// Timers (spinner frames, cursor blink, periodic refresh, toast expiry) are
// recognised by the function that made them and never run: they only ever
// matter with the passage of time, which tests don't wait for. That keeps
// runs fast and every frame deterministic.
var timers = []string{
	"charm.land/bubbletea/v2.Tick.",
	"charm.land/bubbletea/v2.Every.",
	"charm.land/bubbles/v2/spinner.Model.Tick",
	"charm.land/bubbles/v2/cursor.(*Model).Blink",
	// the store's wait for background work, which tests take in as it comes
	"(*Store).waitAsync", // matched anywhere: inlining puts its caller's name first
}

func isTimer(c tea.Cmd) bool {
	name := runtime.FuncForPC(reflect.ValueOf(c).Pointer()).Name()
	for _, t := range timers {
		if strings.HasPrefix(name, t) || strings.HasPrefix(t, "(") && strings.Contains(name, t) {
			return true
		}
	}
	return false
}

// cmdTimeout is a safety net for a command that blocks for another reason
// (an unrecognised timer): it is dropped after this long, with the rest of
// its wave unaffected.
const cmdTimeout = 5 * time.Second

// TB is the part of testing.TB the driver needs; tools outside tests can
// supply their own.
type TB interface {
	Helper()
	Fatal(args ...any)
	Fatalf(format string, args ...any)
	Errorf(format string, args ...any)
}

var _ TB = (*testing.T)(nil)

// Driver wraps a screen under test.
type Driver struct {
	t      TB
	Screen ui.Screen
	W, H   int
	// Emitted collects every message the screen's commands produced: pushes,
	// toasts, compose requests, quits.
	Emitted []tea.Msg
	// Root is set when driving the whole program: navigation, toast and
	// compose messages are recorded and also delivered, since the root
	// handles them itself. A quit stops delivery.
	Root bool
	quit bool
}

// New sizes the screen, runs its Init and settles.
func New(t TB, s ui.Screen, w, h int) *Driver {
	t.Helper()
	d := &Driver{t: t, Screen: s, W: w, H: h}
	s.SetSize(w, h)
	d.Run(s.Init())
	return d
}

// NewRoot drives a whole program whose root handles navigation itself.
func NewRoot(t TB, s ui.Screen, w, h int) *Driver {
	t.Helper()
	d := &Driver{t: t, Screen: s, W: w, H: h, Root: true}
	s.SetSize(w, h)
	d.Run(s.Init())
	return d
}

// Quit reports whether the program asked to quit.
func (d *Driver) Quit() bool { return d.quit }

// Run executes cmd and every command that follows from it, feeding each
// message back to the screen, until nothing more arrives in time.
func (d *Driver) Run(cmd tea.Cmd) {
	d.t.Helper()
	queue := []tea.Cmd{cmd}
	for wave := 0; len(queue) > 0; wave++ {
		if wave > 200 {
			d.t.Fatal("uitest: screen never settled")
		}
		msgs := runWave(queue)
		queue = nil
		for _, msg := range msgs { // in issue order, not finish order: deterministic
			queue = append(queue, d.deliver(msg)...)
		}
	}
}

// deliver hands one message to the screen and returns the commands it led to.
func (d *Driver) deliver(msg tea.Msg) []tea.Cmd {
	if msg == nil {
		return nil
	}
	switch m := msg.(type) {
	case tea.BatchMsg:
		return m
	case tea.QuitMsg, ui.PushMsg, ui.PopMsg, ui.ToastMsg, ui.ComposeMsg:
		d.Emitted = append(d.Emitted, msg)
		if _, q := msg.(tea.QuitMsg); q {
			d.quit = true
		}
		if !d.Root || d.quit {
			return nil
		}
	}
	if reflect.TypeOf(msg).String() == "tea.sequenceMsg" {
		var out []tea.Cmd
		for _, sub := range reflect.ValueOf(msg).Seq2() {
			if c, ok := sub.Interface().(tea.Cmd); ok {
				out = append(out, c)
			}
		}
		return out
	}
	return []tea.Cmd{d.Screen.Update(msg)}
}

// runWave runs cmds concurrently and returns their messages in cmds' order.
func runWave(cmds []tea.Cmd) []tea.Msg {
	out := make([]tea.Msg, len(cmds))
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		done = make(chan struct{})
	)
	for i, c := range cmds {
		if c == nil || isTimer(c) {
			continue
		}
		wg.Go(func() {
			msg := c()
			mu.Lock()
			defer mu.Unlock()
			select {
			case <-done: // too late: the wave moved on
			default:
				out[i] = msg
			}
		})
	}
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(cmdTimeout):
	}
	mu.Lock()
	close(done)
	defer mu.Unlock()
	return slices.Clone(out)
}

// Send delivers msg and settles.
func (d *Driver) Send(msg tea.Msg) {
	d.t.Helper()
	d.Run(func() tea.Msg { return msg })
}

// Press sends keys in order: single characters or names like "enter",
// "esc", "tab", "space", "up", "down", "shift+tab".
func (d *Driver) Press(keys ...string) {
	d.t.Helper()
	for _, k := range keys {
		d.Send(Key(k))
	}
}

// Type sends each rune of s as a key press.
func (d *Driver) Type(s string) {
	d.t.Helper()
	for _, r := range s {
		d.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

var named = map[string]tea.Key{
	"enter":     {Code: tea.KeyEnter},
	"esc":       {Code: tea.KeyEscape},
	"tab":       {Code: tea.KeyTab},
	"shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift},
	"space":     {Code: tea.KeySpace, Text: " "},
	"up":        {Code: tea.KeyUp},
	"down":      {Code: tea.KeyDown},
	"left":      {Code: tea.KeyLeft},
	"right":     {Code: tea.KeyRight},
	"backspace": {Code: tea.KeyBackspace},
	"home":      {Code: tea.KeyHome},
	"end":       {Code: tea.KeyEnd},
	"ctrl+s":    {Code: 's', Mod: tea.ModCtrl},
	"ctrl+d":    {Code: 'd', Mod: tea.ModCtrl},
}

// Key builds the key press for a name as used by Press.
func Key(k string) tea.KeyPressMsg {
	if key, ok := named[k]; ok {
		return tea.KeyPressMsg(key)
	}
	if c, ok := strings.CutPrefix(k, "ctrl+"); ok && len(c) == 1 {
		return tea.KeyPressMsg{Code: rune(c[0]), Mod: tea.ModCtrl}
	}
	for prefix, mod := range map[string]tea.KeyMod{"alt+": tea.ModAlt, "shift+": tea.ModShift, "super+": tea.ModSuper} {
		if rest, ok := strings.CutPrefix(k, prefix); ok {
			key := Key(rest)
			key.Mod |= mod
			key.Text = ""
			return key
		}
	}
	r := []rune(k)
	if len(r) != 1 {
		panic("uitest: unknown key " + k)
	}
	return tea.KeyPressMsg{Code: r[0], Text: k}
}

// View renders the screen as plain text, trailing spaces trimmed.
func (d *Driver) View() string {
	out := lipgloss.NewCanvas(d.W, d.H).Compose(lipgloss.NewCompositor(d.Screen.View())).Render()
	lines := strings.Split(ansi.Strip(out), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// Contains fails the test if the rendered view lacks any of want.
func (d *Driver) Contains(want ...string) {
	d.t.Helper()
	v := d.View()
	for _, w := range want {
		if !strings.Contains(v, w) {
			d.t.Errorf("view missing %q:\n%s", w, v)
			return
		}
	}
}

// Lacks fails the test if the rendered view has any of unwanted.
func (d *Driver) Lacks(unwanted ...string) {
	d.t.Helper()
	v := d.View()
	for _, w := range unwanted {
		if strings.Contains(v, w) {
			d.t.Errorf("view should not contain %q:\n%s", w, v)
			return
		}
	}
}

// Toasts are the toast texts emitted so far.
func (d *Driver) Toasts() []string {
	var out []string
	for _, m := range d.Emitted {
		if t, ok := m.(ui.ToastMsg); ok {
			out = append(out, t.Text)
		}
	}
	return out
}

// Pushed is the last screen pushed, or nil.
func (d *Driver) Pushed() ui.Screen {
	for i := len(d.Emitted) - 1; i >= 0; i-- {
		if p, ok := d.Emitted[i].(ui.PushMsg); ok {
			return p.Screen
		}
	}
	return nil
}

// Compose answers the most recent compose request as if the user typed body
// and chose the action labelled label, then settles.
func (d *Driver) Compose(label, body string) {
	d.t.Helper()
	for i := len(d.Emitted) - 1; i >= 0; i-- {
		req, ok := d.Emitted[i].(ui.ComposeMsg)
		if !ok {
			continue
		}
		for _, a := range req.Actions {
			if a.Label == label {
				d.Run(a.Do(body))
				return
			}
		}
		d.t.Fatalf("compose %q has no action %q", req.Title, label)
	}
	d.t.Fatal("nothing asked to compose")
}

// ComposeTitle is the title of the most recent compose request, or "".
func (d *Driver) ComposeTitle() string {
	for i := len(d.Emitted) - 1; i >= 0; i-- {
		if req, ok := d.Emitted[i].(ui.ComposeMsg); ok {
			return req.Title
		}
	}
	return ""
}
