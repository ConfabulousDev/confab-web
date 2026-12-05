package api

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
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

// TestSetupRoutes_AuthRouteSet pins every /auth route the rate-limited auth
// group registers (all providers and password login enabled), so regrouping
// can neither drop a route nor change its path.
func TestSetupRoutes_AuthRouteSet(t *testing.T) {
	got := registeredRoutes(t, &auth.OAuthConfig{PasswordEnabled: true, GitHubEnabled: true, GoogleEnabled: true, OIDCEnabled: true})
	var authRoutes []string
	for k := range got {
		if strings.Contains(k, " /auth/") {
			authRoutes = append(authRoutes, k)
		}
	}
	slices.Sort(authRoutes)
	want := []string{
		"GET /auth/cli/authorize",
		"GET /auth/device",
		"GET /auth/github/callback",
		"GET /auth/github/login",
		"GET /auth/google/callback",
		"GET /auth/google/login",
		"GET /auth/logout",
		"GET /auth/oidc/callback",
		"GET /auth/oidc/login",
		"POST /auth/device/code",
		"POST /auth/device/token",
		"POST /auth/device/verify",
		"POST /auth/password/login",
	}
	if !slices.Equal(authRoutes, want) {
		t.Errorf("/auth routes:\n got %v\nwant %v", authRoutes, want)
	}
}

// TestSetupRoutes_AuthRateLimit: every /auth route sits behind the auth
// limiter (burst 30), including GET /auth/device (p0gh D2), while non-auth
// routes such as /health are only subject to the much larger global limit.
func TestSetupRoutes_AuthRateLimit(t *testing.T) {
	limited := func(path string) bool {
		srv := NewServer(&db.DB{}, &storage.S3Storage{}, Config{OAuth: &auth.OAuthConfig{}}, nil, BuildInfo{})
		t.Cleanup(srv.Close)
		h := srv.SetupRoutes()
		for i := range 60 {
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
			if rr.Code == http.StatusTooManyRequests {
				if i < 30 {
					t.Errorf("GET %s: 429 after only %d requests, want burst of 30", path, i)
				}
				return true
			}
		}
		return false
	}
	for _, path := range []string{"/auth/logout", "/auth/device", "/auth/cli/authorize"} {
		if !limited(path) {
			t.Errorf("GET %s: no 429 after 60 requests, want the auth rate limiter", path)
		}
	}
	if limited("/health") {
		t.Error("GET /health: got 429 within 60 requests, want no auth rate limit")
	}
}
