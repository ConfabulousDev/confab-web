package user_test

import (
	"context"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/db/dbauth"
	dbuser "github.com/ConfabulousDev/confab-web/internal/db/user"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// TestCountUsers_EmptyDatabase tests counting users in an empty database
func TestCountUsers_EmptyDatabase(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}

	ctx := context.Background()

	count, err := store.CountUsers(ctx)
	if err != nil {
		t.Fatalf("CountUsers failed: %v", err)
	}

	if count != 0 {
		t.Errorf("expected 0 users in empty database, got %d", count)
	}
}

// TestCountUsers_WithUsers tests counting users after creating some
func TestCountUsers_WithUsers(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Create 3 users
	users := []models.OAuthUserInfo{
		{Provider: models.ProviderGitHub, ProviderID: "gh-1", Email: "user1@example.com", Name: "User 1"},
		{Provider: models.ProviderGitHub, ProviderID: "gh-2", Email: "user2@example.com", Name: "User 2"},
		{Provider: models.ProviderGoogle, ProviderID: "google-1", Email: "user3@example.com", Name: "User 3"},
	}

	for _, info := range users {
		_, err := authStore.FindOrCreateUserByOAuth(ctx, info, true)
		if err != nil {
			t.Fatalf("FindOrCreateUserByOAuth failed for %s: %v", info.Email, err)
		}
	}

	count, err := store.CountUsers(ctx)
	if err != nil {
		t.Fatalf("CountUsers failed: %v", err)
	}

	if count != 3 {
		t.Errorf("expected 3 users, got %d", count)
	}
}

// TestCountUsers_AccountLinkingDoesNotDoubleCount tests that linked accounts count as one user
func TestCountUsers_AccountLinkingDoesNotDoubleCount(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Create user with GitHub
	githubInfo := models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "gh-linked",
		Email:      "linked@example.com",
		Name:       "Linked User",
	}
	_, err := authStore.FindOrCreateUserByOAuth(ctx, githubInfo, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth (GitHub) failed: %v", err)
	}

	// Link Google account with same email
	googleInfo := models.OAuthUserInfo{
		Provider:   models.ProviderGoogle,
		ProviderID: "google-linked",
		Email:      "linked@example.com",
		Name:       "Linked User",
	}
	_, err = authStore.FindOrCreateUserByOAuth(ctx, googleInfo, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth (Google) failed: %v", err)
	}

	count, err := store.CountUsers(ctx)
	if err != nil {
		t.Fatalf("CountUsers failed: %v", err)
	}

	// Should still be 1 user (account linking)
	if count != 1 {
		t.Errorf("expected 1 user after account linking, got %d", count)
	}
}

// TestUserExistsByEmail_NonExistent tests checking for a non-existent user
func TestUserExistsByEmail_NonExistent(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}

	ctx := context.Background()

	exists, err := store.UserExistsByEmail(ctx, "nonexistent@example.com")
	if err != nil {
		t.Fatalf("UserExistsByEmail failed: %v", err)
	}

	if exists {
		t.Error("expected user to not exist")
	}
}

// TestUserExistsByEmail_Exists tests checking for an existing user
func TestUserExistsByEmail_Exists(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Create a user
	info := models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "gh-exists",
		Email:      "exists@example.com",
		Name:       "Existing User",
	}
	_, err := authStore.FindOrCreateUserByOAuth(ctx, info, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	exists, err := store.UserExistsByEmail(ctx, "exists@example.com")
	if err != nil {
		t.Fatalf("UserExistsByEmail failed: %v", err)
	}

	if !exists {
		t.Error("expected user to exist")
	}
}

// TestUserExistsByEmail_EmailsStoredLowercase tests that emails are stored and matched in lowercase
// Note: Email normalization to lowercase happens at OAuth entry points (getGitHubUser, getGoogleUser)
// so by the time emails reach the database, they should already be lowercase.
// This test verifies the database layer works correctly with lowercase emails.
func TestUserExistsByEmail_EmailsStoredLowercase(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Create a user with lowercase email (as it would come from OAuth after normalization)
	info := models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "gh-case",
		Email:      "testuser@example.com",
		Name:       "Case Test User",
	}
	user, err := authStore.FindOrCreateUserByOAuth(ctx, info, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	// Verify the email was stored as provided (lowercase)
	if user.Email != "testuser@example.com" {
		t.Errorf("expected email to be stored as 'testuser@example.com', got %q", user.Email)
	}

	// Check with exact case - should find the user
	exists, err := store.UserExistsByEmail(ctx, "testuser@example.com")
	if err != nil {
		t.Fatalf("UserExistsByEmail failed: %v", err)
	}
	if !exists {
		t.Error("expected user to exist with lowercase email")
	}
}

// TestUserExistsByEmail_EmptyEmail tests checking with empty email
func TestUserExistsByEmail_EmptyEmail(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}

	ctx := context.Background()

	exists, err := store.UserExistsByEmail(ctx, "")
	if err != nil {
		t.Fatalf("UserExistsByEmail failed: %v", err)
	}

	if exists {
		t.Error("empty email should not match any user")
	}
}

// TestUserExistsByEmail_MultipleUsers tests with multiple users in database
func TestUserExistsByEmail_MultipleUsers(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Create multiple users
	users := []models.OAuthUserInfo{
		{Provider: models.ProviderGitHub, ProviderID: "gh-multi-1", Email: "multi1@example.com", Name: "Multi 1"},
		{Provider: models.ProviderGitHub, ProviderID: "gh-multi-2", Email: "multi2@example.com", Name: "Multi 2"},
		{Provider: models.ProviderGitHub, ProviderID: "gh-multi-3", Email: "multi3@example.com", Name: "Multi 3"},
	}

	for _, info := range users {
		_, err := authStore.FindOrCreateUserByOAuth(ctx, info, true)
		if err != nil {
			t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
		}
	}

	// Check each user exists
	for _, info := range users {
		exists, err := store.UserExistsByEmail(ctx, info.Email)
		if err != nil {
			t.Fatalf("UserExistsByEmail failed for %s: %v", info.Email, err)
		}
		if !exists {
			t.Errorf("expected user %s to exist", info.Email)
		}
	}

	// Check non-existent user
	exists, err := store.UserExistsByEmail(ctx, "notinlist@example.com")
	if err != nil {
		t.Fatalf("UserExistsByEmail failed: %v", err)
	}
	if exists {
		t.Error("expected user notinlist@example.com to not exist")
	}
}

// TestHasOwnSessions_NoSessions tests that a user with no sessions returns false
func TestHasOwnSessions_NoSessions(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	user, err := authStore.FindOrCreateUserByOAuth(ctx, models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "gh-no-sessions",
		Email:      "nosessions@example.com",
		Name:       "No Sessions User",
	}, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	has, err := store.HasOwnSessions(ctx, user.ID)
	if err != nil {
		t.Fatalf("HasOwnSessions failed: %v", err)
	}
	if has {
		t.Error("expected no sessions for new user")
	}
}

// TestHasOwnSessions_WithSessions tests that a user with sessions returns true
func TestHasOwnSessions_WithSessions(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	user, err := authStore.FindOrCreateUserByOAuth(ctx, models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "gh-with-sessions",
		Email:      "withsessions@example.com",
		Name:       "With Sessions User",
	}, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	// Create a session for this user
	testutil.CreateTestSession(t, env, user.ID, "ext-session-1")

	has, err := store.HasOwnSessions(ctx, user.ID)
	if err != nil {
		t.Fatalf("HasOwnSessions failed: %v", err)
	}
	if !has {
		t.Error("expected user to have sessions")
	}
}

// TestHasOwnSessions_OtherUserSessions tests that another user's sessions don't count
func TestHasOwnSessions_OtherUserSessions(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	user1, err := authStore.FindOrCreateUserByOAuth(ctx, models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "gh-user1",
		Email:      "user1-sessions@example.com",
		Name:       "User 1",
	}, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	user2, err := authStore.FindOrCreateUserByOAuth(ctx, models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "gh-user2",
		Email:      "user2-sessions@example.com",
		Name:       "User 2",
	}, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	// Create a session for user1 only
	testutil.CreateTestSession(t, env, user1.ID, "ext-session-other")

	// user2 should not have sessions
	has, err := store.HasOwnSessions(ctx, user2.ID)
	if err != nil {
		t.Fatalf("HasOwnSessions failed: %v", err)
	}
	if has {
		t.Error("expected user2 to not have sessions")
	}
}

// TestHasAPIKeys_NoKeys tests that a user with no API keys returns false
func TestHasAPIKeys_NoKeys(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	user, err := authStore.FindOrCreateUserByOAuth(ctx, models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "gh-no-keys",
		Email:      "nokeys@example.com",
		Name:       "No Keys User",
	}, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	has, err := store.HasAPIKeys(ctx, user.ID)
	if err != nil {
		t.Fatalf("HasAPIKeys failed: %v", err)
	}
	if has {
		t.Error("expected no API keys for new user")
	}
}

// TestHasAPIKeys_WithKeys tests that a user with API keys returns true
func TestHasAPIKeys_WithKeys(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	user, err := authStore.FindOrCreateUserByOAuth(ctx, models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "gh-with-keys",
		Email:      "withkeys@example.com",
		Name:       "With Keys User",
	}, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	// Create an API key for this user
	testutil.CreateTestAPIKey(t, env, user.ID, "test-key-hash", "Test Key")

	has, err := store.HasAPIKeys(ctx, user.ID)
	if err != nil {
		t.Fatalf("HasAPIKeys failed: %v", err)
	}
	if !has {
		t.Error("expected user to have API keys")
	}
}

// TestHasAPIKeys_OtherUserKeys tests that another user's API keys don't count
func TestHasAPIKeys_OtherUserKeys(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	user1, err := authStore.FindOrCreateUserByOAuth(ctx, models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "gh-key-user1",
		Email:      "user1-keys@example.com",
		Name:       "User 1",
	}, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	user2, err := authStore.FindOrCreateUserByOAuth(ctx, models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "gh-key-user2",
		Email:      "user2-keys@example.com",
		Name:       "User 2",
	}, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	// Create an API key for user1 only
	testutil.CreateTestAPIKey(t, env, user1.ID, "test-key-hash-other", "Test Key")

	// user2 should not have API keys
	has, err := store.HasAPIKeys(ctx, user2.ID)
	if err != nil {
		t.Fatalf("HasAPIKeys failed: %v", err)
	}
	if has {
		t.Error("expected user2 to not have API keys")
	}
}

// TestSetUserAdmin_RoundTrip guards the GetUserByID is_admin SELECT/Scan
// addition (subset-of-columns drift, per backend/CLAUDE.md) and the
// SetUserAdmin store method (5k4v).
func TestSetUserAdmin_RoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	ctx := context.Background()

	user := testutil.CreateTestUser(t, env, "admincol@example.com", "Admin Col")

	// Fresh user: is_admin false, round-trips through GetUserByID.
	got, err := store.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if got.IsAdmin {
		t.Error("new user should have IsAdmin=false")
	}

	// Grant → column flips, GetUserByID reflects it.
	if err := store.SetUserAdmin(ctx, user.ID, true); err != nil {
		t.Fatalf("SetUserAdmin(true): %v", err)
	}
	got, err = store.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID after grant: %v", err)
	}
	if !got.IsAdmin {
		t.Error("expected IsAdmin=true after SetUserAdmin(true)")
	}

	// Revoke → back to false.
	if err := store.SetUserAdmin(ctx, user.ID, false); err != nil {
		t.Fatalf("SetUserAdmin(false): %v", err)
	}
	got, _ = store.GetUserByID(ctx, user.ID)
	if got.IsAdmin {
		t.Error("expected IsAdmin=false after SetUserAdmin(false)")
	}

	// Missing user → ErrUserNotFound.
	if err := store.SetUserAdmin(ctx, 999999, true); err != db.ErrUserNotFound {
		t.Errorf("expected ErrUserNotFound for missing user, got %v", err)
	}
}

// TestGetUserByID tests lookup of an existing user and ErrUserNotFound for a
// missing one.
func TestGetUserByID(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	ctx := context.Background()

	created := testutil.CreateTestUser(t, env, "byid@example.com", "By ID")

	got, err := store.GetUserByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if got.ID != created.ID || got.Email != "byid@example.com" {
		t.Errorf("got id=%d email=%q, want id=%d email=%q", got.ID, got.Email, created.ID, "byid@example.com")
	}
	if got.Name == nil || *got.Name != "By ID" {
		t.Errorf("got name=%v, want %q", got.Name, "By ID")
	}
	if got.Status != models.UserStatusActive {
		t.Errorf("got status=%q, want %q", got.Status, models.UserStatusActive)
	}
	if got.ReadOnly || got.IsAdmin {
		t.Errorf("fresh user should have ReadOnly=false IsAdmin=false, got ReadOnly=%v IsAdmin=%v", got.ReadOnly, got.IsAdmin)
	}

	if _, err := store.GetUserByID(ctx, 999999); err != db.ErrUserNotFound {
		t.Errorf("expected ErrUserNotFound for missing user, got %v", err)
	}
}

// TestUpsertDemoIdentity tests both branches of the CF-483 demo upsert: a new
// row (preExisted=false) and flipping an existing real admin user
// (preExisted=true) to the demo shape.
func TestUpsertDemoIdentity(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	ctx := context.Background()

	assertDemoShape := func(t *testing.T, u *models.User) {
		t.Helper()
		if u.Name == nil || *u.Name != "Demo" {
			t.Errorf("name = %v, want Demo", u.Name)
		}
		if u.Status != models.UserStatusActive {
			t.Errorf("status = %q, want active", u.Status)
		}
		if !u.ReadOnly {
			t.Error("demo user should be read_only")
		}
		if u.IsAdmin {
			t.Error("returned demo user should not be admin")
		}
		testutil.AssertUserMatchesRow(t, env, u)
		full, err := store.GetUserByID(ctx, u.ID)
		if err != nil {
			t.Fatalf("GetUserByID: %v", err)
		}
		if full.IsAdmin {
			t.Error("demo user should not be admin")
		}
		if !full.ReadOnly {
			t.Error("demo user should be read_only in DB")
		}
	}

	t.Run("creates new demo user", func(t *testing.T) {
		env.CleanDB(t)

		u, preExisted, err := store.UpsertDemoIdentity(ctx, "demo@example.com")
		if err != nil {
			t.Fatalf("UpsertDemoIdentity: %v", err)
		}
		if preExisted {
			t.Error("expected preExisted=false for a new row")
		}
		if u.Email != "demo@example.com" {
			t.Errorf("email = %q, want demo@example.com", u.Email)
		}
		assertDemoShape(t, u)

		// Idempotent: a second call hits the conflict branch on the same row.
		u2, preExisted, err := store.UpsertDemoIdentity(ctx, "demo@example.com")
		if err != nil {
			t.Fatalf("second UpsertDemoIdentity: %v", err)
		}
		if !preExisted {
			t.Error("expected preExisted=true on the second call")
		}
		if u2.ID != u.ID {
			t.Errorf("second call returned id %d, want %d", u2.ID, u.ID)
		}
	})

	t.Run("flips existing real user", func(t *testing.T) {
		env.CleanDB(t)

		existing := testutil.CreateTestUser(t, env, "real@example.com", "Real Person")
		if err := store.SetUserAdmin(ctx, existing.ID, true); err != nil {
			t.Fatalf("SetUserAdmin: %v", err)
		}
		if err := store.UpdateUserStatus(ctx, existing.ID, models.UserStatusInactive); err != nil {
			t.Fatalf("UpdateUserStatus: %v", err)
		}

		u, preExisted, err := store.UpsertDemoIdentity(ctx, "real@example.com")
		if err != nil {
			t.Fatalf("UpsertDemoIdentity: %v", err)
		}
		if !preExisted {
			t.Error("expected preExisted=true when the email already exists")
		}
		if u.ID != existing.ID {
			t.Errorf("upsert returned id %d, want existing id %d", u.ID, existing.ID)
		}
		assertDemoShape(t, u)
	})
}

// TestDeletePasswordIdentitiesForUser tests that only the user's password
// identity is removed (cascading its credentials), other identities and users
// are untouched, and a repeat call is an idempotent no-op.
func TestDeletePasswordIdentitiesForUser(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}
	ctx := context.Background()

	countIdentities := func(t *testing.T, userID int64, provider string) int {
		t.Helper()
		var n int
		err := env.DB.QueryRow(env.Ctx,
			`SELECT COUNT(*) FROM user_identities WHERE user_id = $1 AND provider = $2`, userID, provider).Scan(&n)
		if err != nil {
			t.Fatalf("count identities: %v", err)
		}
		return n
	}

	target, err := authStore.CreatePasswordUser(ctx, "pwtarget@example.com", "unused-password-hash", false)
	if err != nil {
		t.Fatalf("CreatePasswordUser target: %v", err)
	}
	// Give the target a second, non-password identity that must survive.
	if _, err := env.DB.Exec(env.Ctx,
		`INSERT INTO user_identities (user_id, provider, provider_id, created_at) VALUES ($1, 'github', 'gh-pwtarget', NOW())`,
		target.ID); err != nil {
		t.Fatalf("insert github identity: %v", err)
	}
	bystander, err := authStore.CreatePasswordUser(ctx, "pwbystander@example.com", "unused-password-hash", false)
	if err != nil {
		t.Fatalf("CreatePasswordUser bystander: %v", err)
	}

	if err := store.DeletePasswordIdentitiesForUser(ctx, target.ID); err != nil {
		t.Fatalf("DeletePasswordIdentitiesForUser: %v", err)
	}

	if n := countIdentities(t, target.ID, "password"); n != 0 {
		t.Errorf("target password identities = %d, want 0", n)
	}
	if n := countIdentities(t, target.ID, "github"); n != 1 {
		t.Errorf("target github identities = %d, want 1", n)
	}
	if n := countIdentities(t, bystander.ID, "password"); n != 1 {
		t.Errorf("bystander password identities = %d, want 1", n)
	}
	var creds int
	if err := env.DB.QueryRow(env.Ctx, `SELECT COUNT(*) FROM identity_passwords`).Scan(&creds); err != nil {
		t.Fatalf("count identity_passwords: %v", err)
	}
	if creds != 1 {
		t.Errorf("identity_passwords rows = %d, want 1 (target's cascaded away, bystander's kept)", creds)
	}

	if err := store.DeletePasswordIdentitiesForUser(ctx, target.ID); err != nil {
		t.Errorf("second DeletePasswordIdentitiesForUser should be a no-op, got %v", err)
	}
}
