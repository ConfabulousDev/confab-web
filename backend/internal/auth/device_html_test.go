package auth

import (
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
