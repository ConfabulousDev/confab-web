package auth

import (
	"strings"
	"testing"
)

// CF-483 / vnh4: the demo identity reaches the frontend as a
// <meta name="confab-demo-identity" content="…"> tag (no inline script, so
// the CSP can send script-src 'self'). The renderer must attribute-escape
// the email so a misconfigured DEMO_IDENTITY_EMAIL cannot break out of the
// content="…" attribute. validation.IsValidEmail rejects payload-bearing
// emails at startup; this is the defense-in-depth escaping layer.

const (
	demoMetaPrefix = `<meta name="confab-demo-identity" content="`
	demoMetaSuffix = `">`
)

// demoMetaContent returns the raw (still-escaped) content attribute value,
// failing when out is not in the expected framing.
func demoMetaContent(t *testing.T, out string) string {
	t.Helper()
	if !strings.HasPrefix(out, demoMetaPrefix) || !strings.HasSuffix(out, demoMetaSuffix) {
		t.Fatalf("output not in expected <meta> framing; got %q", out)
	}
	return strings.TrimSuffix(strings.TrimPrefix(out, demoMetaPrefix), demoMetaSuffix)
}

func TestRenderDemoIdentityMetaTag_EmptyEmail(t *testing.T) {
	if got := RenderDemoIdentityMetaTag(""); got != "" {
		t.Errorf("RenderDemoIdentityMetaTag(\"\") = %q, want \"\"", got)
	}
}

func TestRenderDemoIdentityMetaTag_HappyPath(t *testing.T) {
	const want = `<meta name="confab-demo-identity" content="demo@confabulous.dev">`
	if got := RenderDemoIdentityMetaTag("demo@confabulous.dev"); got != want {
		t.Errorf("RenderDemoIdentityMetaTag = %q, want %q", got, want)
	}
}

// The output is never a script: no inline script may reach index.html.
func TestRenderDemoIdentityMetaTag_IsNotAScript(t *testing.T) {
	out := RenderDemoIdentityMetaTag("demo@confabulous.dev")
	if strings.Contains(strings.ToLower(out), "<script") || strings.Contains(out, "__DEMO_IDENTITY__") {
		t.Errorf("demo identity must not be rendered as a script; got %q", out)
	}
}

// Every attribute-breaking character is entity-escaped inside content="…".
func TestRenderDemoIdentityMetaTag_EscapesAttributeBreakers(t *testing.T) {
	cases := []struct{ in, want string }{
		{`a"b@x`, `a&#34;b@x`},
		{`a'b@x`, `a&#39;b@x`},
		{`a<b@x`, `a&lt;b@x`},
		{`a>b@x`, `a&gt;b@x`},
		{`a&b@x`, `a&amp;b@x`},
	}
	for _, c := range cases {
		if got := demoMetaContent(t, RenderDemoIdentityMetaTag(c.in)); got != c.want {
			t.Errorf("content for %q = %q, want %q", c.in, got, c.want)
		}
	}
}

// XSS attempt: close the attribute and the tag, then open a script.
func TestRenderDemoIdentityMetaTag_EscapesBreakoutPayload(t *testing.T) {
	out := RenderDemoIdentityMetaTag(`"><script>alert(1)</script>@x`)
	content := demoMetaContent(t, out)
	for _, raw := range []string{`"`, `<`, `>`} {
		if strings.Contains(content, raw) {
			t.Errorf("raw %s survived escaping in content=%q", raw, content)
		}
	}
	if strings.Contains(strings.ToLower(out), "<script") {
		t.Errorf("payload produced a <script> tag; output: %q", out)
	}
}
