package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGenerateDevicePageHTML(t *testing.T) {
	t.Run("prefilled code", func(t *testing.T) {
		html := generateDevicePageHTML("ABCD-1234")
		if !strings.Contains(html, "Authorize Device") {
			t.Error("missing page title text")
		}
		if !strings.Contains(html, `value="ABCD-1234"`) {
			t.Error("prefilled code not embedded in input value attribute")
		}
		if !strings.Contains(html, `action="/auth/device/verify"`) {
			t.Error("form must POST to /auth/device/verify")
		}
	})

	t.Run("empty code", func(t *testing.T) {
		html := generateDevicePageHTML("")
		if !strings.Contains(html, `value=""`) {
			t.Error("empty code should produce empty value attribute")
		}
	})
}

func TestGenerateDeviceResultHTML(t *testing.T) {
	t.Run("success path", func(t *testing.T) {
		html := generateDeviceResultHTML(true, "all good", "https://app.example.com")
		if !strings.Contains(html, "Success!") {
			t.Error("missing success title")
		}
		if !strings.Contains(html, "all good") {
			t.Error("missing message")
		}
		if !strings.Contains(html, "https://app.example.com") {
			t.Error("home link should be rendered when the frontend URL is set")
		}
	})

	t.Run("success path without a frontend URL", func(t *testing.T) {
		html := generateDeviceResultHTML(true, "ok", "")
		if strings.Contains(html, `class="home-link"`) {
			t.Error("home link should be omitted when the frontend URL is empty")
		}
	})

	t.Run("home link ignores FRONTEND_URL in the environment", func(t *testing.T) {
		t.Setenv("FRONTEND_URL", "https://env.example.com")
		html := generateDeviceResultHTML(true, "ok", "https://cfg.example.com")
		if strings.Contains(html, "env.example.com") || !strings.Contains(html, "https://cfg.example.com") {
			t.Error("home link must come from the frontend URL argument, not the environment")
		}
	})

	t.Run("failure path", func(t *testing.T) {
		html := generateDeviceResultHTML(false, "something broke", "https://app.example.com")
		if !strings.Contains(html, "Error") {
			t.Error("missing error title")
		}
		if !strings.Contains(html, "something broke") {
			t.Error("missing error message")
		}
		if !strings.Contains(html, "✗") {
			t.Error("missing failure icon")
		}
	})
}

// TestDeviceHTML_EscapesInterpolatedValues: the device pages render through
// html/template, so every interpolated value is escaped for its context — the
// prefilled code (from the query string), the result message and the
// operator-configured frontend URL (p0gh hardening).
func TestDeviceHTML_EscapesInterpolatedValues(t *testing.T) {
	t.Run("prefilled code is attribute-escaped by the page itself", func(t *testing.T) {
		html := generateDevicePageHTML(`"><script>alert(1)</script>`)
		if strings.Contains(html, "<script>alert(1)") {
			t.Fatal("prefilled code must not inject markup")
		}
		if !strings.Contains(html, `value="&#34;&gt;&lt;script&gt;alert(1)&lt;/script&gt;"`) {
			t.Error("prefilled code must be HTML-escaped inside the value attribute")
		}
	})

	t.Run("hostile frontend URL cannot break out of the home link href", func(t *testing.T) {
		html := generateDeviceResultHTML(true, "ok", `https://app.example.com/"><script>alert(1)</script>`)
		if strings.Contains(html, "<script>alert(1)") {
			t.Fatal("frontend URL must not inject markup")
		}
		if !strings.Contains(html, `href="https://app.example.com/%22%3e%3cscript%3ealert%281%29%3c/script%3e"`) {
			t.Error("frontend URL must be URL-normalized inside the href")
		}
	})

	t.Run("non-http frontend URL is neutralized", func(t *testing.T) {
		html := generateDeviceResultHTML(true, "ok", "javascript:alert(1)")
		if strings.Contains(html, "javascript:alert") {
			t.Fatal("javascript: URL must not reach the href")
		}
		if !strings.Contains(html, `href="#ZgotmplZ"`) {
			t.Error("html/template should replace an unsafe URL scheme with #ZgotmplZ")
		}
	})

	t.Run("message is HTML-escaped", func(t *testing.T) {
		html := generateDeviceResultHTML(false, "<b>bad</b> & worse", "")
		if !strings.Contains(html, "<p>&lt;b&gt;bad&lt;/b&gt; &amp; worse</p>") {
			t.Error("message must be HTML-escaped")
		}
	})
}

// TestWriteDeviceResult: HandleDeviceVerify's result pages all go through one
// writer that sets the HTML content type, the status and the rendered page.
func TestWriteDeviceResult(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		success bool
		msg     string
		url     string
		want    []string
		notWant []string
	}{
		{
			name: "success links home", status: http.StatusOK, success: true,
			msg: "Device authorized!", url: "https://app.example.com",
			want: []string{"Success!", "✓", "Device authorized!", `<a href="https://app.example.com" class="home-link">`},
		},
		{
			name: "failure has no home link", status: http.StatusForbidden, success: false,
			msg: "Your email domain is not permitted.", url: "https://app.example.com",
			want:    []string{"Error", "✗", "Your email domain is not permitted."},
			notWant: []string{`class="home-link"`},
		},
		{
			name: "lockout keeps its status", status: http.StatusTooManyRequests, success: false,
			msg: "Too many attempts.", url: "",
			want: []string{"Too many attempts."},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			writeDeviceResult(rr, tc.status, tc.success, tc.msg, tc.url)
			if rr.Code != tc.status {
				t.Errorf("status = %d, want %d", rr.Code, tc.status)
			}
			if ct := rr.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
				t.Errorf("Content-Type = %q, want text/html; charset=utf-8", ct)
			}
			body := rr.Body.String()
			for _, s := range tc.want {
				if !strings.Contains(body, s) {
					t.Errorf("body missing %q", s)
				}
			}
			for _, s := range tc.notWant {
				if strings.Contains(body, s) {
					t.Errorf("body must not contain %q", s)
				}
			}
		})
	}
}
