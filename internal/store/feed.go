package store

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/ui"
)

// Slack's Activity inbox read state, item by item, when there's a browser
// session (see slack.Session). It's what "seen" on Activity and "viewed" on
// Todo are: marking one marks that item in Slack's Activity tab, and
// reading it there (or on your phone) shows here. An item is what Slack
// makes it: a mention is the message, a thread is all its replies, a DM is
// the conversation.

const (
	feedEvery   = 10 // live ticks between looks at the inbox (~30s)
	feedPages   = 3
	feedPerPage = 50
	feedHold    = 15 * time.Second // a mark of yours wins over a look that crossed it
)

type feed struct {
	has      bool
	loading  bool
	items    map[string]slack.FeedItem // by Slack's key
	byMsg    map[string]string         // channel/ts → key, for mentions
	byThread map[string]string         // channel/thread → key
	byConv   map[string]string         // channel → key, for DMs
	marked   map[string]time.Time      // keys you've just marked
	oldest   string                    // how far back what was read of it goes, if not all of it
	asked    time.Time                 // when it was last looked at
	again    bool                      // something's arrived since that look began: look again
	ticking  bool                      // a look's waiting its turn

	reconnected bool // the session's been taken again this run, after it stopped working
}

// expired is Slack no longer taking the session.
func expired(err error) bool {
	var e *slack.Error
	if errors.As(err, &e) {
		return e.Code == "invalid_auth" || e.Code == "not_authed" || e.Code == "token_revoked"
	}
	return strings.Contains(err.Error(), "403")
}

// reconnect takes the session again from the desktop app, quietly.
func (s *Store) reconnect() tea.Cmd {
	me := s.Me.Data
	return func() tea.Msg {
		sess, _, err := slack.ConnectSession(context.Background(), me, false, func(string) {})
		return do(func() tea.Cmd {
			if err != nil {
				return ui.Toast("Slack's Activity read state stopped working (signed out?): run slk session")
			}
			s.Slack.UseSession(sess)
			s.on.failed = time.Time{} // signed in again: show as active again too
			return tea.Batch(s.loadFeed(), s.goOnline())
		})
	}
}

type feedMsg struct {
	items []slack.FeedItem
	err   error
	more  bool // Slack's inbox goes back further than was read
}

// HasFeed is whether Slack's own Activity read state is known.
func (s *Store) HasFeed() bool { return s.feed.has }

func (s *Store) loadFeed() tea.Cmd {
	if s.Slack == nil || !s.Slack.HasSession() || s.feed.loading {
		return nil
	}
	s.feed.loading, s.feed.asked = true, time.Now()
	return func() tea.Msg {
		var all []slack.FeedItem
		cursor := ""
		for range feedPages {
			items, next, err := s.Slack.ActivityFeed(feedPerPage, cursor)
			all = append(all, items...)
			if err != nil {
				return feedMsg{all, err, true}
			}
			if cursor = next; cursor == "" {
				break
			}
		}
		return feedMsg{all, nil, cursor != ""}
	}
}

func (s *Store) fed(msg feedMsg) tea.Cmd {
	s.feed.loading = false
	var again tea.Cmd
	if s.feed.again {
		s.feed.again = false
		again = s.askFeed()
	}
	if msg.err != nil && len(msg.items) == 0 {
		if expired(msg.err) && !s.feed.reconnected {
			s.feed.reconnected = true // once a run: the desktop app's session may be newer
			return s.reconnect()
		}
		if !s.feed.has {
			return ui.Toast("couldn't read Slack's Activity inbox: " + msg.err.Error() + " (slk session to sign in again)")
		}
		return nil
	}
	f := &s.feed
	old := f.items
	f.items = make(map[string]slack.FeedItem, len(msg.items))
	f.byMsg, f.byThread, f.byConv = map[string]string{}, map[string]string{}, map[string]string{}
	for _, it := range msg.items {
		if at, ok := f.marked[it.Key]; ok && time.Since(at) < feedHold {
			if was, ok := old[it.Key]; ok {
				it.Unread = was.Unread
			}
		}
		f.items[it.Key] = it
		s.sawRead(it)
		switch it.Type {
		case "thread_v2":
			f.byThread[it.Channel+"/"+it.ThreadTS] = it.Key
		case "dm":
			f.byConv[it.Channel] = it.Key
		default:
			f.byMsg[it.Channel+"/"+it.TS] = it.Key
		}
	}
	f.has = true
	f.oldest = ""
	if msg.more { // anything older than this is past what was read of it
		for _, it := range msg.items {
			if f.oldest == "" || it.TS != "" && slack.CmpTS(it.TS, f.oldest) < 0 {
				f.oldest = it.TS
			}
		}
	}
	if s.todoDirty {
		s.todoDirty = false
		s.saveTodo()
	}
	return tea.Batch(changed(), s.claimed(), again, s.feedMentions(msg.items))
}

// feedFor is the Activity item a message belongs to, if Slack has one.
func (s *Store) feedFor(m slack.Message) (slack.FeedItem, bool) {
	f := &s.feed
	if !f.has {
		return slack.FeedItem{}, false
	}
	if k, ok := f.byMsg[m.Channel+"/"+m.TS]; ok {
		return f.items[k], true
	}
	if m.ThreadTS != "" {
		if k, ok := f.byThread[m.Channel+"/"+m.ThreadTS]; ok {
			return f.items[k], true
		}
	}
	if k, ok := f.byConv[m.Channel]; ok {
		return f.items[k], true
	}
	return slack.FeedItem{}, false
}

// markFeed marks Activity items read or unread on Slack, at once here.
func (s *Store) markFeed(read bool, items []slack.FeedItem) tea.Cmd {
	if s.feed.marked == nil {
		s.feed.marked = map[string]time.Time{}
	}
	var todo []slack.FeedItem
	for _, it := range items {
		cur := s.feed.items[it.Key]
		if cur.Unread != read {
			continue // already so
		}
		cur.Unread = !read
		s.feed.items[it.Key] = cur
		s.feed.marked[it.Key] = time.Now()
		todo = append(todo, cur)
	}
	if len(todo) == 0 {
		return nil
	}
	return tea.Batch(changed(), func() tea.Msg {
		for _, it := range todo {
			mark := s.Slack.ActivityMarkRead
			if !read {
				mark = s.Slack.ActivityMarkUnread
			}
			if err := mark(it); err != nil {
				return ui.ToastMsg{Text: "couldn't change it in Slack's Activity: " + err.Error(), Err: true}
			}
		}
		return nil
	})
}
