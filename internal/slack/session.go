package slack

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Session is your browser sign-in (an xoxc- token and its d cookie), which
// Slack's own apps use. Some of Slack's features, like the Activity inbox's
// read state, aren't in the public API and only answer to it. slk keeps
// it in session.json (mode 0600) and uses it for those alone.
type Session struct {
	Team   string `json:"team"`
	Token  string `json:"token"`
	Cookie string `json:"cookie"`  // d
	Jar    string `json:"cookies"` // the Cookie header Slack's own sign-in cookies make (d, d-s, …): d alone isn't enough
	URL    string `json:"url"`     // https://team.slack.com/
}

func sessionPath() string { return filepath.Join(ConfigDir(), "session.json") }

// LoadSession is the saved browser sign-in, if there is one.
func LoadSession() (Session, bool) {
	var s Session
	b, err := os.ReadFile(sessionPath())
	if err != nil || json.Unmarshal(b, &s) != nil || !strings.HasPrefix(s.Token, "xoxc-") || s.Cookie == "" {
		return Session{}, false
	}
	return s, true
}

// SaveSession keeps a browser sign-in, readable only by you.
func SaveSession(s Session) error {
	if !strings.HasPrefix(s.Token, "xoxc-") || s.Cookie == "" {
		return errors.New("that isn't a browser session: want an xoxc- token and the d cookie")
	}
	b, _ := json.Marshal(s)
	if err := os.MkdirAll(ConfigDir(), 0o700); err != nil {
		return err
	}
	tmp := sessionPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, sessionPath())
}

// ErrNoSession is a call that needs the browser sign-in, without one.
var ErrNoSession = errors.New("needs your Slack browser session (slk session)")

// UseSession gives the client a browser sign-in for the calls that need it.
func (c *Client) UseSession(s Session) { c.session.Store(&s) }

// HasSession is whether it has one.
func (c *Client) HasSession() bool { return c.session.Load() != nil }

// sessionCall is call with the browser sign-in.
func (c *Client) sessionCall(method string, params url.Values, out any) error {
	s := c.session.Load()
	if s == nil {
		return ErrNoSession
	}
	c.slots <- struct{}{}
	defer func() { <-c.slots }()
	base := c.SessionBase
	if base == "" {
		base = strings.TrimSuffix(s.URL, "/") + "/api/"
		if s.URL == "" {
			base = "https://slack.com/api/"
		}
	}
	form := url.Values{}
	for k, v := range params {
		form[k] = v
	}
	form.Set("token", s.Token)
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequest(http.MethodPost, base+method, strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if s.Jar != "" {
			req.Header.Set("Cookie", s.Jar)
		} else {
			req.Header.Set("Cookie", "d="+cookieValue(s.Cookie))
		}
		req.Header.Set("Origin", "https://app.slack.com")
		req.Header.Set("User-Agent", browserUA)
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return err
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			return err
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < 3 {
			time.Sleep(time.Duration(attempt+1) * time.Second)
			continue
		}
		var head struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(body, &head); err != nil {
			return fmt.Errorf("%s: %s", method, resp.Status)
		}
		if !head.OK {
			return &Error{Method: method, Code: head.Error}
		}
		if out != nil {
			return json.Unmarshal(body, out)
		}
		return nil
	}
}

// cookieValue is the d cookie as browsers send it: URL-encoded.
func cookieValue(v string) string {
	if strings.ContainsAny(v, "+/=") && !strings.Contains(v, "%") {
		return url.QueryEscape(v)
	}
	return v
}
