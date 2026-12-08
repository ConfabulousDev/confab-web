package admin

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/models"
)

// auditRequest builds a request whose context carries a JSON capture logger,
// the session user ID (when userID > 0) and the Middleware-loaded admin user
// (when adminUser is non-nil).
func auditRequest(t *testing.T, userID int64, adminUser *models.User) (*http.Request, *bytes.Buffer) {
	t.Helper()
	buf := &bytes.Buffer{}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users", nil)
	ctx := logger.WithLogger(r.Context(), slog.New(slog.NewJSONHandler(buf, nil)))
	if userID > 0 {
		ctx = auth.SetUserIDForTest(ctx, userID)
	}
	if adminUser != nil {
		ctx = withAdminUser(ctx, adminUser)
	}
	return r.WithContext(ctx), buf
}

func auditLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("log line is not JSON: %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

// auditLog takes the admin identity from the user Middleware stored in the
// request context; it no longer re-reads the user from the database.
func TestAuditLogReadsAdminEmailFromContext(t *testing.T) {
	r, buf := auditRequest(t, 7, &models.User{ID: 7, Email: "boss@example.com"})

	auditLog(r, ActionUserDeactivate, map[string]any{"target_user_id": int64(9)})

	lines := auditLines(t, buf)
	if len(lines) != 1 {
		t.Fatalf("want exactly 1 log line, got %d: %v", len(lines), lines)
	}
	got := lines[0]
	want := map[string]any{
		"level": "INFO", "msg": "ADMIN_AUDIT", "audit": true,
		"action": "user.deactivate", "admin_user_id": float64(7),
		"admin_email": "boss@example.com", "target_user_id": float64(9),
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v (line=%v)", k, got[k], v, got)
		}
	}
}

// A handler mounted without Middleware still audits, with admin_email
// "unknown", and says why in a WARN line.
func TestAuditLogFallsBackToUnknownWithoutContextAdmin(t *testing.T) {
	r, buf := auditRequest(t, 7, nil)

	auditLog(r, ActionUserDelete, nil)

	lines := auditLines(t, buf)
	if len(lines) != 2 {
		t.Fatalf("want a WARN and the audit line, got %d: %v", len(lines), lines)
	}
	if lines[0]["level"] != "WARN" || lines[0]["admin_user_id"] != float64(7) {
		t.Errorf("first line = %v, want a WARN naming admin_user_id 7", lines[0])
	}
	if lines[1]["msg"] != "ADMIN_AUDIT" || lines[1]["admin_email"] != "unknown" || lines[1]["action"] != "user.delete" {
		t.Errorf("audit line = %v, want ADMIN_AUDIT user.delete with admin_email unknown", lines[1])
	}
}

func TestAuditLogWithoutAuthenticatedUserWarnsOnly(t *testing.T) {
	r, buf := auditRequest(t, 0, nil)

	auditLog(r, ActionSettingReset, map[string]any{"key": "k"})

	lines := auditLines(t, buf)
	if len(lines) != 1 || lines[0]["level"] != "WARN" || lines[0]["action"] != "setting.reset" {
		t.Fatalf("want one WARN naming the action, got %v", lines)
	}
}

func TestAdminUserFromContext(t *testing.T) {
	if u, ok := adminUserFrom(httptest.NewRequest(http.MethodGet, "/", nil).Context()); ok || u != nil {
		t.Errorf("empty context: got (%v, %v), want (nil, false)", u, ok)
	}
	want := &models.User{ID: 3, Email: "a@b.c"}
	if u, ok := adminUserFrom(withAdminUser(t.Context(), want)); !ok || u != want {
		t.Errorf("stored user: got (%v, %v), want (%v, true)", u, ok, want)
	}
	if u, ok := adminUserFrom(withAdminUser(t.Context(), nil)); ok || u != nil {
		t.Errorf("stored nil user: got (%v, %v), want (nil, false)", u, ok)
	}
}
