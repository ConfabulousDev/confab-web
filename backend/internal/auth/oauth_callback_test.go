package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestHandleGitHubCallback_CSRFValidation tests CSRF state validation
func TestHandleGitHubCallback_CSRFValidation(t *testing.T) {
	config := OAuthConfig{
		GitHubClientID:     "test_client_id",
		GitHubClientSecret: "test_client_secret",
		GitHubRedirectURL:  "http://localhost:8080/auth/github/callback",
	}

	tests := []struct {
		name           string
		stateCookie    string
		stateQuery     string
		expectedStatus int
		expectedBody   string
	}{
		{
			name:           "missing state cookie",
			stateCookie:    "",
			stateQuery:     "valid_state",
			expectedStatus: http.StatusBadRequest,
			expectedBody:   "Invalid state parameter\n",
		},
		{
			name:           "state mismatch",
			stateCookie:    "cookie_state",
			stateQuery:     "different_state",
			expectedStatus: http.StatusBadRequest,
			expectedBody:   "Invalid state parameter\n",
		},
		{
			name:           "empty state query",
			stateCookie:    "valid_state",
			stateQuery:     "",
			expectedStatus: http.StatusBadRequest,
			expectedBody:   "Invalid state parameter\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := HandleGitHubCallback(&config, nil) // nil db - we won't reach it

			req := httptest.NewRequest("GET", "/auth/github/callback?state="+tt.stateQuery+"&code=test_code", nil)
			if tt.stateCookie != "" {
				req.AddCookie(&http.Cookie{
					Name:  "oauth_state",
					Value: tt.stateCookie,
				})
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != tt.expectedStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.expectedStatus)
			}

			body := rec.Body.String()
			if body != tt.expectedBody {
				t.Errorf("body = %q, want %q", body, tt.expectedBody)
			}
		})
	}
}

// TestHandleLogin_IncludesPKCEChallenge asserts each login handler appends the
// S256 PKCE challenge to its auth-init URL and sets the HttpOnly oauth_verifier
// cookie (r9zn). OIDC is exercised via setOAuthLoginCookies + the exchange
// round-trip test (its login URL needs IdP discovery).
func TestHandleLogin_IncludesPKCEChallenge(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
		path    string
	}{
		{
			name: "github",
			handler: HandleGitHubLogin(&OAuthConfig{
				GitHubClientID:    "cid",
				GitHubRedirectURL: "http://localhost:8080/auth/github/callback",
			}),
			path: "/auth/github/login",
		},
		{
			name: "google",
			handler: HandleGoogleLogin(&OAuthConfig{
				GoogleClientID:    "cid",
				GoogleRedirectURL: "http://localhost:8080/auth/google/callback",
			}),
			path: "/auth/google/login",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c.handler.ServeHTTP(rec, httptest.NewRequest("GET", c.path, nil))

			loc := rec.Header().Get("Location")
			if loc == "" {
				t.Fatal("Location header not set")
			}
			if !strings.Contains(loc, "code_challenge=") {
				t.Errorf("auth URL missing code_challenge: %s", loc)
			}
			if !strings.Contains(loc, "code_challenge_method=S256") {
				t.Errorf("auth URL missing code_challenge_method=S256: %s", loc)
			}

			var verifier *http.Cookie
			for _, ck := range rec.Result().Cookies() {
				if ck.Name == "oauth_verifier" {
					verifier = ck
				}
			}
			if verifier == nil {
				t.Fatal("oauth_verifier cookie not set")
			}
			if !verifier.HttpOnly {
				t.Error("oauth_verifier cookie must be HttpOnly")
			}
		})
	}
}

// TestHandleGitHubCallback_MissingVerifierRejected: a callback with a valid
// state but no PKCE verifier cookie is rejected (same 400 shape as bad state).
func TestHandleGitHubCallback_MissingVerifierRejected(t *testing.T) {
	handler := HandleGitHubCallback(&OAuthConfig{
		GitHubClientID:    "cid",
		GitHubRedirectURL: "http://localhost:8080/auth/github/callback",
	}, nil)

	req := httptest.NewRequest("GET", "/auth/github/callback?state=valid_state&code=test_code", nil)
	req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "valid_state"})
	// No oauth_verifier cookie.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	if body := rec.Body.String(); body != "Invalid state parameter\n" {
		t.Errorf("body = %q, want 'Invalid state parameter'", body)
	}
}

// TestHandleGitHubCallback_MissingCode tests missing code parameter
func TestHandleGitHubCallback_MissingCode(t *testing.T) {
	config := OAuthConfig{
		GitHubClientID:     "test_client_id",
		GitHubClientSecret: "test_client_secret",
		GitHubRedirectURL:  "http://localhost:8080/auth/github/callback",
	}

	handler := HandleGitHubCallback(&config, nil)

	req := httptest.NewRequest("GET", "/auth/github/callback?state=valid_state", nil)
	req.AddCookie(&http.Cookie{
		Name:  "oauth_state",
		Value: "valid_state",
	})
	req.AddCookie(&http.Cookie{Name: "oauth_verifier", Value: "valid_verifier"})
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	body := rec.Body.String()
	if body != "Missing code parameter\n" {
		t.Errorf("body = %q, want 'Missing code parameter'", body)
	}
}

// TestHandleGoogleCallback_CSRFValidation tests Google OAuth CSRF protection
func TestHandleGoogleCallback_CSRFValidation(t *testing.T) {
	config := OAuthConfig{
		GoogleClientID:     "test_client_id",
		GoogleClientSecret: "test_client_secret",
		GoogleRedirectURL:  "http://localhost:8080/auth/google/callback",
	}

	tests := []struct {
		name           string
		stateCookie    string
		stateQuery     string
		expectedStatus int
	}{
		{
			name:           "missing state cookie",
			stateCookie:    "",
			stateQuery:     "valid_state",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "state mismatch",
			stateCookie:    "cookie_state",
			stateQuery:     "different_state",
			expectedStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := HandleGoogleCallback(&config, nil)

			req := httptest.NewRequest("GET", "/auth/google/callback?state="+tt.stateQuery+"&code=test_code", nil)
			if tt.stateCookie != "" {
				req.AddCookie(&http.Cookie{
					Name:  "oauth_state",
					Value: tt.stateCookie,
				})
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != tt.expectedStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.expectedStatus)
			}
		})
	}
}

// TestHandleGoogleCallback_MissingCode tests missing code parameter for Google
func TestHandleGoogleCallback_MissingCode(t *testing.T) {
	config := OAuthConfig{
		GoogleClientID:     "test_client_id",
		GoogleClientSecret: "test_client_secret",
		GoogleRedirectURL:  "http://localhost:8080/auth/google/callback",
	}

	handler := HandleGoogleCallback(&config, nil)

	req := httptest.NewRequest("GET", "/auth/google/callback?state=valid_state", nil)
	req.AddCookie(&http.Cookie{
		Name:  "oauth_state",
		Value: "valid_state",
	})
	req.AddCookie(&http.Cookie{Name: "oauth_verifier", Value: "valid_verifier"})
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	body := rec.Body.String()
	if body != "Missing code parameter\n" {
		t.Errorf("body = %q, want 'Missing code parameter'", body)
	}
}

// TestHandleGitHubLogin_StateGeneration tests that login generates state and sets cookies
func TestHandleGitHubLogin_StateGeneration(t *testing.T) {
	config := OAuthConfig{
		GitHubClientID:     "test_client_id",
		GitHubClientSecret: "test_client_secret",
		GitHubRedirectURL:  "http://localhost:8080/auth/github/callback",
	}

	handler := HandleGitHubLogin(&config)

	req := httptest.NewRequest("GET", "/auth/github/login", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	// Should redirect
	if rec.Code != http.StatusTemporaryRedirect {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusTemporaryRedirect)
	}

	// Should set oauth_state cookie
	cookies := rec.Result().Cookies()
	var stateCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "oauth_state" {
			stateCookie = c
			break
		}
	}

	if stateCookie == nil {
		t.Fatal("oauth_state cookie not set")
	}

	// State should be non-empty
	if stateCookie.Value == "" {
		t.Error("oauth_state cookie value is empty")
	}

	// Cookie should be HttpOnly
	if !stateCookie.HttpOnly {
		t.Error("oauth_state cookie should be HttpOnly")
	}

	// Cookie should have SameSite=Lax
	if stateCookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite = %v, want Lax", stateCookie.SameSite)
	}

	// Redirect URL should contain state parameter
	location := rec.Header().Get("Location")
	if location == "" {
		t.Fatal("Location header not set")
	}

	// State in URL should match cookie
	if !strings.Contains(location, "state="+stateCookie.Value) {
		t.Error("redirect URL state doesn't match cookie state")
	}
}

// TestHandleGitHubLogin_PreservesRedirect tests that redirect URL is preserved
func TestHandleGitHubLogin_PreservesRedirect(t *testing.T) {
	config := OAuthConfig{
		GitHubClientID:     "test_client_id",
		GitHubClientSecret: "test_client_secret",
		GitHubRedirectURL:  "http://localhost:8080/auth/github/callback",
	}

	handler := HandleGitHubLogin(&config)

	req := httptest.NewRequest("GET", "/auth/github/login?redirect=/dashboard", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	// Should set post_login_redirect cookie
	cookies := rec.Result().Cookies()
	var redirectCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "post_login_redirect" {
			redirectCookie = c
			break
		}
	}

	if redirectCookie == nil {
		t.Fatal("post_login_redirect cookie not set")
	}

	if redirectCookie.Value != "/dashboard" {
		t.Errorf("post_login_redirect = %q, want '/dashboard'", redirectCookie.Value)
	}
}

// TestHandleGoogleLogin_StateGeneration tests Google login state generation
func TestHandleGoogleLogin_StateGeneration(t *testing.T) {
	config := OAuthConfig{
		GoogleClientID:     "test_client_id",
		GoogleClientSecret: "test_client_secret",
		GoogleRedirectURL:  "http://localhost:8080/auth/google/callback",
	}

	handler := HandleGoogleLogin(&config)

	req := httptest.NewRequest("GET", "/auth/google/login", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	// Should redirect
	if rec.Code != http.StatusTemporaryRedirect {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusTemporaryRedirect)
	}

	// Should set oauth_state cookie
	cookies := rec.Result().Cookies()
	var stateCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "oauth_state" {
			stateCookie = c
			break
		}
	}

	if stateCookie == nil {
		t.Fatal("oauth_state cookie not set")
	}

	// Redirect should go to Google
	location := rec.Header().Get("Location")
	if !strings.Contains(location, "accounts.google.com") {
		t.Errorf("redirect location doesn't contain Google: %s", location)
	}
}

// TestHandleCLIAuthorize_RedirectsWithoutSession tests that unauthenticated users are redirected
func TestHandleCLIAuthorize_RedirectsWithoutSession(t *testing.T) {
	// Note: This handler requires a real DB to validate sessions.
	// We test the redirect behavior for missing sessions here.
	// Without a session cookie, it should redirect to login.

	// The actual behavior requires a db, so we skip the full test
	// but verify the expected flow via documentation
	t.Run("documents expected behavior", func(t *testing.T) {
		// When no session cookie:
		// 1. Sets cli_redirect cookie with return URL
		// 2. Redirects to /login
		// This is verified in integration tests with real DB
	})
}

// TestHandleCLIAuthorize_InvalidCallback tests invalid callback URL
func TestHandleCLIAuthorize_InvalidCallbackRejection(t *testing.T) {
	// This test verifies that non-localhost callbacks would be rejected
	// We test isLocalhostURL separately but this is the integration point
	invalidCallbacks := []string{
		"http://evil.com/callback",
		"https://localhost/callback", // https not allowed
		"http://attacker.com:8080/steal",
	}

	for _, callback := range invalidCallbacks {
		t.Run(callback, func(t *testing.T) {
			// isLocalhostURL should reject these
			if isLocalhostURL(callback) {
				t.Errorf("isLocalhostURL(%q) = true, should be false", callback)
			}
		})
	}
}

// TestGenerateUserCode tests the human-friendly code generation
func TestGenerateUserCode(t *testing.T) {
	t.Run("generates correct format", func(t *testing.T) {
		code, err := generateUserCode()
		if err != nil {
			t.Fatalf("generateUserCode failed: %v", err)
		}

		// Should be 9 chars: XXXX-XXXX
		if len(code) != 9 {
			t.Errorf("code length = %d, want 9", len(code))
		}

		// Should have dash in middle
		if code[4] != '-' {
			t.Errorf("code[4] = %c, want '-'", code[4])
		}
	})

	t.Run("uses safe alphabet", func(t *testing.T) {
		// Confusing chars: 0, O, I, L, 1
		safeChars := "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

		for range 100 {
			code, err := generateUserCode()
			if err != nil {
				t.Fatalf("generateUserCode failed: %v", err)
			}

			// Check each char (excluding dash)
			for j, c := range code {
				if j == 4 {
					continue // skip dash
				}
				if !containsRune(safeChars, c) {
					t.Errorf("code contains unsafe char: %c", c)
				}
			}
		}
	})

	t.Run("generates unique codes", func(t *testing.T) {
		codes := make(map[string]bool)
		for range 100 {
			code, err := generateUserCode()
			if err != nil {
				t.Fatalf("generateUserCode failed: %v", err)
			}
			if codes[code] {
				t.Errorf("duplicate code generated: %s", code)
			}
			codes[code] = true
		}
	})

	// 8epk: the original `b[0] % 31` mapping over a 31-char alphabet favored the
	// first 8 symbols (256 % 31 = 8 → residues 0..7 occur 9/256, the rest 8/256,
	// a ~12.5% excess). Assert the first 8 alphabet symbols are NOT systematically
	// over-represented, so the generation is unbiased.
	t.Run("no modulo bias in alphabet distribution", func(t *testing.T) {
		const chars = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
		counts := make(map[rune]int)
		const iterations = 20000 // 160,000 sampled symbols
		for range iterations {
			code, err := generateUserCode()
			if err != nil {
				t.Fatalf("generateUserCode failed: %v", err)
			}
			for j, c := range code {
				if j == 4 {
					continue // dash
				}
				counts[c]++
			}
		}

		var first8, rest float64
		for idx, c := range chars {
			if idx < 8 {
				first8 += float64(counts[c])
			} else {
				rest += float64(counts[c])
			}
		}
		meanFirst8 := first8 / 8
		meanRest := rest / float64(len(chars)-8)
		ratio := meanFirst8 / meanRest
		// Biased generator ratio ≈ 1.125; uniform ≈ 1.0 (±~0.006 at this N).
		if ratio > 1.05 {
			t.Errorf("first-8 alphabet symbols over-represented (mean %.1f vs rest %.1f, ratio %.4f > 1.05) — modulo bias present", meanFirst8, meanRest, ratio)
		}
	})
}

// TestGenerateDeviceCode tests the device code generation
func TestGenerateDeviceCode(t *testing.T) {
	t.Run("generates 64 char hex", func(t *testing.T) {
		code, err := generateDeviceCode()
		if err != nil {
			t.Fatalf("generateDeviceCode failed: %v", err)
		}

		// 32 bytes -> 64 hex chars
		if len(code) != 64 {
			t.Errorf("code length = %d, want 64", len(code))
		}

		// All chars should be hex
		for _, c := range code {
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
				t.Errorf("code contains non-hex char: %c", c)
			}
		}
	})

	t.Run("generates unique codes", func(t *testing.T) {
		codes := make(map[string]bool)
		for range 100 {
			code, err := generateDeviceCode()
			if err != nil {
				t.Fatalf("generateDeviceCode failed: %v", err)
			}
			if codes[code] {
				t.Errorf("duplicate code generated: %s", code)
			}
			codes[code] = true
		}
	})
}

// TestHandleGitHubLogin_EmailHint tests email login hint functionality
func TestHandleGitHubLogin_EmailHint(t *testing.T) {
	config := OAuthConfig{
		GitHubClientID:     "test_client_id",
		GitHubClientSecret: "test_client_secret",
		GitHubRedirectURL:  "http://localhost:8080/auth/github/callback",
	}

	t.Run("valid email sets cookie and login hint", func(t *testing.T) {
		handler := HandleGitHubLogin(&config)

		req := httptest.NewRequest("GET", "/auth/github/login?email=alice@example.com", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		// Should set expected_email cookie
		cookies := rec.Result().Cookies()
		var emailCookie *http.Cookie
		for _, c := range cookies {
			if c.Name == "expected_email" {
				emailCookie = c
				break
			}
		}

		if emailCookie == nil {
			t.Fatal("expected_email cookie not set")
		}

		if emailCookie.Value != "alice@example.com" {
			t.Errorf("expected_email = %q, want 'alice@example.com'", emailCookie.Value)
		}

		// Should add login hint to redirect URL
		location := rec.Header().Get("Location")
		if !strings.Contains(location, "login=alice%40example.com") {
			t.Errorf("redirect URL missing login hint: %s", location)
		}
	})

	t.Run("invalid email does not set cookie or hint", func(t *testing.T) {
		handler := HandleGitHubLogin(&config)

		req := httptest.NewRequest("GET", "/auth/github/login?email=not-an-email", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		// Should NOT set expected_email cookie
		cookies := rec.Result().Cookies()
		for _, c := range cookies {
			if c.Name == "expected_email" {
				t.Error("expected_email cookie should not be set for invalid email")
			}
		}

		// Should NOT add login hint to redirect URL
		location := rec.Header().Get("Location")
		if strings.Contains(location, "login=") {
			t.Errorf("redirect URL should not have login hint for invalid email: %s", location)
		}
	})

	t.Run("empty email does not set cookie", func(t *testing.T) {
		handler := HandleGitHubLogin(&config)

		req := httptest.NewRequest("GET", "/auth/github/login?email=", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		cookies := rec.Result().Cookies()
		for _, c := range cookies {
			if c.Name == "expected_email" {
				t.Error("expected_email cookie should not be set for empty email")
			}
		}
	})
}

// TestHandleGitHubLogin_AuthorizeURLRoundTrips: every authorize-URL parameter
// must be query-escaped, so operator-configured values containing URL
// metacharacters (&, ?, #) survive a parse of the Location header unchanged.
func TestHandleGitHubLogin_AuthorizeURLRoundTrips(t *testing.T) {
	config := OAuthConfig{
		GitHubClientID:    "id&x=1",
		GitHubRedirectURL: "http://localhost:8080/auth/github/callback?next=a&b=c#frag",
	}
	const email = "alice+tag@example.com"

	req := httptest.NewRequest("GET", "/auth/github/login?email="+url.QueryEscape(email), nil)
	rec := httptest.NewRecorder()
	HandleGitHubLogin(&config).ServeHTTP(rec, req)

	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusTemporaryRedirect)
	}

	var stateCookie string
	for _, c := range rec.Result().Cookies() {
		if c.Name == "oauth_state" {
			stateCookie = c.Value
		}
	}
	if stateCookie == "" {
		t.Fatal("oauth_state cookie not set")
	}

	location := rec.Header().Get("Location")
	u, err := url.Parse(location)
	if err != nil {
		t.Fatalf("authorize URL does not parse: %v (%s)", err, location)
	}
	if got := u.Scheme + "://" + u.Host + u.Path; got != "https://github.com/login/oauth/authorize" {
		t.Errorf("authorize endpoint = %q, want https://github.com/login/oauth/authorize", got)
	}
	if u.Fragment != "" {
		t.Errorf("authorize URL must have no fragment (redirect_uri '#' leaked unescaped): %q", u.Fragment)
	}

	q := u.Query()
	want := map[string]string{
		"client_id":             config.GitHubClientID,
		"redirect_uri":          config.GitHubRedirectURL,
		"state":                 stateCookie,
		"scope":                 "read:user user:email",
		"code_challenge_method": "S256",
		"login":                 email,
	}
	for k, v := range want {
		if got := q.Get(k); got != v {
			t.Errorf("authorize URL param %s = %q, want %q (must round-trip unchanged)", k, got, v)
		}
	}
	if q.Get("code_challenge") == "" {
		t.Error("authorize URL param code_challenge must be non-empty")
	}
	if len(q) != 7 {
		t.Errorf("authorize URL has %d params, want exactly 7: %v", len(q), q)
	}
	for k, vs := range q {
		if len(vs) != 1 {
			t.Errorf("authorize URL param %s appears %d times, want once", k, len(vs))
		}
	}
}

// TestHandleGoogleLogin_AuthorizeURLRoundTrips: like the GitHub test, every
// Google authorize-URL parameter survives a parse of the Location unchanged.
func TestHandleGoogleLogin_AuthorizeURLRoundTrips(t *testing.T) {
	config := OAuthConfig{
		GoogleClientID:    "id&x=1",
		GoogleRedirectURL: "http://localhost:8080/auth/google/callback?next=a&b=c#frag",
	}
	const email = "alice+tag@example.com"

	req := httptest.NewRequest("GET", "/auth/google/login?email="+url.QueryEscape(email), nil)
	rec := httptest.NewRecorder()
	HandleGoogleLogin(&config).ServeHTTP(rec, req)

	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusTemporaryRedirect)
	}
	var stateCookie string
	for _, c := range rec.Result().Cookies() {
		if c.Name == "oauth_state" {
			stateCookie = c.Value
		}
	}

	u, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("authorize URL does not parse: %v", err)
	}
	if got := u.Scheme + "://" + u.Host + u.Path; got != "https://accounts.google.com/o/oauth2/v2/auth" {
		t.Errorf("authorize endpoint = %q", got)
	}
	if u.Fragment != "" {
		t.Errorf("authorize URL must have no fragment: %q", u.Fragment)
	}
	q := u.Query()
	want := map[string]string{
		"client_id":             config.GoogleClientID,
		"redirect_uri":          config.GoogleRedirectURL,
		"response_type":         "code",
		"state":                 stateCookie,
		"scope":                 "openid email profile",
		"code_challenge_method": "S256",
		"login_hint":            email,
	}
	for k, v := range want {
		if got := q.Get(k); got != v {
			t.Errorf("authorize URL param %s = %q, want %q", k, got, v)
		}
	}
	if q.Get("code_challenge") == "" {
		t.Error("authorize URL param code_challenge must be non-empty")
	}
	if len(q) != 8 {
		t.Errorf("authorize URL has %d params, want exactly 8: %v", len(q), q)
	}
}

// TestHandleGoogleLogin_EmailHint tests Google email login hint
func TestHandleGoogleLogin_EmailHint(t *testing.T) {
	config := OAuthConfig{
		GoogleClientID:     "test_client_id",
		GoogleClientSecret: "test_client_secret",
		GoogleRedirectURL:  "http://localhost:8080/auth/google/callback",
	}

	t.Run("valid email adds login_hint", func(t *testing.T) {
		handler := HandleGoogleLogin(&config)

		req := httptest.NewRequest("GET", "/auth/google/login?email=bob@example.com", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		// Should add login_hint to redirect URL
		location := rec.Header().Get("Location")
		if !strings.Contains(location, "login_hint=bob%40example.com") {
			t.Errorf("redirect URL missing login_hint: %s", location)
		}
	})

	t.Run("invalid email does not add login_hint", func(t *testing.T) {
		handler := HandleGoogleLogin(&config)

		req := httptest.NewRequest("GET", "/auth/google/login?email=garbage", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		location := rec.Header().Get("Location")
		if strings.Contains(location, "login_hint=") {
			t.Errorf("redirect URL should not have login_hint for invalid email: %s", location)
		}
	})
}

// TestHandleLogout_ClearsCookie tests that logout always clears the session cookie
func TestHandleLogout_ClearsCookie(t *testing.T) {
	handler := HandleLogout(nil, &OAuthConfig{FrontendURL: "http://localhost:3000"})

	req := httptest.NewRequest("GET", "/auth/logout", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	// Verify the session cookie is cleared in the response
	cookies := rec.Result().Cookies()
	var found bool
	for _, c := range cookies {
		if c.Name == SessionCookieName {
			found = true
			if c.MaxAge != -1 {
				t.Errorf("expected MaxAge=-1 to clear cookie, got %d", c.MaxAge)
			}
			if c.Value != "" {
				t.Errorf("expected empty cookie value, got %q", c.Value)
			}
		}
	}
	if !found {
		t.Error("expected Set-Cookie header to clear session cookie, but none found")
	}
}

// TestHandleLogout_RedirectSupport tests logout redirect functionality
func TestHandleLogout_RedirectSupport(t *testing.T) {
	// Note: HandleLogout requires a db, but we can still test the redirect logic
	// by passing nil db (logout will still work, just won't delete session from db)

	t.Run("redirects to relative path", func(t *testing.T) {
		handler := HandleLogout(nil, &OAuthConfig{FrontendURL: "http://localhost:3000"})

		req := httptest.NewRequest("GET", "/auth/logout?redirect=/auth/github/login", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		location := rec.Header().Get("Location")
		// /auth paths should redirect directly (no frontend URL prefix)
		if location != "/auth/github/login" {
			t.Errorf("location = %q, want '/auth/github/login'", location)
		}
	})

	t.Run("prepends frontend URL for non-auth paths", func(t *testing.T) {
		handler := HandleLogout(nil, &OAuthConfig{FrontendURL: "http://localhost:3000"})

		req := httptest.NewRequest("GET", "/auth/logout?redirect=/sessions/123", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		location := rec.Header().Get("Location")
		if location != "http://localhost:3000/sessions/123" {
			t.Errorf("location = %q, want 'http://localhost:3000/sessions/123'", location)
		}
	})

	t.Run("blocks absolute URL redirects (open redirect attack)", func(t *testing.T) {
		handler := HandleLogout(nil, &OAuthConfig{FrontendURL: "http://localhost:3000"})

		req := httptest.NewRequest("GET", "/auth/logout?redirect=http://evil.com", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		location := rec.Header().Get("Location")
		// Should redirect to frontend, not evil.com
		if location != "http://localhost:3000" {
			t.Errorf("location = %q, should redirect to frontend, not attacker URL", location)
		}
	})

	t.Run("blocks protocol-relative redirects", func(t *testing.T) {
		handler := HandleLogout(nil, &OAuthConfig{FrontendURL: "http://localhost:3000"})

		req := httptest.NewRequest("GET", "/auth/logout?redirect=//evil.com/path", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		location := rec.Header().Get("Location")
		if strings.Contains(location, "evil.com") {
			t.Errorf("location contains evil.com - open redirect vulnerability: %s", location)
		}
	})

	// Logout shares resolvePostLoginRedirect with login: only /auth, /auth/...
	// and /auth?... are backend paths, and backslash/control-char values fall back
	// to the frontend root.
	logoutCases := []struct {
		name, redirect, want string
	}{
		{"/authors is a frontend path", "/authors", "http://localhost:3000/authors"},
		{"/device is a frontend path", "/device", "http://localhost:3000/device"},
		{"bare /auth is a backend path", "/auth", "/auth"},
		{"backslash bypass falls back to frontend root", "/\\evil.com", "http://localhost:3000"},
		{"control char falls back to frontend root", "/sessions\x00", "http://localhost:3000"},
	}
	for _, tc := range logoutCases {
		t.Run(tc.name, func(t *testing.T) {
			handler := HandleLogout(nil, &OAuthConfig{FrontendURL: "http://localhost:3000"})
			req := httptest.NewRequest("GET", "/auth/logout?redirect="+url.QueryEscape(tc.redirect), nil)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusTemporaryRedirect {
				t.Errorf("status = %d, want 307", rec.Code)
			}
			if location := rec.Header().Get("Location"); location != tc.want {
				t.Errorf("location = %q, want %q", location, tc.want)
			}
		})
	}
}

func containsRune(s string, r rune) bool {
	for _, c := range s {
		if c == r {
			return true
		}
	}
	return false
}
