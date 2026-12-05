package session_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/db"
	dbsession "github.com/ConfabulousDev/confab-web/internal/db/session"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// The owner-only store methods share one sentinel contract (3489): owned → nil,
// another user's session → db.ErrForbidden, missing or malformed id →
// db.ErrSessionNotFound. The API maps these to its per-endpoint statuses.

const (
	ownershipMissingID   = "00000000-0000-4000-8000-000000000000"
	ownershipMalformedID = "not-a-uuid"
)

func TestOwnerOnlyStoreMethods_SentinelContract(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}
	ctx := context.Background()

	owner := testutil.CreateTestUser(t, env, "sentinel-owner@test.com", "Owner")
	other := testutil.CreateTestUser(t, env, "sentinel-other@test.com", "Other")
	const ownerExt = "sentinel-owner-ext"
	sessionID := testutil.CreateTestSession(t, env, owner.ID, ownerExt)

	title := "renamed"
	methods := []struct {
		name string
		// call runs the method against id (a session UUID, or an external_id
		// for UpdateSessionSummary) as userID.
		call func(id string, userID int64) error
		// owned/notYours/missing/malformed are the ids to use; malformed is
		// empty when the method isn't keyed by UUID.
		owned, missing, malformed string
	}{
		{
			name: "VerifySessionOwnership",
			call: func(id string, userID int64) error {
				_, _, err := store.VerifySessionOwnership(ctx, id, userID)
				return err
			},
			owned: sessionID, missing: ownershipMissingID, malformed: ownershipMalformedID,
		},
		{
			name: "UpdateSessionCustomTitle",
			call: func(id string, userID int64) error {
				return store.UpdateSessionCustomTitle(ctx, id, userID, &title)
			},
			owned: sessionID, missing: ownershipMissingID, malformed: ownershipMalformedID,
		},
		{
			name: "UpdateSessionSummary",
			call: func(id string, userID int64) error {
				return store.UpdateSessionSummary(ctx, id, userID, "summary")
			},
			owned: ownerExt, missing: "sentinel-no-such-ext",
		},
	}

	for _, m := range methods {
		t.Run(m.name+"/owned", func(t *testing.T) {
			if err := m.call(m.owned, owner.ID); err != nil {
				t.Errorf("owner call: got %v, want nil", err)
			}
		})
		t.Run(m.name+"/another user's session is forbidden", func(t *testing.T) {
			if err := m.call(m.owned, other.ID); !errors.Is(err, db.ErrForbidden) {
				t.Errorf("got %v, want db.ErrForbidden", err)
			}
		})
		t.Run(m.name+"/missing session is not found", func(t *testing.T) {
			if err := m.call(m.missing, other.ID); !errors.Is(err, db.ErrSessionNotFound) {
				t.Errorf("got %v, want db.ErrSessionNotFound", err)
			}
		})
		if m.malformed != "" {
			t.Run(m.name+"/malformed id is not found", func(t *testing.T) {
				if err := m.call(m.malformed, other.ID); !errors.Is(err, db.ErrSessionNotFound) {
					t.Errorf("got %v, want db.ErrSessionNotFound", err)
				}
			})
		}
	}

	t.Run("VerifySessionOwnership returns external_id and canonical provider", func(t *testing.T) {
		ext, provider, err := store.VerifySessionOwnership(ctx, sessionID, owner.ID)
		if err != nil {
			t.Fatalf("VerifySessionOwnership: %v", err)
		}
		if ext != ownerExt || provider != "claude-code" {
			t.Errorf("got (%q, %q), want (%q, %q)", ext, provider, ownerExt, "claude-code")
		}
	})
}

// TestGetSessionOwnerExternalIDAndProvider_MalformedID: a non-UUID id means
// "not found", like every other sessions-row lookup (3489).
func TestGetSessionOwnerExternalIDAndProvider_MalformedID(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	_, _, _, err := store.GetSessionOwnerExternalIDAndProvider(context.Background(), ownershipMalformedID)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("got %v, want db.ErrSessionNotFound", err)
	}
}
