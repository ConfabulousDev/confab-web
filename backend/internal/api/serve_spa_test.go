package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/auth"
)

const testIndexHTML = "<!doctype html>\n<html>\n  <head>\n    <title>Confab</title>\n  </head>\n  <body><div id=\"root\"></div></body>\n</html>\n"

// newSPAServer builds a Server through NewServer (so env-driven fields are
// read exactly as in production) and returns its serveSPA handler over a
// temp static dir holding testIndexHTML.
func newSPAServer(t *testing.T, demoEmail string) http.Handler {
	t.Helper()
	return newSPAServerWithIndex(t, demoEmail, testIndexHTML)
}

// newSPAServerWithIndex is newSPAServer over a caller-supplied index.html.
func newSPAServerWithIndex(t *testing.T, demoEmail, indexHTML string) http.Handler {
	t.Helper()
	return newSPAServerWithFiles(t, demoEmail, map[string]string{"index.html": indexHTML})
}

// newSPAServerWithFiles is newSPAServer over a static dir holding the given
// files (name relative to the dir → contents).
func newSPAServerWithFiles(t *testing.T, demoEmail string, files map[string]string) http.Handler {
	t.Helper()
	return newSPAServerWithConfig(t, &auth.OAuthConfig{DemoIdentityEmail: demoEmail}, files)
}

// newOGServer is newSPAServerWithIndex over testOGIndexHTML with the given
// startup frontend URL (OAuthConfig.FrontendURL, already trimmed by loadConfig).
func newOGServer(t *testing.T, demoEmail, frontendURL string) http.Handler {
	t.Helper()
	return newSPAServerWithConfig(t, &auth.OAuthConfig{DemoIdentityEmail: demoEmail, FrontendURL: frontendURL},
		map[string]string{"index.html": testOGIndexHTML})
}

// newSPAServerWithConfig builds the SPA router over a static dir holding files.
func newSPAServerWithConfig(t *testing.T, cfg *auth.OAuthConfig, files map[string]string) http.Handler {
	t.Helper()
	// Keep NewServer offline: SaaS mode blanks the pricing fetch URL, and the
	// update check is disabled.
	t.Setenv("ENABLE_SAAS_FOOTER", "true")
	t.Setenv("DISABLE_UPDATE_CHECK", "true")
	dir := t.TempDir()
	for name, contents := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := NewServer(nil, nil, cfg, nil, BuildInfo{})
	t.Cleanup(s.Close)
	return s.serveSPA(dir)
}

func getBody(t *testing.T, h http.Handler, path string) string {
	t.Helper()
	return get(t, h, path).Body.String()
}

// get serves path through h and fails unless the status is 200.
func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d, want 200", path, rec.Code)
	}
	return rec
}

// inlineScriptTags returns every <script …> open tag in body that has no src
// attribute, i.e. every inline script the CSP (script-src 'self') would block.
func inlineScriptTags(body string) []string {
	var inline []string
	lower := strings.ToLower(body)
	for rest := 0; ; {
		i := strings.Index(lower[rest:], "<script")
		if i < 0 {
			return inline
		}
		start := rest + i
		end := strings.IndexByte(lower[start:], '>')
		if end < 0 {
			return append(inline, body[start:])
		}
		tagEnd := start + end + 1
		if !strings.Contains(lower[start:tagEnd], " src=") {
			inline = append(inline, body[start:tagEnd])
		}
		rest = tagEnd
	}
}

// assertNoInlineScript fails when body carries any inline <script>: the CSP
// sends script-src 'self', so an inline script would be blocked in production.
func assertNoInlineScript(t *testing.T, body string) {
	t.Helper()
	if inline := inlineScriptTags(body); len(inline) > 0 {
		t.Errorf("served HTML must carry no inline <script> (CSP is script-src 'self'); found %q in %q", inline, body)
	}
}

// The guard itself must catch inline scripts, or every test using it is a
// false green.
func TestInlineScriptTagsDetectsInlineScripts(t *testing.T) {
	cases := []struct {
		name, html string
		want       int
	}{
		{"external only", `<head><script src="/theme-init.js"></script><script type="module" crossorigin src="/assets/a.js"></script></head>`, 0},
		{"bare inline", `<head><script>alert(1)</script></head>`, 1},
		{"typed inline", `<script type="module">x()</script>`, 1},
		{"upper-case inline", `<SCRIPT>x()</SCRIPT>`, 1},
		{"one of each", `<script src="/a.js"></script><script>x()</script>`, 1},
		{"unterminated tag", `<script`, 1},
		{"no scripts", `<head><meta name="x" content="y"></head>`, 0},
	}
	for _, c := range cases {
		if got := inlineScriptTags(c.html); len(got) != c.want {
			t.Errorf("%s: inlineScriptTags found %d (%q), want %d", c.name, len(got), got, c.want)
		}
	}
}

// Outside demo mode nothing is injected: index.html (root path and SPA
// fallback alike) is served byte-for-byte, so no third-party script can ride
// along in the head.
func TestServeSPAServesIndexUnmodifiedOutsideDemo(t *testing.T) {
	h := newSPAServer(t, "")
	for _, path := range []string{"/", "/index.html", "/sessions/abc"} {
		if body := getBody(t, h, path); body != testIndexHTML {
			t.Errorf("GET %s: index.html must be served unmodified outside demo mode; got %q", path, body)
		}
	}
}

// wantDemoMeta is the demo identity hook (CF-483) for demo@confabulous.dev.
const wantDemoMeta = `<meta name="confab-demo-identity" content="demo@confabulous.dev">`

// testScriptIndexHTML mirrors the real index.html's script shape: the
// classic theme bootstrap first in <head>, the module entry in <body>.
const testScriptIndexHTML = "<!doctype html>\n<html>\n  <head>\n" +
	"    <script src=\"/theme-init.js\"></script>\n" +
	"    <title>Confab</title>\n" +
	"  </head>\n  <body><div id=\"root\"></div><script type=\"module\" crossorigin src=\"/assets/index-abc.js\"></script></body>\n</html>\n"

// The demo identity (CF-483) is passed as a <meta> tag, not an inline
// script (vnh4): it must land exactly once, before </head>, and the served
// HTML must carry no inline script at all.
func TestServeSPAInjectsDemoIdentityMetaTag(t *testing.T) {
	h := newSPAServerWithIndex(t, "demo@confabulous.dev", testScriptIndexHTML)
	for _, path := range []string{"/", "/index.html", "/sessions/abc"} {
		body := getBody(t, h, path)
		if n := strings.Count(body, wantDemoMeta); n != 1 {
			t.Fatalf("GET %s: demo identity meta must be injected exactly once; found %d in %q", path, n, body)
		}
		if strings.Index(body, wantDemoMeta) > strings.Index(body, "</head>") {
			t.Errorf("GET %s: demo identity meta must be injected before </head>; got %q", path, body)
		}
		if strings.Contains(body, "__DEMO_IDENTITY__") {
			t.Errorf("GET %s: the window.__DEMO_IDENTITY__ inline script is gone; got %q", path, body)
		}
		assertNoInlineScript(t, body)
	}
}

// Outside demo mode the served HTML carries no inline script either.
func TestServeSPAServesNoInlineScriptOutsideDemo(t *testing.T) {
	h := newSPAServerWithIndex(t, "", testScriptIndexHTML)
	for _, path := range []string{"/", "/sessions/abc"} {
		body := getBody(t, h, path)
		if body != testScriptIndexHTML {
			t.Errorf("GET %s: index.html must be served unmodified outside demo mode; got %q", path, body)
		}
		if strings.Contains(body, "confab-demo-identity") {
			t.Errorf("GET %s: no demo identity meta outside demo mode; got %q", path, body)
		}
		assertNoInlineScript(t, body)
	}
}

// /theme-init.js is a classic blocking script, so it can't be fingerprinted
// into /assets/; it is served with no-cache so browsers revalidate it and a
// change ships on the next load.
func TestServeSPAThemeInitScriptIsNoCache(t *testing.T) {
	h := newSPAServerWithFiles(t, "", map[string]string{
		"index.html":    testScriptIndexHTML,
		"theme-init.js": "(function(){})();\n",
	})
	rec := get(t, h, "/theme-init.js")
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("/theme-init.js Cache-Control = %q, want %q", got, "no-cache")
	}
	if got := rec.Body.String(); got != "(function(){})();\n" {
		t.Errorf("/theme-init.js body = %q, want the file contents", got)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("/theme-init.js Content-Type = %q, want a JavaScript type (nosniff blocks anything else)", ct)
	}
}

const testOGIndexHTML = "<!doctype html>\n<html>\n  <head>\n" +
	"    <meta property=\"og:image\" content=\"/og-image.png\" />\n" +
	"    <meta name=\"twitter:image\" content=\"/og-image.png\" />\n" +
	"  </head>\n  <body><div id=\"root\"></div></body>\n</html>\n"

// wantAbsoluteOGImage is the rewritten og:image / twitter:image attribute for
// FRONTEND_URL https://x.example.
const wantAbsoluteOGImage = `content="https://x.example/og-image.png"`

// Link-preview crawlers need an absolute og:image / twitter:image URL, so
// serveSPA rewrites the relative /og-image.png to FRONTEND_URL + /og-image.png
// at startup. A trailing slash is stripped earlier, by loadConfig.
func TestServeSPAInjectsAbsoluteOGImageURL(t *testing.T) {
	h := newOGServer(t, "", "https://x.example")
	for _, path := range []string{"/", "/sessions/abc"} {
		body := getBody(t, h, path)
		if n := strings.Count(body, wantAbsoluteOGImage); n != 2 {
			t.Errorf("GET %s: og:image and twitter:image must both use the absolute URL; found %d in %q", path, n, body)
		}
		if strings.Contains(body, `content="/og-image.png"`) {
			t.Errorf("GET %s: no relative og-image URL may remain; got %q", path, body)
		}
		if strings.Contains(body, "x.example//og-image.png") {
			t.Errorf("GET %s: trailing slash on FRONTEND_URL must not double up; got %q", path, body)
		}
	}
}

func TestServeSPAOGImageURLWithoutTrailingSlash(t *testing.T) {
	body := getBody(t, newOGServer(t, "", "https://x.example"), "/")
	if n := strings.Count(body, wantAbsoluteOGImage); n != 2 {
		t.Errorf("og image URLs must be absolute; found %d in %q", n, body)
	}
}

// Without FRONTEND_URL there is no origin to build from, so the relative
// path is left alone rather than rewritten to a bare "/og-image.png" host.
func TestServeSPALeavesOGImageRelativeWithoutFrontendURL(t *testing.T) {
	t.Setenv("FRONTEND_URL", "https://env.example") // ignored: config is the only source
	if body := getBody(t, newOGServer(t, "", ""), "/"); body != testOGIndexHTML {
		t.Errorf("index.html must be unchanged without FRONTEND_URL; got %q", body)
	}
}

// The OG rewrite composes with the demo identity meta: both apply, and the
// meta is still injected exactly once before </head>.
func TestServeSPAOGImageInjectionKeepsDemoIdentityMeta(t *testing.T) {
	body := getBody(t, newOGServer(t, "demo@confabulous.dev", "https://x.example"), "/")
	if n := strings.Count(body, wantDemoMeta); n != 1 {
		t.Fatalf("demo identity meta must be injected exactly once; found %d in %q", n, body)
	}
	if strings.Index(body, wantDemoMeta) > strings.Index(body, "</head>") {
		t.Errorf("demo identity meta must be injected before </head>; got %q", body)
	}
	if n := strings.Count(body, wantAbsoluteOGImage); n != 2 {
		t.Errorf("og image URLs must be absolute in demo mode too; found %d in %q", n, body)
	}
	assertNoInlineScript(t, body)
}

// FRONTEND_URL is operator config, but it lands inside an HTML attribute, so
// it is attribute-escaped: a stray quote cannot break out of content="...".
func TestServeSPAEscapesFrontendURLInOGImage(t *testing.T) {
	body := getBody(t, newOGServer(t, "", `https://x.example/"><script>`), "/")
	if strings.Contains(body, `"><script>`) {
		t.Fatalf("FRONTEND_URL must be HTML-escaped in the og image URL; got %q", body)
	}
	if n := strings.Count(body, `content="https://x.example/&#34;&gt;&lt;script&gt;/og-image.png"`); n != 2 {
		t.Errorf("escaped og image URL must appear twice; found %d in %q", n, body)
	}
}
