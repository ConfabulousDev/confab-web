package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// requestWithSessionID builds a request whose chi route context carries the
// given {id} URL param, as the router would set it.
func requestWithSessionID(id string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions/"+id, nil)
	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}

func TestSessionIDParam_ReturnsID(t *testing.T) {
	rec := httptest.NewRecorder()
	id, ok := sessionIDParam(rec, requestWithSessionID("abc-123"))
	if !ok {
		t.Fatalf("sessionIDParam ok = false, want true (status %d)", rec.Code)
	}
	if id != "abc-123" {
		t.Errorf("sessionIDParam id = %q, want %q", id, "abc-123")
	}
	if rec.Body.Len() != 0 {
		t.Errorf("sessionIDParam wrote a response on success: %q", rec.Body.String())
	}
}

// A malformed (non-UUID) id passes through: the store's lookup turns it into
// a 404, which existing integration tests pin.
func TestSessionIDParam_DoesNotValidateUUIDFormat(t *testing.T) {
	rec := httptest.NewRecorder()
	id, ok := sessionIDParam(rec, requestWithSessionID("not-a-uuid"))
	if !ok || id != "not-a-uuid" {
		t.Errorf("sessionIDParam = (%q, %v), want (%q, true)", id, ok, "not-a-uuid")
	}
}

func TestSessionIDParam_RejectsEmptySessionID(t *testing.T) {
	for name, req := range map[string]*http.Request{
		"empty id param":   requestWithSessionID(""),
		"no route context": httptest.NewRequest(http.MethodGet, "/", nil),
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			if _, ok := sessionIDParam(rec, req); ok {
				t.Fatal("sessionIDParam ok = true, want false for an empty id")
			}
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
			if got := decodeErrorBody(t, rec); got != "Invalid session ID" {
				t.Errorf("error = %q, want %q", got, "Invalid session ID")
			}
		})
	}
}

func TestDecodeJSON_DecodesValidBody(t *testing.T) {
	var v struct {
		Name string `json:"name"`
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"x"}`))
	if !decodeJSON(rec, req, &v) {
		t.Fatalf("decodeJSON = false, want true (status %d)", rec.Code)
	}
	if v.Name != "x" {
		t.Errorf("decoded Name = %q, want %q", v.Name, "x")
	}
	if rec.Body.Len() != 0 {
		t.Errorf("decodeJSON wrote a response on success: %q", rec.Body.String())
	}
}

func TestDecodeJSON_RejectsBadBodyWithInvalidRequestBody(t *testing.T) {
	for name, body := range map[string]string{
		"malformed JSON": "{not json",
		"empty body":     "",
		"wrong type":     `{"name": 7}`,
	} {
		t.Run(name, func(t *testing.T) {
			var v struct {
				Name string `json:"name"`
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
			if decodeJSON(rec, req, &v) {
				t.Fatal("decodeJSON = true, want false for a bad body")
			}
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
			if got := decodeErrorBody(t, rec); got != "Invalid request body" {
				t.Errorf("error = %q, want %q", got, "Invalid request body")
			}
		})
	}
}
