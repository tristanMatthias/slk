package app_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// root adapts the whole program to the driver's Screen, and keeps what it
// writes straight to the terminal (bells, notifications).
type root struct {
	m   *app.Model
	raw *[]string
}

func (r root) Init() tea.Cmd { return r.m.Init() }
func (r root) Update(msg tea.Msg) tea.Cmd {
	if raw, ok := msg.(tea.RawMsg); ok {
		*r.raw = append(*r.raw, fmt.Sprint(raw.Msg))
	}
	_, c := r.m.Update(msg)
	return c
}
func (r root) SetSize(w, h int)       { r.m.Update(tea.WindowSizeMsg{Width: w, Height: h}) }
func (r root) View() *lipgloss.Layer  { return lipgloss.NewLayer(r.m.View().Content) }
func (r root) Help() []ui.HelpSection { return nil }
func (r root) Crumb() string          { return "" }
func (r root) Typing() bool           { return false }

func start(t *testing.T) (*uitest.Driver, *sim.World) {
	d, w, _ := startRaw(t)
	return d, w
}

func startRaw(t *testing.T) (*uitest.Driver, *sim.World, *[]string) {
	t.Helper()
	t.Setenv("SLK_STATE_DIR", t.TempDir())
	t.Setenv("SLK_NOTIFY", "terminal") // OSC 9: written out, so tests can see it
	w := sim.New()
	st := store.New(w.Client())
	m := app.New(st,
		app.Page{Title: "Chats", Emoji: "💬", Key: ui.K.App.Chats, Screen: chats.New(st)},
		app.Page{Title: "Activity", Emoji: "🔔", Key: ui.K.App.Activity, Screen: activity.New(st)},
		app.Page{Title: "Todo", Emoji: "✅", Key: ui.K.App.Todo, Screen: todo.New(st)},
		app.Page{Title: "Search", Emoji: "🔎", Key: ui.K.App.Search, Screen: search.New(st)},
	)
	raw := &[]string{}
	return uitest.NewRoot(t, root{m, raw}, 160, 50), w, raw
}

// sent is the newest message in channel, if it's mine.
func sent(w *sim.World, channel string) string {
	ms := w.Msgs[channel]
	for i := len(ms) - 1; i >= 0; i-- {
		if ms[i].User == sim.Me && ms[i].ThreadTS == "" {
			return ms[i].Text
		}
	}
	return ""
}

func TestStartsWithConversations(t *testing.T) {
	d, _ := start(t)
	d.Contains("◆ slk", "Channels", "Direct messages", "engineering", "mira")
}

func TestJumpAndSend(t *testing.T) {
	d, w := start(t)
	d.Press("ctrl+k")
	d.Type("design")
	d.Press("enter")
	d.Contains("Pixels and their feelings", "New icon set is in Figma")
	d.Press("i")
	d.Type("hello from a test")
	d.Press("enter")
	if got := sent(w, sim.Design); got != "hello from a test" {
		t.Fatalf("design got %q", got)
	}
	d.Contains("hello from a test")
}

func TestActivityListsMentions(t *testing.T) {
	d, _ := start(t)
	d.Press("A")
	d.Contains("Mentions", "mentioned you", "terraform change")
}

func TestTodoMarksDoneWithReaction(t *testing.T) {
	d, w := start(t)
	d.Press("T")
	d.Contains("to do")
	before := w.Called("reactions.add")
	d.Press("j", "x")
	if w.Called("reactions.add") != before+1 {
		t.Fatalf("x should add a ✅ reaction; calls: %v", w.Calls[len(w.Calls)-5:])
	}
}

func TestSearchFinds(t *testing.T) {
	d, _ := start(t)
	d.Press("S")
	d.Type("retry")
	d.Press("enter")
	d.Contains(`results for "retry"`, "fix/retry-4xx")
}

func TestThreadReply(t *testing.T) {
	d, w := start(t)
	d.Press("ctrl+k")
	d.Type("design")
	d.Press("enter", "enter") // open the channel, then the selected (newest) thread
	d.Contains("Screenshots in the thread")
	before := w.Called("chat.postMessage")
	d.Press("r")
	d.Type("looks great")
	d.Press("enter")
	if w.Called("chat.postMessage") != before+1 {
		t.Fatal("reply wasn't sent")
	}
	ms := w.Msgs[sim.Design]
	if last := ms[len(ms)-1]; last.Text != "looks great" || last.ThreadTS == "" {
		t.Fatalf("want a thread reply, got %+v", last)
	}
	d.Contains("looks great")
}

func mention(w *sim.World, channel string) store.NewMsg {
	m := w.Say(sim.Mira, channel, "", "<@"+sim.Me+"> ping")
	return store.NewMsg{Item: store.Item{Message: m, Kind: store.KindMention}}
}

func notified(raw []string) bool {
	for _, r := range raw {
		if strings.HasPrefix(r, "\x1b]9;") {
			return true
		}
	}
	return false
}

func TestNotifiesOnlyWhenAway(t *testing.T) {
	d, w, raw := startRaw(t)
	d.Send(tea.FocusMsg{})
	d.Send(mention(w, sim.Design))
	if notified(*raw) {
		t.Fatal("no desktop notification while you're looking")
	}
	if !strings.Contains(strings.Join(*raw, ""), "\a") {
		t.Fatal("the bell should ring instead")
	}
	d.Send(tea.BlurMsg{})
	d.Send(mention(w, sim.Design))
	if !notified(*raw) {
		t.Fatalf("want an OSC 9 notification while away, got %q", *raw)
	}
	if !strings.Contains((*raw)[len(*raw)-1], "#design · mira: @") {
		t.Fatalf("notification text: %q", (*raw)[len(*raw)-1])
	}
}

func TestMutedConversationOnlyNotifiesMentions(t *testing.T) {
	d, w, raw := startRaw(t)
	d.Send(tea.BlurMsg{})
	d.Press("ctrl+k")
	d.Type("design")
	d.Press("enter", "h", "Z") // back to the sidebar, then the menu
	d.Contains("Mute #design")
	for range 6 { // pause ×4, tomorrow, then mute
		d.Press("j")
	}
	d.Press("k", "enter")
	d.Contains("🔕")
	m := w.Say(sim.Mira, sim.Design, "", "just chatting")
	d.Send(store.NewMsg{Item: store.Item{Message: m, Kind: store.KindReply}})
	if notified(*raw) {
		t.Fatal("a muted conversation shouldn't notify")
	}
	d.Send(mention(w, sim.Design))
	if !notified(*raw) {
		t.Fatal("a mention in a muted conversation should")
	}
}

func TestPauseSnoozesSlack(t *testing.T) {
	d, w, raw := startRaw(t)
	d.Send(tea.BlurMsg{})
	d.Press("Z", "enter") // pause for 30 minutes
	if w.Snooze != "30" {
		t.Fatalf("Slack snooze = %q, want 30", w.Snooze)
	}
	d.Contains("🔕")
	d.Send(mention(w, sim.Design))
	if notified(*raw) {
		t.Fatal("paused: no notification")
	}
	d.Press("Z", "enter") // resume
	if w.Snooze != "" {
		t.Fatal("resume should end Slack's snooze")
	}
	d.Send(mention(w, sim.Design))
	if !notified(*raw) {
		t.Fatal("resumed: notifications again")
	}
}

func TestMentionPopup(t *testing.T) {
	d, w := start(t)
	d.Press("ctrl+k")
	d.Type("design")
	d.Press("enter", "i")
	d.Type("hey @mi")
	d.Contains("Mira Okafor", "@mira · Staff engineer", "↑↓ choose")
	d.Press("enter") // picks, doesn't send
	if got := sent(w, sim.Design); got == "hey @mira " || strings.Contains(got, "<@") {
		t.Fatalf("enter in the popup sent %q", got)
	}
	d.Type("look")
	d.Press("enter")
	if got := sent(w, sim.Design); got != "hey <@"+sim.Mira+"> look" {
		t.Fatalf("sent %q", got)
	}
}

func TestMentionPopupEscKeepsText(t *testing.T) {
	d, w := start(t)
	d.Press("ctrl+k")
	d.Type("design")
	d.Press("enter", "i")
	d.Type("ping @mi")
	d.Contains("↑↓ choose")
	d.Press("esc") // closes it, still writing
	d.Lacks("↑↓ choose")
	d.Contains("-- INSERT --")
	d.Press("enter")
	if got := sent(w, sim.Design); got != "ping @mi" {
		t.Fatalf("sent %q", got)
	}
}

func TestFormattingKeys(t *testing.T) {
	d, w := start(t)
	d.Press("ctrl+k")
	d.Type("design")
	d.Press("enter", "i")
	d.Type("ship")
	d.Press("ctrl+b")
	d.Type(" it ")
	d.Press("ctrl+s")
	d.Type("now")
	d.Press("ctrl+s", "enter")
	if got := sent(w, sim.Design); got != "*ship* it ~now~" {
		t.Fatalf("sent %q", got)
	}
}

func TestThreadReplyToChannelCheckbox(t *testing.T) {
	d, w := start(t)
	d.Press("ctrl+k")
	d.Type("design")
	d.Press("enter", "enter", "r")
	d.Contains("[ ] also send to #design")
	d.Press("alt+s")
	d.Contains("[x] also send to #design")
	d.Type("shipping it")
	d.Press("enter")
	ms := w.Msgs[sim.Design]
	if last := ms[len(ms)-1]; last.Text != "shipping it" || !last.Broadcast {
		t.Fatalf("want a reply sent to the channel too, got %+v", last)
	}
	d.Contains("[ ] also send to #design") // once per reply, like Slack
	d.Type("just here")
	d.Press("enter")
	if last := w.Msgs[sim.Design][len(w.Msgs[sim.Design])-1]; last.Broadcast {
		t.Fatalf("second reply shouldn't go to the channel: %+v", last)
	}
}

func TestTodoViewedMarksThatActivityItemInSlack(t *testing.T) {
	d, w := start(t)
	d.Press("T")
	d.Contains("to do", "● 1 viewed", "4 to do · 1 viewed") // the seed's one old 👀
	reacts, marks := w.Called("reactions.add"), w.Called("conversations.mark")
	d.Press("j", "v") // ola's mention of you
	if w.Called("activity.markRead") != 1 {
		t.Fatalf("v should mark the item read in Slack's Activity: %v", w.Calls[len(w.Calls)-5:])
	}
	if w.Called("reactions.add") != reacts || w.Called("conversations.mark") != marks {
		t.Fatal("v shouldn't react or move the conversation's read line")
	}
	key := "at_user-" + sim.Engineering + "-"
	read := 0
	for k := range w.FeedRead {
		if strings.HasPrefix(k, key) {
			read++
		}
	}
	if read != 1 || len(w.FeedRead) != 1 {
		t.Fatalf("want just that mention read, got %v", w.FeedRead)
	}
	d.Contains("● 2 viewed", "3 to do · 2 viewed")
	d.Press("v")
	if w.Called("activity.markUnread") != 1 || len(w.FeedRead) != 0 {
		t.Fatalf("v again should mark it unread: %v", w.FeedRead)
	}
	d.Contains("● 1 viewed", "4 to do · 1 viewed")
	d.Press("u") // undoes that: viewed again
	d.Contains("3 to do · 2 viewed")
	d.Press("ctrl+r")
	d.Contains("4 to do · 1 viewed")
}

func TestActivityViewedHidesJustThatMessage(t *testing.T) {
	d, w := start(t)
	d.Press("A")
	d.Contains("● New 11", "terraform change", "No rush, after lunch", "Pushed the branch")
	d.Press("v") // ola's mention: Slack's own item for that message
	d.Lacks("terraform change")
	if w.Called("activity.markRead") != 1 || len(w.FeedRead) != 1 {
		t.Fatalf("v should mark that one mention read in Slack's Activity: %v", w.FeedRead)
	}
	d.Press("v") // mira's newest DM: just it, not the conversation
	d.Lacks("No rush, after lunch")
	d.Contains("Pushed the branch", "Hey, do you have a minute", "● New 9")
	if w.Called("activity.markRead") != 1 {
		t.Fatalf("one DM of three viewed shouldn't mark the DM read in Slack: %v", w.FeedRead)
	}
	d.Press("f", "f", "f", "f") // all activity: what's viewed is there too
	d.Contains("📣 All 11", "terraform change", "No rush, after lunch")
	d.Press("f") // round to what's new again
	d.Lacks("No rush, after lunch")

	d.Press("u")
	d.Contains("No rush, after lunch")
	d.Press("u")
	d.Contains("terraform change", "● New 11")
	if w.Called("activity.markUnread") != 1 || len(w.FeedRead) != 0 {
		t.Fatalf("undo should mark the mention unread again: %v", w.FeedRead)
	}
	d.Press("ctrl+r")
	d.Lacks("terraform change")
	if len(w.FeedRead) != 1 {
		t.Fatalf("redo should mark it read again: %v", w.FeedRead)
	}

	d.Press("V") // the lot: now the DMs and the thread are all viewed, so read in Slack
	d.Contains("nothing here")
	if len(w.FeedRead) < 4 {
		t.Fatalf("want every item read once all of it's viewed, got %v", w.FeedRead)
	}
	d.Press("u") // in one go
	d.Contains("● New 10", "No rush, after lunch", "Hey, do you have a minute")
	if len(w.FeedRead) != 1 {
		t.Fatalf("undoing V should leave just the mention read, got %v", w.FeedRead)
	}
}

func TestActivityUnviewOneOfAReadDM(t *testing.T) {
	d, w := start(t)
	d.Press("A", "f", "f", "f", "f") // all activity
	d.Press("V")
	d.Press("j", "v") // mira's newest DM, back to not viewed
	if w.FeedRead["dm-"+sim.DMMira] {
		t.Fatalf("the DM has a message not viewed: it should be unread in Slack: %v", w.FeedRead)
	}
	d.Press("F", "F", "F", "F") // what's new: just that one
	d.Contains("● New 1", "No rush, after lunch")
	d.Lacks("Pushed the branch", "Hey, do you have a minute")
}

func TestDropAnImageAndSendIt(t *testing.T) {
	d, w := start(t)
	path := filepath.Join(t.TempDir(), "my shot.png")
	if err := os.WriteFile(path, []byte("\x89PNG\r\n\x1a\nfake"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.Press("ctrl+k")
	d.Type("design")
	d.Press("enter", "i")
	d.Send(tea.PasteMsg{Content: "'" + path + "'"}) // what dropping a file on a terminal types
	d.Contains("📎 my shot.png", "⌫ on an empty box removes")
	d.Type("new mock")
	d.Press("enter")
	if len(w.Uploads) != 1 {
		t.Fatalf("want one upload, got %d", len(w.Uploads))
	}
	ms := w.Msgs[sim.Design]
	last := ms[len(ms)-1]
	if last.Text != "new mock" || len(last.Files) != 1 || last.Files[0].Name != "my shot.png" {
		t.Fatalf("want the message with the file, got %+v", last)
	}
	d.Lacks("⌫ on an empty box removes")
}

func TestImagesShowInTerminalsThatCan(t *testing.T) {
	t.Setenv("SLK_IMAGES", "on")
	d, _, raw := startRaw(t)
	d.Press("ctrl+k")
	d.Type("design")
	d.Press("enter")
	d.Contains("icons-v2.png")
	sent := func() bool {
		for _, r := range *raw {
			if strings.Contains(r, "\x1b_Ga=t,f=100") && strings.Contains(r, "U=1") {
				return true
			}
		}
		return false
	}
	for i := 0; i < 100 && !sent(); i++ { // the fetch happens in the background
		time.Sleep(20 * time.Millisecond)
		d.Send(struct{}{})
	}
	if !sent() {
		t.Fatal("the image should be sent to the terminal")
	}
	d.Contains(string(rune(0x10EEEE))) // and drawn where the message is
}

func TestImagesAreAChipElsewhere(t *testing.T) {
	t.Setenv("SLK_IMAGES", "off")
	d, _ := start(t)
	d.Press("ctrl+k")
	d.Type("design")
	d.Press("enter")
	d.Contains("🖼  icons-v2.png")
	d.Lacks(string(rune(0x10EEEE)))
}

func TestSidebarCollapses(t *testing.T) {
	d, _ := start(t)
	d.Press("ctrl+k")
	d.Type("design")
	d.Press("enter")
	d.Press("ctrl+b")
	d.Lacks("Direct messages")
	d.Contains("◧ ^b") // the header says where the list went
	d.Press("h")       // going to the list shows it, for now
	d.Contains("Direct messages")
	d.Press("enter")
	d.Lacks("Direct messages")
	d.Press("ctrl+b")
	d.Contains("Direct messages")
}

func TestPresenceAndCards(t *testing.T) {
	d, w := start(t)
	d.Press("ctrl+k")
	d.Type("mira")
	d.Press("enter")
	d.Press("j", "k") // a key or two: the store asks about who's been shown meanwhile
	if w.Called("users.getPresence") == 0 {
		t.Fatal("the DMs on screen should have their presence looked up")
	}
	d.Contains("mira  ● active") // the DM's header
	d.Press("A", "p")            // ola's mention: her card
	d.Contains("👤 ola", "Ola Nordmann", "○ away", "@ola · SRE", "🌴 back Monday", "💬 Message ola", "📋 Copy @ola")
	d.Press("enter")
	if w.Called("conversations.open") != 1 {
		t.Fatalf("Message should start a DM with her: %v", w.Calls[len(w.Calls)-5:])
	}
}

func TestFirstDMFromSomeoneJoinsTheSidebar(t *testing.T) {
	d, w := start(t)
	d.Contains("Direct messages")
	d.Lacks("• sam", "○ sam", "● sam")
	id, _ := w.Client().OpenDM(sim.Sam)
	m := w.Say(sim.Sam, id, "", "hi! quick question")
	d.Send(store.EventMsg(slack.Event{Type: "message", ChannelType: "im", Message: m}))
	if v := d.View(); !strings.Contains(v, "• sam") && !strings.Contains(v, "○ sam") && !strings.Contains(v, "● sam") {
		t.Fatalf("sam's DM should be in the sidebar:\n%s", v)
	}
	if w.Called("users.conversations") < 2 {
		t.Fatal("the list should be loaded again for the rest of it")
	}
}

// opened catches what slk opens in the browser.
func opened(t *testing.T) *[]string {
	var got []string
	was := ui.OpenInBrowser
	ui.OpenInBrowser = func(url string) error { got = append(got, url); return nil }
	t.Cleanup(func() { ui.OpenInBrowser = was })
	return &got
}

func TestOpenTheOneLinkInAMessage(t *testing.T) {
	d, _ := start(t)
	got := opened(t)
	d.Press("S")
	d.Type("RFC")
	d.Press("enter")
	d.Contains("RFC 42", "o open link")
	d.Press("o")
	if len(*got) != 1 || (*got)[0] != "https://docs.acme.test/rfc-42" {
		t.Fatalf("o should open the message's one link, got %v", *got)
	}
	d.Press("O")
	if len(*got) != 2 || !strings.Contains((*got)[1], "/archives/") {
		t.Fatalf("O should open the message in Slack, got %v", *got)
	}
}

func TestOpenPicksAmongSeveralLinks(t *testing.T) {
	d, w := start(t)
	got := opened(t)
	w.Say(sim.Sam, sim.Random, "", "two things: <https://github.com/acme/api/pull/7|PR #7> and <https://status.acme.test> — ask <#"+sim.Engineering+"> or <@"+sim.Kenji+">")
	d.Press("S")
	d.Type("two things")
	d.Press("enter")
	d.Contains("o 3 links") // the person doesn't count
	d.Press("o")
	d.Contains("🔗 Open…", "1 🔗 PR #7  github.com", "2 🔗 status.acme.test", "3 #  engineering", "4 👤 kenji  their card", "5 🌐 The message in Slack", "1-9 pick that one")
	d.Press("2")
	if len(*got) != 1 || (*got)[0] != "https://status.acme.test" {
		t.Fatalf("2 should open the second link, got %v", *got)
	}
	d.Press("o", "3") // a channel: opened in slk, not the browser
	if len(*got) != 1 {
		t.Fatalf("a #channel should open in slk, got %v", *got)
	}
	d.Contains("#engineering  Build things, break nothing")
}

func TestOpenWithNoLinksIsTheMessageInSlack(t *testing.T) {
	d, _ := start(t)
	got := opened(t)
	d.Press("S")
	d.Type("retry")
	d.Press("enter")
	d.Lacks("o open link", "links")
	d.Press("o")
	if len(*got) != 1 || !strings.Contains((*got)[0], "/archives/") {
		t.Fatalf("o with no links should open it in Slack, got %v", *got)
	}
}

func TestOpenASlackLinkStaysInSlk(t *testing.T) {
	d, w := start(t)
	got := opened(t)
	target := w.Msgs[sim.Engineering][0]
	link := "https://acme.slack.com/archives/" + sim.Engineering + "/p" + strings.ReplaceAll(target.TS, ".", "")
	w.Say(sim.Sam, sim.Random, "", "context here: <"+link+">")
	d.Press("S")
	d.Type("context here")
	d.Press("enter", "o")
	if len(*got) != 0 {
		t.Fatalf("a Slack message link should open in slk, not the browser: %v", *got)
	}
	d.Contains("#engineering  Build things, break nothing")
}
