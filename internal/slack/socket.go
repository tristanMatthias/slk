package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// Socket Mode: Slack pushes events down a websocket the moment they happen,
// instead of slk asking every few seconds. It needs the app's app-level
// token (xapp-…, with connections:write), and the app subscribed to events
// on behalf of users: message.channels, message.groups, message.im,
// message.mpim, reaction_added and reaction_removed.

// Event is something that happened in the workspace, as Socket Mode says.
type Event struct {
	// Type is "message" (Message is it; or, by Subtype, an edit with
	// Message the new version, or a deletion of Deleted), or
	// "reaction_added"/"reaction_removed" (User's Reaction on the
	// message at Channel/TS).
	Type, Subtype  string
	Message        Message
	Deleted        string
	Channel, TS    string
	User, Reaction string
	Connected      bool  // for a "status" event: the socket's up
	Err            error `json:"-"` // for a "status" event: why it's down
	ChannelType    string
}

// AppToken is the app-level token for Socket Mode: SLK_APP_TOKEN, or the
// one saved with SaveAppToken; "" if there's none.
func AppToken() string {
	if t := os.Getenv("SLK_APP_TOKEN"); t != "" {
		return t
	}
	b, err := os.ReadFile(appTokenPath())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// SaveAppToken keeps the app-level token, readable only by you.
func SaveAppToken(t string) error {
	if !strings.HasPrefix(t, "xapp-") {
		return errors.New("that isn't an app-level token: they start with xapp-")
	}
	p := appTokenPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(t+"\n"), 0o600)
}

func appTokenPath() string { return filepath.Join(ConfigDir(), "app-token") }

// Listen keeps a Socket Mode connection up until ctx ends, sending each
// event on out, and a "status" event whenever it connects or drops. It
// reconnects by itself, backing off while it can't.
func (c *Client) Listen(ctx context.Context, appToken string, out chan<- Event) {
	wait := time.Second
	for ctx.Err() == nil {
		err := c.listenOnce(ctx, appToken, out, func() { wait = time.Second })
		if ctx.Err() != nil {
			return
		}
		select {
		case out <- Event{Type: "status", Err: err}:
		case <-ctx.Done():
			return
		}
		var bad *Error
		if errors.As(err, &bad) && (bad.Code == "invalid_auth" || bad.Code == "not_authed" || bad.Code == "not_allowed_token_type") {
			return // a wrong token won't come right by retrying
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
		wait = min(wait*2, time.Minute)
	}
}

// listenOnce is one connection, until it drops; up is called once it's
// working.
func (c *Client) listenOnce(ctx context.Context, appToken string, out chan<- Event, up func()) error {
	url, err := c.socketURL(ctx, appToken)
	if err != nil {
		return err
	}
	conn, resp, err := websocket.Dial(ctx, url, nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return fmt.Errorf("connecting: %w", err)
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(4 << 20)
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		var env struct {
			Type       string `json:"type"`
			EnvelopeID string `json:"envelope_id"`
			Reason     string `json:"reason"`
			Payload    struct {
				Event json.RawMessage `json:"event"`
			} `json:"payload"`
		}
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		if env.EnvelopeID != "" { // Slack resends what isn't acknowledged
			ack, _ := json.Marshal(map[string]string{"envelope_id": env.EnvelopeID})
			if err := conn.Write(ctx, websocket.MessageText, ack); err != nil {
				return err
			}
		}
		switch env.Type {
		case "hello":
			up()
			select {
			case out <- Event{Type: "status", Connected: true}:
			case <-ctx.Done():
				return ctx.Err()
			}
		case "disconnect": // Slack's moving us: a new connection carries on
			_ = conn.Close(websocket.StatusNormalClosure, "")
			return fmt.Errorf("slack asked to reconnect (%s)", env.Reason)
		case "events_api":
			if ev, ok := parseEvent(env.Payload.Event); ok {
				select {
				case out <- ev:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
		}
	}
}

// socketURL asks Slack where to connect.
func (c *Client) socketURL(ctx context.Context, appToken string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Base+"apps.connections.open", strings.NewReader(""))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+appToken)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	var r struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		URL   string `json:"url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return "", fmt.Errorf("apps.connections.open: %w", err)
	}
	if !r.OK {
		return "", &Error{Method: "apps.connections.open", Code: r.Error}
	}
	return r.URL, nil
}

// parseEvent reads the events slk uses; ok is false for the rest.
func parseEvent(raw json.RawMessage) (Event, bool) {
	var e struct {
		wireMessage
		Channel     string      `json:"channel"`
		ChannelType string      `json:"channel_type"`
		Message     wireMessage `json:"message"`
		DeletedTS   string      `json:"deleted_ts"`
		Reaction    string      `json:"reaction"`
		Item        struct {
			Channel string `json:"channel"`
			TS      string `json:"ts"`
		} `json:"item"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return Event{}, false
	}
	ev := Event{Type: e.Type, Subtype: e.Subtype, Channel: e.Channel, ChannelType: e.ChannelType, User: e.User}
	switch e.Type {
	case "message":
		switch e.Subtype {
		case "message_changed":
			ev.Message = e.Message.message(e.Channel)
			ev.Message.Edited = true
		case "message_deleted":
			ev.Deleted = e.DeletedTS
		default:
			if hidden[e.Subtype] {
				return Event{}, false
			}
			ev.Message = e.wireMessage.message(e.Channel)
		}
		return ev, true
	case "reaction_added", "reaction_removed":
		ev.Channel, ev.TS, ev.Reaction = e.Item.Channel, e.Item.TS, e.Reaction
		return ev, ev.Channel != "" && ev.TS != ""
	}
	return Event{}, false
}
