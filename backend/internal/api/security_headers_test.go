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
	h := securityHeadersMiddleware()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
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
