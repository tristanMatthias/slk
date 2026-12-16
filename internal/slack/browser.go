package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// FromBrowser opens the workspace in a browser window of its own (a
// Chrome-family browser, with slk's own profile), waits for you to sign
// in, and takes the session from it. The profile is kept, so next time
// it's still signed in and the window closes by itself.
func FromBrowser(ctx context.Context, teamURL string, say func(string)) (Session, error) {
	bin := chromeBinary()
	if bin == "" {
		return Session{}, errors.New("no Chrome, Chromium, Brave or Edge found to sign in with")
	}
	profile := filepath.Join(ConfigDir(), "browser")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return Session{}, err
	}
	portFile := filepath.Join(profile, "DevToolsActivePort")
	_ = os.Remove(portFile)
	cmd := exec.Command(bin, "--user-data-dir="+profile, "--remote-debugging-port=0", "--no-first-run",
		"--no-default-browser-check", "--new-window", "--app="+strings.TrimSuffix(teamURL, "/")+"/")
	if err := cmd.Start(); err != nil {
		return Session{}, err
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	defer func() {
		select {
		case <-exited:
		default:
			_ = cmd.Process.Kill()
		}
	}()
	ws, err := devtools(ctx, portFile, exited)
	if err != nil {
		return Session{}, err
	}
	conn, resp, err := websocket.Dial(ctx, ws, nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return Session{}, err
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(16 << 20)
	say("Sign in to Slack in the window that opened; slk takes it from there.")
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for id := 1; ; id++ {
		jar, err := browserCookies(ctx, conn, id)
		if err != nil {
			return Session{}, err
		}
		if jar["d"] != "" {
			if s, err := sessionFrom(teamURL, jar); err == nil {
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"id":0,"method":"Browser.close"}`))
				return s, nil
			}
		}
		select {
		case <-ctx.Done():
			return Session{}, ctx.Err()
		case <-exited:
			return Session{}, errors.New("the window closed before you'd signed in")
		case <-tick.C:
		}
	}
}

// devtools waits for the browser to say where its DevTools socket is.
func devtools(ctx context.Context, portFile string, exited chan struct{}) (string, error) {
	for i := 0; i < 150; i++ {
		if b, err := os.ReadFile(portFile); err == nil {
			lines := strings.Split(strings.TrimSpace(string(b)), "\n")
			if len(lines) == 2 {
				return "ws://127.0.0.1:" + lines[0] + lines[1], nil
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-exited:
			return "", errors.New("the browser closed straight away (is it already open with slk's profile?)")
		case <-time.After(200 * time.Millisecond):
		}
	}
	return "", errors.New("the browser didn't start its DevTools")
}

// browserCookies asks the browser for Slack's sign-in cookies.
func browserCookies(ctx context.Context, conn *websocket.Conn, id int) (map[string]string, error) {
	req := fmt.Sprintf(`{"id":%d,"method":"Storage.getCookies"}`, id)
	if err := conn.Write(ctx, websocket.MessageText, []byte(req)); err != nil {
		return nil, err
	}
	for {
		_, b, err := conn.Read(ctx)
		if err != nil {
			return nil, err
		}
		var r struct {
			ID     int `json:"id"`
			Result struct {
				Cookies []struct{ Name, Value, Domain string } `json:"cookies"`
			} `json:"result"`
		}
		if json.Unmarshal(b, &r) != nil || r.ID != id {
			continue // an event, or an old answer
		}
		jar := map[string]string{}
		for _, c := range r.Result.Cookies {
			if strings.HasSuffix(c.Domain, "slack.com") && sessionCookies[c.Name] {
				jar[c.Name] = c.Value
			}
		}
		return jar, nil
	}
}

// chromeBinary is a Chrome-family browser to sign in with.
func chromeBinary() string {
	var tries []string
	switch runtime.GOOS {
	case "darwin":
		for _, app := range []string{"Google Chrome", "Chromium", "Brave Browser", "Microsoft Edge", "Arc"} {
			tries = append(tries, "/Applications/"+app+".app/Contents/MacOS/"+app)
		}
	default:
		for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "brave-browser", "microsoft-edge"} {
			if p, err := exec.LookPath(name); err == nil {
				tries = append(tries, p)
			}
		}
	}
	for _, p := range tries {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// ConnectSession gets the browser session for the workspace slk is signed
// in to: from the desktop app, or (if interactive) a browser window. It's
// checked against the workspace and saved. how says where it came from.
func ConnectSession(ctx context.Context, me Me, interactive bool, say func(string)) (s Session, how string, err error) {
	s, err = FromDesktop(me.URL)
	how = "the Slack desktop app"
	if err != nil {
		if !interactive {
			return Session{}, "", err
		}
		desktopErr := err
		s, err = FromBrowser(ctx, me.URL, say)
		how = "a browser sign-in"
		if err != nil {
			return Session{}, "", fmt.Errorf("%w; and %w", desktopErr, err)
		}
	}
	s.Team = me.TeamID
	if err := checkSession(s, me); err != nil {
		return Session{}, "", err
	}
	return s, how, SaveSession(s)
}

// checkSession makes sure a session works, for the same person and
// workspace slk is signed in as.
func checkSession(s Session, me Me) error {
	c := NewWith("https://slack.com/api/", Static(""), &http.Client{Timeout: 20 * time.Second})
	c.UseSession(s)
	var r struct {
		TeamID string `json:"team_id"`
		UserID string `json:"user_id"`
	}
	if err := c.sessionCall("auth.test", nil, &r); err != nil {
		return fmt.Errorf("slack didn't take the session: %w", err)
	}
	if r.TeamID != me.TeamID || r.UserID != me.UserID {
		return errors.New("that session is for someone else, or another workspace")
	}
	return nil
}
