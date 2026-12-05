package api

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	csrf "filippo.io/csrf/gorilla"

	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/storage"
)

// TestParseAllowedOrigins covers the ALLOWED_ORIGINS parser, which yields ONE
// normalized list of full serialized origins (scheme://host[:port]) shared by
// the CORS middleware, the CSRF library's TrustedOrigins and crossOriginGuard
// (h25b). It includes the guard that drops a wildcard "*" entry.
// Startup validation in cmd/server/main.go refuses ALLOWED_ORIGINS=* outright;
// this parser is the in-process defense-in-depth: even if a "*" somehow leaks
// into the env var, it must never reach the chi CORS middleware (which would
// otherwise pair AllowCredentials=true with Access-Control-Allow-Origin: *).
func TestParseAllowedOrigins(t *testing.T) {
	cases := []struct {
		name string
		env  string
		want []string
	}{
		{"single origin", "https://confab.example.com", []string{"https://confab.example.com"}},
		{"multiple with whitespace", "https://a.example.com, https://b.example.com", []string{"https://a.example.com", "https://b.example.com"}},
		{"wildcard is dropped", "*", nil},
		{"wildcard mixed with explicit origin is dropped", "https://confab.example.com,*", []string{"https://confab.example.com"}},
		{"empty entries skipped", "https://confab.example.com,,", []string{"https://confab.example.com"}},

		// Normalization: the result must equal what a browser sends in Origin.
		{"http scheme kept with non-default port", "http://localhost:5173", []string{"http://localhost:5173"}},
		{"host lower-cased and trailing slash dropped", "https://App.example.com/", []string{"https://app.example.com"}},
		{"scheme lower-cased", "HTTPS://confab.example.com", []string{"https://confab.example.com"}},
		{"default https port dropped", "https://x.example.com:443", []string{"https://x.example.com"}},
		{"default http port dropped", "http://x.example.com:80", []string{"http://x.example.com"}},
		{"non-default https port kept", "https://x.example.com:8443", []string{"https://x.example.com:8443"}},
		{"path dropped", "https://x.example.com/app", []string{"https://x.example.com"}},
		{"443 is not the http default port", "http://x.example.com:443", []string{"http://x.example.com:443"}},
		{"IPv6 literal with port", "http://[::1]:5173", []string{"http://[::1]:5173"}},
		{"IPv6 literal with default port", "https://[::1]:443", []string{"https://[::1]"}},

		// Entries that are not origins are skipped, never passed through.
		{"schemeless entry skipped", "confab.example.com,https://ok.example.com", []string{"https://ok.example.com"}},
		{"unparseable entry skipped", "https://bad host.example.com", nil},
		{"scheme without host skipped", "https://", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseAllowedOrigins(tc.env); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ParseAllowedOrigins(%q) = %v, want %v", tc.env, got, tc.want)
			}
		})
	}
}

// TestCrossOriginGuard_TrustsParsedAllowedOrigins wires ParseAllowedOrigins
// straight into crossOriginGuard, the way SetupRoutes does, and exercises the
// no-Sec-Fetch-Site Origin fallback (h25b). The trusted list used to be
// scheme-stripped, so a trusted origin could never match the Origin header.
func TestCrossOriginGuard_TrustsParsedAllowedOrigins(t *testing.T) {
	next := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
	guard := crossOriginGuard(ParseAllowedOrigins("https://app.example.com"), next)

	cases := []struct {
		name   string
		origin string
		want   int
	}{
		{"trusted origin must be allowed", "https://app.example.com", http.StatusOK},
		{"untrusted origin must be rejected", "https://evil.example.com", http.StatusForbidden},
		{"scheme mismatch must be rejected", "http://app.example.com", http.StatusForbidden},
		{"opaque null origin must be rejected", "null", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "https://confab.example.com/auth/device/verify", nil)
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			guard(rec, req)
			if rec.Code != tc.want {
				t.Errorf("Origin %q without Sec-Fetch-Site: status = %d, want %d", tc.origin, rec.Code, tc.want)
			}
		})
	}
}

// TestCSRFProtect_TrustsParsedHTTPOrigin wires ParseAllowedOrigins into the
// CSRF library the way SetupRoutes does. The gorilla shim re-prefixes any
// schemeless entry with "https://", so the old scheme-stripped list silently
// turned an http:// ALLOWED_ORIGINS entry into an https:// one (h25b).
func TestCSRFProtect_TrustsParsedHTTPOrigin(t *testing.T) {
	protect := csrf.Protect([]byte("0123456789abcdef0123456789abcdef"), csrf.TrustedOrigins(ParseAllowedOrigins("http://localhost:5173")))
	handler := protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))

	cases := []struct {
		name   string
		origin string
		want   int
	}{
		{"trusted http origin must be allowed", "http://localhost:5173", http.StatusOK},
		{"https variant of an http entry must be rejected", "https://localhost:5173", http.StatusForbidden},
		{"untrusted origin must be rejected", "http://evil.example.com", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/v1/keys", nil)
			req.Header.Set("Sec-Fetch-Site", "same-site")
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("cross-origin POST from %q: status = %d, want %d", tc.origin, rec.Code, tc.want)
			}
		})
	}
}

// TestDeleteAccountHelpPage_ProviderNeutral pins the CF-353 invariant that
// the public delete-account help page describes uploaded content in
// provider-neutral language. Recipients of this page may have uploaded
// Claude Code sessions, Codex sessions, or both; the bullet list must not
// claim it only deletes "Claude Code session transcripts".
func TestDeleteAccountHelpPage_ProviderNeutral(t *testing.T) {
	server := NewServer(&db.DB{}, &storage.S3Storage{}, Config{OAuth: &auth.OAuthConfig{}}, nil, BuildInfo{})
	t.Cleanup(server.Close)

	req := httptest.NewRequest(http.MethodGet, "/help/delete-account", nil)
	rr := httptest.NewRecorder()
	server.handleDeleteAccountHelp(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	body := rr.Body.String()

	if strings.Contains(body, "Claude Code session transcripts") {
		t.Errorf("privacy page leaks 'Claude Code session transcripts' — should be provider-neutral")
	}
	if !strings.Contains(body, "session transcripts you've uploaded") {
		t.Errorf("privacy page missing the neutral phrase 'session transcripts you've uploaded'")
	}
}

// TestDeleteAccountHelpPage_SupportEmail: the operator-configured support
// email renders as a plain mailto link, and html/template escapes it
// contextually, so a malformed SUPPORT_EMAIL cannot break out of the href or
// the link text (p0gh hardening).
func TestDeleteAccountHelpPage_SupportEmail(t *testing.T) {
	render := func(t *testing.T, email string) string {
		t.Helper()
		server := NewServer(&db.DB{}, &storage.S3Storage{}, Config{OAuth: &auth.OAuthConfig{}, SupportEmail: email}, nil, BuildInfo{})
		t.Cleanup(server.Close)
		rr := httptest.NewRecorder()
		server.handleDeleteAccountHelp(rr, httptest.NewRequest(http.MethodGet, "/help/delete-account", nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rr.Code)
		}
		if ct := rr.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Errorf("Content-Type = %q, want text/html; charset=utf-8", ct)
		}
		return rr.Body.String()
	}

	t.Run("plain email renders the mailto link unchanged", func(t *testing.T) {
		body := render(t, "help@corp.example")
		want := `<a href="mailto:help@corp.example?subject=Account%20Deletion%20Request" class="email-link">help@corp.example</a>`
		if !strings.Contains(body, want) {
			t.Errorf("page missing exact mailto link %s", want)
		}
	})

	t.Run("empty config falls back to the default address", func(t *testing.T) {
		body := render(t, "")
		if !strings.Contains(body, `href="mailto:support@example.com?subject=Account%20Deletion%20Request"`) {
			t.Error("page should fall back to support@example.com")
		}
	})

	t.Run("hostile email is escaped in the href and the link text", func(t *testing.T) {
		body := render(t, `x"><script>alert(1)</script>@evil.example`)
		if strings.Contains(body, "<script>alert(1)") {
			t.Fatal("support email must not inject markup")
		}
		if !strings.Contains(body, `href="mailto:x%22%3e%3cscript%3ealert%281%29%3c/script%3e@evil.example?subject=`) {
			t.Error("support email must be URL-normalized inside the mailto href")
		}
		if !strings.Contains(body, `class="email-link">x&#34;&gt;&lt;script&gt;alert(1)&lt;/script&gt;@evil.example</a>`) {
			t.Error("support email must be HTML-escaped in the link text")
		}
	})
}

// TestCORSPreflight_AllowsPATCH: browsers preflight PATCH (e.g. PATCH
// /api/v1/sessions/{id}/title) in split-origin deployments, so the CORS
// middleware must list it among the allowed methods (p0gh D1).
func TestCORSPreflight_AllowsPATCH(t *testing.T) {
	const origin = "https://app.example.com"
	server := NewServer(&db.DB{}, &storage.S3Storage{}, Config{OAuth: &auth.OAuthConfig{}, AllowedOrigins: []string{origin}}, nil, BuildInfo{})
	t.Cleanup(server.Close)
	h := server.SetupRoutes()

	preflight := func(method, reqOrigin string) string {
		req := httptest.NewRequest(http.MethodOptions, "/api/v1/sessions/abc/title", nil)
		req.Header.Set("Origin", reqOrigin)
		req.Header.Set("Access-Control-Request-Method", method)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr.Header().Get("Access-Control-Allow-Methods")
	}

	for _, m := range []string{http.MethodPatch, http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete} {
		if got := preflight(m, origin); !strings.Contains(got, m) {
			t.Errorf("preflight %s from allowed origin: Access-Control-Allow-Methods = %q, want it to include %s", m, got, m)
		}
	}
	if got := preflight(http.MethodPatch, "https://evil.example.com"); got != "" {
		t.Errorf("preflight PATCH from disallowed origin: Access-Control-Allow-Methods = %q, want empty", got)
	}
	if got := preflight("TRACE", origin); got != "" {
		t.Errorf("preflight TRACE: Access-Control-Allow-Methods = %q, want empty", got)
	}
}
