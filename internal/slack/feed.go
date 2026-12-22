package slack

import (
	"encoding/json"
	"net/url"
	"strconv"
)

// Slack's Activity inbox, which only answers to the browser session (see
// Session). Each item has its own read state: a mention is one message, a
// thread is all its replies to you, a DM is the conversation. Marking one
// read marks that item, nothing else, the way Slack's Activity tab does.

// FeedItem is one thing in your Activity inbox.
type FeedItem struct {
	Type     string // at_user, thread_v2, dm, keyword, …
	Key      string // Slack's id for it: at_user-C1-171.2, thread_v2-C1-170.1, dm-D1
	FeedTS   string
	Unread   bool
	Archived bool
	Channel  string
	TS       string // the message, for a mention; the newest, for a thread or DM
	ThreadTS string // the thread it's in, or is
}

// feedTypes are the kinds of item slk asks for: what's for you to read.
const feedTypes = "at_user,at_user_group,at_channel,at_everyone,keyword,thread_v2,dm,unjoined_channel_mention"

// ActivityFeed is your Activity inbox, newest first, a page at a time.
func (c *Client) ActivityFeed(limit int, cursor string) ([]FeedItem, string, error) {
	params := url.Values{"limit": {strconv.Itoa(limit)}, "types": {feedTypes}, "mode": {"chrono_v1"}, "is_activity_inbox": {"true"}}
	if cursor != "" {
		params.Set("cursor", cursor)
	}
	var out struct {
		Items []struct {
			IsUnread   bool   `json:"is_unread"`
			IsArchived bool   `json:"is_archived"`
			FeedTS     string `json:"feed_ts"`
			Key        string `json:"key"`
			Item       struct {
				Type       string   `json:"type"`
				Message    *feedMsg `json:"message"`
				BundleInfo struct {
					Payload struct {
						Message     *feedMsg `json:"message"`
						ThreadEntry *struct {
							ChannelID string `json:"channel_id"`
							ThreadTS  string `json:"thread_ts"`
							LatestTS  string `json:"latest_ts"`
						} `json:"thread_entry"`
						DMEntry *struct {
							LatestMessage feedMsg `json:"latest_message"`
						} `json:"dm_entry"`
					} `json:"payload"`
				} `json:"bundle_info"`
			} `json:"item"`
		} `json:"items"`
		Meta struct {
			NextCursor string `json:"next_cursor"`
		} `json:"response_metadata"`
	}
	if err := c.sessionCall("activity.feed", params, &out); err != nil {
		return nil, "", err
	}
	items := make([]FeedItem, 0, len(out.Items))
	for _, raw := range out.Items {
		it := FeedItem{Type: raw.Item.Type, Key: raw.Key, FeedTS: raw.FeedTS, Unread: raw.IsUnread, Archived: raw.IsArchived}
		p := raw.Item.BundleInfo.Payload
		switch m := raw.Item.Message; {
		case m != nil:
			it.Channel, it.TS, it.ThreadTS = m.Channel, m.TS, m.ThreadTS
		case p.ThreadEntry != nil:
			it.Channel, it.TS, it.ThreadTS = p.ThreadEntry.ChannelID, p.ThreadEntry.LatestTS, p.ThreadEntry.ThreadTS
		case p.DMEntry != nil:
			it.Channel, it.TS = p.DMEntry.LatestMessage.Channel, p.DMEntry.LatestMessage.TS
		case p.Message != nil:
			it.Channel, it.TS = p.Message.Channel, p.Message.TS
		}
		items = append(items, it)
	}
	return items, out.Meta.NextCursor, nil
}

type feedMsg struct {
	TS       string `json:"ts"`
	Channel  string `json:"channel"`
	ThreadTS string `json:"thread_ts"`
}

// ActivityMarkRead marks one Activity item read, as Slack's own "Mark as
// read" does.
func (c *Client) ActivityMarkRead(it FeedItem) error {
	c.wrote.Add(1)
	return c.sessionCall("activity.markRead", url.Values{"type": {it.Type}, "feed_ts": {it.FeedTS}, "key": {it.Key}}, nil)
}

// ActivityMarkUnread marks one Activity item unread.
func (c *Client) ActivityMarkUnread(it FeedItem) error {
	c.wrote.Add(1)
	entries, _ := json.Marshal([]map[string]string{{"type": it.Type, "key": it.Key, "ts": it.FeedTS, "feed_ts": it.FeedTS}})
	return c.sessionCall("activity.markUnread", url.Values{"entries": {string(entries)}}, nil)
}

// Group is a user group: @on-call and the like.
type Group struct {
	ID, Handle string
	Users      []string
}

// Groups is the workspace's user groups and who's in them. It needs
// usergroups:read, which slk's app doesn't ask for, so it falls back to the
// browser session.
func (c *Client) Groups() ([]Group, error) {
	var r struct {
		Usergroups []struct {
			ID     string   `json:"id"`
			Handle string   `json:"handle"`
			Users  []string `json:"users"`
		} `json:"usergroups"`
	}
	params := vals("include_users", "true")
	err := c.call("usergroups.list", params, &r)
	if err != nil && c.HasSession() {
		err = c.sessionCall("usergroups.list", params, &r)
	}
	if err != nil {
		return nil, err
	}
	out := make([]Group, 0, len(r.Usergroups))
	for _, g := range r.Usergroups {
		out = append(out, Group{g.ID, g.Handle, g.Users})
	}
	return out, nil
}
