package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/auth"
)

// TestCsrfWhenSession tests the conditional CSRF middleware that applies CSRF
// protection only when the request uses session cookie auth (no Bearer token).
func TestCsrfWhenSession(t *testing.T) {
	// Mock CSRF middleware that sets a header to prove it ran
	mockCSRF := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-CSRF-Applied", "true")
			next.ServeHTTP(w, r)
		})
	}

	innerHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := csrfWhenSession(mockCSRF)(innerHandler)

	t.Run("applies CSRF when no Authorization header", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/v1/sessions/123/github-links", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Header().Get("X-CSRF-Applied") != "true" {
			t.Error("expected CSRF middleware to be applied for request without Bearer token")
		}
	})

	t.Run("skips CSRF when Bearer token present", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/v1/sessions/123/github-links", nil)
		req.Header.Set("Authorization", "Bearer cfb_test_key_12345")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Header().Get("X-CSRF-Applied") == "true" {
			t.Error("expected CSRF middleware to be skipped for API key request")
		}
	})

	// The exemption is exactly auth.BearerToken's predicate, the same one the
	// auth middlewares use to pick API-key-only auth.
	for _, tc := range []struct {
		name          string
		authorization string
		wantCSRF      bool
	}{
		{"non-Bearer Authorization", "Basic dXNlcjpwYXNz", true},
		{"lowercase bearer is not Bearer", "bearer cfb_test_key_12345", true},
		{"Bearer with no space is not Bearer", "Bearer", true},
		{"Bearer with empty token is Bearer", "Bearer ", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/v1/test", nil)
			req.Header.Set("Authorization", tc.authorization)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if got := rec.Header().Get("X-CSRF-Applied") == "true"; got != tc.wantCSRF {
				t.Errorf("CSRF applied = %v, want %v", got, tc.wantCSRF)
			}
			if _, bearer := auth.BearerToken(req); bearer == tc.wantCSRF {
				t.Errorf("auth.BearerToken = %v, but CSRF applied = %v; the two must agree", bearer, tc.wantCSRF)
			}
		})
	}
}
