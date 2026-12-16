// shot renders slk's screens to HTML for looking at, against real Slack or
// the simulator, read-only: it never marks anything read and never sends.
//
//	go run ./_dev/shot [-demo] [-w 140 -h 45] [-keys "..."] out.html channel...
package main

import (
	"flag"
	"fmt"
	"html"
	"os"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/slk/internal/activity"
	"github.com/tristanmatthias/slk/internal/app"
	"github.com/tristanmatthias/slk/internal/chats"
	"github.com/tristanmatthias/slk/internal/search"
	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/slack/sim"
	"github.com/tristanmatthias/slk/internal/store"
	"github.com/tristanmatthias/slk/internal/todo"
	"github.com/tristanmatthias/slk/internal/ui"
	"github.com/tristanmatthias/slk/internal/ui/uitest"
)

type root struct{ m *app.Model }

func (r root) Init() tea.Cmd              { return r.m.Init() }
func (r root) Update(msg tea.Msg) tea.Cmd { _, c := r.m.Update(msg); return c }
func (r root) SetSize(w, h int)           { r.m.Update(tea.WindowSizeMsg{Width: w, Height: h}) }
func (r root) View() *lipgloss.Layer      { return lipgloss.NewLayer(r.m.View().Content) }
func (r root) Help() []ui.HelpSection     { return nil }
func (r root) Crumb() string              { return "" }
func (r root) Typing() bool               { return false }

type tb struct{}

func (tb) Helper()                   {}
func (tb) Fatal(a ...any)            { fmt.Fprintln(os.Stderr, a...); os.Exit(1) }
func (tb) Fatalf(f string, a ...any) { fmt.Fprintf(os.Stderr, f+"\n", a...); os.Exit(1) }
func (tb) Errorf(f string, a ...any) { fmt.Fprintf(os.Stderr, f+"\n", a...) }

func main() {
	demo := flag.Bool("demo", false, "use the simulated workspace")
	w := flag.Int("w", 140, "width")
	h := flag.Int("h", 45, "height")
	keys := flag.String("keys", "", "keys to press after opening each channel, space separated")
	flag.Parse()
	out, chans := flag.Arg(0), flag.Args()[1:]
	dir, _ := os.MkdirTemp("", "slk-shot")
	os.Setenv("SLK_STATE_DIR", dir)
	os.Setenv("SLK_NOTIFY", "off")
	var c *slack.Client
	if *demo {
		c = sim.New().Client()
	} else {
		var err error
		if c, err = slack.New(); err == nil {
			if sess, ok := slack.LoadSession(); ok {
				c.UseSession(sess)
			}
		}
		if err != nil {
			tb{}.Fatal(err)
		}
	}
	st := store.New(c)
	st.Away = true // nothing gets marked read
	m := app.New(st,
		app.Page{Title: "Chats", Emoji: "💬", Key: ui.K.App.Chats, Screen: chats.New(st)},
		app.Page{Title: "Activity", Emoji: "🔔", Key: ui.K.App.Activity, Screen: activity.New(st)},
		app.Page{Title: "Todo", Emoji: "✅", Key: ui.K.App.Todo, Screen: todo.New(st)},
		app.Page{Title: "Search", Emoji: "🔎", Key: ui.K.App.Search, Screen: search.New(st)},
	)
	d := uitest.NewRoot(tb{}, root{m}, *w, *h)
	var b strings.Builder
	b.WriteString(page)
	if len(chans) == 0 {
		fmt.Fprintf(&b, "<pre>%s</pre>\n", toHTML(m.View().Content))
	}
	for _, ch := range chans {
		d.Press("esc", "C", "ctrl+k")
		d.Type(ch)
		d.Press("enter")
		if *keys != "" {
			d.Press(strings.Fields(*keys)...)
		}
		ansi := m.View().Content
		fmt.Fprintf(&b, "<h3>%s</h3><pre>%s</pre>\n", html.EscapeString(ch), toHTML(ansi))
	}
	b.WriteString("</body></html>")
	if err := os.WriteFile(out, []byte(b.String()), 0o600); err != nil {
		tb{}.Fatal(err)
	}
}

const page = `<html><head><meta charset="utf-8"><style>
body{margin:0;padding:8px;background:#0b0912;color:#e6e1f0;font:13px/1.3 Menlo,"Apple Color Emoji",monospace}
h3{color:#888;font:12px sans-serif;margin:8px 0 2px}
pre{margin:0;background:#13101e;display:inline-block;font:inherit}
</style></head><body>`

var basic = []string{"#15121f", "#ff6b6b", "#5fe3a1", "#ffd166", "#7aa2ff", "#e043c8", "#7ee0ff", "#d8d2e6",
	"#5c5470", "#ff8f8f", "#8af0bd", "#ffe08a", "#a3bfff", "#ff7ad9", "#a8ecff", "#ffffff"}

// toHTML turns SGR-styled text into spans.
func toHTML(s string) string {
	var b strings.Builder
	var fg, bg string
	var bold, faint, italic, under bool
	open := false
	flush := func() {
		if open {
			b.WriteString("</span>")
		}
		var st []string
		if fg != "" {
			st = append(st, "color:"+fg)
		}
		if bg != "" {
			st = append(st, "background:"+bg)
		}
		if bold {
			st = append(st, "font-weight:bold")
		}
		if faint {
			st = append(st, "opacity:.6")
		}
		if italic {
			st = append(st, "font-style:italic")
		}
		if under {
			st = append(st, "text-decoration:underline")
		}
		fmt.Fprintf(&b, `<span style="%s">`, strings.Join(st, ";"))
		open = true
	}
	color := func(ps []string, i *int) string {
		if *i+1 >= len(ps) {
			return ""
		}
		switch ps[*i+1] {
		case "2":
			if *i+4 < len(ps) {
				r, _ := strconv.Atoi(ps[*i+2])
				g, _ := strconv.Atoi(ps[*i+3])
				bl, _ := strconv.Atoi(ps[*i+4])
				*i += 4
				return fmt.Sprintf("rgb(%d,%d,%d)", r, g, bl)
			}
		case "5":
			if *i+2 < len(ps) {
				n, _ := strconv.Atoi(ps[*i+2])
				*i += 2
				if n < 16 {
					return basic[n]
				}
				return fmt.Sprintf("hsl(%d,40%%,60%%)", n*7%360)
			}
		}
		return ""
	}
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j < len(s) && s[j] == 'm' {
				ps := strings.FieldsFunc(s[i+2:j], func(r rune) bool { return r == ';' || r == ':' })
				if len(ps) == 0 {
					ps = []string{"0"}
				}
				for k := 0; k < len(ps); k++ {
					switch p := ps[k]; p {
					case "0":
						fg, bg, bold, faint, italic, under = "", "", false, false, false, false
					case "1":
						bold = true
					case "2":
						faint = true
					case "3":
						italic = true
					case "4":
						under = true
					case "22":
						bold, faint = false, false
					case "23":
						italic = false
					case "24":
						under = false
					case "39":
						fg = ""
					case "49":
						bg = ""
					case "38":
						fg = color(ps, &k)
					case "48":
						bg = color(ps, &k)
					default:
						n, _ := strconv.Atoi(p)
						switch {
						case n >= 30 && n <= 37:
							fg = basic[n-30]
						case n >= 90 && n <= 97:
							fg = basic[n-90+8]
						case n >= 40 && n <= 47:
							bg = basic[n-40]
						case n >= 100 && n <= 107:
							bg = basic[n-100+8]
						}
					}
				}
				flush()
			}
			i = j
			continue
		}
		if s[i] == 0x1b { // OSC (hyperlinks): skip to ST
			j := i + 1
			for j < len(s) && s[j] != 0x07 && !(s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\') {
				j++
			}
			if j < len(s) && s[j] == 0x1b {
				j++
			}
			i = j
			continue
		}
		switch s[i] {
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '&':
			b.WriteString("&amp;")
		default:
			b.WriteByte(s[i])
		}
	}
	if open {
		b.WriteString("</span>")
	}
	return b.String()
}
