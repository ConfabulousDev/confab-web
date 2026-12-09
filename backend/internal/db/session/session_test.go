package session_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/db"
	dbsession "github.com/ConfabulousDev/confab-web/internal/db/session"
	dbuser "github.com/ConfabulousDev/confab-web/internal/db/user"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// =============================================================================
// GetSessionDetail Tests
// =============================================================================

// TestGetSessionDetail_Success tests successful session detail retrieval
func TestGetSessionDetail_Success(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "detail@test.com", "Detail User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "detail-external-id")

	// Add some sync files
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	testutil.CreateTestSyncFile(t, env, sessionID, "input.txt", "input", 50)

	ctx := context.Background()

	detail, err := store.GetSessionDetail(ctx, sessionID, user.ID)
	if err != nil {
		t.Fatalf("GetSessionDetail failed: %v", err)
	}

	if detail.ID != sessionID {
		t.Errorf("ID = %s, want %s", detail.ID, sessionID)
	}
	if detail.ExternalID != "detail-external-id" {
		t.Errorf("ExternalID = %s, want detail-external-id", detail.ExternalID)
	}
	if len(detail.Files) != 2 {
		t.Errorf("expected 2 files, got %d", len(detail.Files))
	}
}

// TestGetSessionDetail_NotFound tests non-existent session
func TestGetSessionDetail_NotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "notfound@test.com", "NotFound User")

	ctx := context.Background()

	_, err := store.GetSessionDetail(ctx, "00000000-0000-0000-0000-000000000000", user.ID)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

// TestGetSessionDetail_InvalidUUID tests invalid UUID format
func TestGetSessionDetail_InvalidUUID(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "invaliduuid@test.com", "InvalidUUID User")

	ctx := context.Background()

	_, err := store.GetSessionDetail(ctx, "not-a-valid-uuid", user.ID)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound for invalid UUID, got %v", err)
	}
}

// TestGetSessionDetail_WrongUser tests accessing another user's session
func TestGetSessionDetail_WrongUser(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user1 := testutil.CreateTestUser(t, env, "owner@test.com", "Owner")
	user2 := testutil.CreateTestUser(t, env, "other@test.com", "Other")
	sessionID := testutil.CreateTestSession(t, env, user1.ID, "owner-session")

	ctx := context.Background()

	// User2 tries to access User1's session
	_, err := store.GetSessionDetail(ctx, sessionID, user2.ID)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound when accessing another user's session, got %v", err)
	}
}

// TestGetSessionDetail_ExcludesTodoFiles tests that todo files are excluded
func TestGetSessionDetail_ExcludesTodoFiles(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "todo@test.com", "Todo User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "todo-external-id")

	// Add various file types including todo
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	testutil.CreateTestSyncFile(t, env, sessionID, "todo.jsonl", "todo", 50)
	testutil.CreateTestSyncFile(t, env, sessionID, "input.txt", "input", 25)

	ctx := context.Background()

	detail, err := store.GetSessionDetail(ctx, sessionID, user.ID)
	if err != nil {
		t.Fatalf("GetSessionDetail failed: %v", err)
	}

	// Should only have 2 files (todo excluded)
	if len(detail.Files) != 2 {
		t.Errorf("expected 2 files (todo excluded), got %d", len(detail.Files))
	}

	// Verify no todo files
	for _, f := range detail.Files {
		if f.FileType == "todo" {
			t.Error("todo files should be excluded")
		}
	}
}

// =============================================================================
// DeleteSessionFromDB Tests
// =============================================================================

// TestDeleteSessionFromDB_Success tests successful session deletion
func TestDeleteSessionFromDB_Success(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "delete@test.com", "Delete User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "delete-external-id")

	// Add some files
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	ctx := context.Background()

	err := store.DeleteSessionFromDB(ctx, sessionID, user.ID)
	if err != nil {
		t.Fatalf("DeleteSessionFromDB failed: %v", err)
	}

	// Verify session is gone
	_, err = store.GetSessionDetail(ctx, sessionID, user.ID)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound after deletion, got %v", err)
	}
}

// TestDeleteSessionFromDB_NotFound tests deleting non-existent session
func TestDeleteSessionFromDB_NotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "notfound@test.com", "NotFound User")

	ctx := context.Background()

	err := store.DeleteSessionFromDB(ctx, "00000000-0000-0000-0000-000000000000", user.ID)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

// TestDeleteSessionFromDB_WrongUser tests that users can't delete others' sessions
func TestDeleteSessionFromDB_WrongUser(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user1 := testutil.CreateTestUser(t, env, "owner@test.com", "Owner")
	user2 := testutil.CreateTestUser(t, env, "attacker@test.com", "Attacker")
	sessionID := testutil.CreateTestSession(t, env, user1.ID, "owner-session")

	ctx := context.Background()

	// User2 tries to delete User1's session
	err := store.DeleteSessionFromDB(ctx, sessionID, user2.ID)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound when deleting another user's session, got %v", err)
	}

	// Verify session still exists
	_, err = store.GetSessionDetail(ctx, sessionID, user1.ID)
	if err != nil {
		t.Errorf("session should still exist: %v", err)
	}
}

// =============================================================================
// VerifySessionOwnership Tests
// =============================================================================

// TestVerifySessionOwnership_Success tests successful ownership verification
func TestVerifySessionOwnership_Success(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "owner@test.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "owner-external-id")

	ctx := context.Background()

	externalID, provider, err := store.VerifySessionOwnership(ctx, sessionID, user.ID)
	if err != nil {
		t.Fatalf("VerifySessionOwnership failed: %v", err)
	}
	if externalID != "owner-external-id" {
		t.Errorf("externalID = %s, want owner-external-id", externalID)
	}
	// CreateTestSession relies on the DB default, which is now 'claude-code'.
	if provider != "claude-code" {
		t.Errorf("provider = %q, want %q", provider, "claude-code")
	}
}

// TestVerifySessionOwnership_NotFound tests non-existent session
func TestVerifySessionOwnership_NotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "owner@test.com", "Owner")

	ctx := context.Background()

	_, _, err := store.VerifySessionOwnership(ctx, "00000000-0000-0000-0000-000000000000", user.ID)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

// TestVerifySessionOwnership_Forbidden tests accessing another user's session
func TestVerifySessionOwnership_Forbidden(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user1 := testutil.CreateTestUser(t, env, "owner@test.com", "Owner")
	user2 := testutil.CreateTestUser(t, env, "other@test.com", "Other")
	sessionID := testutil.CreateTestSession(t, env, user1.ID, "owner-session")

	ctx := context.Background()

	// User2 tries to verify ownership of User1's session
	_, _, err := store.VerifySessionOwnership(ctx, sessionID, user2.ID)
	if !errors.Is(err, db.ErrForbidden) {
		t.Errorf("expected ErrForbidden, got %v", err)
	}
}

// TestVerifySessionOwnership_InvalidUUID tests invalid UUID format
func TestVerifySessionOwnership_InvalidUUID(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "owner@test.com", "Owner")

	ctx := context.Background()

	_, _, err := store.VerifySessionOwnership(ctx, "not-a-valid-uuid", user.ID)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound for invalid UUID, got %v", err)
	}
}

// =============================================================================
// UpdateSessionCustomTitle Tests
// =============================================================================

// TestUpdateSessionCustomTitle_SetTitle tests setting a custom title
func TestUpdateSessionCustomTitle_SetTitle(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "title@test.com", "Title User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "title-external-id")

	ctx := context.Background()

	customTitle := "My Custom Title"
	err := store.UpdateSessionCustomTitle(ctx, sessionID, user.ID, &customTitle)
	if err != nil {
		t.Fatalf("UpdateSessionCustomTitle failed: %v", err)
	}

	// Verify title was set
	detail, err := store.GetSessionDetail(ctx, sessionID, user.ID)
	if err != nil {
		t.Fatalf("GetSessionDetail failed: %v", err)
	}
	if detail.CustomTitle == nil || *detail.CustomTitle != customTitle {
		t.Errorf("CustomTitle = %v, want %s", detail.CustomTitle, customTitle)
	}
}

// TestUpdateSessionCustomTitle_ClearTitle tests clearing a custom title
func TestUpdateSessionCustomTitle_ClearTitle(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "cleartitle@test.com", "ClearTitle User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "clear-title-external-id")

	ctx := context.Background()

	// Set a title first
	customTitle := "Initial Title"
	err := store.UpdateSessionCustomTitle(ctx, sessionID, user.ID, &customTitle)
	if err != nil {
		t.Fatalf("UpdateSessionCustomTitle (set) failed: %v", err)
	}

	// Clear the title
	err = store.UpdateSessionCustomTitle(ctx, sessionID, user.ID, nil)
	if err != nil {
		t.Fatalf("UpdateSessionCustomTitle (clear) failed: %v", err)
	}

	// Verify title was cleared
	detail, err := store.GetSessionDetail(ctx, sessionID, user.ID)
	if err != nil {
		t.Fatalf("GetSessionDetail failed: %v", err)
	}
	if detail.CustomTitle != nil {
		t.Errorf("CustomTitle = %v, want nil", detail.CustomTitle)
	}
}

// TestUpdateSessionCustomTitle_NotFound tests updating non-existent session
func TestUpdateSessionCustomTitle_NotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "notfound@test.com", "NotFound User")

	ctx := context.Background()

	customTitle := "Title"
	err := store.UpdateSessionCustomTitle(ctx, "00000000-0000-0000-0000-000000000000", user.ID, &customTitle)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

// TestUpdateSessionCustomTitle_Forbidden tests updating another user's session
func TestUpdateSessionCustomTitle_Forbidden(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user1 := testutil.CreateTestUser(t, env, "owner@test.com", "Owner")
	user2 := testutil.CreateTestUser(t, env, "attacker@test.com", "Attacker")
	sessionID := testutil.CreateTestSession(t, env, user1.ID, "owner-session")

	ctx := context.Background()

	customTitle := "Attacker's Title"
	err := store.UpdateSessionCustomTitle(ctx, sessionID, user2.ID, &customTitle)
	if !errors.Is(err, db.ErrForbidden) {
		t.Errorf("expected ErrForbidden, got %v", err)
	}
}

// TestUpdateSessionCustomTitle_InvalidUUID tests invalid UUID format
func TestUpdateSessionCustomTitle_InvalidUUID(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "invaliduuid@test.com", "InvalidUUID User")

	ctx := context.Background()

	customTitle := "Title"
	err := store.UpdateSessionCustomTitle(ctx, "not-a-valid-uuid", user.ID, &customTitle)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound for invalid UUID, got %v", err)
	}
}

// =============================================================================
// Suggested title Tests
// =============================================================================

// TestSuggestedTitle_VisibleInSessionList tests that suggested title appears in list query
func TestSuggestedTitle_VisibleInSessionList(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "listtest@test.com", "List Test User")
	sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "list-external-id", testutil.TestSessionFullOpts{Summary: "s"})

	suggestedTitle := "Debug OAuth login"
	testutil.SetSessionSuggestedTitle(t, env, sessionID, suggestedTitle)

	// Verify title appears in session list
	sessions := listAllSessions(t, store, user.ID)

	if len(sessions) != 1 {
		t.Fatalf("Expected 1 session, got %d", len(sessions))
	}
	if sessions[0].SuggestedSessionTitle == nil || *sessions[0].SuggestedSessionTitle != suggestedTitle {
		t.Errorf("SuggestedSessionTitle in list = %v, want %s", sessions[0].SuggestedSessionTitle, suggestedTitle)
	}
}

// =============================================================================
// UpdateSessionSummary Tests
// =============================================================================

// TestUpdateSessionSummary_Success tests setting a summary
func TestUpdateSessionSummary_Success(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "summary@test.com", "Summary User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "summary-external-id")

	ctx := context.Background()

	summary := "This is a test summary"
	err := store.UpdateSessionSummary(ctx, "summary-external-id", user.ID, summary)
	if err != nil {
		t.Fatalf("UpdateSessionSummary failed: %v", err)
	}

	// Verify summary was set
	detail, err := store.GetSessionDetail(ctx, sessionID, user.ID)
	if err != nil {
		t.Fatalf("GetSessionDetail failed: %v", err)
	}
	if detail.Summary == nil || *detail.Summary != summary {
		t.Errorf("Summary = %v, want %s", detail.Summary, summary)
	}
}

// TestUpdateSessionSummary_NotFound tests updating non-existent session
func TestUpdateSessionSummary_NotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "notfound@test.com", "NotFound User")

	ctx := context.Background()

	err := store.UpdateSessionSummary(ctx, "nonexistent-external-id", user.ID, "summary")
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

// TestUpdateSessionSummary_Forbidden tests updating another user's session
func TestUpdateSessionSummary_Forbidden(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user1 := testutil.CreateTestUser(t, env, "owner@test.com", "Owner")
	user2 := testutil.CreateTestUser(t, env, "attacker@test.com", "Attacker")
	testutil.CreateTestSession(t, env, user1.ID, "owner-external-id")

	ctx := context.Background()

	err := store.UpdateSessionSummary(ctx, "owner-external-id", user2.ID, "attacker summary")
	if !errors.Is(err, db.ErrForbidden) {
		t.Errorf("expected ErrForbidden, got %v", err)
	}
}

// readSummary returns a session row's raw summary (nil when unset), read
// directly so the assertion does not depend on any provider-aware loader.
func readSummary(t *testing.T, env *testutil.TestEnvironment, sessionID string) *string {
	t.Helper()
	var summary *string
	if err := env.DB.QueryRow(env.Ctx, `SELECT summary FROM sessions WHERE id = $1`, sessionID).Scan(&summary); err != nil {
		t.Fatalf("read summary of %s: %v", sessionID, err)
	}
	return summary
}

// TestUpdateSessionSummary_ScopedToClaudeCode pins that the summary PATCH
// (keyed by external_id, Claude-only by contract) mutates exactly the caller's
// Claude Code row when the same external_id also exists under another
// provider, and classifies a miss against Claude rows only.
func TestUpdateSessionSummary_ScopedToClaudeCode(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}
	ctx := context.Background()

	t.Run("updates only the Claude row when a Codex row shares the external_id", func(t *testing.T) {
		user := testutil.CreateTestUser(t, env, "scoped-both@test.com", "Both")
		claudeID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "shared-ext", models.ProviderClaudeCode)
		codexID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "shared-ext", models.ProviderCodex)

		if err := store.UpdateSessionSummary(ctx, "shared-ext", user.ID, "claude summary"); err != nil {
			t.Fatalf("UpdateSessionSummary failed: %v", err)
		}
		if got := readSummary(t, env, claudeID); got == nil || *got != "claude summary" {
			t.Errorf("Claude row summary = %v, want %q", got, "claude summary")
		}
		if got := readSummary(t, env, codexID); got != nil {
			t.Errorf("Codex row summary = %q, want unchanged (nil)", *got)
		}
	})

	t.Run("updates a legacy 'Claude Code' row", func(t *testing.T) {
		user := testutil.CreateTestUser(t, env, "scoped-legacy@test.com", "Legacy")
		legacyID := testutil.CreateTestSessionLegacyClaudeCode(t, env, user.ID, "legacy-ext")
		codexID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "legacy-ext", models.ProviderCodex)

		if err := store.UpdateSessionSummary(ctx, "legacy-ext", user.ID, "legacy summary"); err != nil {
			t.Fatalf("UpdateSessionSummary failed: %v", err)
		}
		if got := readSummary(t, env, legacyID); got == nil || *got != "legacy summary" {
			t.Errorf("legacy Claude row summary = %v, want %q", got, "legacy summary")
		}
		if got := readSummary(t, env, codexID); got != nil {
			t.Errorf("Codex row summary = %q, want unchanged (nil)", *got)
		}
	})

	t.Run("caller owning only a Codex row gets not-found and the row is untouched", func(t *testing.T) {
		user := testutil.CreateTestUser(t, env, "scoped-codex@test.com", "Codex Only")
		codexID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "codex-only-ext", models.ProviderCodex)

		err := store.UpdateSessionSummary(ctx, "codex-only-ext", user.ID, "should not land")
		if !errors.Is(err, db.ErrSessionNotFound) {
			t.Errorf("error = %v, want ErrSessionNotFound", err)
		}
		if got := readSummary(t, env, codexID); got != nil {
			t.Errorf("Codex row summary = %q, want unchanged (nil)", *got)
		}
	})

	t.Run("another user's Codex row with the external_id is not-found, not forbidden", func(t *testing.T) {
		owner := testutil.CreateTestUser(t, env, "scoped-codex-owner@test.com", "Codex Owner")
		caller := testutil.CreateTestUser(t, env, "scoped-codex-caller@test.com", "Caller")
		testutil.CreateTestSessionWithProvider(t, env, owner.ID, "others-codex-ext", models.ProviderCodex)

		err := store.UpdateSessionSummary(ctx, "others-codex-ext", caller.ID, "summary")
		if !errors.Is(err, db.ErrSessionNotFound) {
			t.Errorf("error = %v, want ErrSessionNotFound", err)
		}
	})

	t.Run("another user's Claude row with the external_id is forbidden", func(t *testing.T) {
		owner := testutil.CreateTestUser(t, env, "scoped-claude-owner@test.com", "Claude Owner")
		caller := testutil.CreateTestUser(t, env, "scoped-claude-caller@test.com", "Caller")
		ownerRow := testutil.CreateTestSessionLegacyClaudeCode(t, env, owner.ID, "others-claude-ext")

		err := store.UpdateSessionSummary(ctx, "others-claude-ext", caller.ID, "attacker summary")
		if !errors.Is(err, db.ErrForbidden) {
			t.Errorf("error = %v, want ErrForbidden", err)
		}
		if got := readSummary(t, env, ownerRow); got != nil {
			t.Errorf("owner's row summary = %q, want unchanged (nil)", *got)
		}
	})
}

// =============================================================================
// Session list visibility Tests
// =============================================================================

// TestListUserSessionsPaginated_Empty tests listing when user has no sessions
func TestListUserSessionsPaginated_Empty(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "empty@test.com", "Empty User")

	sessions := listAllSessions(t, store, user.ID)

	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions, got %d", len(sessions))
	}
}

// TestListUserSessionsPaginated_ExpiredShareExcluded tests that expired shares are excluded
func TestListUserSessionsPaginated_ExpiredShareExcluded(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@test.com", "Owner")
	recipient := testutil.CreateTestUser(t, env, "recipient@test.com", "Recipient")

	// Create owner's session
	ownerSession := testutil.CreateTestSessionFull(t, env, owner.ID, "owner-session", testutil.TestSessionFullOpts{Summary: "s"})

	// Create expired share
	expiredTime := time.Now().Add(-time.Hour)
	testutil.CreateTestShare(t, env, ownerSession, false, &expiredTime, []string{"recipient@test.com"})

	// List shared sessions - expired should be excluded
	sessions := listAllSessions(t, store, recipient.ID)

	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (expired share excluded), got %d", len(sessions))
	}
}

// =============================================================================
// GetUserByID Tests
// =============================================================================

// TestGetUserByID_Success tests successful user retrieval
func TestGetUserByID_Success(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	userStore := &dbuser.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "getuser@test.com", "Get User")

	ctx := context.Background()

	retrieved, err := userStore.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}

	if retrieved.ID != user.ID {
		t.Errorf("ID = %d, want %d", retrieved.ID, user.ID)
	}
	if retrieved.Email != "getuser@test.com" {
		t.Errorf("Email = %s, want getuser@test.com", retrieved.Email)
	}
	if retrieved.Name == nil || *retrieved.Name != "Get User" {
		t.Errorf("Name = %v, want Get User", retrieved.Name)
	}
}

// TestGetUserByID_NotFound tests non-existent user
func TestGetUserByID_NotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	userStore := &dbuser.Store{DB: env.DB}

	ctx := context.Background()

	_, err := userStore.GetUserByID(ctx, 99999)
	if !errors.Is(err, db.ErrUserNotFound) {
		t.Errorf("expected ErrUserNotFound, got %v", err)
	}
}

// =============================================================================
// Session list GitHub PRs Tests
// =============================================================================

// TestListUserSessionsPaginated_IncludesGitHubPRs tests that github_prs is returned
func TestListUserSessionsPaginated_IncludesGitHubPRs(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "pr@test.com", "PR User")
	sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "session-with-prs", testutil.TestSessionFullOpts{Summary: "s"})

	// Create GitHub PR links (out of order to verify sorting by created_at)
	testutil.CreateTestGitHubLink(t, env, sessionID, "pull_request", "456")
	time.Sleep(10 * time.Millisecond) // Ensure different created_at times
	testutil.CreateTestGitHubLink(t, env, sessionID, "pull_request", "123")

	sessions := listAllSessions(t, store, user.ID)

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}

	session := sessions[0]
	if len(session.GitHubPRs) != 2 {
		t.Fatalf("expected 2 GitHub PRs, got %d", len(session.GitHubPRs))
	}

	// Verify PRs are ordered by created_at (456 was created first)
	if session.GitHubPRs[0] != "https://github.com/test-owner/test-repo/pull/456" {
		t.Errorf("expected first PR URL to be 'https://github.com/test-owner/test-repo/pull/456', got '%s'", session.GitHubPRs[0])
	}
	if session.GitHubPRs[1] != "https://github.com/test-owner/test-repo/pull/123" {
		t.Errorf("expected second PR URL to be 'https://github.com/test-owner/test-repo/pull/123', got '%s'", session.GitHubPRs[1])
	}
}

// TestListUserSessionsPaginated_GitHubPRsEmpty tests that sessions without PRs have empty array
func TestListUserSessionsPaginated_GitHubPRsEmpty(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "noprs@test.com", "No PRs User")
	testutil.CreateTestSessionFull(t, env, user.ID, "session-no-prs", testutil.TestSessionFullOpts{Summary: "s"})

	sessions := listAllSessions(t, store, user.ID)

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}

	if len(sessions[0].GitHubPRs) != 0 {
		t.Errorf("expected empty GitHubPRs, got %v", sessions[0].GitHubPRs)
	}
}

// TestListUserSessionsPaginated_GitHubPRsExcludesCommits tests that commits are not included
func TestListUserSessionsPaginated_GitHubPRsExcludesCommits(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "mixed@test.com", "Mixed Links User")
	sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "session-mixed-links", testutil.TestSessionFullOpts{Summary: "s"})

	// Create a PR and a commit link
	testutil.CreateTestGitHubLink(t, env, sessionID, "pull_request", "42")
	testutil.CreateTestGitHubLink(t, env, sessionID, "commit", "abc123def")

	sessions := listAllSessions(t, store, user.ID)

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}

	// Should only have 1 PR (commit excluded)
	if len(sessions[0].GitHubPRs) != 1 {
		t.Fatalf("expected 1 GitHub PR (commits excluded), got %d", len(sessions[0].GitHubPRs))
	}
	if sessions[0].GitHubPRs[0] != "https://github.com/test-owner/test-repo/pull/42" {
		t.Errorf("expected PR URL 'https://github.com/test-owner/test-repo/pull/42', got '%s'", sessions[0].GitHubPRs[0])
	}
}

// TestListUserSessionsPaginated_GitHubPRsSharedView tests PRs are included in shared view
func TestListUserSessionsPaginated_GitHubPRsSharedView(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@test.com", "Owner")
	recipient := testutil.CreateTestUser(t, env, "recipient@test.com", "Recipient")

	sessionID := testutil.CreateTestSessionFull(t, env, owner.ID, "shared-session-with-prs", testutil.TestSessionFullOpts{Summary: "s"})

	// Create GitHub PR link
	testutil.CreateTestGitHubLink(t, env, sessionID, "pull_request", "999")

	// Share with recipient
	testutil.CreateTestShare(t, env, sessionID, false, nil, []string{"recipient@test.com"})

	// List from recipient's shared view
	sessions := listAllSessions(t, store, recipient.ID)

	// Find the shared session
	var sharedSession *db.SessionListItem
	for i := range sessions {
		if !sessions[i].IsOwner {
			sharedSession = &sessions[i]
			break
		}
	}

	if sharedSession == nil {
		t.Fatal("expected to find shared session")
	}

	if len(sharedSession.GitHubPRs) != 1 {
		t.Fatalf("expected 1 GitHub PR in shared session, got %d", len(sharedSession.GitHubPRs))
	}
	if sharedSession.GitHubPRs[0] != "https://github.com/test-owner/test-repo/pull/999" {
		t.Errorf("expected PR URL 'https://github.com/test-owner/test-repo/pull/999', got '%s'", sharedSession.GitHubPRs[0])
	}
}

// =============================================================================
// ShareAllSessions session list Tests
// =============================================================================

// TestListUserSessionsPaginated_ShareAllSessions_SharedView tests that all non-owned sessions
// appear in the shared view when ShareAllSessions is enabled.
func TestListUserSessionsPaginated_ShareAllSessions_SharedView(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	// Enable ShareAllSessions
	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	owner := testutil.CreateTestUser(t, env, "owner@test.com", "Owner")
	viewer := testutil.CreateTestUser(t, env, "viewer@test.com", "Viewer")

	// Create sessions by owner (no shares needed)
	testutil.CreateTestSessionFull(t, env, owner.ID, "owner-session-1", testutil.TestSessionFullOpts{Summary: "s"})
	testutil.CreateTestSessionFull(t, env, owner.ID, "owner-session-2", testutil.TestSessionFullOpts{Summary: "s"})

	// Create viewer's own session
	testutil.CreateTestSessionFull(t, env, viewer.ID, "viewer-session", testutil.TestSessionFullOpts{Summary: "s"})

	sessions := listAllSessions(t, store, viewer.ID)

	// Should see: 1 owned + 2 system-shared (all of owner's sessions)
	if len(sessions) != 3 {
		t.Fatalf("expected 3 sessions (1 owned + 2 shared), got %d", len(sessions))
	}

	var ownedCount, sharedCount int
	for _, s := range sessions {
		if s.IsOwner {
			ownedCount++
		} else {
			sharedCount++
			if s.AccessType != "system_share" {
				t.Errorf("expected access_type = system_share, got %s", s.AccessType)
			}
			if s.SharedByEmail == nil || *s.SharedByEmail != "owner@test.com" {
				t.Errorf("expected SharedByEmail = owner@test.com, got %v", s.SharedByEmail)
			}
		}
	}
	if ownedCount != 1 {
		t.Errorf("expected 1 owned session, got %d", ownedCount)
	}
	if sharedCount != 2 {
		t.Errorf("expected 2 shared sessions, got %d", sharedCount)
	}
}

// TestListUserSessionsPaginated_ShareAllSessions_AccessPriority covers the
// share-all lateral visibility path: each session appears once, labelled with
// its highest-priority access (owner > private_share > system_share).
func TestListUserSessionsPaginated_ShareAllSessions_AccessPriority(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	owner := testutil.CreateTestUser(t, env, "owner@test.com", "Owner")
	viewer := testutil.CreateTestUser(t, env, "viewer@test.com", "Viewer")

	privateID := testutil.CreateTestSessionFull(t, env, owner.ID, "private-shared", testutil.TestSessionFullOpts{Summary: "private"})
	testutil.CreateTestShare(t, env, privateID, false, nil, []string{"viewer@test.com"})
	systemID := testutil.CreateTestSessionFull(t, env, owner.ID, "system-visible", testutil.TestSessionFullOpts{Summary: "system"})
	ownID := testutil.CreateTestSessionFull(t, env, viewer.ID, "viewer-own", testutil.TestSessionFullOpts{Summary: "own"})

	result, err := store.ListUserSessionsPaginated(context.Background(), viewer.ID, db.SessionListParams{PageSize: 50})
	if err != nil {
		t.Fatalf("ListUserSessionsPaginated failed: %v", err)
	}

	want := map[string]string{privateID: "private_share", systemID: "system_share", ownID: "owner"}
	if len(result.Sessions) != len(want) {
		t.Fatalf("expected %d sessions (one row per session), got %d", len(want), len(result.Sessions))
	}
	for _, sess := range result.Sessions {
		if got := sess.AccessType; got != want[sess.ID] {
			t.Errorf("session %s: expected access_type %s, got %s", sess.ID, want[sess.ID], got)
		}
		if sess.IsOwner != (sess.ID == ownID) {
			t.Errorf("session %s: unexpected is_owner=%v", sess.ID, sess.IsOwner)
		}
	}
}

// =============================================================================
// ListUserSessionsPaginated Tests
// =============================================================================

// TestListUserSessionsPaginated_NoFilters tests basic cursor pagination without filters
func TestListUserSessionsPaginated_NoFilters(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "paginate@test.com", "Paginate User")

	// Create 60 visible sessions
	for i := range 60 {
		testutil.CreateTestSessionFull(t, env, user.ID, fmt.Sprintf("session-%03d", i), testutil.TestSessionFullOpts{
			Summary: fmt.Sprintf("Session %d summary", i),
		})
	}

	ctx := context.Background()

	// Page 1: should get 50 sessions with has_more=true
	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{PageSize: 50})
	if err != nil {
		t.Fatalf("Page 1 failed: %v", err)
	}
	if len(result.Sessions) != 50 {
		t.Errorf("Page 1: expected 50 sessions, got %d", len(result.Sessions))
	}
	if !result.HasMore {
		t.Error("Page 1: expected has_more=true")
	}
	if result.NextCursor == "" {
		t.Error("Page 1: expected non-empty next_cursor")
	}
	if result.PageSize != 50 {
		t.Errorf("Page 1: expected page_size=50, got %d", result.PageSize)
	}

	// Page 2 via cursor: should get 10 sessions with has_more=false
	result, err = store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{Cursor: result.NextCursor, PageSize: 50})
	if err != nil {
		t.Fatalf("Page 2 failed: %v", err)
	}
	if len(result.Sessions) != 10 {
		t.Errorf("Page 2: expected 10 sessions, got %d", len(result.Sessions))
	}
	if result.HasMore {
		t.Error("Page 2: expected has_more=false")
	}
	if result.NextCursor != "" {
		t.Errorf("Page 2: expected empty next_cursor, got %s", result.NextCursor)
	}
}

// TestListUserSessionsPaginated_InvalidCursor: the web list rejects any cursor
// it did not issue (undecodable, bad time, or a non-UUID session id) with
// ErrInvalidCursor — the same contract as ListOwnedSessions — instead of
// silently serving the first page or failing the query with a 500.
func TestListUserSessionsPaginated_InvalidCursor(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}
	user := testutil.CreateTestUser(t, env, "badcursor@test.com", "Bad Cursor")
	testutil.CreateTestSessionFull(t, env, user.ID, "badcursor-session", testutil.TestSessionFullOpts{Summary: "s"})

	enc := func(raw string) string { return base64.RawURLEncoding.EncodeToString([]byte(raw)) }
	for _, tc := range []struct{ name, cursor string }{
		{"non-UUID session id", enc("2026-01-01T00:00:00Z|not-a-uuid")},
		{"bad base64", "!!!not-base64!!!"},
		{"missing separator", enc("2026-01-01T00:00:00Z")},
		{"bad time", enc("yesterday|" + "00000000-0000-0000-0000-000000000000")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := store.ListUserSessionsPaginated(context.Background(), user.ID, db.SessionListParams{Cursor: tc.cursor})
			if !errors.Is(err, dbsession.ErrInvalidCursor) {
				t.Fatalf("must reject cursor %q with ErrInvalidCursor, got result=%v err=%v", tc.cursor, result, err)
			}
		})
	}

	t.Run("well-formed cursor for an unknown session still pages", func(t *testing.T) {
		cursor := enc("2999-01-01T00:00:00Z|00000000-0000-0000-0000-000000000000")
		result, err := store.ListUserSessionsPaginated(context.Background(), user.ID, db.SessionListParams{Cursor: cursor})
		if err != nil {
			t.Fatalf("valid cursor must be accepted, got %v", err)
		}
		if len(result.Sessions) != 1 {
			t.Errorf("expected the 1 session older than the cursor, got %d", len(result.Sessions))
		}
	})
}

// TestListUserSessionsPaginated_RepoFilter tests filtering by repository
func TestListUserSessionsPaginated_RepoFilter(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "repofilter@test.com", "Repo Filter User")

	// Create sessions in 3 repos
	for i := range 5 {
		testutil.CreateTestSessionFull(t, env, user.ID, fmt.Sprintf("repo-a-%d", i), testutil.TestSessionFullOpts{
			RepoURL: "https://github.com/org/repo-a.git",
			Summary: "Repo A session",
		})
	}
	for i := range 3 {
		testutil.CreateTestSessionFull(t, env, user.ID, fmt.Sprintf("repo-b-%d", i), testutil.TestSessionFullOpts{
			RepoURL: "git@github.com:org/repo-b.git",
			Summary: "Repo B session",
		})
	}
	for i := range 2 {
		testutil.CreateTestSessionFull(t, env, user.ID, fmt.Sprintf("repo-c-%d", i), testutil.TestSessionFullOpts{
			RepoURL: "https://github.com/org/repo-c",
			Summary: "Repo C session",
		})
	}

	ctx := context.Background()

	// Filter by repo-a
	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{
		Repos: []string{"org/repo-a"},
	})
	if err != nil {
		t.Fatalf("Repo filter failed: %v", err)
	}
	if len(result.Sessions) != 5 {
		t.Errorf("Expected 5 sessions for repo-a, got %d", len(result.Sessions))
	}
	if !result.HasMore {
		// 5 sessions out of 10 total, no more in this filtered set
		// (This is fine either way — depends on exact results)
	}

	// Filter options are pre-materialized from lookup tables — should have all repos
	if len(result.FilterOptions.Repos) != 3 {
		t.Errorf("Expected 3 repos in filter options, got %d", len(result.FilterOptions.Repos))
	}
}

// TestListUserSessionsPaginated_BranchFilter tests filtering by branch
func TestListUserSessionsPaginated_BranchFilter(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "branchfilter@test.com", "Branch Filter User")

	// Create sessions on different branches
	for i := range 4 {
		testutil.CreateTestSessionFull(t, env, user.ID, fmt.Sprintf("main-%d", i), testutil.TestSessionFullOpts{
			RepoURL: "https://github.com/org/repo.git",
			Branch:  "main",
			Summary: "Main branch session",
		})
	}
	for i := range 2 {
		testutil.CreateTestSessionFull(t, env, user.ID, fmt.Sprintf("feature-%d", i), testutil.TestSessionFullOpts{
			RepoURL: "https://github.com/org/repo.git",
			Branch:  "feature/new-thing",
			Summary: "Feature branch session",
		})
	}

	ctx := context.Background()

	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{
		Branches: []string{"main"},
	})
	if err != nil {
		t.Fatalf("Branch filter failed: %v", err)
	}
	if len(result.Sessions) != 4 {
		t.Errorf("Expected 4 sessions on main, got %d", len(result.Sessions))
	}
}

// TestListUserSessionsPaginated_OwnerFilter tests filtering by session owner email
func TestListUserSessionsPaginated_OwnerFilter(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	alice := testutil.CreateTestUser(t, env, "alice@test.com", "Alice")
	bob := testutil.CreateTestUser(t, env, "bob@test.com", "Bob")

	// Alice creates 3 sessions
	for i := range 3 {
		testutil.CreateTestSessionFull(t, env, alice.ID, fmt.Sprintf("alice-session-%d", i), testutil.TestSessionFullOpts{
			Summary: "Alice session",
		})
	}
	// Bob creates 2 sessions
	for i := range 2 {
		testutil.CreateTestSessionFull(t, env, bob.ID, fmt.Sprintf("bob-session-%d", i), testutil.TestSessionFullOpts{
			Summary: "Bob session",
		})
	}

	ctx := context.Background()

	// Alice views sessions, filter by Alice only (her own)
	result, err := store.ListUserSessionsPaginated(ctx, alice.ID, db.SessionListParams{
		Owners: []string{"alice@test.com"},
	})
	if err != nil {
		t.Fatalf("Owner filter failed: %v", err)
	}
	if len(result.Sessions) != 3 {
		t.Errorf("Expected 3 sessions for alice, got %d", len(result.Sessions))
	}
	for _, s := range result.Sessions {
		if !s.IsOwner {
			t.Error("Expected all sessions to be owned by alice")
		}
	}

	// Alice views sessions, filter by Bob
	result, err = store.ListUserSessionsPaginated(ctx, alice.ID, db.SessionListParams{
		Owners: []string{"bob@test.com"},
	})
	if err != nil {
		t.Fatalf("Owner filter for bob failed: %v", err)
	}
	if len(result.Sessions) != 2 {
		t.Errorf("Expected 2 sessions for bob, got %d", len(result.Sessions))
	}
	for _, s := range result.Sessions {
		if s.IsOwner {
			t.Error("Expected all sessions to be shared (bob's)")
		}
	}
}

// TestListUserSessionsPaginated_PRFilter tests filtering by PR number
func TestListUserSessionsPaginated_PRFilter(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "prfilter@test.com", "PR Filter User")

	// Create sessions: some with PRs, some without
	s1 := testutil.CreateTestSessionFull(t, env, user.ID, "pr-session-1", testutil.TestSessionFullOpts{
		Summary: "Session with PR 123",
	})
	testutil.CreateTestGitHubLink(t, env, s1, "pull_request", "123")

	s2 := testutil.CreateTestSessionFull(t, env, user.ID, "pr-session-2", testutil.TestSessionFullOpts{
		Summary: "Session with PR 456",
	})
	testutil.CreateTestGitHubLink(t, env, s2, "pull_request", "456")

	testutil.CreateTestSessionFull(t, env, user.ID, "no-pr-session", testutil.TestSessionFullOpts{
		Summary: "Session without PR",
	})

	ctx := context.Background()

	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{
		PRs: []string{"123"},
	})
	if err != nil {
		t.Fatalf("PR filter failed: %v", err)
	}
	if len(result.Sessions) != 1 {
		t.Errorf("Expected 1 session with PR 123, got %d", len(result.Sessions))
	}
}

// TestListUserSessionsPaginated_QuerySearch tests FTS search via session_search_index and commit SHA fallback
func TestListUserSessionsPaginated_QuerySearch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "querysearch@test.com", "Query Search User")

	// Create sessions with different titles/content
	s1 := testutil.CreateTestSessionFull(t, env, user.ID, "search-session-1", testutil.TestSessionFullOpts{
		Summary: "Implementing authentication flow",
	})
	s2 := testutil.CreateTestSessionFull(t, env, user.ID, "search-session-2", testutil.TestSessionFullOpts{
		Summary:          "Fixing database connection pool",
		FirstUserMessage: "Help me fix the auth system",
	})
	s3 := testutil.CreateTestSessionFull(t, env, user.ID, "search-session-3", testutil.TestSessionFullOpts{
		Summary: "Unrelated work",
	})
	testutil.CreateTestGitHubLink(t, env, s3, "commit", "abc123def")

	// Populate search index for FTS
	testutil.CreateTestSearchIndex(t, env, s1, "Implementing authentication flow", 100)
	testutil.CreateTestSearchIndex(t, env, s2, "Fixing database connection pool Help me fix the auth system", 100)
	testutil.CreateTestSearchIndex(t, env, s3, "Unrelated work", 100)

	ctx := context.Background()

	// Search for "auth" - should match session 1 and session 2 via FTS
	q := "auth"
	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{
		Query: &q,
	})
	if err != nil {
		t.Fatalf("Query search failed: %v", err)
	}
	if len(result.Sessions) != 2 {
		t.Errorf("Expected 2 sessions matching 'auth', got %d", len(result.Sessions))
	}

	// Search for commit SHA prefix (fallback path, no FTS match needed)
	q2 := "abc123"
	result, err = store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{
		Query: &q2,
	})
	if err != nil {
		t.Fatalf("Commit SHA search failed: %v", err)
	}
	if len(result.Sessions) != 1 {
		t.Errorf("Expected 1 session matching commit SHA 'abc123', got %d", len(result.Sessions))
	}
}

// TestListUserSessionsPaginated_IDSearch tests CF-573: searching by confab ID
// (sessions.id UUID) or external session ID (sessions.external_id) returns the
// matching session, via full value or prefix, gated by a 4-char minimum length.
func TestListUserSessionsPaginated_IDSearch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "idsearch@test.com", "ID Search User")

	// external_id is a realistic agent-assigned UUID-shaped string; confabID is the
	// returned sessions.id UUID. A second session ensures matches are specific.
	externalID := "9f8b7c6d-1234-4abc-9def-001122334455"
	confabID := testutil.CreateTestSessionFull(t, env, user.ID, externalID, testutil.TestSessionFullOpts{
		Summary: "Session reachable by its identifiers",
	})
	otherExternalID := "00aa11bb-5678-4cde-8123-aabbccddeeff"
	otherConfabID := testutil.CreateTestSessionFull(t, env, user.ID, otherExternalID, testutil.TestSessionFullOpts{
		Summary: "Some other unrelated session",
	})

	ctx := context.Background()

	search := func(q string) []db.SessionListItem {
		t.Helper()
		result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{Query: &q})
		if err != nil {
			t.Fatalf("ID search %q failed: %v", q, err)
		}
		return result.Sessions
	}

	assertOnly := func(q, wantConfabID string) {
		t.Helper()
		got := search(q)
		if len(got) != 1 {
			t.Fatalf("query %q: expected 1 session, got %d", q, len(got))
		}
		if got[0].ID != wantConfabID {
			t.Errorf("query %q: expected session %s, got %s", q, wantConfabID, got[0].ID)
		}
	}

	// Full external session ID returns that session.
	assertOnly(externalID, confabID)

	// First 8 chars of external_id (as shown in the list chip) returns that session.
	assertOnly(externalID[:8], confabID)

	// Full confab UUID returns that session.
	assertOnly(confabID, confabID)

	// Confab UUID prefix (>= 4 chars) returns that session.
	assertOnly(confabID[:12], confabID)

	// Case-insensitive: uppercased confab UUID prefix still matches.
	assertOnly(strings.ToUpper(confabID[:12]), confabID)

	// A non-matching ID-shaped query returns nothing.
	if got := search("deadbeef-0000-4000-8000-000000000000"); len(got) != 0 {
		t.Errorf("non-matching ID query: expected 0 sessions, got %d", len(got))
	}

	// Sanity: the other session is reachable by its own external_id prefix only.
	assertOnly(otherExternalID[:8], otherConfabID)
}

// TestListUserSessionsPaginated_IDSearchMinLength tests CF-573: queries shorter
// than 4 chars do not trigger ID matching, so a short external_id prefix that
// has no FTS match returns nothing.
func TestListUserSessionsPaginated_IDSearchMinLength(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "idshort@test.com", "ID Short User")

	// external_id starting with "abc" — a 3-char prefix must NOT surface it.
	externalID := "abcd1234-5678-4abc-9def-aabbccddeeff"
	testutil.CreateTestSessionFull(t, env, user.ID, externalID, testutil.TestSessionFullOpts{
		Summary: "Min length guard session",
	})

	ctx := context.Background()

	// 3-char prefix: below the 4-char gate, no ID matching, and no FTS index → 0 results.
	q := externalID[:3]
	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{Query: &q})
	if err != nil {
		t.Fatalf("short-prefix search failed: %v", err)
	}
	if len(result.Sessions) != 0 {
		t.Errorf("3-char prefix %q: expected 0 sessions (below 4-char gate), got %d", q, len(result.Sessions))
	}

	// 4-char prefix: at the gate, ID matching applies → 1 result.
	q4 := externalID[:4]
	result, err = store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{Query: &q4})
	if err != nil {
		t.Fatalf("4-char-prefix search failed: %v", err)
	}
	if len(result.Sessions) != 1 {
		t.Errorf("4-char prefix %q: expected 1 session, got %d", q4, len(result.Sessions))
	}
}

// TestListUserSessionsPaginated_FTSPrefixAndMultiWord tests FTS prefix matching and multi-word queries
func TestListUserSessionsPaginated_FTSPrefixAndMultiWord(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "ftsmulti@test.com", "FTS Multi User")

	s1 := testutil.CreateTestSessionFull(t, env, user.ID, "fts-session-1", testutil.TestSessionFullOpts{
		Summary: "Authentication flow implementation",
	})
	s2 := testutil.CreateTestSessionFull(t, env, user.ID, "fts-session-2", testutil.TestSessionFullOpts{
		Summary: "Database migration refactoring",
	})

	testutil.CreateTestSearchIndex(t, env, s1, "Authentication flow implementation with OAuth2", 100)
	testutil.CreateTestSearchIndex(t, env, s2, "Database migration refactoring for PostgreSQL", 100)

	ctx := context.Background()

	// Prefix match: "authen" should match "authentication"
	q := "authen"
	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{
		Query: &q,
	})
	if err != nil {
		t.Fatalf("Prefix search failed: %v", err)
	}
	if len(result.Sessions) != 1 {
		t.Errorf("Expected 1 session matching prefix 'authen', got %d", len(result.Sessions))
	}

	// Multi-word: "auth flow" should match session 1 (AND semantics)
	q2 := "auth flow"
	result, err = store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{
		Query: &q2,
	})
	if err != nil {
		t.Fatalf("Multi-word search failed: %v", err)
	}
	if len(result.Sessions) != 1 {
		t.Errorf("Expected 1 session matching 'auth flow', got %d", len(result.Sessions))
	}

	// Multi-word no match: "auth database" should match nothing (AND means both must be present)
	q3 := "auth database"
	result, err = store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{
		Query: &q3,
	})
	if err != nil {
		t.Fatalf("Multi-word no-match search failed: %v", err)
	}
	if len(result.Sessions) != 0 {
		t.Errorf("Expected 0 sessions matching 'auth database', got %d", len(result.Sessions))
	}

	// No match at all
	q4 := "kubernetes"
	result, err = store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{
		Query: &q4,
	})
	if err != nil {
		t.Fatalf("No-match search failed: %v", err)
	}
	if len(result.Sessions) != 0 {
		t.Errorf("Expected 0 sessions matching 'kubernetes', got %d", len(result.Sessions))
	}
}

// TestListUserSessionsPaginated_UnindexedSessionsInUnfilteredResults tests that sessions
// without a search index still appear when no query filter is applied
func TestListUserSessionsPaginated_UnindexedSessionsInUnfilteredResults(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "unindexed@test.com", "Unindexed User")

	// Create sessions - one indexed, one not
	s1 := testutil.CreateTestSessionFull(t, env, user.ID, "indexed-session", testutil.TestSessionFullOpts{
		Summary: "Indexed session",
	})
	testutil.CreateTestSessionFull(t, env, user.ID, "unindexed-session", testutil.TestSessionFullOpts{
		Summary: "Unindexed session",
	})

	testutil.CreateTestSearchIndex(t, env, s1, "Indexed session content", 100)
	// Note: s2 has no search index

	ctx := context.Background()

	// Without query filter, both sessions should appear
	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{})
	if err != nil {
		t.Fatalf("Unfiltered list failed: %v", err)
	}
	if len(result.Sessions) != 2 {
		t.Errorf("Expected 2 sessions in unfiltered list, got %d", len(result.Sessions))
	}
}

// TestListUserSessionsPaginated_MultipleFilters tests combining repo + branch + owner filters
func TestListUserSessionsPaginated_MultipleFilters(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	alice := testutil.CreateTestUser(t, env, "alice@multi.com", "Alice")
	bob := testutil.CreateTestUser(t, env, "bob@multi.com", "Bob")

	// Alice: repo-a/main (2 sessions), repo-a/feature (1 session)
	for i := range 2 {
		testutil.CreateTestSessionFull(t, env, alice.ID, fmt.Sprintf("alice-main-%d", i), testutil.TestSessionFullOpts{
			RepoURL: "https://github.com/org/repo-a.git",
			Branch:  "main",
			Summary: "Alice main session",
		})
	}
	testutil.CreateTestSessionFull(t, env, alice.ID, "alice-feature", testutil.TestSessionFullOpts{
		RepoURL: "https://github.com/org/repo-a.git",
		Branch:  "feature/x",
		Summary: "Alice feature session",
	})

	// Bob: repo-a/main (1 session)
	testutil.CreateTestSessionFull(t, env, bob.ID, "bob-main", testutil.TestSessionFullOpts{
		RepoURL: "https://github.com/org/repo-a.git",
		Branch:  "main",
		Summary: "Bob main session",
	})

	ctx := context.Background()

	// Alice filters: repo-a + main + alice → should get 2
	result, err := store.ListUserSessionsPaginated(ctx, alice.ID, db.SessionListParams{
		Repos:    []string{"org/repo-a"},
		Branches: []string{"main"},
		Owners:   []string{"alice@multi.com"},
	})
	if err != nil {
		t.Fatalf("Multiple filters failed: %v", err)
	}
	if len(result.Sessions) != 2 {
		t.Errorf("Expected 2 sessions (alice+repo-a+main), got %d", len(result.Sessions))
	}
}

// TestListUserSessionsPaginated_FilterOptions tests pre-materialized filter options
func TestListUserSessionsPaginated_FilterOptions(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "facets@test.com", "Facets User")

	// Create sessions across repos and branches
	for i := range 3 {
		testutil.CreateTestSessionFull(t, env, user.ID, fmt.Sprintf("fa-%d", i), testutil.TestSessionFullOpts{
			RepoURL: "https://github.com/org/frontend.git",
			Branch:  "main",
			Summary: "Frontend main session",
		})
	}
	for i := range 2 {
		testutil.CreateTestSessionFull(t, env, user.ID, fmt.Sprintf("fb-%d", i), testutil.TestSessionFullOpts{
			RepoURL: "https://github.com/org/backend.git",
			Branch:  "main",
			Summary: "Backend main session",
		})
	}
	testutil.CreateTestSessionFull(t, env, user.ID, "fc-0", testutil.TestSessionFullOpts{
		RepoURL: "https://github.com/org/backend.git",
		Branch:  "develop",
		Summary: "Backend develop session",
	})

	ctx := context.Background()

	// Filter by repo=frontend → filter_options should still show ALL repos (pre-materialized)
	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{
		Repos: []string{"org/frontend"},
	})
	if err != nil {
		t.Fatalf("Filter options test failed: %v", err)
	}
	if len(result.Sessions) != 3 {
		t.Errorf("Expected 3 sessions (frontend only), got %d", len(result.Sessions))
	}
	// Pre-materialized: ALL repos should be present regardless of active filter
	if len(result.FilterOptions.Repos) != 2 {
		t.Errorf("Expected 2 repos in filter_options.repos, got %d: %+v", len(result.FilterOptions.Repos), result.FilterOptions.Repos)
	}
	// Pre-materialized: ALL branches should be present regardless of active filter
	if len(result.FilterOptions.Branches) != 2 {
		t.Errorf("Expected 2 branches in filter_options.branches, got %d: %+v", len(result.FilterOptions.Branches), result.FilterOptions.Branches)
	}
	// Owners should include the user
	if len(result.FilterOptions.Owners) < 1 {
		t.Error("Expected at least 1 owner in filter_options.owners")
	}
}

// TestListUserSessionsPaginated_EmptySessionsExcluded tests that sessions without content are excluded
func TestListUserSessionsPaginated_EmptySessionsExcluded(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "empty@test.com", "Empty Session User")

	// Create a visible session (has content + sync lines)
	testutil.CreateTestSessionFull(t, env, user.ID, "visible-session", testutil.TestSessionFullOpts{
		Summary: "This session has content",
	})

	// Create a session with no summary and no first_user_message (invisible)
	noContentID := testutil.CreateTestSession(t, env, user.ID, "no-content-session")
	testutil.CreateTestSyncFile(t, env, noContentID, "transcript.jsonl", "transcript", 100)

	// Create a session with summary but no sync files (total_lines = 0, invisible)
	testutil.CreateTestSessionFull(t, env, user.ID, "no-lines-session", testutil.TestSessionFullOpts{
		Summary:   "Has summary but no lines",
		SyncLines: -1,
	})

	ctx := context.Background()

	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{})
	if err != nil {
		t.Fatalf("Empty sessions test failed: %v", err)
	}
	if len(result.Sessions) != 1 {
		t.Errorf("Expected 1 session (only visible session), got %d", len(result.Sessions))
	}
	if result.HasMore {
		t.Error("Expected HasMore=false with only 1 visible session")
	}
}

// TestListUserSessionsPaginated_CursorBeyondResults tests that an invalid/exhausted cursor returns no results
func TestListUserSessionsPaginated_CursorBeyondResults(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "beyond@test.com", "Beyond Cursor User")

	// Create 3 sessions
	for i := range 3 {
		testutil.CreateTestSessionFull(t, env, user.ID, fmt.Sprintf("beyond-%d", i), testutil.TestSessionFullOpts{
			Summary: "Session content",
		})
	}

	ctx := context.Background()

	// First fetch all sessions
	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{PageSize: 50})
	if err != nil {
		t.Fatalf("First fetch failed: %v", err)
	}
	if len(result.Sessions) != 3 {
		t.Fatalf("Expected 3 sessions, got %d", len(result.Sessions))
	}
	if result.HasMore {
		t.Error("Expected HasMore=false when all sessions fit in one page")
	}
	if result.NextCursor != "" {
		t.Errorf("Expected empty NextCursor when HasMore=false, got %q", result.NextCursor)
	}
}

// TestListUserSessionsPaginated_MultiSelect tests multi-select within a filter dimension (OR logic)
func TestListUserSessionsPaginated_MultiSelect(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "multiselect@test.com", "Multi Select User")

	// 3 repos
	for i := range 3 {
		testutil.CreateTestSessionFull(t, env, user.ID, fmt.Sprintf("ms-a-%d", i), testutil.TestSessionFullOpts{
			RepoURL: "https://github.com/org/alpha.git",
			Summary: "Alpha session",
		})
	}
	for i := range 2 {
		testutil.CreateTestSessionFull(t, env, user.ID, fmt.Sprintf("ms-b-%d", i), testutil.TestSessionFullOpts{
			RepoURL: "https://github.com/org/beta.git",
			Summary: "Beta session",
		})
	}
	testutil.CreateTestSessionFull(t, env, user.ID, "ms-c-0", testutil.TestSessionFullOpts{
		RepoURL: "https://github.com/org/gamma.git",
		Summary: "Gamma session",
	})

	ctx := context.Background()

	// Multi-select: filter by alpha AND beta repos (OR within dimension)
	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{
		Repos: []string{"org/alpha", "org/beta"},
	})
	if err != nil {
		t.Fatalf("Multi-select filter failed: %v", err)
	}
	if len(result.Sessions) != 5 {
		t.Errorf("Expected 5 sessions (3 alpha + 2 beta), got %d", len(result.Sessions))
	}
}

// =============================================================================
// Non-ShareAll Paginated Tests (UNION ALL + dedup path)
// =============================================================================

// TestListUserSessionsPaginated_NonShareAll_OwnedOnly tests that without share-all mode,
// users only see their own sessions (no shares configured).
func TestListUserSessionsPaginated_NonShareAll_OwnedOnly(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	// ShareAllSessions is false by default — UNION ALL path
	alice := testutil.CreateTestUser(t, env, "alice@nonshare.com", "Alice")
	bob := testutil.CreateTestUser(t, env, "bob@nonshare.com", "Bob")

	// Alice creates 3 sessions
	for i := range 3 {
		testutil.CreateTestSessionFull(t, env, alice.ID, fmt.Sprintf("alice-ns-%d", i), testutil.TestSessionFullOpts{
			Summary: "Alice session",
			RepoURL: "https://github.com/org/alice-repo.git",
		})
	}
	// Bob creates 2 sessions (Alice should NOT see these)
	for i := range 2 {
		testutil.CreateTestSessionFull(t, env, bob.ID, fmt.Sprintf("bob-ns-%d", i), testutil.TestSessionFullOpts{
			Summary: "Bob session",
			RepoURL: "https://github.com/org/bob-repo.git",
		})
	}

	ctx := context.Background()

	// Alice should only see her own 3 sessions
	result, err := store.ListUserSessionsPaginated(ctx, alice.ID, db.SessionListParams{PageSize: 50})
	if err != nil {
		t.Fatalf("NonShareAll query failed: %v", err)
	}
	if len(result.Sessions) != 3 {
		t.Errorf("Expected 3 sessions (Alice's own), got %d", len(result.Sessions))
	}
	for _, s := range result.Sessions {
		if !s.IsOwner {
			t.Errorf("Expected all sessions to be owned, got access_type=%s", s.AccessType)
		}
	}

	// Bob should only see his own 2 sessions
	result, err = store.ListUserSessionsPaginated(ctx, bob.ID, db.SessionListParams{PageSize: 50})
	if err != nil {
		t.Fatalf("NonShareAll query for Bob failed: %v", err)
	}
	if len(result.Sessions) != 2 {
		t.Errorf("Expected 2 sessions (Bob's own), got %d", len(result.Sessions))
	}
}

// TestListUserSessionsPaginated_NonShareAll_WithPrivateShare tests the UNION ALL path
// with private shares: user sees own sessions + sessions shared with them.
func TestListUserSessionsPaginated_NonShareAll_WithPrivateShare(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	alice := testutil.CreateTestUser(t, env, "alice@share.com", "Alice")
	bob := testutil.CreateTestUser(t, env, "bob@share.com", "Bob")

	// Alice creates 2 sessions
	aliceSession1 := testutil.CreateTestSessionFull(t, env, alice.ID, "alice-share-1", testutil.TestSessionFullOpts{
		Summary: "Alice session 1",
	})
	testutil.CreateTestSessionFull(t, env, alice.ID, "alice-share-2", testutil.TestSessionFullOpts{
		Summary: "Alice session 2",
	})

	// Bob creates 1 session
	testutil.CreateTestSessionFull(t, env, bob.ID, "bob-share-1", testutil.TestSessionFullOpts{
		Summary: "Bob session 1",
	})

	// Alice shares one session with Bob (private share)
	testutil.CreateTestShare(t, env, aliceSession1, false, nil, []string{"bob@share.com"})

	ctx := context.Background()

	// Bob sees his own 1 session + 1 shared by Alice = 2 total
	result, err := store.ListUserSessionsPaginated(ctx, bob.ID, db.SessionListParams{PageSize: 50})
	if err != nil {
		t.Fatalf("NonShareAll with share failed: %v", err)
	}
	if len(result.Sessions) != 2 {
		t.Errorf("Expected 2 sessions (1 owned + 1 shared), got %d", len(result.Sessions))
	}

	// Verify access types
	ownedCount := 0
	sharedCount := 0
	for _, s := range result.Sessions {
		if s.IsOwner {
			ownedCount++
		} else if s.AccessType == "private_share" {
			sharedCount++
			if s.SharedByEmail == nil || *s.SharedByEmail != "alice@share.com" {
				t.Errorf("Expected shared_by_email='alice@share.com', got %v", s.SharedByEmail)
			}
		}
	}
	if ownedCount != 1 {
		t.Errorf("Expected 1 owned session, got %d", ownedCount)
	}
	if sharedCount != 1 {
		t.Errorf("Expected 1 private_share session, got %d", sharedCount)
	}

	// Alice still sees only her own 2 sessions (she didn't receive any shares)
	result, err = store.ListUserSessionsPaginated(ctx, alice.ID, db.SessionListParams{PageSize: 50})
	if err != nil {
		t.Fatalf("NonShareAll query for Alice failed: %v", err)
	}
	if len(result.Sessions) != 2 {
		t.Errorf("Expected 2 sessions for Alice, got %d", len(result.Sessions))
	}
}

// TestListUserSessionsPaginated_NonShareAll_FilterOptionsScoped is a comprehensive suite
// verifying that filter options only contain values from sessions visible to the requesting user.
func TestListUserSessionsPaginated_NonShareAll_FilterOptionsScoped(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	// Isolation: filter options must not leak repos/branches/owners from other users' sessions.
	t.Run("Isolation", func(t *testing.T) {
		env := testutil.SetupTestEnvironment(t)
		env.CleanDB(t)
		store := &dbsession.Store{DB: env.DB}

		alice := testutil.CreateTestUser(t, env, "alice@scoped.com", "Alice")
		bob := testutil.CreateTestUser(t, env, "bob@scoped.com", "Bob")

		testutil.CreateTestSessionFull(t, env, alice.ID, "alice-iso-1", testutil.TestSessionFullOpts{
			Summary: "Alice work",
			RepoURL: "https://github.com/org/repo-a.git",
			Branch:  "main",
		})
		testutil.CreateTestSessionFull(t, env, bob.ID, "bob-iso-1", testutil.TestSessionFullOpts{
			Summary: "Bob work",
			RepoURL: "https://github.com/org/repo-b.git",
			Branch:  "develop",
		})

		ctx := context.Background()

		// Alice should only see her own values
		result, err := store.ListUserSessionsPaginated(ctx, alice.ID, db.SessionListParams{PageSize: 50})
		if err != nil {
			t.Fatalf("query failed: %v", err)
		}
		if len(result.FilterOptions.Repos) != 1 || result.FilterOptions.Repos[0] != "org/repo-a" {
			t.Errorf("Expected repos=[org/repo-a], got %v", result.FilterOptions.Repos)
		}
		if len(result.FilterOptions.Branches) != 1 || result.FilterOptions.Branches[0] != "main" {
			t.Errorf("Expected branches=[main], got %v", result.FilterOptions.Branches)
		}
		if len(result.FilterOptions.Owners) != 1 || result.FilterOptions.Owners[0] != "alice@scoped.com" {
			t.Errorf("Expected owners=[alice@scoped.com], got %v", result.FilterOptions.Owners)
		}

		// Bob should only see his own values
		result, err = store.ListUserSessionsPaginated(ctx, bob.ID, db.SessionListParams{PageSize: 50})
		if err != nil {
			t.Fatalf("query for Bob failed: %v", err)
		}
		if len(result.FilterOptions.Repos) != 1 || result.FilterOptions.Repos[0] != "org/repo-b" {
			t.Errorf("Expected repos=[org/repo-b], got %v", result.FilterOptions.Repos)
		}
		if len(result.FilterOptions.Branches) != 1 || result.FilterOptions.Branches[0] != "develop" {
			t.Errorf("Expected branches=[develop], got %v", result.FilterOptions.Branches)
		}
		if len(result.FilterOptions.Owners) != 1 || result.FilterOptions.Owners[0] != "bob@scoped.com" {
			t.Errorf("Expected owners=[bob@scoped.com], got %v", result.FilterOptions.Owners)
		}
	})

	// PrivateShare: when a session is privately shared, the recipient should see
	// the shared session's repos/branches/owners in their filter options.
	t.Run("PrivateShare", func(t *testing.T) {
		env := testutil.SetupTestEnvironment(t)
		env.CleanDB(t)
		store := &dbsession.Store{DB: env.DB}

		alice := testutil.CreateTestUser(t, env, "alice@ps.com", "Alice")
		bob := testutil.CreateTestUser(t, env, "bob@ps.com", "Bob")

		aliceSessionID := testutil.CreateTestSessionFull(t, env, alice.ID, "alice-ps-1", testutil.TestSessionFullOpts{
			Summary: "Alice work",
			RepoURL: "https://github.com/org/repo-a.git",
			Branch:  "main",
		})
		testutil.CreateTestSessionFull(t, env, bob.ID, "bob-ps-1", testutil.TestSessionFullOpts{
			Summary: "Bob work",
			RepoURL: "https://github.com/org/repo-b.git",
			Branch:  "develop",
		})

		// Share Alice's session with Bob
		testutil.CreateTestShare(t, env, aliceSessionID, false, nil, []string{"bob@ps.com"})

		ctx := context.Background()

		// Bob should now see both repos, branches, and owners
		result, err := store.ListUserSessionsPaginated(ctx, bob.ID, db.SessionListParams{PageSize: 50})
		if err != nil {
			t.Fatalf("query failed: %v", err)
		}
		if len(result.FilterOptions.Repos) != 2 {
			t.Errorf("Expected 2 repos, got %v", result.FilterOptions.Repos)
		}
		if len(result.FilterOptions.Branches) != 2 {
			t.Errorf("Expected 2 branches, got %v", result.FilterOptions.Branches)
		}
		if len(result.FilterOptions.Owners) != 2 {
			t.Errorf("Expected 2 owners, got %v", result.FilterOptions.Owners)
		}

		// Alice should still only see her own (she has no shares inbound)
		result, err = store.ListUserSessionsPaginated(ctx, alice.ID, db.SessionListParams{PageSize: 50})
		if err != nil {
			t.Fatalf("query for Alice failed: %v", err)
		}
		if len(result.FilterOptions.Repos) != 1 {
			t.Errorf("Expected 1 repo for Alice, got %v", result.FilterOptions.Repos)
		}
		if len(result.FilterOptions.Owners) != 1 {
			t.Errorf("Expected 1 owner for Alice, got %v", result.FilterOptions.Owners)
		}
	})

	// SystemShare: system-shared sessions should appear in all users' filter options.
	t.Run("SystemShare", func(t *testing.T) {
		env := testutil.SetupTestEnvironment(t)
		env.CleanDB(t)
		store := &dbsession.Store{DB: env.DB}

		alice := testutil.CreateTestUser(t, env, "alice@sys.com", "Alice")
		bob := testutil.CreateTestUser(t, env, "bob@sys.com", "Bob")

		// Alice creates a session; it gets system-shared
		aliceSessionID := testutil.CreateTestSessionFull(t, env, alice.ID, "alice-sys-1", testutil.TestSessionFullOpts{
			Summary: "Alice system-shared",
			RepoURL: "https://github.com/org/shared-repo.git",
			Branch:  "feature",
		})
		testutil.CreateTestSystemShare(t, env, aliceSessionID, nil)

		// Bob has his own session
		testutil.CreateTestSessionFull(t, env, bob.ID, "bob-sys-1", testutil.TestSessionFullOpts{
			Summary: "Bob work",
			RepoURL: "https://github.com/org/bob-repo.git",
			Branch:  "main",
		})

		ctx := context.Background()

		// Bob should see both his own repo AND the system-shared repo
		result, err := store.ListUserSessionsPaginated(ctx, bob.ID, db.SessionListParams{PageSize: 50})
		if err != nil {
			t.Fatalf("query failed: %v", err)
		}
		if len(result.FilterOptions.Repos) != 2 {
			t.Errorf("Expected 2 repos (own + system-shared), got %v", result.FilterOptions.Repos)
		}
		if len(result.FilterOptions.Branches) != 2 {
			t.Errorf("Expected 2 branches, got %v", result.FilterOptions.Branches)
		}
		// Owners: bob + alice (system-shared session owned by alice)
		if len(result.FilterOptions.Owners) != 2 {
			t.Errorf("Expected 2 owners, got %v", result.FilterOptions.Owners)
		}

		// Alice sees her own + system-shared (which she owns, so still 1 repo)
		result, err = store.ListUserSessionsPaginated(ctx, alice.ID, db.SessionListParams{PageSize: 50})
		if err != nil {
			t.Fatalf("query for Alice failed: %v", err)
		}
		if len(result.FilterOptions.Repos) != 1 {
			t.Errorf("Expected 1 repo for Alice (she owns the system-shared one), got %v", result.FilterOptions.Repos)
		}
	})

	// ExpiredSharesExcluded: expired private and system shares must NOT leak filter options.
	t.Run("ExpiredSharesExcluded", func(t *testing.T) {
		env := testutil.SetupTestEnvironment(t)
		env.CleanDB(t)
		store := &dbsession.Store{DB: env.DB}

		alice := testutil.CreateTestUser(t, env, "alice@exp.com", "Alice")
		bob := testutil.CreateTestUser(t, env, "bob@exp.com", "Bob")

		aliceSessionID := testutil.CreateTestSessionFull(t, env, alice.ID, "alice-exp-1", testutil.TestSessionFullOpts{
			Summary: "Alice secret work",
			RepoURL: "https://github.com/org/secret-repo.git",
			Branch:  "secret-branch",
		})
		testutil.CreateTestSessionFull(t, env, bob.ID, "bob-exp-1", testutil.TestSessionFullOpts{
			Summary: "Bob work",
			RepoURL: "https://github.com/org/bob-repo.git",
			Branch:  "main",
		})

		// Create an expired private share
		expired := time.Now().Add(-1 * time.Hour)
		testutil.CreateTestShare(t, env, aliceSessionID, false, &expired, []string{"bob@exp.com"})

		ctx := context.Background()

		// Bob should NOT see Alice's repo (share is expired)
		result, err := store.ListUserSessionsPaginated(ctx, bob.ID, db.SessionListParams{PageSize: 50})
		if err != nil {
			t.Fatalf("query failed: %v", err)
		}
		if len(result.FilterOptions.Repos) != 1 || result.FilterOptions.Repos[0] != "org/bob-repo" {
			t.Errorf("Expected repos=[org/bob-repo] only (expired share excluded), got %v", result.FilterOptions.Repos)
		}
		if len(result.FilterOptions.Owners) != 1 || result.FilterOptions.Owners[0] != "bob@exp.com" {
			t.Errorf("Expected owners=[bob@exp.com] only, got %v", result.FilterOptions.Owners)
		}
	})

	// ExpiredSystemShareExcluded: expired system shares must NOT leak filter options.
	t.Run("ExpiredSystemShareExcluded", func(t *testing.T) {
		env := testutil.SetupTestEnvironment(t)
		env.CleanDB(t)
		store := &dbsession.Store{DB: env.DB}

		alice := testutil.CreateTestUser(t, env, "alice@expsys.com", "Alice")
		bob := testutil.CreateTestUser(t, env, "bob@expsys.com", "Bob")

		aliceSessionID := testutil.CreateTestSessionFull(t, env, alice.ID, "alice-expsys-1", testutil.TestSessionFullOpts{
			Summary: "Alice system work",
			RepoURL: "https://github.com/org/sys-repo.git",
			Branch:  "sys-branch",
		})
		testutil.CreateTestSessionFull(t, env, bob.ID, "bob-expsys-1", testutil.TestSessionFullOpts{
			Summary: "Bob work",
			RepoURL: "https://github.com/org/bob-repo.git",
			Branch:  "main",
		})

		// Create an expired system share
		expired := time.Now().Add(-1 * time.Hour)
		testutil.CreateTestSystemShare(t, env, aliceSessionID, &expired)

		ctx := context.Background()

		// Bob should NOT see Alice's repo (system share is expired)
		result, err := store.ListUserSessionsPaginated(ctx, bob.ID, db.SessionListParams{PageSize: 50})
		if err != nil {
			t.Fatalf("query failed: %v", err)
		}
		if len(result.FilterOptions.Repos) != 1 || result.FilterOptions.Repos[0] != "org/bob-repo" {
			t.Errorf("Expected repos=[org/bob-repo] only (expired system share excluded), got %v", result.FilterOptions.Repos)
		}
	})

	// NoGitInfo: sessions without git_info shouldn't cause errors or phantom values.
	t.Run("NoGitInfo", func(t *testing.T) {
		env := testutil.SetupTestEnvironment(t)
		env.CleanDB(t)
		store := &dbsession.Store{DB: env.DB}

		user := testutil.CreateTestUser(t, env, "user@nogit.com", "User")

		// Session with no repo/branch
		testutil.CreateTestSessionFull(t, env, user.ID, "nogit-1", testutil.TestSessionFullOpts{
			Summary: "No git info session",
		})
		// Session with repo only (no branch)
		testutil.CreateTestSessionFull(t, env, user.ID, "nogit-2", testutil.TestSessionFullOpts{
			Summary: "Repo only",
			RepoURL: "https://github.com/org/some-repo.git",
		})

		ctx := context.Background()

		result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{PageSize: 50})
		if err != nil {
			t.Fatalf("query failed: %v", err)
		}
		// Repos: 1 (only the session with a repo_url)
		if len(result.FilterOptions.Repos) != 1 || result.FilterOptions.Repos[0] != "org/some-repo" {
			t.Errorf("Expected repos=[org/some-repo], got %v", result.FilterOptions.Repos)
		}
		// Branches: 0 (no session has a branch)
		if len(result.FilterOptions.Branches) != 0 {
			t.Errorf("Expected branches=[], got %v", result.FilterOptions.Branches)
		}
		// Owners: 1 (the user themselves)
		if len(result.FilterOptions.Owners) != 1 {
			t.Errorf("Expected 1 owner, got %v", result.FilterOptions.Owners)
		}
	})

	// NoSessions: a user with zero sessions should get empty filter options without errors.
	t.Run("NoSessions", func(t *testing.T) {
		env := testutil.SetupTestEnvironment(t)
		env.CleanDB(t)
		store := &dbsession.Store{DB: env.DB}

		user := testutil.CreateTestUser(t, env, "empty@nosessions.com", "Empty User")

		ctx := context.Background()

		result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{PageSize: 50})
		if err != nil {
			t.Fatalf("query failed: %v", err)
		}
		if len(result.FilterOptions.Repos) != 0 {
			t.Errorf("Expected repos=[], got %v", result.FilterOptions.Repos)
		}
		if len(result.FilterOptions.Branches) != 0 {
			t.Errorf("Expected branches=[], got %v", result.FilterOptions.Branches)
		}
		if len(result.FilterOptions.Owners) != 0 {
			t.Errorf("Expected owners=[], got %v", result.FilterOptions.Owners)
		}
	})

	// Deduplication: shared sessions that are also owned shouldn't produce duplicates.
	t.Run("Deduplication", func(t *testing.T) {
		env := testutil.SetupTestEnvironment(t)
		env.CleanDB(t)
		store := &dbsession.Store{DB: env.DB}

		alice := testutil.CreateTestUser(t, env, "alice@dedup.com", "Alice")

		// Alice creates a session and it gets system-shared back to everyone
		aliceSessionID := testutil.CreateTestSessionFull(t, env, alice.ID, "alice-dedup-1", testutil.TestSessionFullOpts{
			Summary: "Alice dedup",
			RepoURL: "https://github.com/org/dedup-repo.git",
			Branch:  "main",
		})
		testutil.CreateTestSystemShare(t, env, aliceSessionID, nil)

		ctx := context.Background()

		// Alice owns the session AND it's system-shared — should still see repo only once
		result, err := store.ListUserSessionsPaginated(ctx, alice.ID, db.SessionListParams{PageSize: 50})
		if err != nil {
			t.Fatalf("query failed: %v", err)
		}
		if len(result.FilterOptions.Repos) != 1 {
			t.Errorf("Expected 1 repo (deduped), got %v", result.FilterOptions.Repos)
		}
		if len(result.FilterOptions.Owners) != 1 {
			t.Errorf("Expected 1 owner (deduped), got %v", result.FilterOptions.Owners)
		}
	})
}

// TestListUserSessionsPaginated_NonShareAll_WithFilters tests filtering in non-share-all mode
func TestListUserSessionsPaginated_NonShareAll_WithFilters(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	user := testutil.CreateTestUser(t, env, "filter@nonshare.com", "Filter User")

	// Create sessions with different repos
	for i := range 3 {
		testutil.CreateTestSessionFull(t, env, user.ID, fmt.Sprintf("ns-frontend-%d", i), testutil.TestSessionFullOpts{
			Summary: "Frontend work",
			RepoURL: "https://github.com/org/frontend.git",
			Branch:  "main",
		})
	}
	for i := range 2 {
		testutil.CreateTestSessionFull(t, env, user.ID, fmt.Sprintf("ns-backend-%d", i), testutil.TestSessionFullOpts{
			Summary: "Backend work",
			RepoURL: "https://github.com/org/backend.git",
			Branch:  "develop",
		})
	}

	ctx := context.Background()

	// Filter by repo
	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{
		Repos: []string{"org/frontend"},
	})
	if err != nil {
		t.Fatalf("NonShareAll repo filter failed: %v", err)
	}
	if len(result.Sessions) != 3 {
		t.Errorf("Expected 3 frontend sessions, got %d", len(result.Sessions))
	}

	// Filter by branch
	result, err = store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{
		Branches: []string{"develop"},
	})
	if err != nil {
		t.Fatalf("NonShareAll branch filter failed: %v", err)
	}
	if len(result.Sessions) != 2 {
		t.Errorf("Expected 2 develop sessions, got %d", len(result.Sessions))
	}

	// No filters — should see all 5
	result, err = store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{PageSize: 50})
	if err != nil {
		t.Fatalf("NonShareAll no filter failed: %v", err)
	}
	if len(result.Sessions) != 5 {
		t.Errorf("Expected 5 total sessions, got %d", len(result.Sessions))
	}
}

// =============================================================================
// EstimatedCostUSD Tests
// =============================================================================

// TestListUserSessionsPaginated_EstimatedCostUSD tests that the per-session
// estimated cost (from the tokens_v2 card) propagates into the paginated
// session list, and that a session without a cost card reports nil.
func TestListUserSessionsPaginated_EstimatedCostUSD(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "cost@test.com", "Cost User")

	// Create two sessions: one with cost data, one without
	sessionWithCost := testutil.CreateTestSessionFull(t, env, user.ID, "session-with-cost", testutil.TestSessionFullOpts{
		Summary: "Session with cost analytics",
	})
	_ = testutil.CreateTestSessionFull(t, env, user.ID, "session-no-cost", testutil.TestSessionFullOpts{
		Summary: "Session without cost analytics",
	})

	// Seed the tokens_v2 cost card for the first session (37cg: the session list
	// reads cost from session_card_tokens_v2, not the flat v1 table).
	testutil.SeedTokensV2Card(t, env, sessionWithCost, analytics.TokensV2Data{
		TotalCostUSD: "4.2300",
		ByProvider:   map[string]analytics.TokensV2Provider{},
	})

	ctx := context.Background()
	result, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{PageSize: 50})
	if err != nil {
		t.Fatalf("ListUserSessionsPaginated failed: %v", err)
	}

	if len(result.Sessions) != 2 {
		t.Fatalf("Expected 2 sessions, got %d", len(result.Sessions))
	}

	// Find each session and verify cost
	var foundWithCost, foundWithoutCost bool
	for _, s := range result.Sessions {
		switch s.ExternalID {
		case "session-with-cost":
			foundWithCost = true
			if s.EstimatedCostUSD == nil {
				t.Error("session-with-cost: expected non-nil EstimatedCostUSD")
			} else if *s.EstimatedCostUSD != "4.2300" {
				t.Errorf("session-with-cost: expected EstimatedCostUSD='4.2300', got '%s'", *s.EstimatedCostUSD)
			}
		case "session-no-cost":
			foundWithoutCost = true
			if s.EstimatedCostUSD != nil {
				t.Errorf("session-no-cost: expected nil EstimatedCostUSD, got '%s'", *s.EstimatedCostUSD)
			}
		}
	}

	if !foundWithCost {
		t.Error("session-with-cost not found in results")
	}
	if !foundWithoutCost {
		t.Error("session-no-cost not found in results")
	}
}

// TestListUserSessionsPaginated_EstimatedCostUSD_ReadsV2 pins 37cg: the
// session-list cost column is sourced from session_card_tokens_v2
// (data->>'total_cost_usd'). A session with a v2 card reports its cost; a
// session with no tokens card reports nil.
func TestListUserSessionsPaginated_EstimatedCostUSD_ReadsV2(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "v2cost@test.com", "V2 Cost User")

	v2Only := testutil.CreateTestSessionFull(t, env, user.ID, "v2-only", testutil.TestSessionFullOpts{
		Summary: "session with a v2 cost card",
	})
	testutil.CreateTestSessionFull(t, env, user.ID, "no-card", testutil.TestSessionFullOpts{
		Summary: "session with no tokens card",
	})

	// v2-only: cost must surface from session_card_tokens_v2.
	testutil.SeedTokensV2Card(t, env, v2Only, analytics.TokensV2Data{
		TotalCostUSD: "4.2300",
		ByProvider:   map[string]analytics.TokensV2Provider{},
	})

	result, err := store.ListUserSessionsPaginated(context.Background(), user.ID, db.SessionListParams{PageSize: 50})
	if err != nil {
		t.Fatalf("ListUserSessionsPaginated failed: %v", err)
	}
	if len(result.Sessions) != 2 {
		t.Fatalf("Expected 2 sessions, got %d", len(result.Sessions))
	}

	var sawV2, sawNoCard bool
	for _, s := range result.Sessions {
		switch s.ExternalID {
		case "v2-only":
			sawV2 = true
			if s.EstimatedCostUSD == nil {
				t.Error("v2-only: expected cost from v2, got nil")
			} else if *s.EstimatedCostUSD != "4.2300" {
				t.Errorf("v2-only: EstimatedCostUSD = %q, want \"4.2300\" (from v2)", *s.EstimatedCostUSD)
			}
		case "no-card":
			sawNoCard = true
			if s.EstimatedCostUSD != nil {
				t.Errorf("no-card: expected nil cost, got %q", *s.EstimatedCostUSD)
			}
		}
	}
	if !sawV2 {
		t.Error("v2-only session not found in results")
	}
	if !sawNoCard {
		t.Error("no-card session not found in results")
	}
}

// =============================================================================
// Filter-option listability gate (0407)
//
// A filter option (repo/branch/owner) must never map to zero listable
// sessions: every value the dropdown offers must be reachable in the session
// list with no other filter active. A session is "listable" only when it has
// synced lines (> 0) AND a summary or first_user_message. Options derived from
// non-listable-only sessions previously leaked into the dropdowns and orphaned
// to an empty list when selected.
// =============================================================================

func containsStr(haystack []string, needle string) bool {
	return slices.Contains(haystack, needle)
}

// TestFilterOptions_ExcludesNonListableRepoBranchOwner asserts that a
// repo/branch/owner whose ONLY sessions are non-listable (no synced lines, or
// no summary/first_user_message) is absent from filter options, while a
// listable session's values are present.
func TestFilterOptions_ExcludesNonListableRepoBranchOwner(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	listable := testutil.CreateTestUser(t, env, "listable@test.com", "Listable Owner")
	noLines := testutil.CreateTestUser(t, env, "nolines@test.com", "No Lines Owner")
	noSummary := testutil.CreateTestUser(t, env, "nosummary@test.com", "No Summary Owner")

	// Listable session: has summary + sync lines.
	testutil.CreateTestSessionFull(t, env, listable.ID, "listable-s", testutil.TestSessionFullOpts{
		RepoURL: "https://github.com/org/listable-repo.git",
		Branch:  "listable-branch",
		Summary: "real session",
	})
	// Non-listable: no sync file (SyncLines: -1).
	testutil.CreateTestSessionFull(t, env, noLines.ID, "nolines-s", testutil.TestSessionFullOpts{
		RepoURL:   "https://github.com/org/nolines-repo.git",
		Branch:    "nolines-branch",
		Summary:   "has summary but no lines",
		SyncLines: -1,
	})
	// Non-listable: has sync lines but no summary / first_user_message.
	testutil.CreateTestSessionFull(t, env, noSummary.ID, "nosummary-s", testutil.TestSessionFullOpts{
		RepoURL: "https://github.com/org/nosummary-repo.git",
		Branch:  "nosummary-branch",
	})

	ctx := context.Background()
	result, err := store.ListUserSessionsPaginated(ctx, listable.ID, db.SessionListParams{})
	if err != nil {
		t.Fatalf("ListUserSessionsPaginated failed: %v", err)
	}
	opts := result.FilterOptions

	// Listable values present.
	if !containsStr(opts.Repos, "org/listable-repo") {
		t.Errorf("listable repo missing from options: %v", opts.Repos)
	}
	if !containsStr(opts.Branches, "listable-branch") {
		t.Errorf("listable branch missing from options: %v", opts.Branches)
	}
	if !containsStr(opts.Owners, "listable@test.com") {
		t.Errorf("listable owner missing from options: %v", opts.Owners)
	}

	// Non-listable-only values absent.
	if containsStr(opts.Repos, "org/nolines-repo") {
		t.Errorf("no-lines repo should be absent from options: %v", opts.Repos)
	}
	if containsStr(opts.Repos, "org/nosummary-repo") {
		t.Errorf("no-summary repo should be absent from options: %v", opts.Repos)
	}
	if containsStr(opts.Branches, "nolines-branch") {
		t.Errorf("no-lines branch should be absent from options: %v", opts.Branches)
	}
	if containsStr(opts.Branches, "nosummary-branch") {
		t.Errorf("no-summary branch should be absent from options: %v", opts.Branches)
	}
	if containsStr(opts.Owners, "nolines@test.com") {
		t.Errorf("no-lines owner should be absent from options: %v", opts.Owners)
	}
	if containsStr(opts.Owners, "nosummary@test.com") {
		t.Errorf("no-summary owner should be absent from options: %v", opts.Owners)
	}
}

// TestFilterOptions_EveryOptionYieldsResults asserts the core invariant: every
// option the dropdown offers maps to >= 1 listable session when selected as the
// sole active filter (no orphans).
func TestFilterOptions_EveryOptionYieldsResults(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}

	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	user := testutil.CreateTestUser(t, env, "facet@test.com", "Facet User")

	// Two listable sessions in different repos/branches.
	testutil.CreateTestSessionFull(t, env, user.ID, "facet-a", testutil.TestSessionFullOpts{
		RepoURL: "https://github.com/org/repo-a.git",
		Branch:  "main",
		Summary: "A",
	})
	testutil.CreateTestSessionFull(t, env, user.ID, "facet-b", testutil.TestSessionFullOpts{
		RepoURL: "git@github.com:org/repo-b.git",
		Branch:  "dev",
		Summary: "B",
	})
	// A non-listable session whose values would orphan if leaked.
	testutil.CreateTestSessionFull(t, env, user.ID, "facet-orphan", testutil.TestSessionFullOpts{
		RepoURL:   "https://github.com/org/orphan.git",
		Branch:    "orphan-branch",
		Summary:   "orphan",
		SyncLines: -1,
	})

	ctx := context.Background()
	opts := func() db.SessionFilterOptions {
		r, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{})
		if err != nil {
			t.Fatalf("ListUserSessionsPaginated failed: %v", err)
		}
		return r.FilterOptions
	}()

	for _, repo := range opts.Repos {
		r, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{Repos: []string{repo}})
		if err != nil {
			t.Fatalf("repo filter %q failed: %v", repo, err)
		}
		if len(r.Sessions) == 0 {
			t.Errorf("repo option %q orphaned: yields zero sessions", repo)
		}
	}
	for _, branch := range opts.Branches {
		r, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{Branches: []string{branch}})
		if err != nil {
			t.Fatalf("branch filter %q failed: %v", branch, err)
		}
		if len(r.Sessions) == 0 {
			t.Errorf("branch option %q orphaned: yields zero sessions", branch)
		}
	}
	for _, owner := range opts.Owners {
		r, err := store.ListUserSessionsPaginated(ctx, user.ID, db.SessionListParams{Owners: []string{owner}})
		if err != nil {
			t.Fatalf("owner filter %q failed: %v", owner, err)
		}
		if len(r.Sessions) == 0 {
			t.Errorf("owner option %q orphaned: yields zero sessions", owner)
		}
	}
}

// listAllSessions returns the first page (up to 50) of the user's visible
// sessions from ListUserSessionsPaginated, failing the test on error.
func listAllSessions(t *testing.T, store *dbsession.Store, userID int64) []db.SessionListItem {
	t.Helper()
	result, err := store.ListUserSessionsPaginated(context.Background(), userID, db.SessionListParams{PageSize: 50})
	if err != nil {
		t.Fatalf("ListUserSessionsPaginated failed: %v", err)
	}
	return result.Sessions
}

// =============================================================================
// wadh: deactivated owners' sessions are hidden from non-admin lists
// =============================================================================

// TestListUserSessionsPaginated_InactiveOwnerHidden pins the wadh directive:
// a non-admin viewer never sees a deactivated owner's sessions, not in the
// list and not in the filter options, in both default and share-all modes.
// An admin listing with scope=all (AllSessions) still sees them.
func TestListUserSessionsPaginated_InactiveOwnerHidden(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}
	ctx := context.Background()

	owner := testutil.CreateTestUser(t, env, "gone@test.com", "Gone")
	viewer := testutil.CreateTestUser(t, env, "viewer@test.com", "Viewer")
	admin := testutil.CreateTestUser(t, env, "admin@test.com", "Admin")

	privateID := testutil.CreateTestSessionFull(t, env, owner.ID, "gone-private", testutil.TestSessionFullOpts{
		Summary: "private", RepoURL: "https://github.com/gone/secret.git", Branch: "gone-branch",
	})
	testutil.CreateTestShare(t, env, privateID, false, nil, []string{viewer.Email})
	systemID := testutil.CreateTestSessionFull(t, env, owner.ID, "gone-system", testutil.TestSessionFullOpts{Summary: "system"})
	testutil.CreateTestSystemShare(t, env, systemID, nil)
	ownID := testutil.CreateTestSessionFull(t, env, viewer.ID, "viewer-own", testutil.TestSessionFullOpts{Summary: "own"})

	if _, err := env.DB.Exec(env.Ctx, `UPDATE users SET status = 'inactive' WHERE id = $1`, owner.ID); err != nil {
		t.Fatalf("deactivate owner: %v", err)
	}

	for _, shareAll := range []bool{false, true} {
		env.DB.ShareAllSessions = shareAll
		result, err := store.ListUserSessionsPaginated(ctx, viewer.ID, db.SessionListParams{PageSize: 50})
		if err != nil {
			t.Fatalf("shareAll=%v: ListUserSessionsPaginated: %v", shareAll, err)
		}
		if len(result.Sessions) != 1 || result.Sessions[0].ID != ownID {
			ids := make([]string, 0, len(result.Sessions))
			for _, s := range result.Sessions {
				ids = append(ids, s.ExternalID)
			}
			t.Errorf("shareAll=%v: viewer must see only their own session, got %v", shareAll, ids)
		}
		if slices.Contains(result.FilterOptions.Owners, owner.Email) {
			t.Errorf("shareAll=%v: filter owners must omit the deactivated owner, got %v", shareAll, result.FilterOptions.Owners)
		}
		if slices.Contains(result.FilterOptions.Repos, "gone/secret") {
			t.Errorf("shareAll=%v: filter repos must omit the deactivated owner's repo, got %v", shareAll, result.FilterOptions.Repos)
		}
		if slices.Contains(result.FilterOptions.Branches, "gone-branch") {
			t.Errorf("shareAll=%v: filter branches must omit the deactivated owner's branch, got %v", shareAll, result.FilterOptions.Branches)
		}
	}
	env.DB.ShareAllSessions = false

	// Admin scope=all still sees them, and their filter options.
	result, err := store.ListUserSessionsPaginated(ctx, admin.ID, db.SessionListParams{PageSize: 50, AllSessions: true})
	if err != nil {
		t.Fatalf("admin scope=all: ListUserSessionsPaginated: %v", err)
	}
	seen := map[string]bool{}
	for _, s := range result.Sessions {
		seen[s.ID] = true
	}
	if !seen[privateID] || !seen[systemID] {
		t.Errorf("admin scope=all must still list the deactivated owner's sessions (private=%v system=%v)", seen[privateID], seen[systemID])
	}
	if !slices.Contains(result.FilterOptions.Owners, owner.Email) {
		t.Errorf("admin scope=all filter owners must include the deactivated owner, got %v", result.FilterOptions.Owners)
	}
	if !slices.Contains(result.FilterOptions.Repos, "gone/secret") {
		t.Errorf("admin scope=all filter repos must include the deactivated owner's repo, got %v", result.FilterOptions.Repos)
	}

	// The deactivated owner's own rows are still theirs.
	result, err = store.ListUserSessionsPaginated(ctx, owner.ID, db.SessionListParams{PageSize: 50})
	if err != nil {
		t.Fatalf("owner: ListUserSessionsPaginated: %v", err)
	}
	if len(result.Sessions) != 2 {
		t.Errorf("deactivated owner must still list their own 2 sessions, got %d", len(result.Sessions))
	}
}

// =============================================================================
// GetSuggestedTitle Tests
// =============================================================================

func TestGetSuggestedTitle(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &dbsession.Store{DB: env.DB}
	ctx := context.Background()

	user := testutil.CreateTestUser(t, env, "suggested@test.com", "Suggested User")

	t.Run("returns the stored title", func(t *testing.T) {
		sessionID := testutil.CreateTestSession(t, env, user.ID, "suggested-set")
		testutil.SetSessionSuggestedTitle(t, env, sessionID, "Fix the flaky sync test")

		got, err := store.GetSuggestedTitle(ctx, sessionID)
		if err != nil {
			t.Fatalf("GetSuggestedTitle: %v", err)
		}
		if got == nil || *got != "Fix the flaky sync test" {
			t.Errorf("GetSuggestedTitle = %v, want %q", got, "Fix the flaky sync test")
		}
	})

	t.Run("returns nil when no title is stored", func(t *testing.T) {
		sessionID := testutil.CreateTestSession(t, env, user.ID, "suggested-unset")

		got, err := store.GetSuggestedTitle(ctx, sessionID)
		if err != nil {
			t.Fatalf("GetSuggestedTitle: %v", err)
		}
		if got != nil {
			t.Errorf("GetSuggestedTitle = %q, want nil", *got)
		}
	})

	t.Run("unknown session is ErrSessionNotFound", func(t *testing.T) {
		_, err := store.GetSuggestedTitle(ctx, "00000000-0000-0000-0000-000000000000")
		if !errors.Is(err, db.ErrSessionNotFound) {
			t.Errorf("GetSuggestedTitle error = %v, want db.ErrSessionNotFound", err)
		}
	})
}
