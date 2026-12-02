package testutil

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/auth"
)

// capturedRequest is what the echo server saw for one request.
type capturedRequest struct {
	method string
	path   string
	header http.Header
	body   string
	cookie *http.Cookie
}

// newEchoClient starts an httptest server that records each request and
// returns a TestClient pointed at it. No Docker: TestServer only needs a URL.
func newEchoClient(t *testing.T) (*TestClient, *capturedRequest) {
	t.Helper()
	got := &capturedRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got.method = r.Method
		got.path = r.URL.Path
		got.header = r.Header.Clone()
		got.body = string(body)
		got.cookie, _ = r.Cookie(auth.SessionCookieName)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	return NewTestClient(t, &TestServer{URL: srv.URL}), got
}

func doRequest(t *testing.T, fn func() (*http.Response, error)) {
	t.Helper()
	resp, err := fn()
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	resp.Body.Close()
}

func TestTestClient_BodyEncodingAndContentType(t *testing.T) {
	cases := []struct {
		name     string
		body     any
		wantBody string
		wantCT   string
	}{
		{"nil body sends no Content-Type", nil, "", ""},
		{"struct is JSON-encoded", struct {
			A string `json:"a"`
		}{"x"}, `{"a":"x"}`, "application/json"},
		{"[]byte is sent verbatim", []byte("raw-bytes"), "raw-bytes", "application/json"},
		{"string is sent verbatim", "raw-string", "raw-string", "application/json"},
		{"io.Reader is streamed verbatim", strings.NewReader("from-reader"), "from-reader", "application/json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, got := newEchoClient(t)
			doRequest(t, func() (*http.Response, error) { return c.Request(http.MethodPut, "/p", tc.body) })
			if got.body != tc.wantBody {
				t.Errorf("body = %q, want %q", got.body, tc.wantBody)
			}
			if ct := got.header.Get("Content-Type"); ct != tc.wantCT {
				t.Errorf("Content-Type = %q, want %q", ct, tc.wantCT)
			}
		})
	}
}

func TestTestClient_UnmarshalableBodyReturnsError(t *testing.T) {
	c, _ := newEchoClient(t)
	if _, err := c.Post("/p", map[string]any{"ch": make(chan int)}); err == nil {
		t.Fatal("expected a marshal error for an unencodable body")
	}
}

func TestTestClient_CSRFHeadersAlwaysSet(t *testing.T) {
	c, got := newEchoClient(t)
	doRequest(t, func() (*http.Response, error) { return c.Get("/p") })
	if o := got.header.Get("Origin"); o != "http://localhost:3000" {
		t.Errorf("Origin = %q, want http://localhost:3000", o)
	}
	if s := got.header.Get("Sec-Fetch-Site"); s != "same-origin" {
		t.Errorf("Sec-Fetch-Site = %q, want same-origin", s)
	}
	if a := got.header.Get("Authorization"); a != "" {
		t.Errorf("unauthenticated client sent Authorization %q", a)
	}
	if got.cookie != nil {
		t.Errorf("unauthenticated client sent session cookie %v", got.cookie)
	}
}

func TestTestClient_VerbHelpers(t *testing.T) {
	c, got := newEchoClient(t)
	cases := []struct {
		method string
		call   func() (*http.Response, error)
	}{
		{http.MethodGet, func() (*http.Response, error) { return c.Get("/v") }},
		{http.MethodPost, func() (*http.Response, error) { return c.Post("/v", nil) }},
		{http.MethodPatch, func() (*http.Response, error) { return c.Patch("/v", nil) }},
		{http.MethodDelete, func() (*http.Response, error) { return c.Delete("/v") }},
	}
	for _, tc := range cases {
		doRequest(t, tc.call)
		if got.method != tc.method || got.path != "/v" {
			t.Errorf("sent %s %s, want %s /v", got.method, got.path, tc.method)
		}
	}
}

func TestTestClient_PostFormOverridesContentType(t *testing.T) {
	c, got := newEchoClient(t)
	doRequest(t, func() (*http.Response, error) { return c.PostForm("/form", "code=ABCD-1234") })
	if got.method != http.MethodPost {
		t.Errorf("method = %s, want POST", got.method)
	}
	if ct := got.header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
		t.Errorf("Content-Type = %q, want form-urlencoded", ct)
	}
	if got.body != "code=ABCD-1234" {
		t.Errorf("body = %q, want the raw form string", got.body)
	}
}

func TestTestClient_WithAPIKeyAndWithSession(t *testing.T) {
	base, got := newEchoClient(t)

	keyed := base.WithAPIKey("cfb_secret")
	doRequest(t, func() (*http.Response, error) { return keyed.Get("/p") })
	if a := got.header.Get("Authorization"); a != "Bearer cfb_secret" {
		t.Errorf("Authorization = %q, want Bearer cfb_secret", a)
	}

	sess := base.WithSession("sess-token")
	doRequest(t, func() (*http.Response, error) { return sess.Get("/p") })
	if got.cookie == nil || got.cookie.Value != "sess-token" {
		t.Errorf("session cookie = %v, want %s=sess-token", got.cookie, auth.SessionCookieName)
	}
	if a := got.header.Get("Authorization"); a != "" {
		t.Errorf("session client sent Authorization %q; WithSession must not carry the API key", a)
	}

	// The With* builders return new clients; the base stays unauthenticated.
	doRequest(t, func() (*http.Response, error) { return base.Get("/p") })
	if got.header.Get("Authorization") != "" || got.cookie != nil {
		t.Errorf("base client was mutated by WithAPIKey/WithSession")
	}
}

func TestSetEnvForTest_RestoresPreviousValue(t *testing.T) {
	const key = "CONFAB_TESTUTIL_SETENV_PROBE"
	t.Setenv(key, "before")

	t.Run("inner", func(t *testing.T) {
		SetEnvForTest(t, key, "during")
		if v := os.Getenv(key); v != "during" {
			t.Fatalf("inside test: %s = %q, want during", key, v)
		}
	})

	if v := os.Getenv(key); v != "before" {
		t.Errorf("after cleanup: %s = %q, want before", key, v)
	}
}
