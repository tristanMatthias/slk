// Package store is everything the app knows from Slack, once: pages don't
// keep their own copies, they show what's here. So a thing is downloaded one
// time however many pages show it, and a change made on one shows on all.
//
//   - A Query is one thing from Slack, kept up to date. Pages call Use when
//     they start, read Data whenever they draw, and get a ChangedMsg when it's
//     different.
//   - A Channel is a conversation's history, and a Thread a thread's: loaded
//     when first shown, and kept up to date while they're on screen.
//   - Writes (sending, editing, reacting, marking read) are made here at once,
//     wherever the message shows, and on Slack in the background; they're
//     undone if Slack says no.
//   - The live feed watches the whole workspace for new messages with one
//     search every few seconds: unread marks, activity and open
//     conversations all come from it (see live.go).
//   - What's here is saved to disk as you go, so the next start shows it at
//     once and loads what's changed behind it (see cache.go).
//
// Like a page, the store is only touched from Update; only fetches and
// writes run elsewhere, and bring their results back as messages.
package store

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/kitty"
	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/ui"
)

// How often things are loaded again when nothing says they've changed.
const (
	usersEvery    = 30 * time.Minute
	convsEvery    = 10 * time.Minute
	activityEvery = 90 * time.Second
	reactedEvery  = 2 * time.Minute
)

type Store struct {
	Slack    *slack.Client
	Me       *Query[slack.Me]
	Users    *Query[[]slack.User]
	Convs    *Query[[]slack.Conversation]
	Activity *Query[[]Item]          // mentions, DMs and replies to you, newest first
	Reacted  *Query[[]slack.Message] // what you've reacted to: ✅ (and, from before, 👀) are todo marks

	// Infos is where you've read to in each conversation, and its newest
	// message: what unread marks come from.
	Infos map[string]slack.Info

	users    map[string]slack.User // by ID
	byName   map[string]string     // handle or display name → ID
	convs    map[string]slack.Conversation
	chanName map[string]string // channel name → ID

	chans   map[string]*Channel
	threads map[string]*Thread
	Drafts  map[string]string // what's being written, by conversation (or thread)

	live    live
	pending map[string]int // messages with a write on its way: loads don't undo it
	ids     int
	me      atomic.Pointer[string]
	opened  []string // conversations opened, most recent last: what the cache keeps
	dirty   bool

	feed   feed   // Slack's Activity inbox, with the browser session
	groups groups // the user groups you're in, and their mentions

	images   bool           // the terminal shows images (kitty.Supported)
	pics     map[string]Pic // by file
	picSlots chan struct{}  // fetches at once
	async    chan tea.Msg   // what background work brings (see waitAsync)

	todoLoaded   bool              // viewed and saved, from todo.json
	viewed       map[string]bool   // messages you've marked viewed (true) or not (false); see viewed.go
	readTo       map[string]string // Slack's thread and DM items: read up to here
	todoDirty    bool
	viewUndo     []viewStep
	presence     map[string]*presence
	strange      strangers
	on           online
	presenceBusy bool
	presenceNext time.Time
	viewRedo     []viewStep
	saved        []slack.Message // what you've put on your todo list
	saving       sync.Mutex
	muted        map[string]bool
	// Away is set while the terminal is out of focus: what arrives in the
	// conversation on screen is news then, and nothing is marked read.
	Away bool
	// AppToken is the app-level token for the socket; without one, slk
	// asks every few seconds instead.
	AppToken   string
	events     chan slack.Event
	stopSocket func()
	// Demo is set for the simulated Slack: nothing is saved.
	Demo bool
}

func New(c *slack.Client) *Store {
	s := &Store{
		Slack: c, Infos: map[string]slack.Info{}, chans: map[string]*Channel{}, threads: map[string]*Thread{},
		Drafts: map[string]string{}, pending: map[string]int{}, pics: map[string]Pic{}, images: kitty.Supported(), picSlots: make(chan struct{}, 4), async: make(chan tea.Msg, 64),
		users: map[string]slack.User{}, byName: map[string]string{}, convs: map[string]slack.Conversation{}, chanName: map[string]string{},
	}
	s.Me = query(0, c.AuthTest)
	s.Users = query(usersEvery, c.Users)
	s.Convs = query(convsEvery, c.Conversations)
	s.Activity = query(activityEvery, s.fetchActivity)
	s.Reacted = query(reactedEvery, func() ([]slack.Message, error) { return c.Reacted(200) })
	s.Me.then = func() tea.Cmd { id := s.Me.Data.UserID; s.me.Store(&id); s.dirty = true; return nil }
	s.Users.then = func() tea.Cmd { s.indexUsers(); s.dirty = true; return nil }
	s.Convs.then = func() tea.Cmd { s.keepMet(); s.dirty = true; return s.loadInfos() }
	s.Activity.then = func() tea.Cmd { s.dirty = true; return nil }
	return s
}

// ChangedMsg tells every screen that something here is different. Loaded is
// what has just been loaded, or nil for a change made here.
type ChangedMsg struct{ Loaded any }

// doMsg brings what happened elsewhere back to Update.
type doMsg struct{ do func() tea.Cmd }

func do(f func() tea.Cmd) tea.Msg { return doMsg{f} }

// Do runs f on the UI thread, where the store may be changed: for what's
// decided elsewhere, like the yes to a question.
func (s *Store) Do(f func() tea.Cmd) tea.Cmd { return func() tea.Msg { return doMsg{f} } }

// Update takes the store's own messages. The app gives it every one first.
func (s *Store) Update(msg tea.Msg) (cmd tea.Cmd, mine bool) {
	if _, waiting := msg.(asyncMsg); !waiting {
		if done := s.drainAsync(); done != nil { // finished in the background meanwhile
			c, mine := s.Update(msg)
			return tea.Batch(done, c), mine
		}
	}
	look := s.lookPresence() // whoever's been shown since
	if look == nil {
		look = s.lookStrangers()
	}
	if look != nil {
		c, mine := s.Update(msg)
		return tea.Batch(look, c), mine
	}
	switch m := msg.(type) {
	case presenceMsg:
		return s.gotPresence(m), true
	case strangersMsg:
		return s.gotStrangers(m), true
	case onlineDone:
		return s.onlineDone(m), true
	case groupsMsg:
		return s.gotGroups(m), true
	case doMsg:
		return m.do(), true
	case liveTick:
		return s.liveTick(), true
	case eventMsg:
		return s.event(m.ev), true
	case saveTick:
		return s.saveTick(), true
	case feedMsg:
		return s.fed(m), true
	case askMsg:
		return s.asked(), true
	case asyncMsg:
		cmd, _ := s.Update(m.msg)
		return tea.Batch(cmd, s.waitAsync()), true
	case picMsg:
		return s.gotPic(m), true
	}
	return nil, false
}

// Start loads what every page needs, and starts the live feed and saving.
func (s *Store) Start() tea.Cmd {
	return tea.Batch(s.Me.Use(), s.Users.Use(), s.Convs.Use(), s.Activity.Use(), s.Reacted.Use(),
		s.startLive(), s.startSocket(), s.loadFeed(), s.waitAsync(), s.refillBlank(), s.Active(), s.lookGroups(), tea.Tick(saveEvery, func(time.Time) tea.Msg { return saveTick{} }))
}

func changed() tea.Cmd { return ui.Emit(ChangedMsg{}) }

// ---- names ----

func (s *Store) indexUsers() {
	clear(s.users)
	clear(s.byName)
	for _, u := range s.Users.Data {
		s.users[u.ID] = u
		if u.Deleted {
			continue
		}
		for _, n := range []string{u.Name, u.Display} {
			if n != "" {
				if _, taken := s.byName[strings.ToLower(n)]; !taken {
					s.byName[strings.ToLower(n)] = u.ID
				}
			}
		}
	}
}

func (s *Store) indexConvs() {
	clear(s.convs)
	clear(s.chanName)
	for _, c := range s.Convs.Data {
		s.convs[c.ID] = c
		if c.Name != "" && !c.IsDM() {
			s.chanName[c.Name] = c.ID
		}
	}
}

// User is someone, by ID: as much as is known.
func (s *Store) User(id string) slack.User {
	if u, ok := s.users[id]; ok {
		return u
	}
	if id == "USLACKBOT" { // not in users.list
		return slack.User{ID: id, Name: "slackbot", RealName: "Slackbot", Bot: true}
	}
	if u, ok := s.stranger(id); ok {
		return u
	}
	return slack.User{ID: id}
}

// UserName is how someone is shown, for slack.Names.
func (s *Store) UserName(id string) string {
	if u, ok := s.users[id]; ok {
		return u.Label()
	}
	if u, ok := s.stranger(id); ok {
		return u.Label()
	}
	return ""
}

// ChannelName is a channel's name, for slack.Names.
func (s *Store) ChannelName(id string) string { return s.convs[id].Name }

// UserID finds someone by handle or display name, for slack.Lookup.
func (s *Store) UserID(name string) string { return s.byName[strings.ToLower(name)] }

// ChannelID finds a channel you're in by name, for slack.Lookup.
func (s *Store) ChannelID(name string) string { return s.chanName[name] }

// Author is who wrote a message, as shown.
func (s *Store) Author(m slack.Message) string {
	if m.User != "" {
		if n := s.UserName(m.User); n != "" {
			return n
		}
	}
	if m.Username == "" && m.BotID != "" {
		if u, ok := s.stranger(m.BotID); ok { // an app that didn't say its name
			return u.Label()
		}
	}
	return cmp.Or(m.Username, m.User, m.BotID, "someone")
}

// IsBot is whether a message is from a bot.
func (s *Store) IsBot(m slack.Message) bool {
	if m.User != "" { // a person's message stays theirs, even sent through an app (as slk's are)
		return s.User(m.User).Bot
	}
	return m.BotID != "" || m.Username != ""
}

// Conv is a conversation you're in, by ID.
func (s *Store) Conv(id string) (slack.Conversation, bool) {
	c, ok := s.convs[id]
	return c, ok
}

// Title is how a conversation is shown: "#general", "Mira Okafor", or a group
// DM's people.
func (s *Store) Title(id string) string {
	c, ok := s.convs[id]
	if !ok {
		return id
	}
	switch c.Kind {
	case slack.KindDM:
		return cmp.Or(s.UserName(c.User), c.User)
	case slack.KindGroup:
		return s.groupName(c)
	}
	return "#" + c.Name
}

// groupName is a group DM's people, other than you.
func (s *Store) groupName(c slack.Conversation) string {
	members := c.Members
	if len(members) == 0 { // "mpdm-mira--priya--you-1"
		name := strings.TrimSuffix(strings.TrimPrefix(c.Name, "mpdm-"), "-1")
		for _, n := range strings.Split(name, "--") {
			if id := s.UserID(n); id != "" {
				members = append(members, id)
			}
		}
	}
	var names []string
	for _, id := range members {
		if id != s.Me.Data.UserID {
			names = append(names, cmp.Or(s.UserName(id), id))
		}
	}
	if len(names) == 0 {
		return c.Name
	}
	return strings.Join(names, ", ")
}

// Markdown is a message's text as markdown.
func (s *Store) Markdown(text string) string { return slack.ToMarkdown(text, s, s.Me.Data.UserID) }

// Plain is a message's text as one line.
func (s *Store) Plain(text string) string { return slack.Plain(text, s, s.Me.Data.UserID) }

// Mrkdwn is what you've written, ready to send.
func (s *Store) Mrkdwn(text string) string { return slack.FromMarkdown(text, s) }

// Link is a message's permalink.
func (s *Store) Link(m slack.Message) string { return s.Slack.Link(m) }

// Mine is whether you wrote a message.
func (s *Store) Mine(m slack.Message) bool { return m.User != "" && m.User == s.Me.Data.UserID }

// MentionsMe is whether a message mentions you (or @here and the like).
func (s *Store) MentionsMe(m slack.Message) bool {
	me := s.Me.Data.UserID
	return me != "" && strings.Contains(m.Text, "<@"+me) ||
		strings.Contains(m.Text, "<!here") || strings.Contains(m.Text, "<!channel") || strings.Contains(m.Text, "<!everyone") ||
		s.mentionsGroup(m)
}

// People is everyone in the workspace who's still here, for picking one.
func (s *Store) People() []slack.User {
	var out []slack.User
	for _, u := range s.Users.Data {
		if !u.Deleted && u.ID != "USLACKBOT" {
			out = append(out, u)
		}
	}
	slices.SortFunc(out, func(a, b slack.User) int {
		return strings.Compare(strings.ToLower(a.Label()), strings.ToLower(b.Label()))
	})
	return out
}

// newID is made up for a message Slack hasn't given a TS yet.
func (s *Store) newID() string {
	s.ids++
	return "sending:" + time.Now().Format("150405.000000") + string(rune('a'+s.ids%26))
}

// Sending is whether a message is still on its way.
func Sending(m slack.Message) bool { return m.Pending || strings.HasPrefix(m.TS, "sending:") }
