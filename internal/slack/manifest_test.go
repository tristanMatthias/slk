package slack

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestManifestURLCarriesTheApp(t *testing.T) {
	u, err := url.Parse(ManifestURL())
	if err != nil || u.Host != "api.slack.com" || u.Query().Get("new_app") != "1" {
		t.Fatalf("url: %v %v", u, err)
	}
	var m struct {
		OAuth struct {
			Redirects []string `json:"redirect_urls"`
			Scopes    struct {
				User []string `json:"user"`
				Bot  []string `json:"bot"`
			} `json:"scopes"`
			PKCE bool `json:"pkce_enabled"`
		} `json:"oauth_config"`
		Settings struct {
			Events struct {
				User []string `json:"user_events"`
			} `json:"event_subscriptions"`
			Socket   bool `json:"socket_mode_enabled"`
			Rotation bool `json:"token_rotation_enabled"`
		} `json:"settings"`
	}
	if err := json.Unmarshal([]byte(u.Query().Get("manifest_json")), &m); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.OAuth.Scopes.User, UserScopes) || len(m.OAuth.Scopes.Bot) != 0 {
		t.Errorf("user scopes only, slk's: %v / %v", m.OAuth.Scopes.User, m.OAuth.Scopes.Bot)
	}
	if len(m.OAuth.Redirects) != portCount || !strings.HasPrefix(m.OAuth.Redirects[0], "http://localhost:9899/") {
		t.Errorf("a redirect for each port slk listens on: %v", m.OAuth.Redirects)
	}
	if !m.OAuth.PKCE || !m.Settings.Socket || !m.Settings.Rotation || !slices.Equal(m.Settings.Events.User, UserEvents) {
		t.Errorf("pkce, socket mode, rotation and events: %+v", m)
	}
}
