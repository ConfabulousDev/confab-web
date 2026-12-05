package api

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/storage"
)

func TestWithMaxBody(t *testing.T) {
	t.Run("allows request under limit", func(t *testing.T) {
		handler := withMaxBody(1024, func(w http.ResponseWriter, r *http.Request) {
			// Read the body to trigger MaxBytesReader
			buf := new(bytes.Buffer)
			_, err := buf.ReadFrom(r.Body)
			if err != nil {
				t.Errorf("unexpected error reading body: %v", err)
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("ok"))
		})

		body := strings.Repeat("x", 512) // 512 bytes, under 1KB limit
		req := httptest.NewRequest("POST", "/test", strings.NewReader(body))
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d", rr.Code)
		}
	})

	t.Run("rejects request over limit", func(t *testing.T) {
		handler := withMaxBody(1024, func(w http.ResponseWriter, r *http.Request) {
			// Read the body to trigger MaxBytesReader
			buf := new(bytes.Buffer)
			_, err := buf.ReadFrom(r.Body)
			if err != nil {
				// MaxBytesReader returns an error when limit exceeded
				http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
				return
			}
			w.WriteHeader(http.StatusOK)
		})

		body := strings.Repeat("x", 2048) // 2KB, over 1KB limit
		req := httptest.NewRequest("POST", "/test", strings.NewReader(body))
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("expected status 413, got %d", rr.Code)
		}
	})

	t.Run("allows request at exact limit", func(t *testing.T) {
		handler := withMaxBody(1024, func(w http.ResponseWriter, r *http.Request) {
			buf := new(bytes.Buffer)
			_, err := buf.ReadFrom(r.Body)
			if err != nil {
				http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
				return
			}
			w.WriteHeader(http.StatusOK)
		})

		body := strings.Repeat("x", 1024) // exactly 1KB
		req := httptest.NewRequest("POST", "/test", strings.NewReader(body))
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d", rr.Code)
		}
	})

	t.Run("rejects request one byte over limit", func(t *testing.T) {
		handler := withMaxBody(1024, func(w http.ResponseWriter, r *http.Request) {
			buf := new(bytes.Buffer)
			_, err := buf.ReadFrom(r.Body)
			if err != nil {
				http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
				return
			}
			w.WriteHeader(http.StatusOK)
		})

		body := strings.Repeat("x", 1025) // 1 byte over limit
		req := httptest.NewRequest("POST", "/test", strings.NewReader(body))
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("expected status 413, got %d", rr.Code)
		}
	})

	t.Run("empty body passes", func(t *testing.T) {
		handler := withMaxBody(1024, func(w http.ResponseWriter, r *http.Request) {
			buf := new(bytes.Buffer)
			_, err := buf.ReadFrom(r.Body)
			if err != nil {
				http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
				return
			}
			w.WriteHeader(http.StatusOK)
		})

		req := httptest.NewRequest("GET", "/test", nil)
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d", rr.Code)
		}
	})
}

func TestMaxBodyConstants(t *testing.T) {
	// Verify constants are set correctly
	tests := []struct {
		name     string
		constant int64
		expected int64
	}{
		{"MaxBodyXS", MaxBodyXS, 2 * 1024},
		{"MaxBodyS", MaxBodyS, 16 * 1024},
		{"MaxBodyM", MaxBodyM, 128 * 1024},
		{"MaxBodyL", MaxBodyL, 2 * 1024 * 1024},
		{"MaxBodyXL", MaxBodyXL, 16 * 1024 * 1024},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.constant != tt.expected {
				t.Errorf("%s = %d, want %d", tt.name, tt.constant, tt.expected)
			}
		})
	}

	// Verify ordering: XS < S < M < L < XL
	if !(MaxBodyXS < MaxBodyS && MaxBodyS < MaxBodyM && MaxBodyM < MaxBodyL && MaxBodyL < MaxBodyXL) {
		t.Error("body size constants should be in ascending order: XS < S < M < L < XL")
	}
}

// bodyReadStatus is a handler that reads the whole body and reports 413 when
// a MaxBytesReader upstream cut it off, 200 otherwise.
func bodyReadStatus(w http.ResponseWriter, r *http.Request) {
	if _, err := io.ReadAll(r.Body); err != nil {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// TestLimitBodyForMethods: the root body-cap middleware caps only the listed
// methods, so a route registered for another method keeps whatever limit its
// own withMaxBody sets (a nested MaxBytesReader can only tighten a limit).
func TestLimitBodyForMethods(t *testing.T) {
	h := limitBodyForMethods(MaxBodyXS, http.MethodGet, http.MethodHead, http.MethodDelete)(http.HandlerFunc(bodyReadStatus))
	cases := []struct {
		method string
		size   int
		want   int
	}{
		{http.MethodGet, MaxBodyXS, http.StatusOK},
		{http.MethodGet, MaxBodyXS + 1, http.StatusRequestEntityTooLarge},
		{http.MethodHead, MaxBodyXS + 1, http.StatusRequestEntityTooLarge},
		{http.MethodDelete, MaxBodyXS + 1, http.StatusRequestEntityTooLarge},
		{http.MethodGet, 0, http.StatusOK},
		{http.MethodPost, MaxBodyXS * 4, http.StatusOK},
		{http.MethodPut, MaxBodyXS * 4, http.StatusOK},
		{http.MethodPatch, MaxBodyXS * 4, http.StatusOK},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, "/x", strings.NewReader(strings.Repeat("x", c.size)))
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != c.want {
			t.Errorf("%s with %d-byte body: status %d, want %d", c.method, c.size, rr.Code, c.want)
		}
	}
}

// TestSetupRoutes_RootBodyCapForGetHeadDelete: GET/HEAD/DELETE routes carry
// no withMaxBody of their own; the router-level middleware caps them at
// MaxBodyXS. POST bodies are not capped at the root (each POST/PUT/PATCH route
// sets its own limit). Probe routes are added to the real router so the full
// middleware stack applies.
func TestSetupRoutes_RootBodyCapForGetHeadDelete(t *testing.T) {
	srv := NewServer(&db.DB{}, &storage.S3Storage{}, Config{OAuth: &auth.OAuthConfig{}}, nil, BuildInfo{})
	t.Cleanup(srv.Close)
	mux, ok := srv.SetupRoutes().(*chi.Mux)
	if !ok {
		t.Fatal("SetupRoutes did not return a *chi.Mux")
	}
	mux.Get("/__probe", bodyReadStatus)
	mux.Delete("/__probe", bodyReadStatus)
	mux.Post("/__probe", bodyReadStatus)

	cases := []struct {
		method string
		size   int
		want   int
	}{
		{http.MethodGet, MaxBodyXS, http.StatusOK},
		{http.MethodGet, MaxBodyXS + 1, http.StatusRequestEntityTooLarge},
		{http.MethodDelete, MaxBodyXS + 1, http.StatusRequestEntityTooLarge},
		{http.MethodPost, MaxBodyXS * 4, http.StatusOK},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, "/__probe", strings.NewReader(strings.Repeat("x", c.size)))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != c.want {
			t.Errorf("%s /__probe with %d-byte body: status %d, want %d", c.method, c.size, rr.Code, c.want)
		}
	}
}
