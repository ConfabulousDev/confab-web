package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/validation"
)

// TestHandleDeviceCode_RejectsOverlongKeyName pins that key-name validation runs
// before any code is generated or stored (nil DB: reaching the store would
// panic). The happy paths are covered by internal/api/auth.
func TestHandleDeviceCode_RejectsOverlongKeyName(t *testing.T) {
	name := strings.Repeat("k", validation.MaxAPIKeyNameLength+1)
	req := httptest.NewRequest(http.MethodPost, "/auth/device/code",
		strings.NewReader(`{"key_name":"`+name+`"}`))
	rec := httptest.NewRecorder()

	HandleDeviceCode(nil, "http://backend.test")(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "key name") {
		t.Errorf("body = %q, want the key-name validation error", rec.Body.String())
	}
}
