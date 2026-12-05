package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/models"
)

// TestRedirectLoginError_RoundTripsSpecialCharacters: descriptions carrying
// URL metacharacters survive the redirect intact, and the query holds only the
// two login-page parameters.
func TestRedirectLoginError_RoundTripsSpecialCharacters(t *testing.T) {
	c := &OAuthConfig{FrontendURL: "http://frontend.test"}
	const desc = "Tom & Jerry #1 + friends = 100% done?"

	rec := httptest.NewRecorder()
	c.redirectLoginError(rec, httptest.NewRequest(http.MethodGet, "/cb", nil), "some_error", desc)

	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want 307", rec.Code)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("bad Location: %v", err)
	}
	if got := loc.Scheme + "://" + loc.Host + loc.Path; got != "http://frontend.test/login" {
		t.Errorf("redirect target = %q, want http://frontend.test/login", got)
	}
	if loc.Fragment != "" {
		t.Errorf("description leaked into the fragment: %q", loc.Fragment)
	}
	q := loc.Query()
	if got := q.Get("error"); got != "some_error" {
		t.Errorf("error = %q, want some_error", got)
	}
	if got := q.Get("error_description"); got != desc {
		t.Errorf("error_description = %q, want %q", got, desc)
	}
	if len(q) != 2 {
		t.Errorf("query has %d keys, want exactly error + error_description: %v", len(q), q)
	}
}

// TestCompleteOAuthLogin_RejectsBrokenInvariantsBeforeDB: the shared tail
// re-checks the fetcher invariants (non-empty provider id, lowercased valid
// email) and rejects with the provider's error code before touching the
// database (a nil DB proves no query ran).
func TestCompleteOAuthLogin_RejectsBrokenInvariantsBeforeDB(t *testing.T) {
	valid := models.OAuthUserInfo{ProviderID: "id-1", Email: "alice@example.com", Name: "Alice"}
	broken := map[string]func(*models.OAuthUserInfo){
		"empty provider id":   func(i *models.OAuthUserInfo) { i.ProviderID = "" },
		"email not lowercase": func(i *models.OAuthUserInfo) { i.Email = "Alice@Example.com" },
		"invalid email":       func(i *models.OAuthUserInfo) { i.Email = "not-an-email" },
		"empty email":         func(i *models.OAuthUserInfo) { i.Email = "" },
	}
	providers := map[models.OAuthProvider]string{
		models.ProviderGitHub: "github_error",
		models.ProviderGoogle: "google_error",
		models.ProviderOIDC:   "oidc_error",
	}
	for provider, wantCode := range providers {
		for name, mutate := range broken {
			t.Run(string(provider)+"/"+name, func(t *testing.T) {
				info := valid
				info.Provider = provider
				mutate(&info)
				c := &OAuthConfig{FrontendURL: "http://frontend.test"}

				rec := httptest.NewRecorder()
				c.completeOAuthLogin(rec, httptest.NewRequest(http.MethodGet, "/cb", nil), nil, info)

				if rec.Code != http.StatusTemporaryRedirect {
					t.Fatalf("status = %d, want 307; body=%q", rec.Code, rec.Body.String())
				}
				loc, err := url.Parse(rec.Header().Get("Location"))
				if err != nil {
					t.Fatalf("bad Location: %v", err)
				}
				if loc.Path != "/login" {
					t.Errorf("redirect path = %q, want /login", loc.Path)
				}
				if got := loc.Query().Get("error"); got != wantCode {
					t.Errorf("error = %q, want %q", got, wantCode)
				}
				if got := loc.Query().Get("error_description"); got != "Failed to retrieve user information. Please try again." {
					t.Errorf("error_description = %q", got)
				}
				for _, ck := range rec.Result().Cookies() {
					if ck.Name == SessionCookieName && ck.Value != "" {
						t.Errorf("session cookie set on invariant rejection: %q", ck.Value)
					}
				}
			})
		}
	}
}
