package store

import (
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/slack"
)

// Your activity is worked out, as Slack's own feed is closed to apps:
//
//   - mentions: a search for <@you>;
//   - DMs: a search for what's been sent to you;
//   - replies: a search for the threads you've written in lately, then those
//     threads, for what others have said in them since you did.
//
// The live feed adds what arrives in between (see forYou).

// Kind is why a message is on your activity.
type Kind int

const (
	KindMention Kind = iota // it mentions you
	KindReply               // a reply in a thread you're in
	KindDM                  // a direct message
)

// Item is a message on your activity.
type Item struct {
	Kind Kind
	slack.Message
	Link string
}

// how far back activity goes, and how many of your threads are looked in.
const (
	activityDays = 14
	threadsMine  = 15
)

func (s *Store) fetchActivity() ([]Item, error) {
	me, err := s.meID()
	if err != nil {
		return nil, err
	}
	var (
		mu    sync.Mutex
		items = map[string]Item{}
		first error
		wg    sync.WaitGroup
	)
	add := func(it Item) {
		mu.Lock()
		defer mu.Unlock()
		if it.User == me || it.Time().Before(time.Now().AddDate(0, 0, -activityDays)) {
			return
		}
		if was, ok := items[it.Key()]; ok && was.Kind <= it.Kind {
			return
		}
		items[it.Key()] = it
	}
	fail := func(err error) {
		mu.Lock()
		if first == nil {
			first = err
		}
		mu.Unlock()
	}
	search := func(q string, n int, kind Kind) {
		defer wg.Done()
		found, _, err := s.Slack.Search(q, n, 1)
		if err != nil {
			fail(err)
			return
		}
		for _, f := range found {
			add(Item{Kind: kind, Message: f.Message, Link: f.Link})
		}
	}
	wg.Add(3)
	go search("<@"+me+">", 60, KindMention)
	go search("to:me", 40, KindDM)
	go func() { // the threads you're in, and what's been said in them since you did
		defer wg.Done()
		found, _, err := s.Slack.Search("from:<@"+me+"> is:thread", 50, 1)
		if err != nil {
			fail(err)
			return
		}
		type thread struct{ channel, ts, since string }
		seen := map[string]bool{}
		var threads []thread
		for _, f := range found {
			root := f.Root()
			if f.ThreadTS == "" || f.Channel == "" {
				continue
			}
			key := f.Channel + "/" + root
			s.live.mineMu.Lock()
			if s.live.mine == nil {
				s.live.mine = map[string]bool{}
			}
			s.live.mine[key] = true
			s.live.mineMu.Unlock()
			if !seen[key] && len(threads) < threadsMine {
				seen[key] = true
				threads = append(threads, thread{f.Channel, root, f.TS})
			}
		}
		var tw sync.WaitGroup
		for _, t := range threads {
			tw.Add(1)
			go func() {
				defer tw.Done()
				msgs, err := s.Slack.Replies(t.channel, t.ts)
				if err != nil {
					return
				}
				// from your first word in it
				start := ""
				for _, m := range msgs {
					if m.User == me {
						start = m.TS
						break
					}
				}
				for _, m := range msgs {
					if start != "" && slack.CmpTS(m.TS, start) > 0 && m.User != me && m.IsReply() {
						add(Item{Kind: KindReply, Message: m})
					}
				}
			}()
		}
		tw.Wait()
	}()
	wg.Wait()
	for _, it := range s.fromFeed() { // what Slack's Activity inbox had that search didn't
		add(it)
	}
	if len(items) == 0 && first != nil {
		return nil, first
	}
	out := make([]Item, 0, len(items))
	for _, it := range items {
		out = append(out, it)
	}
	slices.SortFunc(out, func(a, b Item) int { return slack.CmpTS(b.TS, a.TS) })
	return out, nil
}

// meID is who you are, asking Slack if it isn't known yet. It's run off the
// UI thread.
func (s *Store) meID() (string, error) {
	if id := s.me.Load(); id != nil && *id != "" {
		return *id, nil
	}
	me, err := s.Slack.AuthTest()
	if err != nil {
		return "", err
	}
	s.me.Store(&me.UserID)
	return me.UserID, nil
}

// addActivity puts a message that's arrived on your activity.
func (s *Store) addActivity(it Item) {
	all := s.Activity.Data
	for i, was := range all {
		if was.Key() == it.Key() {
			if it.Kind < was.Kind {
				all[i].Kind = it.Kind
			}
			return
		}
	}
	next := append([]Item{it}, all...)
	s.Activity.Data, s.Activity.base = next, next
}

// Unviewed is how many activity items you haven't viewed.
func (s *Store) Unviewed() int {
	n := 0
	for _, it := range s.Activity.Data {
		if !s.Viewed(it.Message) {
			n++
		}
	}
	return n
}

// refillBlank fetches again what's on your activity with nothing to show:
// app messages slk kept before it read Block Kit.
func (s *Store) refillBlank() tea.Cmd {
	if s.Slack == nil {
		return nil
	}
	var want []slack.Message
	for _, it := range s.Activity.Data {
		if strings.TrimSpace(it.Summary()) == "" && len(it.Files) == 0 && len(want) < 40 {
			want = append(want, it.Message)
		}
	}
	if len(want) == 0 {
		return nil
	}
	return func() tea.Msg {
		got := map[string]slack.Message{}
		for _, m := range want {
			if f, err := s.Slack.Message(m.Channel, m.TS, m.ThreadTS); err == nil {
				got[f.Key()] = f
			}
		}
		return do(func() tea.Cmd {
			fill := func(x *slack.Message) {
				if f, ok := got[x.Key()]; ok {
					x.Text, x.Attachments, x.Files = f.Text, f.Attachments, f.Files
				}
			}
			for i := range s.Activity.Data {
				fill(&s.Activity.Data[i].Message)
			}
			s.eachMessage(fill)
			s.dirty = true
			return changed()
		})
	}
}
