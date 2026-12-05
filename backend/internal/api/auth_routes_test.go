package api

import (
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/storage"
)

// registeredRoutes walks the full router and returns "METHOD pattern" keys.
func registeredRoutes(t *testing.T, cfg *auth.OAuthConfig) map[string]bool {
	t.Helper()
	srv := NewServer(&db.DB{}, &storage.S3Storage{}, Config{OAuth: cfg}, nil, BuildInfo{})
	t.Cleanup(srv.Close)
	routes, ok := srv.SetupRoutes().(chi.Routes)
	if !ok {
		t.Fatal("SetupRoutes did not return a chi router")
	}
	got := map[string]bool{}
	err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		got[method+" "+route] = true
		return nil
	})
	if err != nil {
		t.Fatalf("chi.Walk: %v", err)
	}
	return got
}

// TestSetupRoutes_RegistersOnlyEnabledOAuthProviders: the OAuth login and
// callback routes come from auth.EnabledOAuthProviders, so a disabled
// provider has no routes at all.
func TestSetupRoutes_RegistersOnlyEnabledOAuthProviders(t *testing.T) {
	cases := []struct {
		name    string
		cfg     *auth.OAuthConfig
		enabled []string
	}{
		{"none enabled", &auth.OAuthConfig{}, nil},
		{"github only", &auth.OAuthConfig{GitHubEnabled: true}, []string{"github"}},
		{"google and oidc", &auth.OAuthConfig{GoogleEnabled: true, OIDCEnabled: true}, []string{"google", "oidc"}},
		{"all", &auth.OAuthConfig{GitHubEnabled: true, GoogleEnabled: true, OIDCEnabled: true}, []string{"github", "google", "oidc"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := registeredRoutes(t, c.cfg)
			for _, provider := range []string{"github", "google", "oidc"} {
				want := false
				for _, e := range c.enabled {
					want = want || e == provider
				}
				for _, path := range []string{"/auth/" + provider + "/login", "/auth/" + provider + "/callback"} {
					if has := got["GET "+path]; has != want {
						t.Errorf("GET %s registered = %v, want %v", path, has, want)
					}
				}
			}
		})
	}
}
