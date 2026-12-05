package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Cookies are Secure unless the startup config sets InsecureDevMode. The zero
// value and a nil config are the secure default; the env var is never read
// per request (caxj).
func TestCookieSecure_FollowsConfigDevMode(t *testing.T) {
	cases := []struct {
		name string
		cfg  *OAuthConfig
		want bool
	}{
		{"nil config defaults to secure", nil, true},
		{"zero config defaults to secure", &OAuthConfig{}, true},
		{"InsecureDevMode disables secure", &OAuthConfig{InsecureDevMode: true}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.cfg.cookieSecure(); got != c.want {
				t.Errorf("cookieSecure() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestCookieSecure_IgnoresEnv(t *testing.T) {
	t.Setenv("INSECURE_DEV_MODE", "true")
	if !(&OAuthConfig{}).cookieSecure() {
		t.Error("cookieSecure() must follow the config, not INSECURE_DEV_MODE in the environment")
	}
}

// Every cookie the OAuth login start sets carries Secure exactly when the
// config is not in dev mode.
func TestSetOAuthLoginCookies_SecureFollowsDevMode(t *testing.T) {
	for _, devMode := range []bool{false, true} {
		cfg := &OAuthConfig{InsecureDevMode: devMode}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/login?email=user@example.com&redirect=/dashboard", nil)
		if _, _, _, _, err := cfg.setOAuthLoginCookies(rec, req); err != nil {
			t.Fatalf("setOAuthLoginCookies: %v", err)
		}
		cookies := rec.Result().Cookies()
		if len(cookies) != 4 {
			t.Fatalf("devMode=%v: got %d cookies, want 4", devMode, len(cookies))
		}
		for _, c := range cookies {
			if c.Secure == devMode {
				t.Errorf("devMode=%v: cookie %s Secure=%v, want %v", devMode, c.Name, c.Secure, !devMode)
			}
		}
	}
}

func TestClearCookieWritesExpiredCookie(t *testing.T) {
	rec := httptest.NewRecorder()
	(&OAuthConfig{}).clearCookie(rec, "test_cookie")

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 cookie, got %d", len(cookies))
	}
	c := cookies[0]
	if c.Name != "test_cookie" {
		t.Errorf("Name = %q, want test_cookie", c.Name)
	}
	if c.MaxAge != -1 {
		t.Errorf("MaxAge = %d, want -1", c.MaxAge)
	}
	if c.Value != "" {
		t.Errorf("Value = %q, want empty", c.Value)
	}
	if !c.HttpOnly {
		t.Error("expected HttpOnly")
	}
	if c.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite = %v, want SameSiteLaxMode", c.SameSite)
	}
}

func TestHandleCLIRedirect(t *testing.T) {
	cases := []struct {
		name         string
		cookieValue  string // empty means no cookie
		wantRedirect bool
		wantLocation string
	}{
		{
			name:         "no cookie returns false",
			cookieValue:  "",
			wantRedirect: false,
		},
		{
			name:         "valid /auth/cli/ prefix redirects",
			cookieValue:  "/auth/cli/abc",
			wantRedirect: true,
			wantLocation: "/auth/cli/abc",
		},
		{
			name:         "rejects open redirect to external URL",
			cookieValue:  "https://evil.com/phish",
			wantRedirect: false,
		},
		{
			name:         "rejects substring match (must be prefix)",
			cookieValue:  "https://evil.com/auth/cli/abc",
			wantRedirect: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/", nil)
			if c.cookieValue != "" {
				req.AddCookie(&http.Cookie{Name: "cli_redirect", Value: c.cookieValue})
			}

			got := (&OAuthConfig{}).handleCLIRedirect(rec, req, http.StatusTemporaryRedirect)
			if got != c.wantRedirect {
				t.Errorf("handleCLIRedirect = %v, want %v", got, c.wantRedirect)
			}
			if c.wantRedirect {
				if rec.Code != http.StatusTemporaryRedirect {
					t.Errorf("status = %d, want %d", rec.Code, http.StatusTemporaryRedirect)
				}
				if loc := rec.Header().Get("Location"); loc != c.wantLocation {
					t.Errorf("Location = %q, want %q", loc, c.wantLocation)
				}
			} else if rec.Code == http.StatusTemporaryRedirect {
				t.Error("no redirect should be written")
			}
		})
	}
}

func TestOAuthHTTPClient_HasTimeout(t *testing.T) {
	c := oauthHTTPClient()
	if c == nil {
		t.Fatal("oauthHTTPClient returned nil")
	}
	if c.Timeout != oauthAPITimeout {
		t.Errorf("Timeout = %v, want %v", c.Timeout, oauthAPITimeout)
	}
	if c.Timeout == 0 {
		t.Error("Timeout should not be zero — risks hanging")
	}
}

func TestSetOAuthLoginCookies_HappyPath(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/login?email=user@example.com&redirect=/dashboard", nil)

	state, challenge, validEmail, expectedEmail, err := (&OAuthConfig{}).setOAuthLoginCookies(rec, req)
	if err != nil {
		t.Fatalf("setOAuthLoginCookies: %v", err)
	}
	if state == "" {
		t.Error("expected non-empty state")
	}
	if challenge == "" {
		t.Error("expected non-empty PKCE challenge")
	}
	if !validEmail {
		t.Error("expected validEmail=true for valid email hint")
	}
	if expectedEmail != "user@example.com" {
		t.Errorf("expectedEmail = %q, want user@example.com", expectedEmail)
	}

	cookies := map[string]*http.Cookie{}
	for _, c := range rec.Result().Cookies() {
		cookies[c.Name] = c
	}
	for _, want := range []string{"oauth_state", "oauth_verifier", "post_login_redirect", "expected_email"} {
		if cookies[want] == nil {
			t.Errorf("missing cookie: %s", want)
		}
	}
	// The PKCE verifier cookie must be HttpOnly + short-lived, mirroring oauth_state.
	if v := cookies["oauth_verifier"]; v != nil {
		if !v.HttpOnly {
			t.Error("oauth_verifier cookie must be HttpOnly")
		}
		if v.MaxAge != 300 {
			t.Errorf("oauth_verifier MaxAge = %d, want 300", v.MaxAge)
		}
		// challenge == base64url-no-pad(SHA256(verifier))
		sum := sha256.Sum256([]byte(v.Value))
		if want := base64.RawURLEncoding.EncodeToString(sum[:]); want != challenge {
			t.Errorf("challenge %q != S256(verifier) %q", challenge, want)
		}
	}
}

func TestSetOAuthLoginCookies_InvalidEmailHint(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/login?email=not-an-email", nil)

	_, _, validEmail, _, err := (&OAuthConfig{}).setOAuthLoginCookies(rec, req)
	if err != nil {
		t.Fatalf("setOAuthLoginCookies: %v", err)
	}
	if validEmail {
		t.Error("validEmail should be false for malformed email")
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "expected_email" {
			t.Error("expected_email cookie should not be emitted for invalid hint")
		}
	}
}

func TestSetOAuthLoginCookies_OmitsRedirectAndEmailWhenAbsent(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/login", nil)

	state, _, validEmail, expectedEmail, err := (&OAuthConfig{}).setOAuthLoginCookies(rec, req)
	if err != nil {
		t.Fatalf("setOAuthLoginCookies: %v", err)
	}
	if state == "" {
		t.Error("state should always be set, even without redirect/email hint")
	}
	if validEmail {
		t.Error("validEmail should be false when email param absent")
	}
	if expectedEmail != "" {
		t.Errorf("expectedEmail = %q, want empty", expectedEmail)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "post_login_redirect" {
			t.Error("post_login_redirect cookie should not be emitted without ?redirect=")
		}
		if c.Name == "expected_email" {
			t.Error("expected_email cookie should not be emitted without ?email=")
		}
	}
}

func TestWriteDeviceTokenError_FormatAndStatus(t *testing.T) {
	rec := httptest.NewRecorder()
	writeDeviceTokenError(rec, http.StatusBadRequest, "authorization_pending")

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store (RFC 6749 §5.1)", cc)
	}

	var got DeviceTokenResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body is not valid JSON: %v", err)
	}
	if got.Error != "authorization_pending" {
		t.Errorf("error = %q, want authorization_pending", got.Error)
	}
	if got.AccessToken != "" {
		t.Errorf("AccessToken should be omitted on error, got %q", got.AccessToken)
	}
}

func TestSetOAuthLoginCookies_StateLengthAndUniqueness(t *testing.T) {
	seen := map[string]bool{}
	for i := range 4 {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/login", nil)
		state, _, _, _, err := (&OAuthConfig{}).setOAuthLoginCookies(rec, req)
		if err != nil {
			t.Fatalf("iteration %d: %v", i, err)
		}
		if seen[state] {
			t.Errorf("duplicate state token: %q", state)
		}
		seen[state] = true
		if len(state) < 16 {
			t.Errorf("state suspiciously short: %q", state)
		}
	}
}
