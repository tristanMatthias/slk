// Package slack is the gateway to Slack's Web API: signing in, the calls slk
// makes, and the types they come back as. Nothing else talks to Slack.
//
// It's a user-token client (see auth.go), so it sees and does what you can.
// Slack keeps its activity feed, saved items and unread counts behind
// endpoints that only its own clients may call, so slk works those out from
// search, history and reactions instead (see the store).
package slack

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Client calls Slack. Its methods block, and are safe to call at once from
// many goroutines: the store runs them off the UI thread.
type Client struct {
	Base   string // https://slack.com/api/, or the simulated Slack's
	HTTP   *http.Client
	tokens *Source
	slots  chan struct{} // at most this many requests at once
	wrote  atomic.Int64
	team   atomic.Pointer[string] // https://team.slack.com/, once known, for links

	session     atomic.Pointer[Session] // the browser sign-in, for what only it can do
	SessionBase string                  // where those calls go, if not the team's own (the simulator)
}

// New is a client for the real Slack, with the saved sign-in.
func New() (*Client, error) {
	t, err := LoadTokens()
	if err != nil {
		return nil, err
	}
	return NewWith("https://slack.com/api/", NewSource(t), &http.Client{Timeout: 30 * time.Second}), nil
}

// NewWith is a client for any Slack: the simulated one passes its own
// transport.
func NewWith(base string, tokens *Source, h *http.Client) *Client {
	return &Client{Base: base, HTTP: h, tokens: tokens, slots: make(chan struct{}, 8)}
}

// Wrote counts the changes made through the client.
func (c *Client) Wrote() int64 { return c.wrote.Load() }

// Error is Slack saying no.
type Error struct {
	Method, Code, Needed string
}

func (e *Error) Error() string {
	msg := map[string]string{
		"not_in_channel":      "you're not in that channel",
		"channel_not_found":   "that channel doesn't exist, or you can't see it",
		"cant_update_message": "Slack won't let you edit that message",
		"cant_delete_message": "Slack won't let you delete that message",
		"message_not_found":   "that message is gone",
		"already_reacted":     "you've already reacted with that",
		"no_reaction":         "you hadn't reacted with that",
		"invalid_name":        "that isn't an emoji Slack knows",
		"ratelimited":         "Slack says slow down: try again in a moment",
		"is_archived":         "that channel is archived",
		"msg_too_long":        "that message is too long for Slack",
	}[e.Code]
	if msg == "" {
		msg = e.Code
	}
	if e.Needed != "" {
		msg += " (needs " + e.Needed + ")"
	}
	return msg
}

// call posts params to method and decodes the answer into out, waiting out
// Slack's rate limits and renewing the token if it's expired.
func (c *Client) call(method string, params url.Values, out any) error {
	c.slots <- struct{}{}
	defer func() { <-c.slots }()
	ctx := context.Background()
	for attempt := 0; ; attempt++ {
		tok, err := c.tokens.Token(ctx)
		if err != nil && tok == "" {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Base+method, strings.NewReader(params.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := c.HTTP.Do(req)
		if err != nil {
			if attempt < 2 {
				time.Sleep(time.Duration(attempt+1) * 300 * time.Millisecond)
				continue
			}
			return err
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			return err
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < 4 {
			wait, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
			time.Sleep(time.Duration(max(1, wait)) * time.Second)
			continue
		}
		var head struct {
			OK       bool   `json:"ok"`
			Error    string `json:"error"`
			Needed   string `json:"needed"`
			Response struct {
				Messages []string `json:"messages"`
			} `json:"response_metadata"`
		}
		if err := json.Unmarshal(body, &head); err != nil {
			return fmt.Errorf("%s: %s", method, resp.Status)
		}
		if !head.OK {
			if (head.Error == "token_expired" || head.Error == "invalid_auth") && attempt == 0 {
				c.tokens.Expired()
				continue
			}
			return &Error{Method: method, Code: head.Error, Needed: head.Needed}
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(body, out)
	}
}

func vals(kv ...string) url.Values {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			v.Set(kv[i], kv[i+1])
		}
	}
	return v
}

// ---- reading ----

// AuthTest is who the token is for.
func (c *Client) AuthTest() (Me, error) {
	var r struct {
		URL    string `json:"url"`
		Team   string `json:"team"`
		User   string `json:"user"`
		TeamID string `json:"team_id"`
		UserID string `json:"user_id"`
	}
	if err := c.call("auth.test", nil, &r); err != nil {
		return Me{}, err
	}
	c.team.Store(&r.URL)
	return Me{UserID: r.UserID, User: r.User, TeamID: r.TeamID, Team: r.Team, URL: r.URL}, nil
}

type wireUser struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	RealName string `json:"real_name"`
	Deleted  bool   `json:"deleted"`
	IsBot    bool   `json:"is_bot"`
	TZ       string `json:"tz"`
	Profile  struct {
		DisplayName string `json:"display_name"`
		RealName    string `json:"real_name"`
		Title       string `json:"title"`
		StatusText  string `json:"status_text"`
		StatusEmoji string `json:"status_emoji"`
	} `json:"profile"`
}

func (w wireUser) user() User {
	status := strings.TrimSpace(w.Profile.StatusEmoji + " " + w.Profile.StatusText)
	return User{ID: w.ID, Name: w.Name, Display: w.Profile.DisplayName, RealName: firstOf(w.Profile.RealName, w.RealName),
		Title: w.Profile.Title, Status: status, Bot: w.IsBot || w.ID == "USLACKBOT", Deleted: w.Deleted, TZ: w.TZ}
}

func firstOf(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// Users is everyone in the workspace.
func (c *Client) Users() ([]User, error) {
	var all []User
	cursor := ""
	for {
		var r struct {
			Members []wireUser `json:"members"`
			Meta    struct {
				Next string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := c.call("users.list", vals("limit", "500", "cursor", cursor), &r); err != nil {
			return nil, err
		}
		for _, m := range r.Members {
			all = append(all, m.user())
		}
		if cursor = r.Meta.Next; cursor == "" {
			return all, nil
		}
	}
}

// UserInfo is one person, for someone not in the list (another workspace's).
func (c *Client) UserInfo(id string) (User, error) {
	var r struct {
		User wireUser `json:"user"`
	}
	err := c.call("users.info", vals("user", id), &r)
	return r.User.user(), err
}

// BotName is an app's name, for a message that doesn't say who sent it.
func (c *Client) BotName(id string) (string, error) {
	var r struct {
		Bot struct {
			Name string `json:"name"`
		} `json:"bot"`
	}
	err := c.call("bots.info", vals("bot", id), &r)
	return r.Bot.Name, err
}

type wireConv struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	IsChannel  bool   `json:"is_channel"`
	IsGroup    bool   `json:"is_group"`
	IsIM       bool   `json:"is_im"`
	IsMpim     bool   `json:"is_mpim"`
	IsPrivate  bool   `json:"is_private"`
	IsArchived bool   `json:"is_archived"`
	User       string `json:"user"`
	Updated    int64  `json:"updated"`
	Topic      struct {
		Value string `json:"value"`
	} `json:"topic"`
	Purpose struct {
		Value string `json:"value"`
	} `json:"purpose"`
	LastRead string          `json:"last_read"`
	Unread   int             `json:"unread_count_display"`
	Latest   json.RawMessage `json:"latest"`
}

func (w wireConv) conv() Conversation {
	c := Conversation{ID: w.ID, Name: w.Name, User: w.User, Topic: w.Topic.Value, Purpose: w.Purpose.Value, Archived: w.IsArchived, Updated: w.Updated}
	switch {
	case w.IsIM:
		c.Kind = KindDM
	case w.IsMpim:
		c.Kind = KindGroup
	case w.IsPrivate || w.IsGroup:
		c.Kind = KindPrivate
	}
	return c
}

// Conversations is every channel and DM you're in.
func (c *Client) Conversations() ([]Conversation, error) {
	var all []Conversation
	cursor := ""
	for {
		var r struct {
			Channels []wireConv `json:"channels"`
			Meta     struct {
				Next string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		err := c.call("users.conversations", vals("types", "public_channel,private_channel,mpim,im", "exclude_archived", "true", "limit", "999", "cursor", cursor), &r)
		if err != nil {
			return nil, err
		}
		for _, w := range r.Channels {
			all = append(all, w.conv())
		}
		if cursor = r.Meta.Next; cursor == "" {
			return all, nil
		}
	}
}

// Info is where you've read to in a conversation. For DMs Slack also says
// how many are unread, and the latest.
func (c *Client) Info(channel string) (Info, error) {
	var r struct {
		Channel wireConv `json:"channel"`
	}
	if err := c.call("conversations.info", vals("channel", channel), &r); err != nil {
		return Info{}, err
	}
	info := Info{LastRead: r.Channel.LastRead, Unread: r.Channel.Unread}
	var latest struct {
		TS string `json:"ts"`
	}
	if len(r.Channel.Latest) > 0 && json.Unmarshal(r.Channel.Latest, &latest) == nil {
		info.Latest = latest.TS
	}
	return info, nil
}

// wireMessage is a message as Slack sends it.
type wireMessage struct {
	Type        string            `json:"type"`
	Subtype     string            `json:"subtype"`
	TS          string            `json:"ts"`
	ThreadTS    string            `json:"thread_ts"`
	User        string            `json:"user"`
	Username    string            `json:"username"`
	BotID       string            `json:"bot_id"`
	Text        string            `json:"text"`
	ReplyCount  int               `json:"reply_count"`
	LatestReply string            `json:"latest_reply"`
	ReplyUsers  []string          `json:"reply_users"`
	Reactions   []Reaction        `json:"reactions"`
	Files       []File            `json:"files"`
	Attachments []Attachment      `json:"attachments"`
	Blocks      []json.RawMessage `json:"blocks"`
	Edited      *struct {
		TS string `json:"ts"`
	} `json:"edited"`
	BotProfile *struct {
		Name string `json:"name"`
	} `json:"bot_profile"`
	Channel   json.RawMessage `json:"channel"`
	Permalink string          `json:"permalink"`
}

func (w wireMessage) message(channel string) Message {
	m := Message{Channel: channel, TS: w.TS, ThreadTS: w.ThreadTS, User: w.User, Username: w.Username, BotID: w.BotID,
		Subtype: w.Subtype, Text: w.Text, Edited: w.Edited != nil, ReplyCount: w.ReplyCount, LatestReply: w.LatestReply,
		ReplyUsers: w.ReplyUsers, Reactions: w.Reactions, Files: w.Files, Attachments: w.Attachments,
		Broadcast: w.Subtype == "thread_broadcast"}
	if m.Username == "" && w.BotProfile != nil {
		m.Username = w.BotProfile.Name
	}
	// what Slack shows for an app's message is its blocks, not its text
	if b := blocksText(w.Blocks, w.Text); b != "" {
		m.Text = b
	}
	if len(m.Attachments) > 0 {
		m.Attachments = slices.Clone(m.Attachments)
		for i := range m.Attachments {
			a := &m.Attachments[i]
			if b := blocksText(a.Blocks, ""); b != "" && a.Text == "" {
				a.Text = b
			}
			a.Blocks = nil
		}
	}
	if m.ThreadTS == "" && w.Permalink != "" { // search results say so only in the link
		if u, err := url.Parse(w.Permalink); err == nil {
			m.ThreadTS = u.Query().Get("thread_ts")
		}
	}
	return m
}

func messages(channel string, ws []wireMessage) []Message {
	out := make([]Message, 0, len(ws))
	for _, w := range ws {
		if hidden[w.Subtype] {
			continue
		}
		out = append(out, w.message(channel))
	}
	return out
}

// hidden are the subtypes that aren't anything to read.
var hidden = map[string]bool{"channel_join": false, "message_deleted": true, "message_changed": true, "tombstone": true, "message_replied": true}

// History is a conversation's messages, newest first, from before latest
// (or now), at most limit; more is whether there are older ones.
func (c *Client) History(channel, latest, oldest string, limit int) (msgs []Message, more bool, err error) {
	var r struct {
		Messages []wireMessage `json:"messages"`
		HasMore  bool          `json:"has_more"`
	}
	err = c.call("conversations.history", vals("channel", channel, "latest", latest, "oldest", oldest, "limit", strconv.Itoa(limit), "inclusive", "false"), &r)
	return messages(channel, r.Messages), r.HasMore, err
}

// Message is the one message at channel/ts, in a thread or not.
func (c *Client) Message(channel, ts, thread string) (Message, error) {
	if thread != "" && thread != ts {
		msgs, err := c.Replies(channel, thread)
		for _, m := range msgs {
			if m.TS == ts {
				return m, nil
			}
		}
		return Message{}, cmp.Or(err, error(&Error{Code: "message_not_found"}))
	}
	var r struct {
		Messages []wireMessage `json:"messages"`
	}
	if err := c.call("conversations.history", vals("channel", channel, "latest", ts, "oldest", ts, "limit", "1", "inclusive", "true"), &r); err != nil {
		return Message{}, err
	}
	if len(r.Messages) == 0 {
		return Message{}, &Error{Code: "message_not_found"}
	}
	return r.Messages[0].message(channel), nil
}

// Replies is a thread: its first message, then every reply, oldest first.
func (c *Client) Replies(channel, ts string) ([]Message, error) {
	var all []Message
	cursor := ""
	for {
		var r struct {
			Messages []wireMessage `json:"messages"`
			Meta     struct {
				Next string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := c.call("conversations.replies", vals("channel", channel, "ts", ts, "limit", "200", "cursor", cursor), &r); err != nil {
			return nil, err
		}
		all = append(all, messages(channel, r.Messages)...)
		if cursor = r.Meta.Next; cursor == "" {
			return all, nil
		}
	}
}

// Found is a message search found, with where it is.
type Found struct {
	Message
	ChannelName string
	Kind        Kind
	Link        string
}

// Search finds messages, newest first: Slack's search syntax, like
// "from:@me", "in:#general", "<@U123>".
func (c *Client) Search(query string, count, page int) ([]Found, int, error) {
	var r struct {
		Messages struct {
			Total   int           `json:"total"`
			Matches []wireMessage `json:"matches"`
		} `json:"messages"`
	}
	err := c.call("search.messages", vals("query", query, "count", strconv.Itoa(count), "page", strconv.Itoa(max(1, page)), "sort", "timestamp", "sort_dir", "desc"), &r)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Found, 0, len(r.Messages.Matches))
	for _, w := range r.Messages.Matches {
		var ch wireConv
		_ = json.Unmarshal(w.Channel, &ch)
		f := Found{Message: w.message(ch.ID), ChannelName: ch.Name, Kind: ch.conv().Kind, Link: w.Permalink}
		out = append(out, f)
	}
	return out, r.Messages.Total, nil
}

// Reacted is the messages you've reacted to, newest reaction first.
func (c *Client) Reacted(limit int) ([]Message, error) {
	var r struct {
		Items []struct {
			Type    string      `json:"type"`
			Channel string      `json:"channel"`
			Message wireMessage `json:"message"`
		} `json:"items"`
	}
	if err := c.call("reactions.list", vals("count", strconv.Itoa(limit), "full", "true"), &r); err != nil {
		return nil, err
	}
	var out []Message
	for _, it := range r.Items {
		if it.Type == "message" {
			out = append(out, it.Message.message(it.Channel))
		}
	}
	return out, nil
}

// Presence is whether someone's active on Slack now ("active" or "away").
func (c *Client) Presence(user string) (bool, error) {
	var r struct {
		Presence string `json:"presence"`
	}
	if err := c.call("users.getPresence", vals("user", user), &r); err != nil {
		return false, err
	}
	return r.Presence == "active", nil
}

// Members is who's in a conversation.
func (c *Client) Members(channel string) ([]string, error) {
	var all []string
	cursor := ""
	for {
		var r struct {
			Members []string `json:"members"`
			Meta    struct {
				Next string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := c.call("conversations.members", vals("channel", channel, "limit", "500", "cursor", cursor), &r); err != nil {
			return nil, err
		}
		all = append(all, r.Members...)
		if cursor = r.Meta.Next; cursor == "" {
			return all, nil
		}
	}
}

// ---- writing ----

// Post sends a message, in a thread if thread is set; broadcast also sends a
// reply to the channel.
func (c *Client) Post(channel, thread, text string, broadcast bool) (Message, error) {
	var r struct {
		TS      string      `json:"ts"`
		Message wireMessage `json:"message"`
	}
	b := ""
	if broadcast {
		b = "true"
	}
	err := c.call("chat.postMessage", vals("channel", channel, "thread_ts", thread, "text", text, "reply_broadcast", b, "link_names", "true"), &r)
	if err != nil {
		return Message{}, err
	}
	c.wrote.Add(1)
	m := r.Message.message(channel)
	if m.TS == "" {
		m.TS = r.TS
	}
	return m, nil
}

// Edit changes the text of one of your messages.
func (c *Client) Edit(channel, ts, text string) error {
	err := c.call("chat.update", vals("channel", channel, "ts", ts, "text", text, "link_names", "true"), nil)
	if err == nil {
		c.wrote.Add(1)
	}
	return err
}

// Delete takes one of your messages away.
func (c *Client) Delete(channel, ts string) error {
	err := c.call("chat.delete", vals("channel", channel, "ts", ts), nil)
	if err == nil {
		c.wrote.Add(1)
	}
	return err
}

// React adds an emoji to a message, or takes yours away.
func (c *Client) React(channel, ts, name string, on bool) error {
	method := "reactions.remove"
	if on {
		method = "reactions.add"
	}
	err := c.call(method, vals("channel", channel, "timestamp", ts, "name", SlackEmoji(name)), nil)
	var e *Error
	if errors.As(err, &e) && (e.Code == "already_reacted" || e.Code == "no_reaction") {
		err = nil // it's how it was asked to be
	}
	if err == nil {
		c.wrote.Add(1)
	}
	return err
}

// Mark says you've read a conversation up to ts.
func (c *Client) Mark(channel, ts string) error {
	return c.call("conversations.mark", vals("channel", channel, "ts", ts), nil)
}

// Snooze pauses your Slack notifications everywhere (phone included) for
// minutes. EndSnooze resumes them.
func (c *Client) Snooze(minutes int) error {
	return c.call("dnd.setSnooze", vals("num_minutes", strconv.Itoa(minutes)), nil)
}

func (c *Client) EndSnooze() error {
	err := c.call("dnd.endSnooze", nil, nil)
	if e := (*Error)(nil); errors.As(err, &e) && e.Code == "snooze_not_active" {
		return nil
	}
	return err
}

// OpenDM is the DM with someone (or a group), started if it has to be.
func (c *Client) OpenDM(users ...string) (string, error) {
	var r struct {
		Channel struct {
			ID string `json:"id"`
		} `json:"channel"`
	}
	err := c.call("conversations.open", vals("users", strings.Join(users, ","), "return_im", "true"), &r)
	return r.Channel.ID, err
}

// ---- links ----

// Link is a message's permalink, worked out rather than asked for.
func (c *Client) Link(m Message) string {
	base := "https://slack.com/"
	if t := c.team.Load(); t != nil && *t != "" {
		base = *t
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	link := base + "archives/" + m.Channel
	if m.TS == "" {
		return link
	}
	link += "/p" + strings.ReplaceAll(m.TS, ".", "")
	if m.IsReply() {
		link += "?thread_ts=" + m.ThreadTS + "&cid=" + m.Channel
	}
	return link
}

// Ref is a place a Slack link goes: a conversation, and maybe a message in
// it, and the thread that's in.
type Ref struct{ Channel, TS, Thread string }

var linkRE = regexp.MustCompile(`https?://[\w.-]*slack\.com/archives/([A-Z0-9]+)(?:/p(\d{10})(\d{6}))?(?:\?[^\s>]*)?`)

// ParseLink finds a Slack message link in text.
func ParseLink(text string) (Ref, bool) {
	m := linkRE.FindStringSubmatch(text)
	if m == nil {
		return Ref{}, false
	}
	r := Ref{Channel: m[1]}
	if m[2] != "" {
		r.TS = m[2] + "." + m[3]
	}
	if u, err := url.Parse(m[0]); err == nil {
		r.Thread = u.Query().Get("thread_ts")
	}
	return r, true
}

// SetTeam is the workspace's address, for links, as remembered from before.
func (c *Client) SetTeam(url string) {
	if url != "" {
		c.team.Store(&url)
	}
}
