package access_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/db/access"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// =============================================================================
// CreateShare Tests
// =============================================================================

// TestCreateShare_PublicSuccess tests creating a public share
func TestCreateShare_PublicSuccess(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "share-external-id")

	ctx := context.Background()

	share, err := store.CreateShare(ctx, sessionID, owner.ID, true, nil, nil)
	if err != nil {
		t.Fatalf("CreateShare failed: %v", err)
	}

	if !share.IsPublic {
		t.Error("share should be public")
	}
	if share.SessionID != sessionID {
		t.Errorf("SessionID = %s, want %s", share.SessionID, sessionID)
	}
}

// TestCreateShare_PrivateWithRecipients tests creating a private share with recipients
func TestCreateShare_PrivateWithRecipients(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient") // Create user so lookup works
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "share-external-id")

	ctx := context.Background()
	recipients := []string{"recipient@example.com"}

	share, err := store.CreateShare(ctx, sessionID, owner.ID, false, nil, recipients)
	if err != nil {
		t.Fatalf("CreateShare failed: %v", err)
	}

	if share.IsPublic {
		t.Error("share should not be public")
	}
	if len(share.Recipients) != 1 {
		t.Errorf("expected 1 recipient, got %d", len(share.Recipients))
	}
	if share.Recipients[0] != "recipient@example.com" {
		t.Errorf("recipient = %s, want recipient@example.com", share.Recipients[0])
	}
}

// TestCreateShare_SessionNotFound tests creating share for non-existent session
func TestCreateShare_SessionNotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")

	ctx := context.Background()

	_, err := store.CreateShare(ctx, "00000000-0000-0000-0000-000000000000", owner.ID, true, nil, nil)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

// TestCreateShare_WrongOwner tests creating share for another user's session
func TestCreateShare_WrongOwner(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	attacker := testutil.CreateTestUser(t, env, "attacker@example.com", "Attacker")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "owner-session")

	ctx := context.Background()

	// Attacker tries to create share for owner's session
	_, err := store.CreateShare(ctx, sessionID, attacker.ID, true, nil, nil)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound (security), got %v", err)
	}
}

// =============================================================================
// ListShares Tests
// =============================================================================

// TestListShares_Success tests listing shares for a session
func TestListShares_Success(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "list-shares-session")

	// Create multiple shares
	testutil.CreateTestShare(t, env, sessionID, true, nil, nil)
	testutil.CreateTestShare(t, env, sessionID, false, nil, []string{"recipient@example.com"})

	ctx := context.Background()

	shares, err := store.ListShares(ctx, sessionID, owner.ID)
	if err != nil {
		t.Fatalf("ListShares failed: %v", err)
	}

	if len(shares) != 2 {
		t.Errorf("expected 2 shares, got %d", len(shares))
	}
}

// TestListShares_SessionNotFound tests listing shares for non-existent session
func TestListShares_SessionNotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")

	ctx := context.Background()

	_, err := store.ListShares(ctx, "00000000-0000-0000-0000-000000000000", owner.ID)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

// TestListShares_WrongOwner tests listing shares for another user's session
func TestListShares_WrongOwner(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	attacker := testutil.CreateTestUser(t, env, "attacker@example.com", "Attacker")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "owner-session")

	ctx := context.Background()

	// Attacker tries to list owner's shares
	_, err := store.ListShares(ctx, sessionID, attacker.ID)
	if !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound (security), got %v", err)
	}
}

// =============================================================================
// RevokeShare Tests
// =============================================================================

// TestRevokeShare_Success tests revoking a share
func TestRevokeShare_Success(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "revoke-session")

	shareID := testutil.CreateTestShare(t, env, sessionID, true, nil, nil)

	ctx := context.Background()

	err := store.RevokeShare(ctx, shareID, owner.ID)
	if err != nil {
		t.Fatalf("RevokeShare failed: %v", err)
	}

	// Verify share is gone
	shares, err := store.ListShares(ctx, sessionID, owner.ID)
	if err != nil {
		t.Fatalf("ListShares failed: %v", err)
	}
	if len(shares) != 0 {
		t.Errorf("expected 0 shares after revoke, got %d", len(shares))
	}
}

// TestRevokeShare_Unauthorized tests revoking another user's share
func TestRevokeShare_Unauthorized(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	attacker := testutil.CreateTestUser(t, env, "attacker@example.com", "Attacker")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "owner-session")

	shareID := testutil.CreateTestShare(t, env, sessionID, true, nil, nil)

	ctx := context.Background()

	// Attacker tries to revoke owner's share
	err := store.RevokeShare(ctx, shareID, attacker.ID)
	if !errors.Is(err, db.ErrShareNotFound) {
		t.Errorf("expected ErrShareNotFound, got %v", err)
	}

	// Verify share still exists
	shares, err := store.ListShares(ctx, sessionID, owner.ID)
	if err != nil {
		t.Fatalf("ListShares failed: %v", err)
	}
	if len(shares) != 1 {
		t.Error("share should still exist")
	}
}

// TestRevokeShare_NotFound tests revoking non-existent share
func TestRevokeShare_NotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")

	ctx := context.Background()

	err := store.RevokeShare(ctx, 99999, owner.ID)
	if !errors.Is(err, db.ErrShareNotFound) {
		// Missing and not-yours share are deliberately indistinguishable (doesn't reveal if share exists)
		t.Errorf("expected ErrShareNotFound, got %v", err)
	}
}

// =============================================================================
// ListAllUserShares Tests
// =============================================================================

// TestListAllUserShares_Success tests listing all shares across sessions
func TestListAllUserShares_Success(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	session1 := testutil.CreateTestSession(t, env, owner.ID, "session-1")
	session2 := testutil.CreateTestSession(t, env, owner.ID, "session-2")

	// Create shares for different sessions
	testutil.CreateTestShare(t, env, session1, true, nil, nil)
	testutil.CreateTestShare(t, env, session2, true, nil, nil)

	ctx := context.Background()

	shares, err := store.ListAllUserShares(ctx, owner.ID)
	if err != nil {
		t.Fatalf("ListAllUserShares failed: %v", err)
	}

	if len(shares) != 2 {
		t.Errorf("expected 2 shares across sessions, got %d", len(shares))
	}
}

// TestListAllUserShares_Empty tests listing when user has no shares
func TestListAllUserShares_Empty(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	testutil.CreateTestSession(t, env, owner.ID, "no-shares-session")

	ctx := context.Background()

	shares, err := store.ListAllUserShares(ctx, owner.ID)
	if err != nil {
		t.Fatalf("ListAllUserShares failed: %v", err)
	}

	if len(shares) != 0 {
		t.Errorf("expected 0 shares, got %d", len(shares))
	}
}

// TestListAllUserShares_SessionTitle verifies each share carries the session's
// display title with the same precedence as the session list (d9ks): custom >
// suggested > summary > first user message, skipping empty strings, and nil
// when the session has no title source at all.
func TestListAllUserShares_SessionTitle(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}
	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")

	// custom and suggested are pointers so a case can store '' (exercising the
	// NULLIF guard) as distinct from leaving the column NULL (nil).
	cases := []struct {
		name      string
		custom    *string
		suggested *string
		summary   string
		firstMsg  string
		want      *string
	}{
		{name: "custom-wins", custom: new("Custom"), suggested: new("Suggested"), summary: "Summary", firstMsg: "First", want: new("Custom")},
		{name: "suggested-over-summary", suggested: new("Suggested"), summary: "Summary", firstMsg: "First", want: new("Suggested")},
		{name: "empty-custom-skipped", custom: new(""), suggested: new(""), summary: "Summary", firstMsg: "First", want: new("Summary")},
		{name: "first-message-fallback", firstMsg: "First", want: new("First")},
		{name: "no-title-source", want: nil},
	}

	wantByShare := make(map[int64]*string, len(cases))
	for _, tc := range cases {
		sessionID := testutil.CreateTestSessionFull(t, env, owner.ID, tc.name, testutil.TestSessionFullOpts{
			Summary:          tc.summary,
			FirstUserMessage: tc.firstMsg,
		})
		if tc.custom != nil {
			testutil.SetSessionCustomTitle(t, env, sessionID, *tc.custom)
		}
		if tc.suggested != nil {
			testutil.SetSessionSuggestedTitle(t, env, sessionID, *tc.suggested)
		}
		shareID := testutil.CreateTestShare(t, env, sessionID, true, nil, nil)
		wantByShare[shareID] = tc.want
	}

	shares, err := store.ListAllUserShares(context.Background(), owner.ID)
	if err != nil {
		t.Fatalf("ListAllUserShares failed: %v", err)
	}
	if len(shares) != len(cases) {
		t.Fatalf("expected %d shares, got %d", len(cases), len(shares))
	}

	for _, sh := range shares {
		want, ok := wantByShare[sh.ID]
		if !ok {
			t.Fatalf("unexpected share %d", sh.ID)
		}
		switch {
		case want == nil && sh.SessionTitle != nil:
			t.Errorf("share %d (%s): SessionTitle = %q, want nil", sh.ID, sh.ExternalID, *sh.SessionTitle)
		case want != nil && sh.SessionTitle == nil:
			t.Errorf("share %d (%s): SessionTitle = nil, want %q", sh.ID, sh.ExternalID, *want)
		case want != nil && *sh.SessionTitle != *want:
			t.Errorf("share %d (%s): SessionTitle = %q, want %q", sh.ID, sh.ExternalID, *sh.SessionTitle, *want)
		}

		// Wire shape: session_title is the only title field; the raw summary and
		// first-message fields are no longer sent.
		raw, err := json.Marshal(sh)
		if err != nil {
			t.Fatalf("marshal share: %v", err)
		}
		var wire map[string]any
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatalf("unmarshal share: %v", err)
		}
		for _, gone := range []string{"session_summary", "session_first_user_message"} {
			if _, present := wire[gone]; present {
				t.Errorf("share %d: JSON still carries %q", sh.ID, gone)
			}
		}
		if _, present := wire["session_title"]; present != (want != nil) {
			t.Errorf("share %d: session_title present = %v, want %v", sh.ID, present, want != nil)
		}
	}
}

// =============================================================================
// Expired-share filtering on list endpoints (CF-433 / 0as2, finding H3)
// =============================================================================

// TestListShares_ExcludesExpired verifies that ListShares omits shares whose
// expires_at is in the past — owners must not see ghost rows for shares that no
// longer grant access (GetSessionAccessType already rejects them).
func TestListShares_ExcludesExpired(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "list-shares-expiry")

	past := time.Now().UTC().Add(-24 * time.Hour)
	future := time.Now().UTC().Add(24 * time.Hour)
	testutil.CreateTestShare(t, env, sessionID, true, &past, nil)   // expired
	testutil.CreateTestShare(t, env, sessionID, true, &future, nil) // live (expires later)
	testutil.CreateTestShare(t, env, sessionID, true, nil, nil)     // live (never expires)

	ctx := context.Background()
	shares, err := store.ListShares(ctx, sessionID, owner.ID)
	if err != nil {
		t.Fatalf("ListShares failed: %v", err)
	}
	if len(shares) != 2 {
		t.Fatalf("expected 2 live shares (expired filtered out), got %d", len(shares))
	}
	for _, share := range shares {
		if share.ExpiresAt != nil && !share.ExpiresAt.After(time.Now()) {
			t.Errorf("ListShares returned an expired share (id=%d, expires_at=%v)", share.ID, share.ExpiresAt)
		}
	}
}

// TestListAllUserShares_ExcludesExpired verifies the cross-session owner listing
// also filters out expired shares.
func TestListAllUserShares_ExcludesExpired(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	session1 := testutil.CreateTestSession(t, env, owner.ID, "all-shares-expiry-1")
	session2 := testutil.CreateTestSession(t, env, owner.ID, "all-shares-expiry-2")

	past := time.Now().UTC().Add(-24 * time.Hour)
	future := time.Now().UTC().Add(24 * time.Hour)
	testutil.CreateTestShare(t, env, session1, true, &past, nil)   // expired
	testutil.CreateTestShare(t, env, session2, true, &future, nil) // live
	testutil.CreateTestShare(t, env, session2, true, nil, nil)     // live (never expires)

	ctx := context.Background()
	shares, err := store.ListAllUserShares(ctx, owner.ID)
	if err != nil {
		t.Fatalf("ListAllUserShares failed: %v", err)
	}
	if len(shares) != 2 {
		t.Fatalf("expected 2 live shares (expired filtered out), got %d", len(shares))
	}
	for _, share := range shares {
		if share.ExpiresAt != nil && !share.ExpiresAt.After(time.Now()) {
			t.Errorf("ListAllUserShares returned an expired share (id=%d, expires_at=%v)", share.ID, share.ExpiresAt)
		}
	}
}

// TestListSystemShares_ExcludesExpired verifies the admin system-share listing
// filters out expired shares (the ticket named only the owner lists, but the
// system-share list has the identical gap).
func TestListSystemShares_ExcludesExpired(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	session1 := testutil.CreateTestSession(t, env, owner.ID, "sys-shares-expiry-1")
	session2 := testutil.CreateTestSession(t, env, owner.ID, "sys-shares-expiry-2")
	session3 := testutil.CreateTestSession(t, env, owner.ID, "sys-shares-expiry-3")

	past := time.Now().UTC().Add(-24 * time.Hour)
	future := time.Now().UTC().Add(24 * time.Hour)
	testutil.CreateTestSystemShare(t, env, session1, &past)   // expired
	testutil.CreateTestSystemShare(t, env, session2, &future) // live
	testutil.CreateTestSystemShare(t, env, session3, nil)     // live (never expires)

	ctx := context.Background()
	shares, err := store.ListSystemShares(ctx)
	if err != nil {
		t.Fatalf("ListSystemShares failed: %v", err)
	}
	if len(shares) != 2 {
		t.Fatalf("expected 2 live system shares (expired filtered out), got %d", len(shares))
	}
	for _, share := range shares {
		if share.ExpiresAt != nil && !share.ExpiresAt.After(time.Now()) {
			t.Errorf("ListSystemShares returned an expired share (id=%d, expires_at=%v)", share.ID, share.ExpiresAt)
		}
	}
}

// =============================================================================
// DeleteExpiredShares Tests (v9mc — periodic physical cleanup)
// =============================================================================

// TestDeleteExpiredShares_DeletesOnlyBeyondRetention verifies that
// DeleteExpiredShares hard-deletes only shares whose expires_at is older than
// the retention window, leaving within-retention, live (future), and
// never-expiring (null) shares untouched. It also confirms the join-table rows
// for every share type (public, recipient, system) cascade away with the
// deleted parent row, and that the returned count matches the parent rows
// removed.
func TestDeleteExpiredShares_DeletesOnlyBeyondRetention(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "delete-expired-shares")

	const retention = 30 * 24 * time.Hour
	now := time.Now().UTC()
	beyond := now.Add(-retention - 24*time.Hour) // expired well beyond retention -> delete
	within := now.Add(-24 * time.Hour)           // expired but within grace -> keep
	future := now.Add(24 * time.Hour)            // live -> keep

	// Beyond-retention shares, one of each type (all should be deleted).
	delPublic := testutil.CreateTestShare(t, env, sessionID, true, &beyond, nil)
	delRecipient := testutil.CreateTestShare(t, env, sessionID, false, &beyond, []string{"recipient@example.com"})
	delSystem := testutil.CreateTestSystemShare(t, env, sessionID, &beyond)

	// Within-retention and live shares (all should survive).
	keepWithin := testutil.CreateTestShare(t, env, sessionID, true, &within, nil)
	keepFuture := testutil.CreateTestShare(t, env, sessionID, true, &future, nil)
	keepNull := testutil.CreateTestShare(t, env, sessionID, true, nil, nil)

	ctx := context.Background()
	deleted, err := store.DeleteExpiredShares(ctx, retention)
	if err != nil {
		t.Fatalf("DeleteExpiredShares failed: %v", err)
	}
	if deleted != 3 {
		t.Fatalf("expected 3 shares deleted, got %d", deleted)
	}

	// Beyond-retention parent rows are gone.
	for _, id := range []int64{delPublic, delRecipient, delSystem} {
		if shareRowExists(t, env, id) {
			t.Errorf("expected share %d to be deleted, but it still exists", id)
		}
	}
	// Their join-table rows cascaded away.
	if joinRowExists(t, env, "session_share_public", delPublic) {
		t.Errorf("session_share_public row for %d should have cascaded", delPublic)
	}
	if joinRowExists(t, env, "session_share_recipients", delRecipient) {
		t.Errorf("session_share_recipients row for %d should have cascaded", delRecipient)
	}
	if joinRowExists(t, env, "session_share_system", delSystem) {
		t.Errorf("session_share_system row for %d should have cascaded", delSystem)
	}

	// Within-retention and live shares survive.
	for _, id := range []int64{keepWithin, keepFuture, keepNull} {
		if !shareRowExists(t, env, id) {
			t.Errorf("expected share %d to survive, but it was deleted", id)
		}
	}
}

// TestDeleteExpiredShares_NoExpiredRows verifies that DeleteExpiredShares is a
// no-op (returns 0, no error) when nothing is beyond the retention window.
func TestDeleteExpiredShares_NoExpiredRows(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "delete-expired-noop")

	future := time.Now().UTC().Add(24 * time.Hour)
	testutil.CreateTestShare(t, env, sessionID, true, &future, nil)
	testutil.CreateTestShare(t, env, sessionID, true, nil, nil)

	deleted, err := store.DeleteExpiredShares(context.Background(), 30*24*time.Hour)
	if err != nil {
		t.Fatalf("DeleteExpiredShares failed: %v", err)
	}
	if deleted != 0 {
		t.Fatalf("expected 0 shares deleted, got %d", deleted)
	}
}

func shareRowExists(t *testing.T, env *testutil.TestEnvironment, id int64) bool {
	t.Helper()
	var exists bool
	if err := env.DB.QueryRow(env.Ctx,
		"SELECT EXISTS(SELECT 1 FROM session_shares WHERE id = $1)", id).Scan(&exists); err != nil {
		t.Fatalf("failed to check session_shares row %d: %v", id, err)
	}
	return exists
}

func joinRowExists(t *testing.T, env *testutil.TestEnvironment, table string, shareID int64) bool {
	t.Helper()
	var exists bool
	// table is a fixed literal from this test, not user input.
	query := "SELECT EXISTS(SELECT 1 FROM " + table + " WHERE share_id = $1)"
	if err := env.DB.QueryRow(env.Ctx, query, shareID).Scan(&exists); err != nil {
		t.Fatalf("failed to check %s row %d: %v", table, shareID, err)
	}
	return exists
}

// =============================================================================
// Provider canonicalization on share reads (CF-370)
// =============================================================================

// TestListSystemShares_PopulatesCanonicalProvider verifies that the admin
// system-shares list returns the canonical provider for each row, including
// for legacy "Claude Code" session_type rows that older binaries may have
// written. The admin UI needs this to render the provider chip without
// re-implementing NormalizeProvider in the frontend.
func TestListSystemShares_PopulatesCanonicalProvider(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")

	claudeSessionID := testutil.CreateTestSessionWithProvider(t, env, owner.ID, "ext-claude", "claude-code")
	codexSessionID := testutil.CreateTestSessionWithProvider(t, env, owner.ID, "ext-codex", "codex")
	legacySessionID := testutil.CreateTestSessionLegacyClaudeCode(t, env, owner.ID, "ext-legacy")

	testutil.CreateTestSystemShare(t, env, claudeSessionID, nil)
	testutil.CreateTestSystemShare(t, env, codexSessionID, nil)
	testutil.CreateTestSystemShare(t, env, legacySessionID, nil)

	ctx := context.Background()
	shares, err := store.ListSystemShares(ctx)
	if err != nil {
		t.Fatalf("ListSystemShares failed: %v", err)
	}
	if len(shares) != 3 {
		t.Fatalf("expected 3 system shares, got %d", len(shares))
	}

	wantProvider := map[string]string{
		claudeSessionID: "claude-code",
		codexSessionID:  "codex",
		legacySessionID: "claude-code", // legacy "Claude Code" normalizes to canonical
	}
	for _, share := range shares {
		want, ok := wantProvider[share.SessionID]
		if !ok {
			t.Errorf("unexpected share for session %s", share.SessionID)
			continue
		}
		if share.Provider != want {
			t.Errorf("session %s: Provider = %q, want %q", share.SessionID, share.Provider, want)
		}
	}
}

// TestListShares_PopulatesCanonicalProvider mirrors the system-shares test for
// the owner-side ListShares path. Provider is exposed in the JSON response so
// any consumer (current or future) gets a canonical value regardless of what
// the legacy session_type column stored.
func TestListShares_PopulatesCanonicalProvider(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSessionLegacyClaudeCode(t, env, owner.ID, "legacy-share")
	testutil.CreateTestShare(t, env, sessionID, true, nil, nil)

	ctx := context.Background()
	shares, err := store.ListShares(ctx, sessionID, owner.ID)
	if err != nil {
		t.Fatalf("ListShares failed: %v", err)
	}
	if len(shares) != 1 {
		t.Fatalf("expected 1 share, got %d", len(shares))
	}
	if got := shares[0].Provider; got != "claude-code" {
		t.Errorf("legacy session: Provider = %q, want %q", got, "claude-code")
	}
}

// TestCreateSystemShare_ReturnsCanonicalProvider verifies that the system
// share constructor populates the canonical Provider on the returned struct so
// callers (like the admin audit log) can record it without an extra round-trip.
func TestCreateSystemShare_ReturnsCanonicalProvider(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	codexSessionID := testutil.CreateTestSessionWithProvider(t, env, owner.ID, "ext-codex", "codex")
	legacySessionID := testutil.CreateTestSessionLegacyClaudeCode(t, env, owner.ID, "ext-legacy")

	ctx := context.Background()

	codexShare, err := store.CreateSystemShare(ctx, codexSessionID, nil)
	if err != nil {
		t.Fatalf("CreateSystemShare (codex) failed: %v", err)
	}
	if codexShare.Provider != "codex" {
		t.Errorf("codex share: Provider = %q, want %q", codexShare.Provider, "codex")
	}

	legacyShare, err := store.CreateSystemShare(ctx, legacySessionID, nil)
	if err != nil {
		t.Fatalf("CreateSystemShare (legacy) failed: %v", err)
	}
	if legacyShare.Provider != "claude-code" {
		t.Errorf("legacy share: Provider = %q, want %q", legacyShare.Provider, "claude-code")
	}
}

// =============================================================================
// CountUserSharesSince Tests
// =============================================================================

// TestCountUserSharesSince_CountsOnlyOwnerSharesInWindow asserts the daily
// share-creation quota counter scopes to the owning user and the time window.
func TestCountUserSharesSince_CountsOnlyOwnerSharesInWindow(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	other := testutil.CreateTestUser(t, env, "other@example.com", "Other")
	ownerSession := testutil.CreateTestSession(t, env, owner.ID, "owner-ext")
	otherSession := testutil.CreateTestSession(t, env, other.ID, "other-ext")

	ctx := context.Background()

	// Empty to start.
	n, err := store.CountUserSharesSince(ctx, owner.ID, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("CountUserSharesSince (empty) failed: %v", err)
	}
	if n != 0 {
		t.Errorf("expected 0 shares, got %d", n)
	}

	// Owner creates 3 shares.
	for i := range 3 {
		if _, err := store.CreateShare(ctx, ownerSession, owner.ID, true, nil, nil); err != nil {
			t.Fatalf("CreateShare %d failed: %v", i, err)
		}
	}
	// The other user creates a share that must NOT count toward owner's quota.
	if _, err := store.CreateShare(ctx, otherSession, other.ID, true, nil, nil); err != nil {
		t.Fatalf("CreateShare (other) failed: %v", err)
	}

	n, err = store.CountUserSharesSince(ctx, owner.ID, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("CountUserSharesSince failed: %v", err)
	}
	if n != 3 {
		t.Errorf("expected 3 shares for owner, got %d", n)
	}

	// A window starting well in the future excludes all rows (a year out so no
	// clock/timezone skew at the boundary can flip the result).
	n, err = store.CountUserSharesSince(ctx, owner.ID, time.Now().Add(365*24*time.Hour))
	if err != nil {
		t.Fatalf("CountUserSharesSince (future window) failed: %v", err)
	}
	if n != 0 {
		t.Errorf("expected 0 shares in future window, got %d", n)
	}
}

// =============================================================================
// Recipient resolution and listing
// =============================================================================

// TestCreateShare_ResolvesRecipientUserIDs pins the batch email → user_id
// resolution: matching is case-insensitive, the email is stored as given, and
// an email with no account is stored with a NULL user_id (pending signup).
func TestCreateShare_ResolvesRecipientUserIDs(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "resolve-recipients")

	ctx := context.Background()
	emails := []string{"Recipient@Example.COM", "stranger@example.com"}
	share, err := store.CreateShare(ctx, sessionID, owner.ID, false, nil, emails)
	if err != nil {
		t.Fatalf("CreateShare failed: %v", err)
	}
	if !slices.Equal(share.Recipients, emails) {
		t.Errorf("Recipients = %v, want %v", share.Recipients, emails)
	}

	rows, err := env.DB.Conn().QueryContext(ctx,
		`SELECT email, user_id FROM session_share_recipients WHERE share_id = $1`, share.ID)
	if err != nil {
		t.Fatalf("query recipients: %v", err)
	}
	defer rows.Close()
	got := map[string]sql.NullInt64{}
	for rows.Next() {
		var email string
		var uid sql.NullInt64
		if err := rows.Scan(&email, &uid); err != nil {
			t.Fatalf("scan recipient: %v", err)
		}
		got[email] = uid
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate recipients: %v", err)
	}

	if len(got) != 2 {
		t.Fatalf("expected 2 recipient rows, got %d: %v", len(got), got)
	}
	if uid := got["Recipient@Example.COM"]; !uid.Valid || uid.Int64 != recipient.ID {
		t.Errorf("mixed-case recipient user_id = %v, want %d", uid, recipient.ID)
	}
	if uid := got["stranger@example.com"]; uid.Valid {
		t.Errorf("unknown recipient user_id = %d, want NULL", uid.Int64)
	}

	// The resolved recipient gets recipient access through the new share.
	info, err := store.GetSessionAccessType(ctx, sessionID, &recipient.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}
	if info.AccessType != db.SessionAccessRecipient {
		t.Errorf("AccessType = %v, want %v", info.AccessType, db.SessionAccessRecipient)
	}
}

// TestListShares_LoadsRecipients asserts both owner list paths attach the
// recipient emails (sorted) to non-public shares and leave public shares
// without recipients.
func TestListShares_LoadsRecipients(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "list-recipients")
	publicID := testutil.CreateTestShare(t, env, sessionID, true, nil, nil)
	privateID := testutil.CreateTestShare(t, env, sessionID, false, nil,
		[]string{"b@example.com", "a@example.com"})

	wantRecipients := map[int64][]string{
		publicID:  nil,
		privateID: {"a@example.com", "b@example.com"},
	}

	ctx := context.Background()

	shares, err := store.ListShares(ctx, sessionID, owner.ID)
	if err != nil {
		t.Fatalf("ListShares failed: %v", err)
	}
	if len(shares) != 2 {
		t.Fatalf("ListShares: expected 2 shares, got %d", len(shares))
	}
	for _, sh := range shares {
		want, ok := wantRecipients[sh.ID]
		if !ok {
			t.Fatalf("ListShares: unexpected share %d", sh.ID)
		}
		if !slices.Equal(sh.Recipients, want) {
			t.Errorf("ListShares share %d: Recipients = %v, want %v", sh.ID, sh.Recipients, want)
		}
	}

	all, err := store.ListAllUserShares(ctx, owner.ID)
	if err != nil {
		t.Fatalf("ListAllUserShares failed: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("ListAllUserShares: expected 2 shares, got %d", len(all))
	}
	for _, sh := range all {
		want, ok := wantRecipients[sh.ID]
		if !ok {
			t.Fatalf("ListAllUserShares: unexpected share %d", sh.ID)
		}
		if !slices.Equal(sh.Recipients, want) {
			t.Errorf("ListAllUserShares share %d: Recipients = %v, want %v", sh.ID, sh.Recipients, want)
		}
	}
}

// TestListShares_RecipientsSortedOrNilWithoutRows asserts the recipient
// aggregation on both owner list paths: recipients inserted out of order come
// back sorted by email, and a non-public share with no recipient rows (a
// recipient share created with no emails, or a system share) keeps Recipients
// nil, exactly as the per-share load did.
func TestListShares_RecipientsSortedOrNilWithoutRows(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "list-recipients-agg")
	threeID := testutil.CreateTestShare(t, env, sessionID, false, nil,
		[]string{"carol@example.com", "alice@example.com", "bob@example.com"})
	emptyID := testutil.CreateTestShare(t, env, sessionID, false, nil, nil)
	systemID := testutil.CreateTestSystemShare(t, env, sessionID, nil)

	wantRecipients := map[int64][]string{
		threeID:  {"alice@example.com", "bob@example.com", "carol@example.com"},
		emptyID:  nil,
		systemID: nil,
	}
	check := func(path string, id int64, got []string) {
		t.Helper()
		want, ok := wantRecipients[id]
		if !ok {
			t.Fatalf("%s: unexpected share %d", path, id)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s share %d: Recipients = %v, want %v", path, id, got, want)
		}
		if want == nil && got != nil {
			t.Errorf("%s share %d: Recipients = %#v, want nil (not an empty slice)", path, id, got)
		}
	}

	ctx := context.Background()
	shares, err := store.ListShares(ctx, sessionID, owner.ID)
	if err != nil {
		t.Fatalf("ListShares failed: %v", err)
	}
	if len(shares) != len(wantRecipients) {
		t.Fatalf("ListShares: expected %d shares, got %d", len(wantRecipients), len(shares))
	}
	for _, sh := range shares {
		check("ListShares", sh.ID, sh.Recipients)
	}

	all, err := store.ListAllUserShares(ctx, owner.ID)
	if err != nil {
		t.Fatalf("ListAllUserShares failed: %v", err)
	}
	if len(all) != len(wantRecipients) {
		t.Fatalf("ListAllUserShares: expected %d shares, got %d", len(wantRecipients), len(all))
	}
	for _, sh := range all {
		check("ListAllUserShares", sh.ID, sh.Recipients)
	}
}

// TestCreateShare_OwnerScopedButSystemShareIsNot pins the one difference
// between the two create paths: CreateShare only finds the caller's own
// session (another user's is ErrSessionNotFound), while the admin-only
// CreateSystemShare skips the ownership check. Both fill the session identity.
func TestCreateShare_OwnerScopedButSystemShareIsNot(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}
	ctx := context.Background()

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	other := testutil.CreateTestUser(t, env, "other@example.com", "Other")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "owner-scoped-create")

	if _, err := store.CreateShare(ctx, sessionID, other.ID, true, nil, nil); !errors.Is(err, db.ErrSessionNotFound) {
		t.Fatalf("CreateShare on another user's session: err = %v, want ErrSessionNotFound", err)
	}

	recipients := []string{"zed@example.com", "amy@example.com"}
	share, err := store.CreateShare(ctx, sessionID, owner.ID, false, nil, recipients)
	if err != nil {
		t.Fatalf("CreateShare (owner): %v", err)
	}
	if share.ID == 0 || share.CreatedAt.IsZero() {
		t.Errorf("CreateShare: ID = %d, CreatedAt = %v, want both set", share.ID, share.CreatedAt)
	}
	if share.SessionID != sessionID || share.ExternalID != "owner-scoped-create" {
		t.Errorf("CreateShare: SessionID/ExternalID = %q/%q, want %q/%q", share.SessionID, share.ExternalID, sessionID, "owner-scoped-create")
	}
	if share.IsPublic {
		t.Error("CreateShare: IsPublic = true, want false")
	}
	// The create path returns recipients in input order; only the list paths sort.
	if !slices.Equal(share.Recipients, recipients) {
		t.Errorf("CreateShare: Recipients = %v, want input order %v", share.Recipients, recipients)
	}

	sys, err := store.CreateSystemShare(ctx, sessionID, nil)
	if err != nil {
		t.Fatalf("CreateSystemShare (no ownership check): %v", err)
	}
	if sys.ID == 0 || sys.ID == share.ID {
		t.Errorf("CreateSystemShare: ID = %d, want a new share id", sys.ID)
	}
	if sys.ExternalID != "owner-scoped-create" || sys.IsPublic || sys.Recipients != nil {
		t.Errorf("CreateSystemShare: ExternalID=%q IsPublic=%v Recipients=%v, want owner-scoped-create/false/nil",
			sys.ExternalID, sys.IsPublic, sys.Recipients)
	}
}

// TestCreateSystemShare_SessionNotFound covers both not-found shapes: a
// well-formed UUID with no row, and a malformed ID Postgres rejects as an
// invalid UUID. Both map to db.ErrSessionNotFound.
func TestCreateSystemShare_SessionNotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}
	ctx := context.Background()

	for _, id := range []string{"00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
		if _, err := store.CreateSystemShare(ctx, id, nil); !errors.Is(err, db.ErrSessionNotFound) {
			t.Errorf("CreateSystemShare(%q): expected ErrSessionNotFound, got %v", id, err)
		}
	}
}

// TestShareStore_InvalidUUIDIsSessionNotFound asserts every owner-scoped
// sessions lookup maps a malformed session ID to db.ErrSessionNotFound rather
// than leaking a Postgres syntax error.
func TestShareStore_InvalidUUIDIsSessionNotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}
	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	ctx := context.Background()

	if _, err := store.CreateShare(ctx, "not-a-uuid", owner.ID, true, nil, nil); !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("CreateShare: expected ErrSessionNotFound, got %v", err)
	}
	if _, err := store.ListShares(ctx, "not-a-uuid", owner.ID); !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("ListShares: expected ErrSessionNotFound, got %v", err)
	}
	info := &db.SessionAccessInfo{AccessType: db.SessionAccessOwner}
	if _, err := store.GetSessionDetailWithAccess(ctx, "not-a-uuid", &owner.ID, info, nil); !errors.Is(err, db.ErrSessionNotFound) {
		t.Errorf("GetSessionDetailWithAccess: expected ErrSessionNotFound, got %v", err)
	}
}
