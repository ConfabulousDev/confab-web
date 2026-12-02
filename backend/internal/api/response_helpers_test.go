package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/db"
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
	t.Setenv("TRUSTED_PROXY_HEADERS", "")
	if got := parseTrustedProxyHeaders(); got != nil {
		t.Errorf("unset: got %#v, want nil (trust all headers)", got)
	}

	t.Setenv("TRUSTED_PROXY_HEADERS", " Fly-Client-IP , ,CF-Connecting-IP")
	want := []string{"Fly-Client-IP", "CF-Connecting-IP"}
	if got := parseTrustedProxyHeaders(); !slices.Equal(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}
