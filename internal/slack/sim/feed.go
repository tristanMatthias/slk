package sim

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"github.com/tristanmatthias/slk/internal/slack"
)

// Slack's Activity inbox, worked out from the workspace the way Slack
// does: a mention of you is an item, a thread you follow is an item (its
// replies after yours: you follow one you wrote in or under, were
// mentioned in, or followed), a DM is an item. FeedRead is which are read.

type feedEntry struct {
	key, typ, channel, ts, thread string
}

func (w *World) feed() []feedEntry {
	var out []feedEntry
	for _, c := range w.Convs {
		ms := w.Msgs[c.ID]
		if c.Kind == slack.KindDM || c.Kind == slack.KindGroup {
			for i := len(ms) - 1; i >= 0; i-- {
				if ms[i].User != Me && !ms[i].IsReply() {
					out = append(out, feedEntry{key: "dm-" + c.ID, typ: "dm", channel: c.ID, ts: ms[i].TS})
					break
				}
			}
			continue
		}
		latest := map[string]string{} // thread → newest reply by someone else after you
		mine := map[string]bool{}
		for _, m := range ms {
			if m.User != Me && strings.Contains(m.Text, "<@"+Me+">") {
				key := "at_user-" + c.ID + "-" + m.TS
				if m.ThreadTS != "" {
					key += "-" + m.ThreadTS
				}
				out = append(out, feedEntry{key: key, typ: "at_user", channel: c.ID, ts: m.TS, thread: m.ThreadTS})
			}
			for _, g := range w.Groups {
				if m.User != Me && slices.Contains(g.Users, Me) && strings.Contains(m.Text, "<!subteam^"+g.ID) {
					out = append(out, feedEntry{key: "at_user_group-" + c.ID + "-" + m.TS, typ: "at_user_group", channel: c.ID, ts: m.TS, thread: m.ThreadTS})
				}
			}
			root := m.ThreadTS
			if root == "" {
				root = m.TS
			}
			switch {
			case m.User == Me:
				mine[root] = true
				delete(latest, root)
			case mine[root] && m.IsReply():
				latest[root] = m.TS
			}
			if m.User != Me && strings.Contains(m.Text, "<@"+Me+">") || w.Follows[c.ID+"/"+root] {
				mine[root] = true
			}
		}
		for root, ts := range latest {
			out = append(out, feedEntry{key: "thread_v2-" + c.ID + "-" + root, typ: "thread_v2", channel: c.ID, ts: ts, thread: root})
		}
	}
	slices.SortFunc(out, func(a, b feedEntry) int { return slack.CmpTS(b.ts, a.ts) })
	return out
}

// Group is a user group: @on-call and the like.
type Group struct {
	ID, Handle string
	Users      []string
}

func (w *World) answerFeed(method string, q url.Values) (any, string) {
	switch method {
	case "usergroups.list":
		var gs []any
		for _, g := range w.Groups {
			gs = append(gs, map[string]any{"id": g.ID, "handle": g.Handle, "users": g.Users})
		}
		return map[string]any{"usergroups": gs}, ""
	case "activity.feed":
		var items []obj
		for _, e := range w.feed() {
			it := obj{"key": e.key, "feed_ts": e.ts, "is_unread": !w.FeedRead[e.key], "is_archived": false}
			switch e.typ {
			case "thread_v2":
				it["item"] = obj{"type": e.typ, "bundle_info": obj{"payload": obj{"thread_entry": obj{"channel_id": e.channel, "thread_ts": e.thread, "latest_ts": e.ts}}}}
			case "dm":
				it["item"] = obj{"type": e.typ, "bundle_info": obj{"payload": obj{"dm_entry": obj{"latest_message": obj{"channel": e.channel, "ts": e.ts}}}}}
			default:
				it["item"] = obj{"type": e.typ, "message": obj{"channel": e.channel, "ts": e.ts, "thread_ts": e.thread}}
			}
			items = append(items, it)
		}
		return obj{"items": items, "response_metadata": obj{"next_cursor": ""}}, ""
	case "activity.markRead":
		if q.Get("key") == "" || q.Get("type") == "" || q.Get("feed_ts") == "" {
			return nil, "invalid_arguments"
		}
		w.FeedRead[q.Get("key")] = true
		return obj{}, ""
	case "activity.markUnread":
		var entries []struct{ Key string }
		if json.Unmarshal([]byte(q.Get("entries")), &entries) != nil || len(entries) == 0 {
			return nil, "invalid_arguments"
		}
		for _, e := range entries {
			delete(w.FeedRead, e.Key)
		}
		return obj{}, ""
	}
	return nil, "unknown_method"
}
