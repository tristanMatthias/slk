// Package chat draws conversations: a message as lines (render.go), a
// conversation or thread as a list of them you move through (log.go), and the
// box you write in at the bottom (input.go). The conversations page and the
// thread screen are both made of these.
//
// Drawing a message means turning its mrkdwn into markdown and laying that
// out, which is the slowest thing slk does, so each message is drawn once per
// width and kept until it changes: scrolling, moving and new messages arriving
// only draw what's new.
package chat

import (
	"fmt"
	"hash/fnv"
	"image/color"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tristanmatthias/slk/internal/kitty"
	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/ui"
)

// Opts is how a message is drawn.
type Opts struct {
	Compact  bool // follows one of the same person's: no name line
	InThread bool // in its thread: no "3 replies" under it
	Context  bool // shown with where it is (#channel), for activity and todo
	Full     bool // a long message shown whole, not folded
}

// Folding: a message longer than foldOver lines shows foldTo of them and
// says how many more there are, until it's opened (space) or read in its
// thread.
const (
	foldOver = 14
	foldTo   = 8
)

type drawnKey struct {
	key, sig string
	w        int
	opts     Opts
	theme    int64
}

var drawn = struct {
	sync.Mutex
	m map[drawnKey][]string
}{m: map[drawnKey][]string{}}

// sig is everything about a message that changes how it looks.
func sig(st *store.Store, m slack.Message) string {
	h := fnv.New64a()
	h.Write([]byte(m.Text))
	h.Write([]byte(m.User))
	h.Write([]byte(st.Author(m)))
	for _, r := range m.Reactions {
		h.Write([]byte(r.Name))
		h.Write([]byte(strconv.Itoa(r.Count)))
		if m.Reacted(r.Name, st.Me.Data.UserID) {
			h.Write([]byte{1})
		}
	}
	for _, f := range m.Files {
		h.Write([]byte(f.ID))
	}
	h.Write([]byte(st.PicSig(m)))
	for _, a := range m.Attachments {
		h.Write([]byte(a.Title + a.Text + a.Fallback + a.Pretext))
		for _, f := range a.Fields {
			h.Write([]byte(f.Title + f.Value))
		}
	}
	_, _ = fmt.Fprint(h, m.Edited, m.ReplyCount, m.LatestReply, m.Pending, m.Broadcast, len(m.ReplyUsers))
	return strconv.FormatUint(h.Sum64(), 36)
}

// Lines is a message drawn w wide, without the cursor's gutter.
func Lines(st *store.Store, m slack.Message, w int, o Opts) []string {
	k := drawnKey{m.Key(), sig(st, m), w, o, ui.ThemeVersion.Load()}
	if o.Context || m.ReplyCount > 0 { // "last reply 3h ago" and the like go stale
		k.sig += strconv.FormatInt(time.Now().Unix()/60, 36)
	}
	drawn.Lock()
	if ls, ok := drawn.m[k]; ok {
		drawn.Unlock()
		return ls
	}
	drawn.Unlock()
	ls := render(st, m, w, o)
	drawn.Lock()
	if len(drawn.m) > 20000 {
		clear(drawn.m)
	}
	drawn.m[k] = ls
	drawn.Unlock()
	return ls
}

// NameColor is the colour someone's name is in: yours blue, bots cyan, and
// everyone else one of a few, the same one each time.
func NameColor(st *store.Store, m slack.Message) color.Color {
	switch {
	case st.Mine(m):
		return ui.Blue
	case st.IsBot(m):
		return ui.Cyan
	}
	h := fnv.New32a()
	h.Write([]byte(m.User + m.Username))
	return []color.Color{ui.Magenta, ui.Yellow, ui.Green, ui.Orange, ui.Teal, ui.Red}[h.Sum32()%6]
}

// Clock is a time as messages show it: "3:04 PM".
func Clock(t time.Time) string { return t.Format("3:04 PM") }

// Header is a message's first line: who, when, and what's special about it.
func Header(st *store.Store, m slack.Message, o Opts) ui.Line {
	name := st.Author(m)
	l := ui.L(ui.S(name, lipgloss.NewStyle().Foreground(NameColor(st, m)).Bold(true)))
	if st.IsBot(m) {
		l = append(l, ui.Gap(1), ui.S(" bot ", ui.FgS(ui.Muted).Background(ui.BgRaised)))
	}
	if o.Context {
		l = append(l, ui.S("  "+st.Title(m.Channel), ui.FgS(ui.Cyan)))
		if m.IsReply() {
			l = append(l, ui.S(" 🧵", ui.Dim))
		}
	}
	at := Clock(m.Time())
	if o.Context {
		at = ui.Ago(m.Time()) + " ago"
	}
	if store.Sending(m) {
		at = "sending…"
	}
	l = append(l, ui.S("  "+at, ui.Dim))
	if m.Edited {
		l = append(l, ui.S(" · edited", ui.Dim))
	}
	if m.Broadcast {
		l = append(l, ui.S(" · ↗ also sent to the channel", ui.Dim))
	}
	return l
}

func render(st *store.Store, m slack.Message, w int, o Opts) []string {
	var out []string
	if !o.Compact || o.Context {
		out = append(out, Header(st, m, o).Render(w, nil))
	}
	body := st.Markdown(m.Text)
	if m.Subtype == "channel_join" || m.Subtype == "channel_leave" {
		out = append(out, ui.L(ui.S(st.Plain(m.Text), ui.Dim.Italic(true))).Render(w, nil))
		body = ""
	}
	if body != "" {
		md := ui.Markdown{}.Lines(body, w)
		for i, l := range md {
			md[i] = customEmoji(l)
		}
		if store.Sending(m) {
			for i, l := range md {
				md[i] = ui.Dim.Render(ansiStrip(l))
			}
		}
		out = append(out, md...)
	}
	for _, a := range m.Attachments {
		out = append(out, attachment(st, a, w)...)
	}
	head := 0
	if !o.Compact || o.Context {
		head = 1
	}
	if !o.Full && !o.InThread && len(out)-head > foldOver {
		more := len(out) - head - foldTo
		out = append(out[:head+foldTo:head+foldTo],
			ui.L(ui.S("⋯ "+ui.Plural(more, "more line"), ui.FgS(ui.Blue)), ui.S("  space to read it all", ui.Dim)).Render(w, nil))
	}
	for _, f := range m.Files {
		name := f.Title
		if name == "" {
			name = f.Name
		}
		icon := "📎 "
		if f.IsImage() {
			icon = "🖼  "
			if p := st.Pic(f); p.Ready && w >= p.Cols {
				out = append(out, kitty.Placeholder(p.ID, p.Cols, p.Rows)...)
			} else if !p.Failed && !p.Ready {
				out = append(out, ui.L(ui.Busy("loading the image")...).Render(w, nil))
			}
		}
		l := ui.L(ui.Raw(icon), ui.S(name, ui.FgS(ui.Blue).Underline(true)))
		if f.Size > 0 {
			l = append(l, ui.S("  "+size(f.Size), ui.Dim))
		}
		out = append(out, l.Render(w, nil))
	}
	if len(m.Reactions) > 0 {
		out = append(out, reactions(st, m, w)...)
	}
	if m.HasThread() && !o.InThread {
		out = append(out, threadLine(st, m).Render(w, nil))
	}
	if len(out) == 0 {
		out = []string{ui.L(ui.S("(no text)", ui.Dim)).Render(w, nil)}
	}
	return out
}

// attachment is a link preview or a bot's card: a coloured bar down its
// left, its title (a link, if it has one), and its text as markdown.
func attachment(st *store.Store, a slack.Attachment, w int) []string {
	var edge color.Color = ui.Border
	if a.Color != "" {
		if c, err := parseHex(a.Color); err == nil {
			edge = c
		}
	}
	bar := ui.L(ui.S("▍ ", ui.FgS(edge))).Render(2, nil)
	var out []string
	add := func(lines []string) {
		for _, l := range lines {
			out = append(out, bar+l)
		}
	}
	md := func(text string, max int) {
		lines := ui.Markdown{}.Lines(st.Markdown(text), w-2)
		if len(lines) > max {
			lines = append(lines[:max-1:max-1], ui.L(ui.S("⋯", ui.Dim)).Render(w-2, nil))
		}
		add(lines)
	}
	if a.Pretext != "" {
		md(a.Pretext, 3)
	}
	if a.Title != "" {
		t := ui.S(st.Plain(a.Title), ui.Title)
		if a.Link != "" {
			t = ui.S(st.Plain(a.Title), ui.FgS(ui.Blue).Bold(true))
		}
		add([]string{ui.L(t).Render(w-2, nil)})
	}
	switch {
	case a.Text != "":
		md(a.Text, 8)
	case a.Title == "" && a.Pretext == "" && len(a.Fields) == 0 && a.Fallback != "":
		md(a.Fallback, 4)
	}
	if len(a.Fields) > 0 {
		var fs []string
		for _, f := range a.Fields {
			if f.Value != "" {
				fs = append(fs, "*"+f.Title+"* "+f.Value)
			}
		}
		md(strings.Join(fs, "\n"), 8)
	}
	return out
}

func parseHex(s string) (color.Color, error) {
	s = strings.TrimPrefix(s, "#")
	switch s {
	case "good":
		return ui.Green, nil
	case "warning":
		return ui.Yellow, nil
	case "danger":
		return ui.Red, nil
	}
	_, err := strconv.ParseUint(s, 16, 32)
	if err != nil || len(s) != 6 {
		return nil, fmt.Errorf("not a colour")
	}
	return lipgloss.Color("#" + s), nil
}

// reactions are the emoji on a message, yours highlighted, as many lines as
// they need.
func reactions(st *store.Store, m slack.Message, w int) []string {
	var lines []string
	var l ui.Line
	for _, r := range m.Reactions {
		mine := m.Reacted(r.Name, st.Me.Data.UserID)
		bg, fg := ui.BgRaised, ui.Soft
		if mine {
			bg, fg = ui.BgSelect, ui.FgS(ui.Blue).Bold(true)
		}
		var chip ui.Line
		if e := slack.Emoji(r.Name); e != "" {
			chip = ui.L(ui.S(" "+e+" "+strconv.Itoa(r.Count)+" ", fg.Background(bg)))
		} else { // a custom emoji: there's no picture of it here, so its name
			name, _, _ := strings.Cut(r.Name, "::")
			chip = ui.L(ui.S(" "+name, ui.FgS(ui.Muted).Italic(true).Background(bg)), ui.S(" "+strconv.Itoa(r.Count)+" ", fg.Background(bg)))
		}
		if l.Width()+chip.Width()+1 > w && len(l) > 0 {
			lines = append(lines, l.Render(w, nil))
			l = nil
		}
		l = append(append(l, chip...), ui.Gap(1))
	}
	return append(lines, l.Render(w, nil))
}

// threadLine is what's under a message that started a thread.
func threadLine(st *store.Store, m slack.Message) ui.Line {
	l := ui.L(ui.S("💬 ", ui.Plain), ui.S(ui.Plural(m.ReplyCount, "reply"), ui.FgS(ui.Blue).Bold(true)))
	if m.LatestReply != "" {
		l = append(l, ui.S("  last "+ui.Ago(slack.TSTime(m.LatestReply))+" ago", ui.Dim))
	}
	var who []string
	for i, u := range m.ReplyUsers {
		if i == 3 {
			who = append(who, fmt.Sprintf("+%d", len(m.ReplyUsers)-3))
			break
		}
		who = append(who, st.UserName(u))
	}
	if len(who) > 0 {
		l = append(l, ui.S("  "+strings.Join(who, ", "), ui.Dim))
	}
	return l
}

func size(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

func ansiStrip(s string) string { return ansi.Strip(s) }

// custom is a :name: that's still there after the emoji Slack and slk both
// know have become pictures: the workspace's own.
var custom = regexp.MustCompile(`:([a-z][a-z0-9_+'-]*):`)

// customEmoji shows them as their names, quietly, instead of as text in
// colons. Only faint and italic are switched, so whatever style is around
// them carries on.
func customEmoji(l string) string {
	if !strings.Contains(l, ":") {
		return l
	}
	return custom.ReplaceAllString(l, "\x1b[2;3m$1\x1b[22;23m")
}
