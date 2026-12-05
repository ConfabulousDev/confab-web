package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func cspFor(t *testing.T, staticDir string) string {
	t.Helper()
	t.Setenv("STATIC_FILES_DIR", staticDir)
	h := securityHeadersMiddleware(false)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	csp := rec.Header().Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("Content-Security-Policy header must be set")
	}
	return csp
}

// cspDirective returns the value of one CSP directive (e.g. "font-src"), or "" if absent.
func cspDirective(csp, name string) string {
	for d := range strings.SplitSeq(csp, ";") {
		d = strings.TrimSpace(d)
		if v, ok := strings.CutPrefix(d, name+" "); ok {
			return v
		}
	}
	return ""
}

// The Lobster wordmark font is self-hosted, so no CSP mode may allow Google Fonts.
func TestCSPAllowsNoThirdPartyFonts(t *testing.T) {
	modes := []struct {
		name, staticDir string
	}{
		{"static SPA", "/srv/static"},
		{"API only", ""},
	}
	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			csp := cspFor(t, m.staticDir)
			for _, origin := range []string{"fonts.googleapis.com", "fonts.gstatic.com"} {
				if strings.Contains(csp, origin) {
					t.Errorf("CSP must not allow %s (Lobster is self-hosted); got %q", origin, csp)
				}
			}
			if got := cspDirective(csp, "font-src"); got != "'self'" {
				t.Errorf("font-src must be exactly 'self'; got %q", got)
			}
			if got := cspDirective(csp, "style-src"); got != "'self' 'unsafe-inline'" {
				t.Errorf("style-src must be exactly 'self' 'unsafe-inline'; got %q", got)
			}
		})
	}
}

// Both modes send one identical CSP and it allows no third-party origin: the
// only non-'self' sources are inline style and data:/https: images. There is
// no inline script anywhere (vnh4): the theme bootstrap is /theme-init.js and
// the demo identity is a <meta> tag. A new third-party embed must update this
// test deliberately.
func TestCSPIsExactlySelfOnlyPerMode(t *testing.T) {
	const want = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'"
	modes := []struct {
		name, staticDir string
	}{
		{"static SPA", "/srv/static"},
		{"API only", ""},
	}
	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			csp := cspFor(t, m.staticDir)
			if csp != want {
				t.Errorf("CSP = %q, want %q", csp, want)
			}
			if got := cspDirective(csp, "frame-src"); got != "" {
				t.Errorf("CSP must not set frame-src (no third-party frames); got %q", got)
			}
		})
	}
}

// script-src must never allow inline or eval'd script in any mode: with
// 'unsafe-inline', any sanitizer bypass in rendered transcript HTML (an
// <img onerror>, say) would execute.
func TestCSPScriptSrcAllowsNoInlineOrEvalInAnyMode(t *testing.T) {
	for _, staticDir := range []string{"/srv/static", ""} {
		scriptSrc := cspDirective(cspFor(t, staticDir), "script-src")
		if scriptSrc != "'self'" {
			t.Errorf("STATIC_FILES_DIR=%q: script-src must be exactly 'self'; got %q", staticDir, scriptSrc)
		}
		for _, bad := range []string{"'unsafe-inline'", "'unsafe-eval'"} {
			if strings.Contains(scriptSrc, bad) {
				t.Errorf("STATIC_FILES_DIR=%q: script-src must not contain %s; got %q", staticDir, bad, scriptSrc)
			}
		}
	}
}

// HSTS follows the startup dev-mode flag, not a per-request env read: present
// unless InsecureDevMode (caxj).
func TestSecurityHeaders_HSTSFollowsDevMode(t *testing.T) {
	t.Setenv("INSECURE_DEV_MODE", "true") // ignored: the parameter decides
	cases := []struct {
		name     string
		devMode  bool
		wantHSTS string
	}{
		{"production sends HSTS", false, "max-age=31536000; includeSubDomains"},
		{"dev mode omits HSTS", true, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := securityHeadersMiddleware(c.devMode)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			if got := rec.Header().Get("Strict-Transport-Security"); got != c.wantHSTS {
				t.Errorf("Strict-Transport-Security = %q, want %q", got, c.wantHSTS)
			}
		})
	}
}

// The www → apex redirect keeps plain http only in dev mode for a non-TLS
// request; production always redirects to https. Non-www hosts pass through.
func TestWWWRedirect_SchemeFollowsDevMode(t *testing.T) {
	t.Setenv("INSECURE_DEV_MODE", "true") // ignored: the parameter decides
	cases := []struct {
		name         string
		devMode      bool
		host         string
		wantLocation string // "" means pass through
	}{
		{"production redirects to https", false, "www.example.com", "https://example.com/p?q=1"},
		{"dev mode keeps http", true, "www.example.com:8080", "http://example.com:8080/p?q=1"},
		{"apex host passes through", false, "example.com", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			called := false
			h := wwwRedirectMiddleware(c.devMode)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
			req := httptest.NewRequest(http.MethodGet, "/p?q=1", nil)
			req.Host = c.host
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if c.wantLocation == "" {
				if !called || rec.Code != http.StatusOK {
					t.Errorf("non-www host must pass through; called=%v status=%d", called, rec.Code)
				}
				return
			}
			if rec.Code != http.StatusMovedPermanently {
				t.Fatalf("status = %d, want 301", rec.Code)
			}
			if loc := rec.Header().Get("Location"); loc != c.wantLocation {
				t.Errorf("Location = %q, want %q", loc, c.wantLocation)
			}
		})
	}
}
