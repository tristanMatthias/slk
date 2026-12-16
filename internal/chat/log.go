package chat

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/ui"
)

// Log is a conversation or thread as a list you move through a message at a
// time, newest at the bottom: days divided, a person's messages in a row
// under one name, and a line where what you haven't read starts.
//
//	log.Set(c.Msgs, c.Version, more)  // when the messages may have changed
//	log.View(w, h, focused)
type Log struct {
	st   *store.Store
	msgs []slack.Message
	rows []row
	list ui.List

	ver, w  int
	n       int  // messages when last laid out
	more    bool // there are older ones to load
	loading bool // they're on their way
	thread  bool // a thread: its first message, then the replies

	// Unread is where the "new" line goes: before the first message after
	// it. It's set when the conversation opens, and stays put while you read.
	Unread string
	// stuck is whether the cursor is on the newest message, so it moves on
	// to new ones as they arrive.
	stuck bool
	// Match marks messages that a search found.
	Match func(slack.Message) bool
	// open is the long messages you've unfolded.
	open map[string]bool
}

// The gutter left of every message: the cursor's bar, then the sender's
// avatar on the first line of their run (or, on the cursor, a later
// message's time).
const (
	avatarW = 5
	gutterW = 1 + 1 + avatarW + 1
)

type rowKind int

const (
	rowMsg rowKind = iota
	rowDay
	rowNew
	rowTop // the start of the conversation, or older ones loading
)

type row struct {
	kind    rowKind
	msg     int
	day     string
	compact bool
}

// NewLog is an empty log; thread says it's a thread's.
func NewLog(st *store.Store, thread bool) *Log { return &Log{st: st, thread: thread, stuck: true} }

// Set gives the log its messages, oldest first. It lays them out again only
// if they've changed (by version, or the width), keeping the cursor on the
// message it was on, or on the newest if it was there.
func (l *Log) Set(msgs []slack.Message, version int, more, loading bool) {
	if version == l.ver && len(msgs) == l.n && l.rows != nil && more == l.more && loading == l.loading {
		return
	}
	keep := ""
	if m, ok := l.Cur(); ok {
		keep = m.TS
	}
	stuck := l.stuck || len(l.rows) == 0
	l.msgs, l.ver, l.n, l.more, l.loading = msgs, version, len(msgs), more, loading
	l.layout()
	if stuck {
		l.Last()
		return
	}
	l.Goto(keep)
}

// Reset forgets the layout, for a different conversation.
func (l *Log) Reset() {
	l.rows, l.msgs, l.ver, l.n, l.stuck, l.Unread = nil, nil, -1, 0, true, ""
	l.list.Top()
}

func dayOf(t time.Time) string {
	now := time.Now()
	switch y, m, d := t.Date(); {
	case y == now.Year() && m == now.Month() && d == now.Day():
		return "Today"
	case now.Sub(t) < 48*time.Hour && t.Day() == now.Add(-24*time.Hour).Day():
		return "Yesterday"
	case y == now.Year():
		return t.Format("Monday, January 2")
	}
	return t.Format("Monday, January 2, 2006")
}

func (l *Log) layout() {
	l.rows = l.rows[:0]
	l.rows = append(l.rows, row{kind: rowTop})
	day, lastUser, lastAt, newShown := "", "", time.Time{}, false
	for i, m := range l.msgs {
		at := m.Time()
		if store.Sending(m) {
			at = time.Now()
		}
		if d := dayOf(at); d != day && !(l.thread && i == 0) {
			l.rows = append(l.rows, row{kind: rowDay, day: d})
			day, lastUser = d, ""
		}
		if !newShown && l.Unread != "" && !store.Sending(m) && slack.CmpTS(m.TS, l.Unread) > 0 && !l.st.Mine(m) {
			l.rows = append(l.rows, row{kind: rowNew})
			newShown, lastUser = true, ""
		}
		who := m.User + m.Username
		compact := who == lastUser && at.Sub(lastAt) < 5*time.Minute && !(l.thread && i == 1)
		l.rows = append(l.rows, row{kind: rowMsg, msg: i, compact: compact})
		lastUser, lastAt = who, at
		if l.thread && i == 0 {
			lastUser = "" // the replies start afresh under it
			l.rows = append(l.rows, row{kind: rowDay, day: ui.Plural(max(0, len(l.msgs)-1), "reply")})
		}
	}
	l.list.Layout(len(l.rows), l.height)
}

// inner is the width messages are drawn at: the list's, less the gutter.
func (l *Log) inner() int { return max(10, l.list.Inner(l.w)-gutterW) }

func (l *Log) height(i int) int {
	r := l.rows[i]
	if r.kind != rowMsg {
		return 1
	}
	n := len(Lines(l.st, l.msgs[r.msg], l.inner(), l.opts(r)))
	if !r.compact {
		n++ // a blank line before each person's run
	}
	return n
}

func (l *Log) opts(r row) Opts {
	return Opts{Compact: r.compact, InThread: l.thread, Full: l.open[l.msgs[r.msg].Key()]}
}

// Unfold shows the message under the cursor whole, or folds it again;
// false if it isn't long.
func (l *Log) Unfold() bool {
	m, ok := l.Cur()
	if !ok {
		return false
	}
	r := l.rows[l.list.Cursor]
	o := l.opts(r)
	o.Full = true
	full := len(Lines(l.st, m, l.inner(), o))
	o.Full = false
	if full == len(Lines(l.st, m, l.inner(), o)) {
		return false
	}
	if l.open == nil {
		l.open = map[string]bool{}
	}
	l.open[m.Key()] = !l.open[m.Key()]
	l.list.Layout(len(l.rows), l.height)
	l.Goto(m.TS)
	return true
}

// avatar is someone's initials on their colour.
func avatar(st *store.Store, m slack.Message) string {
	name := []rune(strings.TrimPrefix(st.Author(m), "@"))
	init := "?"
	if f := strings.Fields(string(name)); len(f) > 1 {
		init = strings.ToUpper(string([]rune(f[0])[:1]) + string([]rune(f[1])[:1]))
	} else if len(name) > 0 {
		init = strings.ToUpper(string(name[:1]))
		if len(name) > 1 {
			init += string(name[1:2])
		}
	}
	return ui.L(ui.S(" "+init+" ", lipgloss.NewStyle().Foreground(ui.Bg).Background(NameColor(st, m)).Bold(true))).Render(avatarW-1, nil)
}

// Resize sets the window: w wide, h high.
func (l *Log) Resize(w, h int) {
	if w != l.w {
		l.w = w
		if l.rows != nil {
			keep, stuck := "", l.stuck
			if m, ok := l.Cur(); ok {
				keep = m.TS
			}
			l.list.Layout(len(l.rows), l.height)
			if stuck {
				l.Last()
			} else {
				l.Goto(keep)
			}
		}
	}
	l.list.Resize(h)
}

// Cur is the message under the cursor.
func (l *Log) Cur() (slack.Message, bool) {
	if l.list.Cursor >= len(l.rows) || l.rows[l.list.Cursor].kind != rowMsg {
		return slack.Message{}, false
	}
	return l.msgs[l.rows[l.list.Cursor].msg], true
}

// Len is how many messages it has.
func (l *Log) Len() int { return len(l.msgs) }

// Move moves d messages, skipping the lines between them.
func (l *Log) Move(d int) {
	i := l.list.Cursor
	for step := 0; step < abs(d); step++ {
		j := i
		for {
			j += sign(d)
			if j < 0 || j >= len(l.rows) {
				j = i
				break
			}
			if l.rows[j].kind == rowMsg {
				break
			}
		}
		i = j
	}
	if d < 0 && i == l.list.Cursor && len(l.rows) > 0 { // at the top: show the start
		l.list.Set(0)
		l.list.Set(i)
		l.list.ScrollTo(0)
	}
	l.list.Set(i)
	l.stuck = l.atLast()
}

// Page moves about half a window.
func (l *Log) Page(d int) {
	h := l.list.Height() / 2
	lines := 0
	for lines < h {
		before := l.list.Cursor
		l.Move(sign(d))
		if l.list.Cursor == before {
			break
		}
		lines += l.height(l.list.Cursor)
	}
}

// First and Last go to the oldest and newest messages.
func (l *Log) First() {
	l.list.Set(0)
	l.Move(1)
	l.list.ScrollTo(0)
	l.stuck = l.atLast()
}

func (l *Log) Last() {
	for i := len(l.rows) - 1; i >= 0; i-- {
		if l.rows[i].kind == rowMsg {
			l.list.Set(i)
			l.stuck = true
			return
		}
	}
	l.list.Set(len(l.rows) - 1)
	l.stuck = true
}

// Goto puts the cursor on a message by TS; false if it isn't here.
func (l *Log) Goto(ts string) bool {
	for i, r := range l.rows {
		if r.kind == rowMsg && l.msgs[r.msg].TS == ts {
			l.list.Set(i)
			l.stuck = l.atLast()
			return true
		}
	}
	return false
}

// AtTop is whether the cursor is on the oldest message here: time to load
// older ones.
func (l *Log) AtTop() bool {
	for i, r := range l.rows {
		if r.kind == rowMsg {
			return l.list.Cursor <= i
		}
	}
	return true
}

func (l *Log) atLast() bool {
	for i := len(l.rows) - 1; i >= 0; i-- {
		if l.rows[i].kind == rowMsg {
			return l.list.Cursor >= i
		}
	}
	return true
}

// Stuck is whether the cursor is on the newest message.
func (l *Log) Stuck() bool { return l.stuck }

// Seek moves to the next (d=1) or previous message that is, wrapping
// around; false if there's none.
func (l *Log) Seek(d int, is func(slack.Message) bool) bool {
	n := len(l.rows)
	for k := 1; k <= n; k++ {
		i := ((l.list.Cursor+d*k)%n + n) % n
		if r := l.rows[i]; r.kind == rowMsg && is(l.msgs[r.msg]) {
			l.list.Set(i)
			l.stuck = l.atLast()
			return true
		}
	}
	return false
}

// Click puts the cursor on the message under line y.
func (l *Log) Click(y int) {
	i := l.list.At(y)
	for i < len(l.rows) && l.rows[i].kind != rowMsg {
		i++
	}
	if i < len(l.rows) {
		l.list.Set(i)
	}
	l.stuck = l.atLast()
}

// Wheel scrolls.
func (l *Log) Wheel(d int) {
	l.list.Wheel(d)
	for l.list.Cursor < len(l.rows)-1 && l.rows[l.list.Cursor].kind != rowMsg {
		l.list.Cursor++
	}
	l.stuck = l.atLast()
}

// View draws the window; focused shows the cursor in full colour.
func (l *Log) View(focused bool) string {
	w := l.w
	inner := l.inner()
	return l.list.View(w, func(i int, sel bool) []string {
		r := l.rows[i]
		rw := l.list.Inner(w)
		switch r.kind {
		case rowTop:
			text := "This is the very beginning."
			switch {
			case l.loading:
				return []string{ui.L(ui.Gap(2)).Render(1, nil) + ui.L(ui.Busy("loading older messages")...).Render(rw-1, nil)}
			case l.more:
				text = "↑ older messages: keep going up, or ^o"
			case l.thread:
				text = "The thread"
			}
			return []string{ui.L(ui.S("  "+text, ui.Dim)).Render(rw, nil)}
		case rowDay:
			return []string{divider(r.day, ui.Soft, rw)}
		case rowNew:
			return []string{divider("new", ui.FgS(ui.Red).Bold(true), rw)}
		}
		m := l.msgs[r.msg]
		lines := Lines(l.st, m, inner, l.opts(r))
		bar := ui.S(" ", ui.Plain)
		switch {
		case sel && focused:
			bar = ui.S("▌", ui.FgS(ui.Blue))
		case sel:
			bar = ui.S("▌", ui.FgS(ui.Border))
		case l.Match != nil && l.Match(m):
			bar = ui.S("▌", ui.FgS(ui.Yellow))
		case l.st.MentionsMe(m) && !l.st.Mine(m):
			bar = ui.S("▎", ui.FgS(ui.Yellow))
		}
		blank := ui.L(bar, ui.Gap(gutterW-1)).Render(gutterW, nil)
		first := blank
		switch {
		case !r.compact:
			first = ui.L(bar, ui.Gap(1)).Render(2, nil) + avatar(l.st, m) + ui.L(ui.Gap(gutterW-2-(avatarW-1))).Render(gutterW-2-(avatarW-1), nil)
		case sel:
			first = ui.L(bar, ui.Gap(1), ui.S(m.Time().Format("3:04"), ui.Dim)).Render(gutterW, nil)
		}
		out := make([]string, 0, len(lines)+1)
		if !r.compact {
			out = append(out, "")
		}
		for i, ln := range lines {
			g := blank
			if i == 0 {
				g = first
			}
			s := g + ln
			if sel && focused {
				s = ui.Highlight(s, ui.BgRaised)
			}
			out = append(out, s)
		}
		return out
	})
}

func divider(text string, st interface{ Render(...string) string }, w int) string {
	label := " " + text + " "
	side := max(0, (w-len([]rune(label)))/2)
	return ui.FgS(ui.Border).Render(strings.Repeat("─", side)) + st.Render(label) + ui.FgS(ui.Border).Render(strings.Repeat("─", max(0, w-side-len([]rune(label)))))
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func sign(n int) int {
	if n < 0 {
		return -1
	}
	return 1
}
