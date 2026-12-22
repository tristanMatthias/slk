// Package sim is a simulated Slack: an "acme" workspace with channels, DMs,
// threads, mentions and reactions, answering the Web API calls slk makes from
// memory. It backs `slk --demo` and the tests, so nothing is ever sent to a
// real workspace by either.
package sim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tristanmatthias/slk/internal/slack"
)

// Me is who you are in the simulated workspace.
const Me = "U00ME"

// World is the simulated workspace. Its fields are what's in it; lock mu to
// look at them while it's running.
type World struct {
	mu          sync.Mutex
	Users       []slack.User
	Convs       []slack.Conversation
	Msgs        map[string][]slack.Message // by channel, oldest first, replies included
	LastRead    map[string]string
	FeedRead    map[string]bool   // Activity items you've read, by Slack's key
	Uploads     map[string][]byte // what's been uploaded, by file ID
	uploadNames map[string]string
	Latency     time.Duration
	Snooze      string          // minutes, while snoozed
	Away        map[string]bool // who's away; everyone else is active
	// Outsiders are people from other organizations: in shared channels,
	// known to users.info but not in users.list.
	Outsiders []slack.User
	Groups    []Group         // user groups, like @on-call
	Follows   map[string]bool // threads you've followed without writing in them, by channel/root
	// Unindexed is messages search can\'t find yet, by TS: Slack\'s search
	// takes a while to catch up.
	Unindexed map[string]bool
	Calls     []string // every method called, in order
	Fail      map[string]string
	clock     time.Time
	seq       int
	sock      sockets
	rtm       rtm
}

// New is the workspace as it starts.
func New() *World {
	w := &World{Msgs: map[string][]slack.Message{}, LastRead: map[string]string{}, FeedRead: map[string]bool{}, Uploads: map[string][]byte{}, uploadNames: map[string]string{}, Away: map[string]bool{Ola: true, Sam: true}, Fail: map[string]string{}, clock: time.Now()}
	w.seed()
	return w
}

// Client is a slack.Client talking to the world.
func (w *World) Client() *slack.Client {
	c := slack.NewWith("https://acme.slack.test/api/", slack.Static("xoxp-sim"), &http.Client{Transport: w})
	c.SessionBase = c.Base // Slack's Activity inbox too, as if signed in in the browser
	c.UseSession(slack.Session{Token: "xoxc-sim", Cookie: "sim"})
	return c
}

// Called is how many times method has been called.
func (w *World) Called(method string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, c := range w.Calls {
		if c == method {
			n++
		}
	}
	return n
}

// Find is the message with this TS, anywhere.
func (w *World) Find(ts string) (slack.Message, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, ms := range w.Msgs {
		for _, m := range ms {
			if m.TS == ts {
				return m, true
			}
		}
	}
	return slack.Message{}, false
}

// Say has someone send a message, as if from another Slack client: for the
// demo's liveliness and tests of what arrives while you watch.
func (w *World) Say(user, channel, thread, text string) slack.Message {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.post(user, channel, thread, text, false)
}

// next is a new timestamp, after every other.
func (w *World) next() string {
	w.seq++
	t := time.Now().Truncate(time.Microsecond) // as fine as a TS goes
	if !t.After(w.clock) {
		t = w.clock.Add(time.Millisecond)
	}
	w.clock = t
	return slack.TS(t)
}

func (w *World) post(user, channel, thread, text string, broadcast bool) slack.Message {
	m := slack.Message{Channel: channel, TS: w.next(), ThreadTS: thread, User: user, Text: text, Broadcast: broadcast}
	if broadcast {
		m.Subtype = "thread_broadcast"
	}
	w.Msgs[channel] = append(w.Msgs[channel], m)
	if thread != "" {
		ms := w.Msgs[channel]
		for i := range ms {
			if ms[i].TS == thread {
				ms[i].ThreadTS = thread
				ms[i].ReplyCount++
				ms[i].LatestReply = m.TS
				if !slices.Contains(ms[i].ReplyUsers, user) {
					ms[i].ReplyUsers = append(ms[i].ReplyUsers, user)
				}
			}
		}
	}
	if user == Me {
		w.LastRead[channel] = m.TS
	}
	w.emitMessage(m)
	return m
}

// RoundTrip answers a call to the Web API.
func (w *World) RoundTrip(req *http.Request) (*http.Response, error) {
	if w.Latency > 0 {
		time.Sleep(w.Latency)
	}
	if raw, ok := w.rawFile(req); ok { // an upload, or a file's bytes: not the API
		return raw, nil
	}
	method := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]
	body, _ := io.ReadAll(req.Body)
	q, _ := url.ParseQuery(string(body))
	w.mu.Lock()
	w.Calls = append(w.Calls, method)
	var out any
	err := w.Fail[method]
	if err == "" {
		out, err = w.answer(method, q)
	}
	w.mu.Unlock()
	res := map[string]any{"ok": err == ""}
	if err != "" {
		res["error"] = err
	} else if m, ok := out.(map[string]any); ok {
		for k, v := range m {
			res[k] = v
		}
	}
	b, _ := json.Marshal(res)
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(b)), Request: req}, nil
}

type obj = map[string]any

func (w *World) conv(id string) (slack.Conversation, bool) {
	for _, c := range w.Convs {
		if c.ID == id {
			return c, true
		}
	}
	return slack.Conversation{}, false
}

func wireConv(c slack.Conversation) obj {
	o := obj{"id": c.ID, "name": c.Name, "is_channel": c.Kind == slack.KindChannel, "is_group": c.Kind == slack.KindPrivate,
		"is_im": c.Kind == slack.KindDM, "is_mpim": c.Kind == slack.KindGroup, "is_private": c.Kind != slack.KindChannel,
		"topic": obj{"value": c.Topic}, "purpose": obj{"value": c.Purpose}, "updated": c.Updated}
	if c.User != "" {
		o["user"] = c.User
	}
	return o
}

func wireMsg(m slack.Message) obj {
	o := obj{"type": "message", "ts": m.TS, "text": m.Text}
	if m.User != "" {
		o["user"] = m.User
	}
	if m.ThreadTS != "" {
		o["thread_ts"] = m.ThreadTS
	}
	if m.Subtype != "" {
		o["subtype"] = m.Subtype
	}
	if m.Username != "" {
		o["username"], o["bot_id"] = m.Username, "B1"
	}
	if m.ReplyCount > 0 {
		o["reply_count"], o["latest_reply"], o["reply_users"] = m.ReplyCount, m.LatestReply, m.ReplyUsers
	}
	if len(m.Reactions) > 0 {
		o["reactions"] = m.Reactions
	}
	if len(m.Files) > 0 {
		o["files"] = m.Files
	}
	if m.Edited {
		o["edited"] = obj{"ts": m.TS}
	}
	return o
}

func (w *World) top(ch string) []slack.Message {
	var out []slack.Message
	for _, m := range w.Msgs[ch] {
		if !m.IsReply() || m.Broadcast {
			out = append(out, m)
		}
	}
	return out
}

func (w *World) answer(method string, q url.Values) (any, string) {
	if strings.HasPrefix(method, "activity.") || method == "usergroups.list" {
		return w.answerFeed(method, q)
	}
	if strings.HasPrefix(method, "files.") {
		return w.answerFiles(method, q)
	}
	switch method {
	case "auth.test":
		return obj{"url": "https://acme.slack.test/", "team": "Acme", "user": "you", "team_id": "T1", "user_id": Me}, ""
	case "users.list":
		var ms []obj
		for _, u := range w.Users {
			ms = append(ms, obj{"id": u.ID, "name": u.Name, "real_name": u.RealName, "is_bot": u.Bot, "deleted": u.Deleted, "tz": u.TZ,
				"profile": obj{"display_name": u.Display, "real_name": u.RealName, "title": u.Title, "status_text": u.Status}})
		}
		return obj{"members": ms}, ""
	case "users.getPresence":
		for _, u := range w.Users {
			if u.ID == q.Get("user") {
				p := "active"
				if w.Away[u.ID] || u.Bot {
					p = "away"
				}
				return obj{"presence": p}, ""
			}
		}
		return nil, "user_not_found"
	case "users.info":
		for _, u := range append(slices.Clone(w.Users), w.Outsiders...) {
			if u.ID == q.Get("user") {
				return obj{"user": obj{"id": u.ID, "name": u.Name, "profile": obj{"display_name": u.Display, "real_name": u.RealName}}}, ""
			}
		}
		return nil, "user_not_found"
	case "users.conversations":
		var cs []obj
		for _, c := range w.Convs {
			cs = append(cs, wireConv(c))
		}
		return obj{"channels": cs}, ""
	case "conversations.info":
		c, ok := w.conv(q.Get("channel"))
		if !ok {
			return nil, "channel_not_found"
		}
		o := wireConv(c)
		o["last_read"] = w.LastRead[c.ID]
		if c.IsDM() {
			top := w.top(c.ID)
			n := 0
			for _, m := range top {
				if slack.CmpTS(m.TS, w.LastRead[c.ID]) > 0 && m.User != Me {
					n++
				}
			}
			o["unread_count_display"] = n
			if len(top) > 0 {
				o["latest"] = wireMsg(top[len(top)-1])
			}
		}
		return obj{"channel": o}, ""
	case "conversations.history":
		ch := q.Get("channel")
		if _, ok := w.conv(ch); !ok {
			return nil, "channel_not_found"
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		if limit <= 0 {
			limit = 100
		}
		latest, oldest := q.Get("latest"), q.Get("oldest")
		var out []obj
		top := w.top(ch)
		more := false
		for i := len(top) - 1; i >= 0; i-- {
			m := top[i]
			edge := 0 // inclusive: latest and oldest themselves count
			if q.Get("inclusive") == "true" {
				edge = 1
			}
			if latest != "" && slack.CmpTS(m.TS, latest) >= edge || oldest != "" && slack.CmpTS(m.TS, oldest) <= -edge {
				continue
			}
			if len(out) == limit {
				more = true
				break
			}
			out = append(out, wireMsg(m))
		}
		return obj{"messages": out, "has_more": more}, ""
	case "conversations.replies":
		ch, ts := q.Get("channel"), q.Get("ts")
		var out []obj
		for _, m := range w.Msgs[ch] {
			if m.TS == ts || m.ThreadTS == ts {
				out = append(out, wireMsg(m))
			}
		}
		if len(out) == 0 {
			return nil, "thread_not_found"
		}
		return obj{"messages": out}, ""
	case "conversations.members":
		var ids []string
		for _, u := range w.Users {
			ids = append(ids, u.ID)
		}
		return obj{"members": ids}, ""
	case "dnd.setSnooze":
		w.Snooze = q.Get("num_minutes")
		return nil, ""
	case "dnd.endSnooze":
		if w.Snooze == "" {
			return nil, "snooze_not_active"
		}
		w.Snooze = ""
		return nil, ""
	case "conversations.mark":
		w.LastRead[q.Get("channel")] = q.Get("ts")
		return nil, ""
	case "conversations.open":
		users := q.Get("users")
		for _, c := range w.Convs {
			if c.Kind == slack.KindDM && c.User == users {
				return obj{"channel": obj{"id": c.ID}}, ""
			}
		}
		id := fmt.Sprintf("D%04d", len(w.Convs))
		w.Convs = append(w.Convs, slack.Conversation{ID: id, Kind: slack.KindDM, User: users})
		return obj{"channel": obj{"id": id}}, ""
	case "search.messages":
		return w.search(q), ""
	case "reactions.list":
		var items []obj
		for ch, ms := range w.Msgs {
			for _, m := range ms {
				for _, r := range m.Reactions {
					if slices.Contains(r.Users, Me) {
						items = append(items, obj{"type": "message", "channel": ch, "message": wireMsg(m)})
						break
					}
				}
			}
		}
		return obj{"items": items}, ""
	case "reactions.add", "reactions.remove":
		m := w.msg(q.Get("channel"), q.Get("timestamp"))
		if m == nil {
			return nil, "message_not_found"
		}
		on := method == "reactions.add"
		if m.Reacted(q.Get("name"), Me) == on {
			return nil, map[bool]string{true: "already_reacted", false: "no_reaction"}[on]
		}
		*m = m.WithReaction(q.Get("name"), Me, on)
		w.emit(obj{"type": map[bool]string{true: "reaction_added", false: "reaction_removed"}[on], "user": Me,
			"reaction": q.Get("name"), "item": obj{"type": "message", "channel": m.Channel, "ts": m.TS}})
		return nil, ""
	case "apps.connections.open":
		return obj{"url": w.socketURL()}, ""
	case "rtm.connect":
		return obj{"url": w.rtmURL()}, ""
	case "chat.postMessage":
		ch := q.Get("channel")
		if _, ok := w.conv(ch); !ok {
			return nil, "channel_not_found"
		}
		m := w.post(Me, ch, q.Get("thread_ts"), q.Get("text"), q.Get("reply_broadcast") == "true")
		return obj{"ts": m.TS, "channel": ch, "message": wireMsg(m)}, ""
	case "chat.update":
		m := w.msg(q.Get("channel"), q.Get("ts"))
		if m == nil {
			return nil, "message_not_found"
		}
		if m.User != Me {
			return nil, "cant_update_message"
		}
		m.Text, m.Edited = q.Get("text"), true
		w.emit(obj{"type": "message", "subtype": "message_changed", "channel": m.Channel, "message": wireMsg(*m)})
		return nil, ""
	case "chat.delete":
		ch, ts := q.Get("channel"), q.Get("ts")
		m := w.msg(ch, ts)
		if m == nil {
			return nil, "message_not_found"
		}
		if m.User != Me {
			return nil, "cant_delete_message"
		}
		w.Msgs[ch] = slices.DeleteFunc(w.Msgs[ch], func(x slack.Message) bool { return x.TS == ts })
		w.emit(obj{"type": "message", "subtype": "message_deleted", "channel": ch, "deleted_ts": ts})
		return nil, ""
	}
	return nil, "unknown_method"
}

func (w *World) msg(ch, ts string) *slack.Message {
	for i := range w.Msgs[ch] {
		if w.Msgs[ch][i].TS == ts {
			return &w.Msgs[ch][i]
		}
	}
	return nil
}

// search understands the queries slk makes: "*", "<@U…>", "from:<@U…>",
// "to:me", "is:thread", "in:#name", "after:", and plain words.
func (w *World) search(q url.Values) obj {
	terms := strings.Fields(q.Get("query"))
	count, _ := strconv.Atoi(q.Get("count"))
	if count <= 0 {
		count = 20
	}
	var all []slack.Message
	for _, ms := range w.Msgs {
		all = append(all, ms...)
	}
	slices.SortFunc(all, func(a, b slack.Message) int { return slack.CmpTS(b.TS, a.TS) })
	var out []obj
	total := 0
	for _, m := range all {
		c, _ := w.conv(m.Channel)
		if !w.matches(m, c, terms) || w.Unindexed[m.TS] {
			continue
		}
		total++
		if len(out) >= count {
			continue
		}
		o := wireMsg(m)
		o["channel"] = wireConv(c)
		link := "https://acme.slack.test/archives/" + m.Channel + "/p" + strings.ReplaceAll(m.TS, ".", "")
		if m.ThreadTS != "" {
			link += "?thread_ts=" + m.ThreadTS
		}
		o["permalink"] = link
		delete(o, "thread_ts") // as Slack: only the link says
		out = append(out, o)
	}
	return obj{"messages": obj{"total": total, "matches": out}}
}

func (w *World) matches(m slack.Message, c slack.Conversation, terms []string) bool {
	for _, t := range terms {
		switch {
		case t == "*":
		case t == "is:thread":
			if m.ThreadTS == "" {
				return false
			}
		case t == "to:me":
			if c.Kind != slack.KindDM && c.Kind != slack.KindGroup || m.User == Me {
				return false
			}
		case t == "from:me" || t == "from:<@"+Me+">":
			if m.User != Me {
				return false
			}
		case strings.HasPrefix(t, "from:<@"):
			if m.User != strings.TrimSuffix(strings.TrimPrefix(t, "from:<@"), ">") {
				return false
			}
		case strings.HasPrefix(t, "in:#"):
			if c.Name != t[4:] {
				return false
			}
		case strings.HasPrefix(t, "after:"), strings.HasPrefix(t, "before:"):
		default:
			if !strings.Contains(strings.ToLower(m.Text), strings.ToLower(t)) {
				return false
			}
		}
	}
	return true
}
