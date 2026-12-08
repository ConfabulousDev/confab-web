package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// rootUUID/childUUID/grandchildUUID are fixed across tests so SQL traces are
// easy to read when something fails.
const (
	rootUUID       = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	childUUID      = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	grandchildUUID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	siblingUUID    = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
)

// setupCodexEnv creates a user + codex session + the codex store, returning
// them in one bundle. The session_type is set to "codex" because in
// production all writers to codex_rollouts go through a codex session.
func setupCodexEnv(t *testing.T) (*Store, int64, string, context.Context) {
	t.Helper()
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "rollout@test.com", "Rollout User")
	sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-codex", "codex")
	return &Store{DB: env.DB}, user.ID, sessionID, context.Background()
}

func makeRolloutParams(threadUUID, sessionID, hostedFile string, parent *string) CodexRolloutParams {
	return CodexRolloutParams{
		ThreadUUID:       threadUUID,
		ParentThreadUUID: parent,
		HostedSessionID:  sessionID,
		HostedFileName:   hostedFile,
		RolloutPath:      "/home/u/.codex/sessions/" + threadUUID + ".jsonl",
	}
}

func TestUpsertCodexRollout_RootInsert(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, userID, sessionID, ctx := setupCodexEnv(t)

	if err := store.UpsertCodexRollout(ctx, userID, makeRolloutParams(rootUUID, sessionID, "rollout-root.jsonl", nil)); err != nil {
		t.Fatalf("UpsertCodexRollout: %v", err)
	}

	got, err := store.getCodexRollout(ctx, userID, rootUUID)
	if err != nil {
		t.Fatalf("getCodexRollout: %v", err)
	}
	if got.ThreadUUID != rootUUID {
		t.Errorf("ThreadUUID = %q, want %q", got.ThreadUUID, rootUUID)
	}
	if got.ParentThreadUUID != nil {
		t.Errorf("ParentThreadUUID = %v, want nil", got.ParentThreadUUID)
	}
	if got.HostedSessionID != sessionID {
		t.Errorf("HostedSessionID = %q, want %q", got.HostedSessionID, sessionID)
	}
	if got.HostedFileName != "rollout-root.jsonl" {
		t.Errorf("HostedFileName = %q, want %q", got.HostedFileName, "rollout-root.jsonl")
	}
}

func TestUpsertCodexRollout_ChildWithParent(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, userID, sessionID, ctx := setupCodexEnv(t)

	parent := rootUUID
	if err := store.UpsertCodexRollout(ctx, userID, makeRolloutParams(childUUID, sessionID, "child.jsonl", &parent)); err != nil {
		t.Fatalf("UpsertCodexRollout: %v", err)
	}

	got, err := store.getCodexRollout(ctx, userID, childUUID)
	if err != nil {
		t.Fatalf("getCodexRollout: %v", err)
	}
	if got.ParentThreadUUID == nil || *got.ParentThreadUUID != rootUUID {
		t.Errorf("ParentThreadUUID = %v, want %q", got.ParentThreadUUID, rootUUID)
	}
}

func TestUpsertCodexRollout_IdempotentRepeat(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, userID, sessionID, ctx := setupCodexEnv(t)

	p := makeRolloutParams(rootUUID, sessionID, "root.jsonl", nil)
	if err := store.UpsertCodexRollout(ctx, userID, p); err != nil {
		t.Fatalf("first UpsertCodexRollout: %v", err)
	}
	if err := store.UpsertCodexRollout(ctx, userID, p); err != nil {
		t.Fatalf("second UpsertCodexRollout: %v", err)
	}

	var count int
	row := store.conn().QueryRowContext(ctx,
		"SELECT COUNT(*) FROM codex_rollouts WHERE user_id = $1 AND thread_uuid = $2",
		userID, rootUUID)
	if err := row.Scan(&count); err != nil {
		t.Fatalf("count query: %v", err)
	}
	if count != 1 {
		t.Errorf("row count after idempotent upsert = %d, want 1", count)
	}
}

func TestUpsertCodexRollout_FirstWriteWinsOnParent(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, userID, sessionID, ctx := setupCodexEnv(t)

	// First write: parent = rootUUID
	first := makeRolloutParams(childUUID, sessionID, "child.jsonl", new(rootUUID))
	if err := store.UpsertCodexRollout(ctx, userID, first); err != nil {
		t.Fatalf("first: %v", err)
	}

	// Second write: parent = siblingUUID (different). Must be preserved.
	second := makeRolloutParams(childUUID, sessionID, "child.jsonl", new(siblingUUID))
	if err := store.UpsertCodexRollout(ctx, userID, second); err != nil {
		t.Fatalf("second: %v", err)
	}

	got, err := store.getCodexRollout(ctx, userID, childUUID)
	if err != nil {
		t.Fatalf("getCodexRollout: %v", err)
	}
	if got.ParentThreadUUID == nil || *got.ParentThreadUUID != rootUUID {
		t.Errorf("ParentThreadUUID = %v, want %q (first-write-wins)", got.ParentThreadUUID, rootUUID)
	}
}

func TestUpsertCodexRollout_ParentNilThenSet(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, userID, sessionID, ctx := setupCodexEnv(t)

	// First write: parent unknown (nil). Then learn parent on a later chunk.
	if err := store.UpsertCodexRollout(ctx, userID, makeRolloutParams(childUUID, sessionID, "child.jsonl", nil)); err != nil {
		t.Fatalf("first: %v", err)
	}
	if err := store.UpsertCodexRollout(ctx, userID, makeRolloutParams(childUUID, sessionID, "child.jsonl", new(rootUUID))); err != nil {
		t.Fatalf("second: %v", err)
	}

	got, err := store.getCodexRollout(ctx, userID, childUUID)
	if err != nil {
		t.Fatalf("getCodexRollout: %v", err)
	}
	if got.ParentThreadUUID == nil || *got.ParentThreadUUID != rootUUID {
		t.Errorf("ParentThreadUUID = %v, want %q (nil -> set must succeed)", got.ParentThreadUUID, rootUUID)
	}
}

func TestUpsertCodexRollout_NonEmptyPreservedOverEmpty(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, userID, sessionID, ctx := setupCodexEnv(t)

	// First write: model populated.
	first := makeRolloutParams(rootUUID, sessionID, "root.jsonl", nil)
	first.Model = "gpt-5"
	first.CWD = "/home/u/project"
	if err := store.UpsertCodexRollout(ctx, userID, first); err != nil {
		t.Fatalf("first: %v", err)
	}

	// Second write: model/cwd empty (CLI may not include them in later chunks).
	second := makeRolloutParams(rootUUID, sessionID, "root.jsonl", nil)
	if err := store.UpsertCodexRollout(ctx, userID, second); err != nil {
		t.Fatalf("second: %v", err)
	}

	got, err := store.getCodexRollout(ctx, userID, rootUUID)
	if err != nil {
		t.Fatalf("getCodexRollout: %v", err)
	}
	if got.Model != "gpt-5" {
		t.Errorf("Model = %q, want %q (empty must not overwrite non-empty)", got.Model, "gpt-5")
	}
	if got.CWD != "/home/u/project" {
		t.Errorf("CWD = %q, want %q", got.CWD, "/home/u/project")
	}
}

func TestUpsertCodexRollout_EmptyOverwrittenByNonEmpty(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, userID, sessionID, ctx := setupCodexEnv(t)

	first := makeRolloutParams(rootUUID, sessionID, "root.jsonl", nil) // model empty
	if err := store.UpsertCodexRollout(ctx, userID, first); err != nil {
		t.Fatalf("first: %v", err)
	}

	second := first
	second.Model = "gpt-5"
	if err := store.UpsertCodexRollout(ctx, userID, second); err != nil {
		t.Fatalf("second: %v", err)
	}

	got, err := store.getCodexRollout(ctx, userID, rootUUID)
	if err != nil {
		t.Fatalf("getCodexRollout: %v", err)
	}
	if got.Model != "gpt-5" {
		t.Errorf("Model = %q, want %q (non-empty must overwrite empty)", got.Model, "gpt-5")
	}
}

func TestUpsertCodexRollout_UpdatedAtAdvances(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, userID, sessionID, ctx := setupCodexEnv(t)

	p := makeRolloutParams(rootUUID, sessionID, "root.jsonl", nil)
	if err := store.UpsertCodexRollout(ctx, userID, p); err != nil {
		t.Fatalf("first: %v", err)
	}
	r1, _ := store.getCodexRollout(ctx, userID, rootUUID)
	first := r1.UpdatedAt

	time.Sleep(20 * time.Millisecond) // Postgres NOW() resolution > sub-µs but be safe

	if err := store.UpsertCodexRollout(ctx, userID, p); err != nil {
		t.Fatalf("second: %v", err)
	}
	r2, _ := store.getCodexRollout(ctx, userID, rootUUID)
	if !r2.UpdatedAt.After(first) {
		t.Errorf("updated_at did not advance: first=%v second=%v", first, r2.UpdatedAt)
	}
}

func TestUpsertCodexRollout_RejectsMissingSession(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, userID, _, ctx := setupCodexEnv(t)

	bogusSession := "ffffffff-ffff-4fff-8fff-ffffffffffff"
	err := store.UpsertCodexRollout(ctx, userID, makeRolloutParams(rootUUID, bogusSession, "x.jsonl", nil))
	if err == nil {
		t.Fatal("expected FK violation when hosted_session_id does not exist, got nil")
	}
}

func TestUpsertCodexRollout_CrossUserNamespacing(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	userA := testutil.CreateTestUser(t, env, "a@test.com", "A")
	userB := testutil.CreateTestUser(t, env, "b@test.com", "B")
	sessA := testutil.CreateTestSessionWithProvider(t, env, userA.ID, "ext-a", "codex")
	sessB := testutil.CreateTestSessionWithProvider(t, env, userB.ID, "ext-b", "codex")
	store := &Store{DB: env.DB}
	ctx := context.Background()

	// Same thread UUID for both users.
	if err := store.UpsertCodexRollout(ctx, userA.ID, makeRolloutParams(rootUUID, sessA, "a.jsonl", nil)); err != nil {
		t.Fatalf("A upsert: %v", err)
	}
	if err := store.UpsertCodexRollout(ctx, userB.ID, makeRolloutParams(rootUUID, sessB, "b.jsonl", nil)); err != nil {
		t.Fatalf("B upsert: %v", err)
	}

	gotA, err := store.getCodexRollout(ctx, userA.ID, rootUUID)
	if err != nil {
		t.Fatalf("A get: %v", err)
	}
	if gotA.HostedSessionID != sessA {
		t.Errorf("A HostedSessionID = %q, want %q", gotA.HostedSessionID, sessA)
	}

	gotB, err := store.getCodexRollout(ctx, userB.ID, rootUUID)
	if err != nil {
		t.Fatalf("B get: %v", err)
	}
	if gotB.HostedSessionID != sessB {
		t.Errorf("B HostedSessionID = %q, want %q", gotB.HostedSessionID, sessB)
	}
}

func TestGetCodexRollout_OtherUserHidden(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	userA := testutil.CreateTestUser(t, env, "a@test.com", "A")
	userB := testutil.CreateTestUser(t, env, "b@test.com", "B")
	sessA := testutil.CreateTestSessionWithProvider(t, env, userA.ID, "ext-a", "codex")
	store := &Store{DB: env.DB}
	ctx := context.Background()

	if err := store.UpsertCodexRollout(ctx, userA.ID, makeRolloutParams(rootUUID, sessA, "a.jsonl", nil)); err != nil {
		t.Fatalf("A upsert: %v", err)
	}

	_, err := store.getCodexRollout(ctx, userB.ID, rootUUID)
	if !errors.Is(err, errCodexRolloutNotFound) {
		t.Errorf("user B reading A's row got err=%v, want errCodexRolloutNotFound", err)
	}
}

func TestCodexRollouts_CascadeOnSessionDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	store, userID, sessionID, ctx := setupCodexEnv(t)

	mustUpsertRollout(t, store, userID, makeRolloutParams(rootUUID, sessionID, "r.jsonl", nil))
	mustUpsertRollout(t, store, userID, makeRolloutParams(childUUID, sessionID, "c.jsonl", new(rootUUID)))

	if _, err := store.conn().ExecContext(ctx, `DELETE FROM sessions WHERE id = $1`, sessionID); err != nil {
		t.Fatalf("delete session: %v", err)
	}

	var count int
	row := store.conn().QueryRowContext(ctx,
		"SELECT COUNT(*) FROM codex_rollouts WHERE user_id = $1", userID)
	if err := row.Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Errorf("rollouts after session delete = %d, want 0 (ON DELETE CASCADE)", count)
	}
}

func TestCodexRollouts_CascadeOnUserDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "del@test.com", "Del")
	sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-del", "codex")
	store := &Store{DB: env.DB}
	ctx := context.Background()

	mustUpsertRollout(t, store, user.ID, makeRolloutParams(rootUUID, sessionID, "r.jsonl", nil))

	if _, err := store.conn().ExecContext(ctx, `DELETE FROM users WHERE id = $1`, user.ID); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	var count int
	row := store.conn().QueryRowContext(ctx, "SELECT COUNT(*) FROM codex_rollouts")
	if err := row.Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Errorf("rollouts after user delete = %d, want 0", count)
	}
}

func TestCodexRolloutsTable_SchemaShape(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)

	// Table must be queryable.
	var n int
	if err := env.DB.QueryRow(env.Ctx, `SELECT COUNT(*) FROM codex_rollouts`).Scan(&n); err != nil {
		t.Fatalf("codex_rollouts table missing or unqueryable: %v", err)
	}

	// Both indexes must exist.
	for _, idxName := range []string{
		"idx_codex_rollouts_user_parent",
		"idx_codex_rollouts_session",
	} {
		var exists bool
		err := env.DB.QueryRow(env.Ctx,
			`SELECT EXISTS (
				SELECT 1 FROM pg_indexes
				WHERE schemaname = 'public' AND indexname = $1
			)`, idxName).Scan(&exists)
		if err != nil {
			t.Fatalf("pg_indexes lookup for %q: %v", idxName, err)
		}
		if !exists {
			t.Errorf("expected index %q to exist", idxName)
		}
	}
}

func mustUpsertRollout(t *testing.T, s *Store, userID int64, p CodexRolloutParams) {
	t.Helper()
	if err := s.UpsertCodexRollout(context.Background(), userID, p); err != nil {
		t.Fatalf("UpsertCodexRollout(%s): %v", p.ThreadUUID, err)
	}
}
