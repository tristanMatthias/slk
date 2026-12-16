package slack

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Signing in is Slack's browser OAuth with PKCE, against a Slack app of your
// own, made from slk's manifest (see manifest.go and slk setup). Only its
// Client ID is needed: there's no secret. Slack calls a loopback redirect a
// "non-web URI" and insists on PKCE for it, and won't grant bot scopes
// through it, so slk is a user-token client: it acts as you.
//
// The app rotates tokens: each lasts 12 hours, and the refresh token that
// renews it can be spent once. So a refresh is saved before it's used.

// Loopback ports tried in order. Every one is registered as a redirect URL
// on the app; Slack matches the port too.
const (
	portFirst = 9899
	portCount = 5
)

var (
	authorizeURL = "https://slack.com/oauth/v2/authorize"
	accessURL    = "https://slack.com/api/oauth.v2.access"
)

// UserScopes are what slk asks for, the same as the app grants.
var UserScopes = []string{
	"channels:history", "channels:read", "channels:write", "groups:history",
	"groups:read", "groups:write", "im:history", "im:read", "im:write",
	"mpim:history", "mpim:read", "mpim:write",
	"users:read", "chat:write", "files:read", "files:write", "reactions:read", "reactions:write",
	"users:write", "dnd:write", "users.profile:write", "search:read",
}

// Tokens is what signing in gives: the user token, and while it rotates the
// refresh token and when it runs out (unix seconds).
type Tokens struct {
	Team      string `json:"team"`
	TeamID    string `json:"team_id"`
	User      string `json:"user"`
	Refresh   string `json:"refresh,omitempty"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
}

// ConfigDir is where slk keeps its sign-in. SLK_CONFIG_DIR overrides it.
func ConfigDir() string {
	if d := os.Getenv("SLK_CONFIG_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "slk")
	}
	return filepath.Join(home, ".config", "slk")
}

func tokensPath() string { return filepath.Join(ConfigDir(), "tokens.json") }

// ClientID is your Slack app's, to sign in with: SLK_CLIENT_ID, or
// client_id in oauth.json in the config directory (slk setup writes it).
// "" until there's one.
func ClientID() string {
	if id := os.Getenv("SLK_CLIENT_ID"); id != "" {
		return id
	}
	var c struct {
		ClientID string `json:"client_id"`
	}
	if b, err := os.ReadFile(filepath.Join(ConfigDir(), "oauth.json")); err == nil && json.Unmarshal(b, &c) == nil && c.ClientID != "" {
		return c.ClientID
	}
	return ""
}

// ErrNoApp is that there's no Slack app to sign in with yet.
var ErrNoApp = errors.New("no Slack app set up yet: run `slk setup`")

// SaveClientID remembers your Slack app's Client ID.
func SaveClientID(id string) error {
	id = strings.TrimSpace(id)
	if !clientIDRE.MatchString(id) {
		return fmt.Errorf("%q doesn't look like a Client ID: it's two numbers with a dot between, like 1234567890.1234567890", id)
	}
	if err := os.MkdirAll(ConfigDir(), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(map[string]string{"client_id": id}, "", "  ")
	return os.WriteFile(filepath.Join(ConfigDir(), "oauth.json"), append(b, '\n'), 0o600)
}

var clientIDRE = regexp.MustCompile(`^\d+\.\d+$`)

// ErrSignedOut is that there's no sign-in saved: run slk login.
var ErrSignedOut = errors.New("not signed in to Slack: run `slk login`")

// LoadTokens reads the saved sign-in.
func LoadTokens() (Tokens, error) {
	var t Tokens
	b, err := os.ReadFile(tokensPath())
	if errors.Is(err, os.ErrNotExist) {
		return t, ErrSignedOut
	}
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal(b, &t); err != nil {
		return t, fmt.Errorf("reading %s: %w", tokensPath(), err)
	}
	if t.User == "" {
		return t, ErrSignedOut
	}
	return t, nil
}

// SaveTokens writes the sign-in, readable only by you.
func SaveTokens(t Tokens) error {
	if err := os.MkdirAll(ConfigDir(), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	tmp := tokensPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, tokensPath())
}

// Logout forgets the sign-in.
func Logout() error {
	err := os.Remove(tokensPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// refreshSkew is how long before it runs out a token is renewed.
const refreshSkew = 30 * time.Minute

// Source hands out a token that works, renewing it when it's about to run
// out. It's safe to use from many requests at once.
type Source struct {
	mu   sync.Mutex
	t    Tokens
	http *http.Client
	// save keeps a renewed sign-in; tests and the demo don't.
	save func(Tokens) error
}

// NewSource gives out t's token, renewing and saving it as it needs.
func NewSource(t Tokens) *Source { return &Source{t: t, http: http.DefaultClient, save: SaveTokens} }

// Static is a token that's never renewed: the simulated Slack's.
func Static(token string) *Source { return &Source{t: Tokens{User: token}} }

// Token is a token that works for now.
func (s *Source) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.t.Refresh == "" || s.t.ExpiresAt == 0 || time.Now().Add(refreshSkew).Unix() < s.t.ExpiresAt {
		return s.t.User, nil
	}
	next, err := refresh(ctx, s.http, ClientID(), s.t.Refresh)
	if err != nil {
		if time.Now().Unix() < s.t.ExpiresAt { // still good for a little while
			return s.t.User, nil
		}
		return "", fmt.Errorf("renewing your Slack sign-in: %w (run `slk login`)", err)
	}
	next.Team, next.TeamID = s.t.Team, s.t.TeamID
	s.t = next
	if s.save != nil {
		if err := s.save(next); err != nil { // the old refresh token is spent: say so loudly
			return next.User, fmt.Errorf("couldn't save your renewed Slack sign-in, you may need to `slk login` next time: %w", err)
		}
	}
	return next.User, nil
}

// Expired is when the server said the token is no good: renew it at once.
func (s *Source) Expired() {
	s.mu.Lock()
	if s.t.Refresh != "" {
		s.t.ExpiresAt = 1
	}
	s.mu.Unlock()
}

// ---- signing in ----

func redirectURI(port int) string { return fmt.Sprintf("http://localhost:%d/callback", port) }

func listenLoopback() (net.Listener, string, error) {
	var last error
	for port := portFirst; port < portFirst+portCount; port++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			return ln, redirectURI(port), nil
		}
		last = err
	}
	return nil, "", fmt.Errorf("no free port in %d–%d for the sign-in to come back to: %w", portFirst, portFirst+portCount-1, last)
}

func randHex() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Login signs in through the browser: it opens Slack's consent page, waits
// for it to come back to a server on localhost, and trades the code for
// tokens, which it saves. url, if given, is told the page's address, for when
// the browser doesn't open.
func Login(ctx context.Context, open func(string) error, url func(string)) (Tokens, error) {
	if ClientID() == "" {
		return Tokens{}, ErrNoApp
	}
	state := randHex()
	vb := make([]byte, 32)
	_, _ = rand.Read(vb)
	verifier := base64.RawURLEncoding.EncodeToString(vb)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	ln, redirect, err := listenLoopback()
	if err != nil {
		return Tokens{}, err
	}
	defer func() { _ = ln.Close() }()
	type result struct {
		code string
		err  error
	}
	got := make(chan result, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "text/html")
		res := result{code: q.Get("code")}
		msg := "Signed in. You can close this tab and go back to the terminal."
		switch {
		case q.Get("error") != "":
			res, msg = result{err: fmt.Errorf("slack said no: %s", q.Get("error"))}, "Sign-in was cancelled."
		case q.Get("state") != state:
			res, msg = result{err: errors.New("the sign-in came back for a different attempt: try again")}, "That sign-in was for another attempt. Try again."
		}
		_, _ = fmt.Fprintf(w, `<!doctype html><body style="font-family:system-ui;background:#1a1b26;color:#c0caf5;display:grid;place-items:center;height:100vh;margin:0"><div><h2>◆ slk</h2><p>%s</p></div>`, msg)
		select {
		case got <- res:
		default:
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Shutdown(context.Background()) //nolint:errcheck

	page := authorizeURL + "?" + urlValues(map[string]string{
		"client_id": ClientID(), "user_scope": strings.Join(UserScopes, ","), "redirect_uri": redirect,
		"state": state, "code_challenge": challenge, "code_challenge_method": "S256",
	})
	if url != nil {
		url(page)
	}
	if open != nil {
		_ = open(page)
	}
	select {
	case <-ctx.Done():
		return Tokens{}, ctx.Err()
	case r := <-got:
		if r.err != nil {
			return Tokens{}, r.err
		}
		t, err := exchange(ctx, http.DefaultClient, map[string]string{
			"client_id": ClientID(), "code": r.code, "redirect_uri": redirect, "code_verifier": verifier,
		})
		if err != nil {
			return Tokens{}, err
		}
		return t, SaveTokens(t)
	}
}

func urlValues(m map[string]string) string {
	v := url.Values{}
	for k, x := range m {
		v.Set(k, x)
	}
	return v.Encode()
}

type accessResponse struct {
	OK           bool   `json:"ok"`
	Error        string `json:"error"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	TokenType    string `json:"token_type"`
	Team         struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"team"`
	AuthedUser struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	} `json:"authed_user"`
}

func postAccess(ctx context.Context, c *http.Client, form map[string]string) (accessResponse, error) {
	var out accessResponse
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, accessURL, strings.NewReader(urlValues(form)))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.Do(req)
	if err != nil {
		return out, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return out, fmt.Errorf("oauth: %s", resp.Status)
	}
	if !out.OK {
		return out, fmt.Errorf("oauth: %s", out.Error)
	}
	return out, nil
}

func exchange(ctx context.Context, c *http.Client, form map[string]string) (Tokens, error) {
	out, err := postAccess(ctx, c, form)
	if err != nil {
		return Tokens{}, err
	}
	if out.AuthedUser.AccessToken == "" {
		return Tokens{}, errors.New("oauth: Slack didn't grant a user token")
	}
	t := Tokens{Team: out.Team.Name, TeamID: out.Team.ID, User: out.AuthedUser.AccessToken, Refresh: out.AuthedUser.RefreshToken}
	if out.AuthedUser.ExpiresIn > 0 {
		t.ExpiresAt = time.Now().Unix() + out.AuthedUser.ExpiresIn
	}
	return t, nil
}

func refresh(ctx context.Context, c *http.Client, clientID, token string) (Tokens, error) {
	out, err := postAccess(ctx, c, map[string]string{"client_id": clientID, "grant_type": "refresh_token", "refresh_token": token})
	if err != nil {
		return Tokens{}, err
	}
	access := cmp.Or(out.AuthedUser.AccessToken, out.AccessToken)
	next := cmp.Or(out.AuthedUser.RefreshToken, out.RefreshToken)
	expires := cmp.Or(out.AuthedUser.ExpiresIn, out.ExpiresIn)
	if access == "" || next == "" {
		return Tokens{}, errors.New("oauth refresh: Slack's answer had no new token")
	}
	t := Tokens{User: access, Refresh: next}
	if expires > 0 {
		t.ExpiresAt = time.Now().Unix() + expires
	}
	return t, nil
}
