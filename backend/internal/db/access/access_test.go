package access_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/db/access"
	dbsession "github.com/ConfabulousDev/confab-web/internal/db/session"
	dbuser "github.com/ConfabulousDev/confab-web/internal/db/user"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// =============================================================================
// GetSessionAccessType Tests (CF-132: Canonical Session URLs)
// =============================================================================

// TestGetSessionAccessType_Owner tests that session owner has owner access
func TestGetSessionAccessType_Owner(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	ctx := context.Background()

	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &owner.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessOwner {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessOwner, accessInfo.AccessType)
	}
	if accessInfo.ShareID != nil {
		t.Error("expected ShareID = nil for owner access")
	}
}

// TestGetSessionAccessType_PublicShare_Unauthenticated tests public share access without auth
func TestGetSessionAccessType_PublicShare_Unauthenticated(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create public share
	shareID := testutil.CreateTestShare(t, env, sessionID, true, nil, nil)

	ctx := context.Background()

	// Unauthenticated access (nil viewerUserID)
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, nil, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessPublic {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessPublic, accessInfo.AccessType)
	}
	if accessInfo.ShareID == nil || *accessInfo.ShareID != shareID {
		t.Errorf("expected ShareID = %d, got %v", shareID, accessInfo.ShareID)
	}
}

// TestGetSessionAccessType_PublicShare_Authenticated tests public share access with auth (non-owner)
func TestGetSessionAccessType_PublicShare_Authenticated(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create public share
	shareID := testutil.CreateTestShare(t, env, sessionID, true, nil, nil)

	ctx := context.Background()

	// Authenticated non-owner should get public access (not owner access)
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &viewer.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessPublic {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessPublic, accessInfo.AccessType)
	}
	if accessInfo.ShareID == nil || *accessInfo.ShareID != shareID {
		t.Errorf("expected ShareID = %d, got %v", shareID, accessInfo.ShareID)
	}
}

// TestGetSessionAccessType_SystemShare_Authenticated tests system share access for authenticated user
func TestGetSessionAccessType_SystemShare_Authenticated(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create system share
	shareID := testutil.CreateTestSystemShare(t, env, sessionID, nil)

	ctx := context.Background()

	// Any authenticated user should get system access
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &viewer.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessSystem {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessSystem, accessInfo.AccessType)
	}
	if accessInfo.ShareID == nil || *accessInfo.ShareID != shareID {
		t.Errorf("expected ShareID = %d, got %v", shareID, accessInfo.ShareID)
	}
}

// TestGetSessionAccessType_SystemShare_Unauthenticated tests that system share requires auth
func TestGetSessionAccessType_SystemShare_Unauthenticated(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create system share (no public share)
	testutil.CreateTestSystemShare(t, env, sessionID, nil)

	ctx := context.Background()

	// Unauthenticated should get no access (system shares require auth)
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, nil, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessNone, accessInfo.AccessType)
	}
}

// TestGetSessionAccessType_RecipientShare_Authorized tests recipient share access for authorized user
func TestGetSessionAccessType_RecipientShare_Authorized(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create private share with recipient
	shareID := testutil.CreateTestShare(t, env, sessionID, false, nil, []string{"recipient@example.com"})

	ctx := context.Background()

	// Recipient should get recipient access
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &recipient.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessRecipient {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessRecipient, accessInfo.AccessType)
	}
	if accessInfo.ShareID == nil || *accessInfo.ShareID != shareID {
		t.Errorf("expected ShareID = %d, got %v", shareID, accessInfo.ShareID)
	}
}

// TestGetSessionAccessType_RecipientShare_NotAuthorized tests that non-recipients can't access private shares
func TestGetSessionAccessType_RecipientShare_NotAuthorized(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
	nonRecipient := testutil.CreateTestUser(t, env, "nonrecipient@example.com", "Non-Recipient")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create private share with specific recipient
	testutil.CreateTestShare(t, env, sessionID, false, nil, []string{"recipient@example.com"})

	ctx := context.Background()

	// Non-recipient should get no access
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &nonRecipient.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessNone, accessInfo.AccessType)
	}

	// Verify actual recipient still has access
	accessInfo, err = store.GetSessionAccessType(ctx, sessionID, &recipient.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}
	if accessInfo.AccessType != db.SessionAccessRecipient {
		t.Errorf("expected recipient AccessType = %s, got %s", db.SessionAccessRecipient, accessInfo.AccessType)
	}
}

// TestGetSessionAccessType_RecipientShare_Unauthenticated tests that private shares require auth
func TestGetSessionAccessType_RecipientShare_Unauthenticated(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create private share
	testutil.CreateTestShare(t, env, sessionID, false, nil, []string{"recipient@example.com"})

	ctx := context.Background()

	// Unauthenticated should get no access
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, nil, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessNone, accessInfo.AccessType)
	}
}

// TestGetSessionAccessType_NoAccess tests that users without any access get none
func TestGetSessionAccessType_NoAccess(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	stranger := testutil.CreateTestUser(t, env, "stranger@example.com", "Stranger")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")
	// No shares created

	ctx := context.Background()

	// Stranger should get no access
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &stranger.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessNone, accessInfo.AccessType)
	}
}

// TestGetSessionAccessType_SessionNotFound tests error handling for non-existent session
func TestGetSessionAccessType_SessionNotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")

	ctx := context.Background()

	// Non-existent session should return ErrSessionNotFound
	_, err := store.GetSessionAccessType(ctx, "00000000-0000-0000-0000-000000000000", &viewer.ID, nil)
	if err != db.ErrSessionNotFound {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

// TestGetSessionAccessType_InvalidUUID tests error handling for invalid session ID
func TestGetSessionAccessType_InvalidUUID(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")

	ctx := context.Background()

	// Invalid UUID should return ErrSessionNotFound
	_, err := store.GetSessionAccessType(ctx, "not-a-uuid", &viewer.ID, nil)
	if err != db.ErrSessionNotFound {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

// TestGetSessionAccessType_ExpiredPublicShare tests that expired public shares don't grant access
func TestGetSessionAccessType_ExpiredPublicShare(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create expired public share
	expiredTime := time.Now().Add(-time.Hour)
	testutil.CreateTestShare(t, env, sessionID, true, &expiredTime, nil)

	ctx := context.Background()

	// Expired share should not grant access
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, nil, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s for expired share, got %s", db.SessionAccessNone, accessInfo.AccessType)
	}
}

// TestGetSessionAccessType_ExpiredSystemShare tests that expired system shares don't grant access
func TestGetSessionAccessType_ExpiredSystemShare(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create expired system share
	expiredTime := time.Now().Add(-time.Hour)
	testutil.CreateTestSystemShare(t, env, sessionID, &expiredTime)

	ctx := context.Background()

	// Expired share should not grant access
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &viewer.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s for expired share, got %s", db.SessionAccessNone, accessInfo.AccessType)
	}
}

// TestGetSessionAccessType_ExpiredRecipientShare tests that expired private shares don't grant access
func TestGetSessionAccessType_ExpiredRecipientShare(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create expired private share
	expiredTime := time.Now().Add(-time.Hour)
	testutil.CreateTestShare(t, env, sessionID, false, &expiredTime, []string{"recipient@example.com"})

	ctx := context.Background()

	// Expired share should not grant access even to recipient
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &recipient.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s for expired share, got %s", db.SessionAccessNone, accessInfo.AccessType)
	}
}

// TestGetSessionAccessType_AccessPrecedence tests that owner access takes precedence over shares
func TestGetSessionAccessType_AccessPrecedence(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create public share
	testutil.CreateTestShare(t, env, sessionID, true, nil, nil)

	ctx := context.Background()

	// Owner should get owner access, not public access
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &owner.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessOwner {
		t.Errorf("expected AccessType = %s (owner should take precedence), got %s", db.SessionAccessOwner, accessInfo.AccessType)
	}
}

// TestGetSessionAccessType_MultipleShares tests access through any valid share
func TestGetSessionAccessType_MultipleShares(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create expired public share
	expiredTime := time.Now().Add(-time.Hour)
	testutil.CreateTestShare(t, env, sessionID, true, &expiredTime, nil)

	// Create valid private share for recipient
	testutil.CreateTestShare(t, env, sessionID, false, nil, []string{"recipient@example.com"})

	ctx := context.Background()

	// Recipient should get access through the valid private share, not the expired public one
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &recipient.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessRecipient {
		t.Errorf("expected AccessType = %s (through valid share), got %s", db.SessionAccessRecipient, accessInfo.AccessType)
	}
}

// TestGetSessionAccessType_SystemTakesPrecedenceOverPublic tests that system share is returned before public share
// (more specific access types take precedence)
func TestGetSessionAccessType_SystemTakesPrecedenceOverPublic(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create both public and system shares
	testutil.CreateTestShare(t, env, sessionID, true, nil, nil)

	systemShareID := testutil.CreateTestSystemShare(t, env, sessionID, nil)

	ctx := context.Background()

	// Should get system access (more specific than public)
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &viewer.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessSystem {
		t.Errorf("expected AccessType = %s (system takes precedence over public), got %s", db.SessionAccessSystem, accessInfo.AccessType)
	}
	if accessInfo.ShareID == nil || *accessInfo.ShareID != systemShareID {
		t.Errorf("expected ShareID = %d (system share), got %v", systemShareID, accessInfo.ShareID)
	}
}

// TestGetSessionAccessType_RecipientTakesPrecedenceOverSystem tests that recipient share is returned before system share
func TestGetSessionAccessType_RecipientTakesPrecedenceOverSystem(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create both system and recipient shares
	testutil.CreateTestSystemShare(t, env, sessionID, nil)

	recipientShareID := testutil.CreateTestShare(t, env, sessionID, false, nil, []string{"recipient@example.com"})

	ctx := context.Background()

	// Should get recipient access (more specific than system)
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &recipient.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessRecipient {
		t.Errorf("expected AccessType = %s (recipient takes precedence over system), got %s", db.SessionAccessRecipient, accessInfo.AccessType)
	}
	if accessInfo.ShareID == nil || *accessInfo.ShareID != recipientShareID {
		t.Errorf("expected ShareID = %d (recipient share), got %v", recipientShareID, accessInfo.ShareID)
	}
}

// =============================================================================
// GetSessionDetailWithAccess Tests
// =============================================================================

// TestGetSessionDetailWithAccess_Owner tests owner access returns full details
func TestGetSessionDetailWithAccess_Owner(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	ctx := context.Background()

	accessInfo := &db.SessionAccessInfo{AccessType: db.SessionAccessOwner}
	session, err := store.GetSessionDetailWithAccess(ctx, sessionID, &owner.ID, accessInfo, nil)
	if err != nil {
		t.Fatalf("GetSessionDetailWithAccess failed: %v", err)
	}

	if session.ID != sessionID {
		t.Errorf("expected session ID = %s, got %s", sessionID, session.ID)
	}
	if session.IsOwner == nil || !*session.IsOwner {
		t.Error("expected IsOwner = true for owner access")
	}
	// Owner should have access to hostname/username (even if nil in test data)
}

// TestGetSessionDetailWithAccess_SharedAccess tests shared access hides sensitive fields
func TestGetSessionDetailWithAccess_SharedAccess(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Add PII fields to the session
	_, err := env.DB.Exec(env.Ctx,
		"UPDATE sessions SET hostname = 'test-host', username = 'test-user', cwd = '/Users/test-user/dev/project', transcript_path = '/Users/test-user/.claude/transcript.jsonl' WHERE id = $1",
		sessionID)
	if err != nil {
		t.Fatalf("failed to update session: %v", err)
	}

	ctx := context.Background()

	shareID := int64(1)
	accessInfo := &db.SessionAccessInfo{AccessType: db.SessionAccessPublic, ShareID: &shareID}
	session, err := store.GetSessionDetailWithAccess(ctx, sessionID, &viewer.ID, accessInfo, nil)
	if err != nil {
		t.Fatalf("GetSessionDetailWithAccess failed: %v", err)
	}

	if session.ID != sessionID {
		t.Errorf("expected session ID = %s, got %s", sessionID, session.ID)
	}
	if session.IsOwner == nil || *session.IsOwner {
		t.Error("expected IsOwner = false for shared access")
	}
	// Shared access should NOT have any PII fields
	if session.Hostname != nil {
		t.Error("expected Hostname = nil for shared access")
	}
	if session.Username != nil {
		t.Error("expected Username = nil for shared access")
	}
	if session.CWD != nil {
		t.Error("expected CWD = nil for shared access")
	}
	if session.TranscriptPath != nil {
		t.Error("expected TranscriptPath = nil for shared access")
	}
}

// TestGetSessionDetailWithAccess_InactiveOwner tests that inactive owner blocks access
func TestGetSessionDetailWithAccess_InactiveOwner(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Deactivate owner
	userStore := &dbuser.Store{DB: env.DB}
	err := userStore.UpdateUserStatus(context.Background(), owner.ID, "inactive")
	if err != nil {
		t.Fatalf("failed to deactivate owner: %v", err)
	}

	ctx := context.Background()

	shareID := int64(1)
	accessInfo := &db.SessionAccessInfo{AccessType: db.SessionAccessPublic, ShareID: &shareID}
	_, err = store.GetSessionDetailWithAccess(ctx, sessionID, &viewer.ID, accessInfo, nil)
	if err != db.ErrOwnerInactive {
		t.Errorf("expected ErrOwnerInactive, got %v", err)
	}
}

// TestGetSessionDetailWithAccess_UpdatesLastAccessedAt tests that share's last_accessed_at is updated
func TestGetSessionDetailWithAccess_UpdatesLastAccessedAt(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create public share
	shareID := testutil.CreateTestShare(t, env, sessionID, true, nil, nil)

	ctx := context.Background()

	// Get initial last_accessed_at (should be NULL)
	var lastAccessedBefore *time.Time
	row := env.DB.QueryRow(env.Ctx, "SELECT last_accessed_at FROM session_shares WHERE id = $1", shareID)
	if err := row.Scan(&lastAccessedBefore); err != nil {
		t.Fatalf("failed to query share: %v", err)
	}
	if lastAccessedBefore != nil {
		t.Error("expected last_accessed_at to be NULL initially")
	}

	// Access the session
	accessInfo := &db.SessionAccessInfo{AccessType: db.SessionAccessPublic, ShareID: &shareID}
	_, err := store.GetSessionDetailWithAccess(ctx, sessionID, &viewer.ID, accessInfo, nil)
	if err != nil {
		t.Fatalf("GetSessionDetailWithAccess failed: %v", err)
	}

	// Check that last_accessed_at was updated
	var lastAccessedAfter *time.Time
	row = env.DB.QueryRow(env.Ctx, "SELECT last_accessed_at FROM session_shares WHERE id = $1", shareID)
	if err := row.Scan(&lastAccessedAfter); err != nil {
		t.Fatalf("failed to query share: %v", err)
	}
	if lastAccessedAfter == nil {
		t.Error("expected last_accessed_at to be set after access")
	}
}

// TestSessionDetailReaders_Equivalent locks the contract that the two
// SessionDetail readers — the owner-only one in db/session and the
// canonical-access one in db/access — return the same field values for
// the same owner+session input.
//
// The two readers are independent SQL implementations of "load a
// SessionDetail row." CF-347 added the Provider field to one and missed
// the other, which shipped a production bug. This test will fail the
// next time anyone adds a new SessionDetail column to one reader and
// not the other.
//
// IsOwner / SharedByEmail are intentionally set by the access path and
// not by the owner-only path; they are excluded from the comparison.
func TestSessionDetailReaders_Equivalent(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)

	// Three provider values are exercised because the canonical-vs-legacy
	// normalization is itself part of what the readers must agree on.
	providers := []struct {
		name      string
		stored    string
		canonical string
	}{
		{"claude-code", models.ProviderClaudeCode, models.ProviderClaudeCode},
		{"codex", models.ProviderCodex, models.ProviderCodex},
		{"legacy Claude Code", models.ProviderClaudeCodeLegacy, models.ProviderClaudeCode},
	}

	for _, p := range providers {
		t.Run(p.name, func(t *testing.T) {
			env.CleanDB(t)

			owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
			sessionID := testutil.CreateTestSessionWithProvider(
				t, env, owner.ID, "equiv-"+p.name, p.stored,
			)

			ctx := context.Background()
			sessionStore := &dbsession.Store{DB: env.DB}
			accessStore := &access.Store{DB: env.DB}

			fromSession, err := sessionStore.GetSessionDetail(ctx, sessionID, owner.ID)
			if err != nil {
				t.Fatalf("GetSessionDetail failed: %v", err)
			}

			ownerAccess := &db.SessionAccessInfo{AccessType: db.SessionAccessOwner}
			fromAccess, err := accessStore.GetSessionDetailWithAccess(ctx, sessionID, &owner.ID, ownerAccess, nil)
			if err != nil {
				t.Fatalf("GetSessionDetailWithAccess failed: %v", err)
			}

			// Both readers must canonicalize Provider identically.
			if fromSession.Provider != p.canonical {
				t.Errorf("GetSessionDetail: Provider = %q, want %q", fromSession.Provider, p.canonical)
			}
			if fromAccess.Provider != p.canonical {
				t.Errorf("GetSessionDetailWithAccess: Provider = %q, want %q", fromAccess.Provider, p.canonical)
			}

			// Normalize the access-path-only fields before structural compare.
			// IsOwner, SharedByEmail and AccessType (xtrf) are *intentional*
			// divergences: the access path computes them; the owner-only path
			// doesn't. Everything else must match.
			if fromAccess.AccessType != db.SessionAccessOwner {
				t.Errorf("GetSessionDetailWithAccess: AccessType = %q, want owner", fromAccess.AccessType)
			}
			cmpAccess := *fromAccess
			cmpAccess.IsOwner = nil
			cmpAccess.SharedByEmail = nil
			cmpAccess.AccessType = ""

			if !reflect.DeepEqual(*fromSession, cmpAccess) {
				t.Errorf("SessionDetail mismatch between readers:\n"+
					"  GetSessionDetail          = %+v\n"+
					"  GetSessionDetailWithAccess = %+v",
					*fromSession, cmpAccess)
			}
		})
	}
}

// TestGetSessionDetailWithAccess_SessionNotFound tests error for non-existent session
func TestGetSessionDetailWithAccess_SessionNotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")

	ctx := context.Background()

	accessInfo := &db.SessionAccessInfo{AccessType: db.SessionAccessPublic}
	_, err := store.GetSessionDetailWithAccess(ctx, "00000000-0000-0000-0000-000000000000", &viewer.ID, accessInfo, nil)
	if err != db.ErrSessionNotFound {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

// =============================================================================
// AuthMayHelp Tests (CF-132: Login Prompt for Non-Public Shares)
// =============================================================================

// TestGetSessionAccessType_AuthMayHelp_RecipientShare tests that AuthMayHelp is true
// when session has recipient shares and user is unauthenticated
func TestGetSessionAccessType_AuthMayHelp_RecipientShare(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create recipient share (non-public)
	testutil.CreateTestShare(t, env, sessionID, false, nil, []string{recipient.Email})

	ctx := context.Background()

	// Unauthenticated user should get AuthMayHelp=true
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, nil, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessNone, accessInfo.AccessType)
	}
	if !accessInfo.AuthMayHelp {
		t.Error("expected AuthMayHelp = true for session with recipient share")
	}
}

// TestGetSessionAccessType_AuthMayHelp_SystemShare tests that AuthMayHelp is true
// when session has system shares and user is unauthenticated
func TestGetSessionAccessType_AuthMayHelp_SystemShare(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create system share (non-public)
	testutil.CreateTestSystemShare(t, env, sessionID, nil)

	ctx := context.Background()

	// Unauthenticated user should get AuthMayHelp=true
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, nil, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessNone, accessInfo.AccessType)
	}
	if !accessInfo.AuthMayHelp {
		t.Error("expected AuthMayHelp = true for session with system share")
	}
}

// TestGetSessionAccessType_AuthMayHelp_NoShares tests that AuthMayHelp is false
// when session has no shares
func TestGetSessionAccessType_AuthMayHelp_NoShares(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	ctx := context.Background()

	// Unauthenticated user should get AuthMayHelp=false (no shares exist)
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, nil, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessNone, accessInfo.AccessType)
	}
	if accessInfo.AuthMayHelp {
		t.Error("expected AuthMayHelp = false for session with no shares")
	}
}

// TestGetSessionAccessType_AuthMayHelp_OnlyPublicShare tests that AuthMayHelp is false
// when session has only public shares (user already has access, no need to login)
func TestGetSessionAccessType_AuthMayHelp_OnlyPublicShare(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create public share
	testutil.CreateTestShare(t, env, sessionID, true, nil, nil)

	ctx := context.Background()

	// Unauthenticated user should get public access (not "no access")
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, nil, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	// With a public share, user gets access - AuthMayHelp is irrelevant
	if accessInfo.AccessType != db.SessionAccessPublic {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessPublic, accessInfo.AccessType)
	}
}

// TestGetSessionAccessType_AuthMayHelp_AuthenticatedNoAccess tests that AuthMayHelp is false
// when user is authenticated but has no access (they're already logged in)
func TestGetSessionAccessType_AuthMayHelp_AuthenticatedNoAccess(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	otherUser := testutil.CreateTestUser(t, env, "other@example.com", "Other")
	recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create recipient share for a different user
	testutil.CreateTestShare(t, env, sessionID, false, nil, []string{recipient.Email})

	ctx := context.Background()

	// Authenticated user (not the recipient) should get AuthMayHelp=false
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &otherUser.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessNone, accessInfo.AccessType)
	}
	if accessInfo.AuthMayHelp {
		t.Error("expected AuthMayHelp = false for authenticated user without access")
	}
}

// TestGetSessionAccessType_AuthMayHelp_ExpiredShare tests that AuthMayHelp is false
// when non-public shares exist but are expired
func TestGetSessionAccessType_AuthMayHelp_ExpiredShare(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create expired recipient share
	expiredAt := time.Now().Add(-24 * time.Hour) // Expired yesterday
	testutil.CreateTestShare(t, env, sessionID, false, &expiredAt, []string{recipient.Email})

	ctx := context.Background()

	// Unauthenticated user should get AuthMayHelp=false (share is expired)
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, nil, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessNone, accessInfo.AccessType)
	}
	if accessInfo.AuthMayHelp {
		t.Error("expected AuthMayHelp = false for session with only expired shares")
	}
}

// =============================================================================
// SharedByEmail Tests (CF-xxx: Show Owner Email for Shared Sessions)
// =============================================================================

// TestGetSessionDetailWithAccess_OwnerNoSharedByEmail tests that owner access does NOT include SharedByEmail
func TestGetSessionDetailWithAccess_OwnerNoSharedByEmail(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	ctx := context.Background()

	accessInfo := &db.SessionAccessInfo{AccessType: db.SessionAccessOwner}
	session, err := store.GetSessionDetailWithAccess(ctx, sessionID, &owner.ID, accessInfo, nil)
	if err != nil {
		t.Fatalf("GetSessionDetailWithAccess failed: %v", err)
	}

	if session.SharedByEmail != nil {
		t.Errorf("expected SharedByEmail = nil for owner access, got %q", *session.SharedByEmail)
	}
	if session.IsOwner == nil || !*session.IsOwner {
		t.Error("expected IsOwner = true for owner access")
	}
}

// TestGetSessionDetailWithAccess_PublicShareHidesOwnerEmail tests that public
// share access — reachable by anonymous viewers — never exposes the owner's
// email, neither via owner_email nor shared_by_email (p99d PII leak). Contrast
// with the system/recipient variants, where the entitled viewer keeps it.
func TestGetSessionDetailWithAccess_PublicShareHidesOwnerEmail(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create public share
	shareID := testutil.CreateTestShare(t, env, sessionID, true, nil, nil)

	ctx := context.Background()

	// Unauthenticated access via public share
	accessInfo := &db.SessionAccessInfo{AccessType: db.SessionAccessPublic, ShareID: &shareID}
	session, err := store.GetSessionDetailWithAccess(ctx, sessionID, nil, accessInfo, nil)
	if err != nil {
		t.Fatalf("GetSessionDetailWithAccess failed: %v", err)
	}

	if session.SharedByEmail != nil {
		t.Errorf("expected SharedByEmail = nil for public share access, got %q", *session.SharedByEmail)
	}
	if session.OwnerEmail != "" {
		t.Errorf("expected OwnerEmail = \"\" for public share access, got %q", session.OwnerEmail)
	}
	if session.IsOwner == nil || *session.IsOwner {
		t.Error("expected IsOwner = false for public share access")
	}
}

// TestGetSessionDetailWithAccess_SystemShareHasSharedByEmail tests that system share access includes SharedByEmail
func TestGetSessionDetailWithAccess_SystemShareHasSharedByEmail(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create system share
	shareID := testutil.CreateTestSystemShare(t, env, sessionID, nil)

	ctx := context.Background()

	accessInfo := &db.SessionAccessInfo{AccessType: db.SessionAccessSystem, ShareID: &shareID}
	session, err := store.GetSessionDetailWithAccess(ctx, sessionID, &viewer.ID, accessInfo, nil)
	if err != nil {
		t.Fatalf("GetSessionDetailWithAccess failed: %v", err)
	}

	if session.SharedByEmail == nil {
		t.Fatal("expected SharedByEmail to be set for system share access")
	}
	if *session.SharedByEmail != "owner@example.com" {
		t.Errorf("expected SharedByEmail = %q, got %q", "owner@example.com", *session.SharedByEmail)
	}
	if session.IsOwner == nil || *session.IsOwner {
		t.Error("expected IsOwner = false for system share access")
	}
}

// TestGetSessionDetailWithAccess_RecipientShareHasSharedByEmail tests that recipient share access includes SharedByEmail
func TestGetSessionDetailWithAccess_RecipientShareHasSharedByEmail(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	// Create private share with recipient
	shareID := testutil.CreateTestShare(t, env, sessionID, false, nil, []string{"recipient@example.com"})

	ctx := context.Background()

	accessInfo := &db.SessionAccessInfo{AccessType: db.SessionAccessRecipient, ShareID: &shareID}
	session, err := store.GetSessionDetailWithAccess(ctx, sessionID, &recipient.ID, accessInfo, nil)
	if err != nil {
		t.Fatalf("GetSessionDetailWithAccess failed: %v", err)
	}

	if session.SharedByEmail == nil {
		t.Fatal("expected SharedByEmail to be set for recipient share access")
	}
	if *session.SharedByEmail != "owner@example.com" {
		t.Errorf("expected SharedByEmail = %q, got %q", "owner@example.com", *session.SharedByEmail)
	}
	if session.IsOwner == nil || *session.IsOwner {
		t.Error("expected IsOwner = false for recipient share access")
	}
}

// =============================================================================
// ShareAllSessions Tests (on-prem mode)
// =============================================================================

// TestGetSessionAccessType_ShareAllSessions_Authenticated tests that any authenticated
// user gets system access when ShareAllSessions is enabled.
func TestGetSessionAccessType_ShareAllSessions_Authenticated(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	// Enable ShareAllSessions
	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")
	// No shares created

	ctx := context.Background()

	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &viewer.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessSystem {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessSystem, accessInfo.AccessType)
	}
	// ShareAllSessions should not return a ShareID (no rows to track)
	if accessInfo.ShareID != nil {
		t.Errorf("expected ShareID = nil for ShareAllSessions, got %v", accessInfo.ShareID)
	}
}

// TestGetSessionAccessType_ShareAllSessions_Unauthenticated tests that unauthenticated
// users still get no access when ShareAllSessions is enabled.
func TestGetSessionAccessType_ShareAllSessions_Unauthenticated(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	// Enable ShareAllSessions
	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	ctx := context.Background()

	// Unauthenticated (nil viewerUserID) should still get no access
	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, nil, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s, got %s", db.SessionAccessNone, accessInfo.AccessType)
	}
}

// TestGetSessionAccessType_ShareAllSessions_OwnerStillOwner tests that session owners
// still get owner access (not downgraded to system) when ShareAllSessions is enabled.
func TestGetSessionAccessType_ShareAllSessions_OwnerStillOwner(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	// Enable ShareAllSessions
	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = false }()

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")

	ctx := context.Background()

	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &owner.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessOwner {
		t.Errorf("expected AccessType = %s (owner takes precedence), got %s", db.SessionAccessOwner, accessInfo.AccessType)
	}
}

// TestGetSessionAccessType_ShareAllSessions_Disabled tests that default behavior
// is unchanged when ShareAllSessions is false.
func TestGetSessionAccessType_ShareAllSessions_Disabled(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	// ShareAllSessions is false by default
	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
	sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session")
	// No shares created

	ctx := context.Background()

	accessInfo, err := store.GetSessionAccessType(ctx, sessionID, &viewer.ID, nil)
	if err != nil {
		t.Fatalf("GetSessionAccessType failed: %v", err)
	}

	if accessInfo.AccessType != db.SessionAccessNone {
		t.Errorf("expected AccessType = %s (no shares, flag disabled), got %s", db.SessionAccessNone, accessInfo.AccessType)
	}
}

// TestGetSessionAccessType_OwnerUserIDIsSessionOwner: every access path
// reports the session OWNER's user id, never the viewer's, so read handlers
// can build the owner's S3 path and charge the owner's recap quota without a
// second session lookup (es1d).
func TestGetSessionAccessType_OwnerUserIDIsSessionOwner(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	store := &access.Store{DB: env.DB}

	owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
	viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
	recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")

	cases := []struct {
		name       string
		setup      func(sessionID string) // shares for the session
		shareAll   bool
		viewer     *int64
		adminCheck access.AdminCheck
		want       db.SessionAccessType
	}{
		{name: "owner", viewer: &owner.ID, want: db.SessionAccessOwner},
		{
			name:  "public share, anonymous",
			setup: func(id string) { testutil.CreateTestShare(t, env, id, true, nil, nil) },
			want:  db.SessionAccessPublic,
		},
		{
			name:   "public share, authenticated non-owner",
			setup:  func(id string) { testutil.CreateTestShare(t, env, id, true, nil, nil) },
			viewer: &viewer.ID,
			want:   db.SessionAccessPublic,
		},
		{
			name:   "system share",
			setup:  func(id string) { testutil.CreateTestSystemShare(t, env, id, nil) },
			viewer: &viewer.ID,
			want:   db.SessionAccessSystem,
		},
		{
			name:   "recipient share",
			setup:  func(id string) { testutil.CreateTestShare(t, env, id, false, nil, []string{"recipient@example.com"}) },
			viewer: &recipient.ID,
			want:   db.SessionAccessRecipient,
		},
		{name: "share-all", shareAll: true, viewer: &viewer.ID, want: db.SessionAccessSystem},
		{name: "admin, no shares", viewer: &viewer.ID, adminCheck: adminCheck(true, nil), want: db.SessionAccessAdmin},
		{
			name:       "admin, uncovered shares",
			setup:      func(id string) { testutil.CreateTestShare(t, env, id, false, nil, []string{"someone@example.com"}) },
			viewer:     &viewer.ID,
			adminCheck: adminCheck(true, nil),
			want:       db.SessionAccessAdmin,
		},
		{name: "no access", viewer: &viewer.ID, want: db.SessionAccessNone},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sessionID := testutil.CreateTestSession(t, env, owner.ID, "owner-id-session-"+string(rune('a'+i)))
			if tc.setup != nil {
				tc.setup(sessionID)
			}
			env.DB.ShareAllSessions = tc.shareAll
			defer func() { env.DB.ShareAllSessions = false }()

			info, err := store.GetSessionAccessType(context.Background(), sessionID, tc.viewer, tc.adminCheck)
			if err != nil {
				t.Fatalf("GetSessionAccessType failed: %v", err)
			}
			if info.AccessType != tc.want {
				t.Fatalf("AccessType = %s, want %s", info.AccessType, tc.want)
			}
			if info.OwnerUserID != owner.ID {
				t.Errorf("OwnerUserID must be the session owner (%d) for %s access, got %d", owner.ID, tc.want, info.OwnerUserID)
			}
		})
	}
}
