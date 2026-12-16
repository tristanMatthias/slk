package slack

import (
	"encoding/json"
	"net/url"
)

// slk signs in with a Slack app of your own, in your workspace: Slack has no
// way for a terminal app to share one. Manifest is that app, as Slack's app
// manifest: user scopes only (slk acts as you), the loopback redirects slk
// listens on, PKCE, rotating tokens, and Socket Mode with the events slk
// shows live. ManifestURL opens Slack's "create an app" with it filled in.

// UserEvents are what Socket Mode tells slk of as it happens.
var UserEvents = []string{"message.channels", "message.groups", "message.im", "message.mpim", "reaction_added", "reaction_removed"}

// Manifest is slk's Slack app.
func Manifest() map[string]any {
	redirects := make([]string, portCount)
	for i := range portCount {
		redirects[i] = redirectURI(portFirst + i)
	}
	return map[string]any{
		"_metadata": map[string]any{"major_version": 1, "minor_version": 1},
		"display_information": map[string]any{
			"name":             "slk",
			"description":      "A fast, vim-style Slack client for the terminal.",
			"background_color": "#1a1626",
		},
		"oauth_config": map[string]any{
			"redirect_urls": redirects,
			"scopes":        map[string]any{"user": UserScopes},
			"pkce_enabled":  true,
		},
		"settings": map[string]any{
			"event_subscriptions":    map[string]any{"user_events": UserEvents},
			"socket_mode_enabled":    true,
			"token_rotation_enabled": true,
			"org_deploy_enabled":     false,
		},
	}
}

// ManifestURL opens Slack's "create an app" page with slk's manifest.
func ManifestURL() string {
	b, _ := json.Marshal(Manifest())
	return "https://api.slack.com/apps?new_app=1&manifest_json=" + url.QueryEscape(string(b))
}
