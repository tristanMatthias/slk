package slack

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// Me is who's signed in, and where.
type Me struct {
	UserID, User string
	TeamID, Team string
	URL          string // https://team.slack.com/
}

// User is someone in the workspace.
type User struct {
	ID       string `json:"id"`
	Name     string `json:"name"`         // the handle
	Display  string `json:"display_name"` // what Slack shows
	RealName string `json:"real_name"`
	Title    string `json:"title,omitempty"`
	Status   string `json:"status,omitempty"` // emoji and text
	Bot      bool   `json:"bot,omitempty"`
	Deleted  bool   `json:"deleted,omitempty"`
	TZ       string `json:"tz,omitempty"`
}

// Label is how someone is shown: their display name, else real name, else
// handle.
func (u User) Label() string { return cmp.Or(u.Display, u.RealName, u.Name, u.ID) }

// Kind is what a conversation is.
type Kind int

const (
	KindChannel Kind = iota // public channel
	KindPrivate             // private channel
	KindGroup               // group DM
	KindDM                  // a DM with one person
)

// Conversation is a channel or DM you're in.
type Conversation struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Kind     Kind     `json:"kind"`
	User     string   `json:"user,omitempty"` // a DM's other person
	Topic    string   `json:"topic,omitempty"`
	Purpose  string   `json:"purpose,omitempty"`
	Archived bool     `json:"archived,omitempty"`
	Members  []string `json:"members,omitempty"` // a group DM's, from its name
	Updated  int64    `json:"updated,omitempty"` // unix ms
}

// IsDM is a one-to-one or group DM.
func (c Conversation) IsDM() bool { return c.Kind == KindDM || c.Kind == KindGroup }

// Reaction is an emoji on a message, and who put it there.
type Reaction struct {
	Name  string   `json:"name"`
	Count int      `json:"count"`
	Users []string `json:"users"`
}

// File is something attached to a message.
type File struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Title    string `json:"title"`
	Mimetype string `json:"mimetype"`
	Size     int64  `json:"size"`
	URL      string `json:"permalink"`

	// For images: where to fetch them (with the token), the sizes Slack
	// keeps, and the original's pixels.
	Private  string `json:"url_private,omitempty"`
	Thumb480 string `json:"thumb_480,omitempty"`
	Thumb720 string `json:"thumb_720,omitempty"`
	Thumb960 string `json:"thumb_960,omitempty"`
	W        int    `json:"original_w,omitempty"`
	H        int    `json:"original_h,omitempty"`
}

// IsImage is a file that's a picture slk can show.
func (f File) IsImage() bool {
	switch f.Mimetype {
	case "image/png", "image/jpeg", "image/gif":
		return f.Private != "" || f.Thumb480 != ""
	}
	return false
}

// Attachment is the old-style rich content bots send.
type Attachment struct {
	Title    string  `json:"title,omitempty"`
	Pretext  string  `json:"pretext,omitempty"`
	Text     string  `json:"text,omitempty"`
	Fallback string  `json:"fallback,omitempty"`
	Color    string  `json:"color,omitempty"`
	Link     string  `json:"title_link,omitempty"`
	Fields   []Field `json:"fields,omitempty"`
	// Blocks is the attachment's Block Kit, which slk reads into Text.
	Blocks []json.RawMessage `json:"blocks,omitempty"`
}

// Field is a label and its value, in an attachment's table.
type Field struct {
	Title string `json:"title,omitempty"`
	Value string `json:"value,omitempty"`
}

// Summary is what a message says in a line: its text, or else what its
// attachments say.
func (m Message) Summary() string {
	if strings.TrimSpace(m.Text) != "" {
		return m.Text
	}
	for _, a := range m.Attachments {
		for _, s := range []string{a.Pretext, a.Title, a.Text, a.Fallback} {
			if strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	for _, f := range m.Files {
		if f.Title != "" {
			return f.Title
		}
	}
	return ""
}

// Message is a message, in a channel or a thread.
type Message struct {
	Channel     string       `json:"channel"`
	TS          string       `json:"ts"`
	ThreadTS    string       `json:"thread_ts,omitempty"` // the thread it's in; TS itself for one that started a thread
	User        string       `json:"user,omitempty"`
	Username    string       `json:"username,omitempty"` // a bot's
	BotID       string       `json:"bot_id,omitempty"`
	Subtype     string       `json:"subtype,omitempty"`
	Text        string       `json:"text"`
	Edited      bool         `json:"edited,omitempty"`
	ReplyCount  int          `json:"reply_count,omitempty"`
	LatestReply string       `json:"latest_reply,omitempty"`
	ReplyUsers  []string     `json:"reply_users,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`
	Files       []File       `json:"files,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
	// Broadcast is a thread reply also sent to the channel.
	Broadcast bool `json:"broadcast,omitempty"`
	// Pending is a message being sent, which Slack hasn't given a TS yet.
	Pending bool `json:"-"`
}

// Key is what identifies a message anywhere: its channel and TS.
func (m Message) Key() string { return m.Channel + "/" + m.TS }

// IsReply is a message in a thread that didn't start it.
func (m Message) IsReply() bool { return m.ThreadTS != "" && m.ThreadTS != m.TS }

// HasThread is a message that started a thread with replies.
func (m Message) HasThread() bool { return m.ReplyCount > 0 && !m.IsReply() }

// Root is the TS of the thread a reply would go in: its own thread's, or
// its own to start one.
func (m Message) Root() string { return cmp.Or(m.ThreadTS, m.TS) }

// Time is when it was sent.
func (m Message) Time() time.Time { return TSTime(m.TS) }

// Reacted is whether you (me) put the emoji name on it.
func (m Message) Reacted(name, me string) bool {
	for _, r := range m.Reactions {
		if r.Name == name {
			for _, u := range r.Users {
				if u == me {
					return true
				}
			}
		}
	}
	return false
}

// WithReaction is m with your reaction added, or taken away.
func (m Message) WithReaction(name, me string, on bool) Message {
	out := make([]Reaction, 0, len(m.Reactions)+1)
	found := false
	for _, r := range m.Reactions {
		if r.Name != name {
			out = append(out, r)
			continue
		}
		found = true
		var users []string
		for _, u := range r.Users {
			if u != me {
				users = append(users, u)
			}
		}
		if on {
			users = append(users, me)
		}
		if len(users) > 0 {
			out = append(out, Reaction{Name: name, Count: len(users), Users: users})
		}
	}
	if !found && on {
		out = append(out, Reaction{Name: name, Count: 1, Users: []string{me}})
	}
	m.Reactions = out
	return m
}

// TSTime reads a Slack timestamp, "1797296000.023629".
func TSTime(ts string) time.Time {
	sec, frac, _ := strings.Cut(ts, ".")
	s, _ := strconv.ParseInt(sec, 10, 64)
	us, _ := strconv.ParseInt((frac + "000000")[:6], 10, 64)
	return time.Unix(s, us*1000)
}

// CmpTS orders timestamps.
func CmpTS(a, b string) int {
	as, af, _ := strings.Cut(a, ".")
	bs, bf, _ := strings.Cut(b, ".")
	if c := cmp.Compare(len(as), len(bs)); c != 0 {
		return c
	}
	return cmp.Or(strings.Compare(as, bs), strings.Compare(af, bf))
}

// TS is a timestamp for t.
func TS(t time.Time) string {
	return strconv.FormatInt(t.Unix(), 10) + "." + strconv.FormatInt(int64(t.Nanosecond()/1000)+1000000, 10)[1:]
}

// Info is where you've got to in a conversation.
type Info struct {
	LastRead string `json:"last_read,omitempty"`
	Latest   string `json:"latest,omitempty"` // the newest message's TS
	Unread   int    `json:"unread,omitempty"` // what Slack counts, where it does (DMs)
}

// HasUnread is whether there's anything newer than where you read to.
func (i Info) HasUnread() bool {
	return i.Unread > 0 || i.Latest != "" && CmpTS(i.Latest, i.LastRead) > 0
}
