package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/storage"
)

// decodeErrorBody returns the {"error": ...} message of a recorded response.
func decodeErrorBody(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	return body.Error
}

func TestRespondOwnershipError(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		wantHandled bool
		wantStatus  int
		wantMsg     string
	}{
		{"not found", db.ErrSessionNotFound, true, http.StatusNotFound, "Session not found"},
		{"wrapped not found", fmt.Errorf("lookup: %w", db.ErrSessionNotFound), true, http.StatusNotFound, "Session not found"},
		{"forbidden", db.ErrForbidden, true, http.StatusForbidden, "Access denied"},
		{"other error left to caller", errors.New("db down"), false, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			if got := respondOwnershipError(rec, tt.err); got != tt.wantHandled {
				t.Fatalf("respondOwnershipError = %v, want %v", got, tt.wantHandled)
			}
			if !tt.wantHandled {
				if rec.Body.Len() != 0 {
					t.Errorf("unhandled error wrote a body: %q", rec.Body.String())
				}
				return
			}
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if msg := decodeErrorBody(t, rec); msg != tt.wantMsg {
				t.Errorf("error = %q, want %q", msg, tt.wantMsg)
			}
		})
	}
}

// fakeOwnershipVerifier returns a fixed VerifySessionOwnership result.
type fakeOwnershipVerifier struct {
	externalID, provider string
	err                  error
}

func (f fakeOwnershipVerifier) VerifySessionOwnership(context.Context, string, int64) (string, string, error) {
	return f.externalID, f.provider, f.err
}

func TestRequireOwnedSession(t *testing.T) {
	t.Run("owned session passes through external_id and provider", func(t *testing.T) {
		for _, notOwned := range []int{http.StatusForbidden, http.StatusNotFound} {
			rec := httptest.NewRecorder()
			ext, provider, ok := requireOwnedSession(t.Context(), rec,
				fakeOwnershipVerifier{externalID: "ext-1", provider: "codex"}, "s1", 7, notOwned)
			if !ok || ext != "ext-1" || provider != "codex" {
				t.Errorf("notOwned=%d: got (%q, %q, %v), want (ext-1, codex, true)", notOwned, ext, provider, ok)
			}
			if rec.Body.Len() != 0 {
				t.Errorf("notOwned=%d: owned session wrote a body: %q", notOwned, rec.Body.String())
			}
		}
	})

	tests := []struct {
		name       string
		err        error
		notOwned   int
		wantStatus int
		wantMsg    string
		wantLog    bool
	}{
		{"missing, 403 endpoint", db.ErrSessionNotFound, http.StatusForbidden, http.StatusNotFound, "Session not found", false},
		{"missing, 404 endpoint", db.ErrSessionNotFound, http.StatusNotFound, http.StatusNotFound, "Session not found", false},
		{"not yours, 403 endpoint", db.ErrForbidden, http.StatusForbidden, http.StatusForbidden, "Access denied", false},
		{"not yours, 404 endpoint hides existence", db.ErrForbidden, http.StatusNotFound, http.StatusNotFound, "Session not found", false},
		{"wrapped not yours, 403 endpoint", fmt.Errorf("verify: %w", db.ErrForbidden), http.StatusForbidden, http.StatusForbidden, "Access denied", false},
		{"unexpected error, 403 endpoint", errors.New("db down"), http.StatusForbidden, http.StatusInternalServerError, "Failed to verify session", true},
		{"unexpected error, 404 endpoint", errors.New("db down"), http.StatusNotFound, http.StatusInternalServerError, "Failed to verify session", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			ctx := logger.WithLogger(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)))
			rec := httptest.NewRecorder()

			ext, provider, ok := requireOwnedSession(ctx, rec,
				fakeOwnershipVerifier{externalID: "ext-1", provider: "codex", err: tt.err}, "s1", 7, tt.notOwned)
			if ok || ext != "" || provider != "" {
				t.Fatalf("got (%q, %q, %v), want (\"\", \"\", false)", ext, provider, ok)
			}
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if msg := decodeErrorBody(t, rec); msg != tt.wantMsg {
				t.Errorf("error = %q, want %q", msg, tt.wantMsg)
			}
			logged := strings.Contains(logs.String(), "Failed to verify session ownership") &&
				strings.Contains(logs.String(), "session_id=s1")
			if logged != tt.wantLog {
				t.Errorf("logged = %v, want %v; logs: %q", logged, tt.wantLog, logs.String())
			}
		})
	}
}

func TestRespondCanonicalAccessError(t *testing.T) {
	t.Run("nil error writes nothing", func(t *testing.T) {
		rec := httptest.NewRecorder()
		if respondCanonicalAccessError(t.Context(), rec, nil, "s1") {
			t.Fatal("respondCanonicalAccessError(nil) = true, want false")
		}
		if rec.Body.Len() != 0 {
			t.Errorf("wrote a body for nil error: %q", rec.Body.String())
		}
	})

	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{"session not found", db.ErrSessionNotFound, http.StatusNotFound, "Session not found"},
		{"owner inactive", fmt.Errorf("access: %w", db.ErrOwnerInactive), http.StatusForbidden, "This session is no longer available"},
		{"other error", errors.New("db down"), http.StatusInternalServerError, "Failed to get session"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			if !respondCanonicalAccessError(t.Context(), rec, tt.err, "s1") {
				t.Fatal("respondCanonicalAccessError = false, want true")
			}
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if msg := decodeErrorBody(t, rec); msg != tt.wantMsg {
				t.Errorf("error = %q, want %q", msg, tt.wantMsg)
			}
		})
	}
}

func TestRespondStorageError(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{"object not found", fmt.Errorf("get: %w", storage.ErrObjectNotFound), http.StatusNotFound, "File not found in storage"},
		{"access denied", storage.ErrAccessDenied, http.StatusForbidden, "Storage access denied"},
		{"network error", storage.ErrNetworkError, http.StatusServiceUnavailable, "Storage temporarily unavailable"},
		{"other error uses default message", errors.New("boom"), http.StatusInternalServerError, "Failed to upload chunk"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			respondStorageError(rec, tt.err, "Failed to upload chunk")
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if msg := decodeErrorBody(t, rec); msg != tt.wantMsg {
				t.Errorf("error = %q, want %q", msg, tt.wantMsg)
			}
		})
	}
}

func TestParseTrustedProxyHeaders(t *testing.T) {
	if got := ParseTrustedProxyHeaders(""); got != nil {
		t.Errorf("unset: got %#v, want nil (trust all headers)", got)
	}

	want := []string{"Fly-Client-IP", "CF-Connecting-IP"}
	if got := ParseTrustedProxyHeaders(" Fly-Client-IP , ,CF-Connecting-IP"); !slices.Equal(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}
