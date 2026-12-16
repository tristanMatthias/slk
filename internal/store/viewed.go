package store

import (
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
	"github.com/tristanmatthias/slk/internal/state"
	"github.com/tristanmatthias/slk/internal/ui"
)

// Viewed is a mark on one message: you've seen it. Activity hides what's
// viewed (unless you show all of it), Todo moves it along.
//
// It follows Slack's Activity read state (see feed.go) as closely as that
// lets it. A mention is its own item there, so viewing a mention is Slack's
// "Mark as read" on it. A thread or a DM is one item for all its messages,
// so each message is marked here, and the item's marked read in Slack once
// every message of it you've been shown is viewed. Reading it in Slack
// views all it had then (readTo). Messages Slack has no item for are marked
// here only. Marks are kept in todo.json with what you've saved; no
// reactions either way.

var (
	viewedSetting = state.Setting[map[string]bool]{Key: "viewed", File: "todo.json"}
	readToSetting = state.Setting[map[string]string]{Key: "readTo", File: "todo.json"}
	savedSetting  = state.Setting[[]slack.Message]{Key: "saved", File: "todo.json"}
)

const (
	keepViewed = 2000
	keepSteps  = 200 // undo history
)

func (s *Store) loadTodo() {
	if s.todoLoaded {
		return
	}
	s.todoLoaded = true
	if s.Demo {
		s.viewed, s.readTo = map[string]bool{}, map[string]string{}
		return
	}
	s.viewed = viewedSetting.Get(map[string]bool{})
	s.readTo = readToSetting.Get(map[string]string{})
	s.saved = savedSetting.Get(nil)
}

func (s *Store) saveTodo() {
	if s.Demo {
		return
	}
	if len(s.viewed) > keepViewed { // the oldest go: they're long off the list
		keys := make([]string, 0, len(s.viewed))
		for k := range s.viewed {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, func(a, b string) int { return slack.CmpTS(tsOfKey(a), tsOfKey(b)) })
		for _, k := range keys[:len(keys)-keepViewed] {
			delete(s.viewed, k)
		}
	}
	viewed, readTo, saved := clone(s.viewed), clone(s.readTo), slices.Clone(s.saved)
	go func() { viewedSetting.Set(viewed); readToSetting.Set(readTo); savedSetting.Set(saved) }()
}

func clone[V any](m map[string]V) map[string]V {
	out := make(map[string]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func tsOfKey(k string) string {
	for i := len(k) - 1; i >= 0; i-- {
		if k[i] == '/' {
			return k[i+1:]
		}
	}
	return k
}

// grouped is an Activity item that's many messages: a thread, or a DM.
func grouped(it slack.FeedItem) bool { return it.Type == "thread_v2" || it.Type == "dm" }

// Viewed is whether you've viewed m.
func (s *Store) Viewed(m slack.Message) bool {
	s.loadTodo()
	it, inSlack := s.feedFor(m)
	if inSlack && !grouped(it) {
		return !it.Unread
	}
	if v, ok := s.viewed[m.Key()]; ok {
		return v
	}
	if inSlack {
		to, ok := s.readTo[it.Key]
		return !it.Unread || ok && slack.CmpTS(m.TS, to) <= 0
	}
	return m.Reacted(MarkViewed, s.Me.Data.UserID) // from before: your 👀
}

// sawRead notes a thread or DM Slack says is read: all it had is viewed,
// even once something new comes in.
func (s *Store) sawRead(it slack.FeedItem) {
	s.loadTodo()
	if !grouped(it) || it.Unread || it.FeedTS == "" {
		return
	}
	if to, ok := s.readTo[it.Key]; !ok || slack.CmpTS(it.FeedTS, to) > 0 {
		s.readTo[it.Key] = it.FeedTS
		s.todoDirty = true
	}
}

// group is the messages on your activity that are in Slack's item it.
func (s *Store) group(it slack.FeedItem) []slack.Message {
	var out []slack.Message
	for _, a := range s.Activity.Data {
		if f, ok := s.feedFor(a.Message); ok && f.Key == it.Key {
			out = append(out, a.Message)
		}
	}
	return out
}

type viewStep struct {
	on bool
	ms []slack.Message
}

// SetViewed marks just these messages viewed, or not. It can be undone.
func (s *Store) SetViewed(on bool, ms ...slack.Message) tea.Cmd {
	var change []slack.Message
	for _, m := range ms {
		if s.Viewed(m) != on {
			change = append(change, m)
		}
	}
	if len(change) == 0 {
		return nil
	}
	s.viewUndo = append(s.viewUndo, viewStep{on, change})
	if len(s.viewUndo) > keepSteps {
		s.viewUndo = s.viewUndo[1:]
	}
	s.viewRedo = nil
	return s.setViewed(on, change)
}

// UndoViewed takes back the last viewed marks. It says which message to
// show: the first it changed.
func (s *Store) UndoViewed() (tea.Cmd, string) {
	if len(s.viewUndo) == 0 {
		return ui.Toast("nothing to undo"), ""
	}
	st := s.viewUndo[len(s.viewUndo)-1]
	s.viewUndo = s.viewUndo[:len(s.viewUndo)-1]
	s.viewRedo = append(s.viewRedo, st)
	return tea.Batch(s.setViewed(!st.on, st.ms), ui.Toast("↶ "+viewedWord(!st.on, len(st.ms)))), st.ms[0].Key()
}

// RedoViewed puts back what UndoViewed took back.
func (s *Store) RedoViewed() (tea.Cmd, string) {
	if len(s.viewRedo) == 0 {
		return ui.Toast("nothing to redo"), ""
	}
	st := s.viewRedo[len(s.viewRedo)-1]
	s.viewRedo = s.viewRedo[:len(s.viewRedo)-1]
	s.viewUndo = append(s.viewUndo, st)
	return tea.Batch(s.setViewed(st.on, st.ms), ui.Toast("↷ "+viewedWord(st.on, len(st.ms)))), st.ms[0].Key()
}

func viewedWord(on bool, n int) string {
	w := "not viewed"
	if on {
		w = "viewed"
	}
	if n > 1 {
		return strconv.Itoa(n) + " " + w
	}
	return w
}

func (s *Store) setViewed(on bool, ms []slack.Message) tea.Cmd {
	s.loadTodo()
	me := s.Me.Data.UserID
	cmds := []tea.Cmd{changed()}
	read, unread := map[string]slack.FeedItem{}, map[string]slack.FeedItem{}
	for _, m := range ms {
		it, inSlack := s.feedFor(m)
		switch {
		case inSlack && !grouped(it): // a mention: Slack's own item
			delete(s.viewed, m.Key())
			if on {
				read[it.Key] = it
			} else {
				unread[it.Key] = it
			}
		case inSlack && on:
			s.viewed[m.Key()] = true
			if !slices.ContainsFunc(s.group(it), func(o slack.Message) bool { return !s.Viewed(o) }) {
				read[it.Key] = it // all of it's viewed: so it's read
			}
		case inSlack:
			if _, ok := unread[it.Key]; !ok && s.Viewed(m) {
				// the rest of it stays viewed, just not this one
				for _, o := range s.group(it) {
					if o.Key() != m.Key() && s.Viewed(o) {
						s.viewed[o.Key()] = true
					}
				}
				delete(s.readTo, it.Key)
				if !it.Unread {
					unread[it.Key] = it
				}
			}
			s.viewed[m.Key()] = false
		case on:
			s.viewed[m.Key()] = true
		default:
			delete(s.viewed, m.Key())
			if m.Reacted(MarkViewed, me) {
				cmds = append(cmds, s.React(m, MarkViewed, false))
			}
		}
	}
	for _, it := range read {
		s.sawRead(slack.FeedItem{Type: it.Type, Key: it.Key, FeedTS: it.FeedTS})
	}
	s.saveTodo()
	return tea.Batch(append(cmds, s.markFeed(true, values(read)), s.markFeed(false, values(unread)))...)
}

func values(m map[string]slack.FeedItem) []slack.FeedItem {
	out := make([]slack.FeedItem, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

// Saved is what you've kept on your todo list from a conversation.
func (s *Store) Saved() []slack.Message {
	s.loadTodo()
	return s.saved
}

// IsSaved is whether m is on your todo list by your choice.
func (s *Store) IsSaved(m slack.Message) bool {
	s.loadTodo()
	return slices.ContainsFunc(s.saved, func(x slack.Message) bool { return x.Key() == m.Key() })
}

// SetSaved puts m on your todo list, or takes it off. It's kept here, not on
// Slack, so nobody sees it.
func (s *Store) SetSaved(on bool, m slack.Message) tea.Cmd {
	s.loadTodo()
	s.saved = slices.DeleteFunc(s.saved, func(x slack.Message) bool { return x.Key() == m.Key() })
	if on {
		s.saved = append(s.saved, m)
	}
	s.saveTodo()
	return changed()
}
