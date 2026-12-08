package db

import (
	"strings"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/models"
)

// TestUserScanTargets_MatchesColumnOrder pins the invariant that
// UserScanTargets returns one pointer per UserColumns entry, in the same
// order, covering every models.User field. database/sql would surface a count
// mismatch at Scan time, but a same-count reorder would silently scan values
// into the wrong fields.
func TestUserScanTargets_MatchesColumnOrder(t *testing.T) {
	var cols []string
	for c := range strings.SplitSeq(UserColumns, ",") {
		cols = append(cols, strings.TrimSpace(c))
	}

	var u models.User
	targets := UserScanTargets(&u)

	want := map[string]any{
		"u.id":         &u.ID,
		"u.email":      &u.Email,
		"u.name":       &u.Name,
		"u.avatar_url": &u.AvatarURL,
		"u.status":     &u.Status,
		"u.read_only":  &u.ReadOnly,
		"u.is_admin":   &u.IsAdmin,
		"u.created_at": &u.CreatedAt,
		"u.updated_at": &u.UpdatedAt,
	}

	if len(targets) != len(cols) {
		t.Fatalf("got %d scan targets for %d columns", len(targets), len(cols))
	}
	if len(cols) != len(want) {
		t.Fatalf("UserColumns has %d columns, test expects %d: %v", len(cols), len(want), cols)
	}
	for i, col := range cols {
		exp, ok := want[col]
		if !ok {
			t.Errorf("column %d %q not covered by this test", i, col)
			continue
		}
		if targets[i] != exp {
			t.Errorf("column %d %q: scan target points at the wrong field", i, col)
		}
	}
}
