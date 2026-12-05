package auth

import (
	"cmp"
	"net/http"

	"github.com/ConfabulousDev/confab-web/internal/db"
)

// OAuthProvider describes one OAuth login provider: its identity on the wire
// (/auth/config), its routes, and its handlers. EnabledOAuthProviders is the
// single list that drives both route registration and /auth/config, so adding
// a provider means adding one entry there. Password login is not an OAuth
// provider and is not in the table.
type OAuthProvider struct {
	Name         string // "github" | "google" | "oidc"; also the error-code and route segment
	DisplayName  string // login button label
	LoginPath    string // GET; starts the OAuth flow
	CallbackPath string // GET; the provider redirects back here
	Login        func(*OAuthConfig) http.HandlerFunc
	Callback     func(*OAuthConfig, *db.DB) http.HandlerFunc
}

// EnabledOAuthProviders returns the providers enabled in cfg, in the fixed
// order github, google, oidc. The OIDC display name defaults to "SSO" here
// and nowhere else.
func EnabledOAuthProviders(cfg *OAuthConfig) []OAuthProvider {
	all := []struct {
		enabled  bool
		provider OAuthProvider
	}{
		{cfg.GitHubEnabled, OAuthProvider{
			Name: "github", DisplayName: "GitHub",
			LoginPath: "/auth/github/login", CallbackPath: "/auth/github/callback",
			Login: HandleGitHubLogin, Callback: HandleGitHubCallback,
		}},
		{cfg.GoogleEnabled, OAuthProvider{
			Name: "google", DisplayName: "Google",
			LoginPath: "/auth/google/login", CallbackPath: "/auth/google/callback",
			Login: HandleGoogleLogin, Callback: HandleGoogleCallback,
		}},
		{cfg.OIDCEnabled, OAuthProvider{
			Name: "oidc", DisplayName: cmp.Or(cfg.OIDCDisplayName, "SSO"),
			LoginPath: "/auth/oidc/login", CallbackPath: "/auth/oidc/callback",
			Login: HandleOIDCLogin, Callback: HandleOIDCCallback,
		}},
	}
	enabled := []OAuthProvider{}
	for _, p := range all {
		if p.enabled {
			enabled = append(enabled, p.provider)
		}
	}
	return enabled
}
