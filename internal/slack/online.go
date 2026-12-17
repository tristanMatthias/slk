package slack

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/coder/websocket"
)

// Online: Slack shows you as active only while one of your clients holds a
// real-time connection; an app calling the Web API doesn't count. slk holds
// one, through the browser session (an app's user token would need
// rtm:stream, which apps like slk's can't have), for as long as you're
// using it.

const (
	onlinePing  = 30 * time.Second
	onlineRetry = 5 * time.Second
	onlineMost  = 5 * time.Minute // longest wait between tries
)

// StayOnline holds a connection that shows you as active until ctx ends,
// connecting again when it drops. It needs the browser session.
func (c *Client) StayOnline(ctx context.Context) error {
	if !c.HasSession() {
		return ErrNoSession
	}
	wait := onlineRetry
	for {
		start := time.Now()
		err := c.online(ctx)
		if ctx.Err() != nil {
			return nil //nolint:nilerr // let go of, not failed
		}
		var e *Error
		if errors.As(err, &e) && (e.Code == "invalid_auth" || e.Code == "not_authed" || e.Code == "token_revoked") {
			return err // signed out: no use trying again
		}
		if time.Since(start) > time.Minute { // it held a while: try again soon
			wait = onlineRetry
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		wait = min(wait*2, onlineMost)
	}
}

// online is one connection, held until it drops or ctx ends.
func (c *Client) online(ctx context.Context) error {
	var r struct {
		URL string `json:"url"`
	}
	if err := c.sessionCall("rtm.connect", vals("batch_presence_aware", "1", "presence_sub", "true"), &r); err != nil {
		return err
	}
	s := c.session.Load()
	h := http.Header{}
	if s.Jar != "" {
		h.Set("Cookie", s.Jar)
	} else {
		h.Set("Cookie", "d="+cookieValue(s.Cookie))
	}
	h.Set("Origin", "https://app.slack.com")
	h.Set("User-Agent", browserUA)
	conn, resp, err := websocket.Dial(ctx, r.URL, &websocket.DialOptions{HTTPHeader: h})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
	conn.SetReadLimit(16 << 20)

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() { // Slack drops a connection that says nothing
		t := time.NewTicker(onlinePing)
		defer t.Stop()
		for id := 1; ; id++ {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if conn.Write(ctx, websocket.MessageText, []byte(`{"id":`+strconv.Itoa(id)+`,"type":"ping"}`)) != nil {
					stop()
					return
				}
			}
		}
	}()
	for { // what it says isn't needed: slk has its own feeds
		if _, _, err := conn.Read(ctx); err != nil {
			return err
		}
	}
}
