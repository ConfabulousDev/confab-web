package session

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// setupCursorEnv creates a user + cursor session + the cursor store. The
// session provider is "cursor" because in production all writers to
// cursor_session_meta go through a cursor session.
func setupCursorEnv(t *testing.T) (*Store, string, context.Context) {
	t.Helper()
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "cursor-meta@test.com", "Cursor User")
	sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cursor", "cursor")
	return &Store{DB: env.DB}, sessionID, context.Background()
}

// readCursorMeta reads the stored cursor_session_meta row back directly (production
// reads it from analytics via its own query). found is false when no row exists.
func readCursorMeta(t *testing.T, s *Store, sessionID string) (model string, updatedAt time.Time, found bool) {
	t.Helper()
	err := s.conn().QueryRowContext(context.Background(),
		`SELECT model, updated_at FROM cursor_session_meta WHERE session_id = $1`, sessionID,
	).Scan(&model, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, false
	}
	if err != nil {
		t.Fatalf("read cursor_session_meta: %v", err)
	}
	return model, updatedAt, true
}

func TestUpsertCursorModel_Insert(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, sessionID, ctx := setupCursorEnv(t)

	if _, _, found := readCursorMeta(t, store, sessionID); found {
		t.Fatal("found = true before upsert, want no meta row")
	}

	if err := store.UpsertCursorModel(ctx, sessionID, "composer-2.5"); err != nil {
		t.Fatalf("UpsertCursorModel: %v", err)
	}

	model, _, found := readCursorMeta(t, store, sessionID)
	if !found {
		t.Fatal("found = false, want true after upsert")
	}
	if model != "composer-2.5" {
		t.Errorf("model = %q, want %q", model, "composer-2.5")
	}
}

func TestUpsertCursorModel_FirstNonEmptyWins(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, sessionID, ctx := setupCursorEnv(t)

	if err := store.UpsertCursorModel(ctx, sessionID, "composer-2.5"); err != nil {
		t.Fatalf("first UpsertCursorModel: %v", err)
	}
	// A later, different model must NOT clobber the first one.
	if err := store.UpsertCursorModel(ctx, sessionID, "gpt-5"); err != nil {
		t.Fatalf("second UpsertCursorModel: %v", err)
	}

	model, _, _ := readCursorMeta(t, store, sessionID)
	if model != "composer-2.5" {
		t.Errorf("model = %q, want %q (first write wins)", model, "composer-2.5")
	}
}

func TestUpsertCursorModel_UpdatedAtAdvances(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, sessionID, ctx := setupCursorEnv(t)

	if err := store.UpsertCursorModel(ctx, sessionID, "composer-2.5"); err != nil {
		t.Fatalf("first UpsertCursorModel: %v", err)
	}
	_, first, _ := readCursorMeta(t, store, sessionID)

	time.Sleep(20 * time.Millisecond)

	if err := store.UpsertCursorModel(ctx, sessionID, "composer-2.5"); err != nil {
		t.Fatalf("second UpsertCursorModel: %v", err)
	}
	_, second, _ := readCursorMeta(t, store, sessionID)
	if !second.After(first) {
		t.Errorf("updated_at did not advance: first=%v second=%v", first, second)
	}
}

func TestUpsertCursorModel_RejectsMissingSession(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, _, ctx := setupCursorEnv(t)

	// FK to sessions(id): an unknown session must be rejected, not silently stored.
	err := store.UpsertCursorModel(ctx, "00000000-0000-0000-0000-000000000000", "composer-2.5")
	if err == nil {
		t.Fatal("UpsertCursorModel with unknown session: err = nil, want FK violation")
	}
}
