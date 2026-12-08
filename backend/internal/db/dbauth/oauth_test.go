package dbauth_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/db/dbauth"
	dbuser "github.com/ConfabulousDev/confab-web/internal/db/user"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

func TestFindOrCreateUserByOAuth_NewUser(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping database test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Create a new user via GitHub OAuth
	info := models.OAuthUserInfo{
		Provider:         models.ProviderGitHub,
		ProviderID:       "github-123456",
		ProviderUsername: "testuser",
		Email:            "test@example.com",
		Name:             "Test User",
		AvatarURL:        "https://github.com/avatar.png",
	}

	user, err := store.FindOrCreateUserByOAuth(ctx, info, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	// Verify user was created
	if user.ID == 0 {
		t.Error("Expected user ID to be set")
	}
	if user.Email != info.Email {
		t.Errorf("Expected email %q, got %q", info.Email, user.Email)
	}
	if user.Name == nil || *user.Name != info.Name {
		t.Errorf("Expected name %q, got %v", info.Name, user.Name)
	}
	if user.AvatarURL == nil || *user.AvatarURL != info.AvatarURL {
		t.Errorf("Expected avatar URL %q, got %v", info.AvatarURL, user.AvatarURL)
	}

	// Verify identity was created
	var identityCount int
	err = env.DB.QueryRow(ctx,
		`SELECT COUNT(*) FROM user_identities WHERE user_id = $1 AND provider = $2 AND provider_id = $3`,
		user.ID, info.Provider, info.ProviderID).Scan(&identityCount)
	if err != nil {
		t.Fatalf("Failed to query identity: %v", err)
	}
	if identityCount != 1 {
		t.Errorf("Expected 1 identity, got %d", identityCount)
	}

	// Verify provider_username was stored
	var providerUsername *string
	err = env.DB.QueryRow(ctx,
		`SELECT provider_username FROM user_identities WHERE user_id = $1 AND provider = $2`,
		user.ID, info.Provider).Scan(&providerUsername)
	if err != nil {
		t.Fatalf("Failed to query provider_username: %v", err)
	}
	if providerUsername == nil || *providerUsername != info.ProviderUsername {
		t.Errorf("Expected provider_username %q, got %v", info.ProviderUsername, providerUsername)
	}
}

func TestFindOrCreateUserByOAuth_ExistingIdentity(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping database test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Create initial user
	info := models.OAuthUserInfo{
		Provider:         models.ProviderGitHub,
		ProviderID:       "github-existing",
		ProviderUsername: "existinguser",
		Email:            "existing@example.com",
		Name:             "Existing User",
		AvatarURL:        "https://github.com/avatar1.png",
	}

	user1, err := store.FindOrCreateUserByOAuth(ctx, info, true)
	if err != nil {
		t.Fatalf("First FindOrCreateUserByOAuth failed: %v", err)
	}

	// Login again with updated profile info
	info.Name = "Updated Name"
	info.AvatarURL = "https://github.com/avatar2.png"
	info.ProviderUsername = "newusername"

	user2, err := store.FindOrCreateUserByOAuth(ctx, info, true)
	if err != nil {
		t.Fatalf("Second FindOrCreateUserByOAuth failed: %v", err)
	}

	// Should be the same user
	if user1.ID != user2.ID {
		t.Errorf("Expected same user ID %d, got %d", user1.ID, user2.ID)
	}

	// Verify profile was updated
	userStore := &dbuser.Store{DB: env.DB}
	updatedUser, err := userStore.GetUserByID(ctx, user1.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}
	if updatedUser.Name == nil || *updatedUser.Name != "Updated Name" {
		t.Errorf("Expected name %q, got %v", "Updated Name", updatedUser.Name)
	}
	if updatedUser.AvatarURL == nil || *updatedUser.AvatarURL != "https://github.com/avatar2.png" {
		t.Errorf("Expected avatar URL to be updated")
	}

	// Verify provider_username was updated
	var providerUsername *string
	err = env.DB.QueryRow(ctx,
		`SELECT provider_username FROM user_identities WHERE user_id = $1 AND provider = $2`,
		user1.ID, info.Provider).Scan(&providerUsername)
	if err != nil {
		t.Fatalf("Failed to query provider_username: %v", err)
	}
	if providerUsername == nil || *providerUsername != "newusername" {
		t.Errorf("Expected provider_username %q, got %v", "newusername", providerUsername)
	}

	// Verify still only one identity
	var identityCount int
	err = env.DB.QueryRow(ctx,
		`SELECT COUNT(*) FROM user_identities WHERE user_id = $1`,
		user1.ID).Scan(&identityCount)
	if err != nil {
		t.Fatalf("Failed to count identities: %v", err)
	}
	if identityCount != 1 {
		t.Errorf("Expected 1 identity, got %d", identityCount)
	}
}

func TestFindOrCreateUserByOAuth_AccountLinking_GitHubFirst(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping database test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	sharedEmail := "shared@example.com"

	// User signs in with GitHub first
	githubInfo := models.OAuthUserInfo{
		Provider:         models.ProviderGitHub,
		ProviderID:       "github-link-test",
		ProviderUsername: "githubuser",
		Email:            sharedEmail,
		Name:             "GitHub User",
		AvatarURL:        "https://github.com/avatar.png",
	}

	githubUser, err := store.FindOrCreateUserByOAuth(ctx, githubInfo, true)
	if err != nil {
		t.Fatalf("GitHub FindOrCreateUserByOAuth failed: %v", err)
	}

	// User signs in with Google (same email)
	googleInfo := models.OAuthUserInfo{
		Provider:         models.ProviderGoogle,
		ProviderID:       "google-link-test",
		ProviderUsername: "",
		Email:            sharedEmail,
		Name:             "Google User",
		AvatarURL:        "https://google.com/avatar.png",
	}

	googleUser, err := store.FindOrCreateUserByOAuth(ctx, googleInfo, true)
	if err != nil {
		t.Fatalf("Google FindOrCreateUserByOAuth failed: %v", err)
	}

	// Should be the SAME user (account linking)
	if githubUser.ID != googleUser.ID {
		t.Errorf("Expected accounts to be linked. GitHub user ID: %d, Google user ID: %d", githubUser.ID, googleUser.ID)
	}

	// Verify user has both identities
	var identityCount int
	err = env.DB.QueryRow(ctx,
		`SELECT COUNT(*) FROM user_identities WHERE user_id = $1`,
		githubUser.ID).Scan(&identityCount)
	if err != nil {
		t.Fatalf("Failed to count identities: %v", err)
	}
	if identityCount != 2 {
		t.Errorf("Expected 2 identities (GitHub + Google), got %d", identityCount)
	}

	// Verify both provider identities exist
	var githubIdentityExists, googleIdentityExists bool
	err = env.DB.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM user_identities WHERE user_id = $1 AND provider = 'github')`,
		githubUser.ID).Scan(&githubIdentityExists)
	if err != nil || !githubIdentityExists {
		t.Error("GitHub identity not found")
	}

	err = env.DB.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM user_identities WHERE user_id = $1 AND provider = 'google')`,
		githubUser.ID).Scan(&googleIdentityExists)
	if err != nil || !googleIdentityExists {
		t.Error("Google identity not found")
	}
}

func TestFindOrCreateUserByOAuth_AccountLinking_GoogleFirst(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping database test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	sharedEmail := "google-first@example.com"

	// User signs in with Google first
	googleInfo := models.OAuthUserInfo{
		Provider:         models.ProviderGoogle,
		ProviderID:       "google-first-test",
		ProviderUsername: "",
		Email:            sharedEmail,
		Name:             "Google User",
		AvatarURL:        "https://google.com/avatar.png",
	}

	googleUser, err := store.FindOrCreateUserByOAuth(ctx, googleInfo, true)
	if err != nil {
		t.Fatalf("Google FindOrCreateUserByOAuth failed: %v", err)
	}

	// User signs in with GitHub (same email)
	githubInfo := models.OAuthUserInfo{
		Provider:         models.ProviderGitHub,
		ProviderID:       "github-first-test",
		ProviderUsername: "githubuser2",
		Email:            sharedEmail,
		Name:             "GitHub User",
		AvatarURL:        "https://github.com/avatar.png",
	}

	githubUser, err := store.FindOrCreateUserByOAuth(ctx, githubInfo, true)
	if err != nil {
		t.Fatalf("GitHub FindOrCreateUserByOAuth failed: %v", err)
	}

	// Should be the SAME user (account linking)
	if googleUser.ID != githubUser.ID {
		t.Errorf("Expected accounts to be linked. Google user ID: %d, GitHub user ID: %d", googleUser.ID, githubUser.ID)
	}

	// Verify user has both identities
	var identityCount int
	err = env.DB.QueryRow(ctx,
		`SELECT COUNT(*) FROM user_identities WHERE user_id = $1`,
		googleUser.ID).Scan(&identityCount)
	if err != nil {
		t.Fatalf("Failed to count identities: %v", err)
	}
	if identityCount != 2 {
		t.Errorf("Expected 2 identities (GitHub + Google), got %d", identityCount)
	}
}

func TestFindOrCreateUserByOAuth_MultipleIdentitiesLogin(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping database test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	sharedEmail := "multi-login@example.com"

	// Create user with GitHub
	githubInfo := models.OAuthUserInfo{
		Provider:         models.ProviderGitHub,
		ProviderID:       "github-multi",
		ProviderUsername: "multiuser",
		Email:            sharedEmail,
		Name:             "Multi User",
		AvatarURL:        "https://github.com/avatar.png",
	}

	user1, err := store.FindOrCreateUserByOAuth(ctx, githubInfo, true)
	if err != nil {
		t.Fatalf("GitHub FindOrCreateUserByOAuth failed: %v", err)
	}

	// Link Google
	googleInfo := models.OAuthUserInfo{
		Provider:         models.ProviderGoogle,
		ProviderID:       "google-multi",
		ProviderUsername: "",
		Email:            sharedEmail,
		Name:             "Multi User",
		AvatarURL:        "https://google.com/avatar.png",
	}

	user2, err := store.FindOrCreateUserByOAuth(ctx, googleInfo, true)
	if err != nil {
		t.Fatalf("Google FindOrCreateUserByOAuth failed: %v", err)
	}

	// Both should be same user
	if user1.ID != user2.ID {
		t.Fatalf("Expected same user after linking")
	}

	// Now login again with GitHub - should find via identity, not email
	user3, err := store.FindOrCreateUserByOAuth(ctx, githubInfo, true)
	if err != nil {
		t.Fatalf("Second GitHub login failed: %v", err)
	}
	if user3.ID != user1.ID {
		t.Errorf("Login with GitHub should return same user. Expected %d, got %d", user1.ID, user3.ID)
	}

	// Login with Google - should find via identity, not email
	user4, err := store.FindOrCreateUserByOAuth(ctx, googleInfo, true)
	if err != nil {
		t.Fatalf("Second Google login failed: %v", err)
	}
	if user4.ID != user1.ID {
		t.Errorf("Login with Google should return same user. Expected %d, got %d", user1.ID, user4.ID)
	}

	// Still only 2 identities (not duplicated)
	var identityCount int
	err = env.DB.QueryRow(ctx,
		`SELECT COUNT(*) FROM user_identities WHERE user_id = $1`,
		user1.ID).Scan(&identityCount)
	if err != nil {
		t.Fatalf("Failed to count identities: %v", err)
	}
	if identityCount != 2 {
		t.Errorf("Expected 2 identities, got %d", identityCount)
	}
}

func TestFindOrCreateUserByOAuth_DifferentEmailsDifferentUsers(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping database test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// User 1 with GitHub
	user1Info := models.OAuthUserInfo{
		Provider:         models.ProviderGitHub,
		ProviderID:       "github-user1",
		ProviderUsername: "user1",
		Email:            "user1@example.com",
		Name:             "User One",
		AvatarURL:        "https://github.com/user1.png",
	}

	user1, err := store.FindOrCreateUserByOAuth(ctx, user1Info, true)
	if err != nil {
		t.Fatalf("User1 FindOrCreateUserByOAuth failed: %v", err)
	}

	// User 2 with GitHub (different email)
	user2Info := models.OAuthUserInfo{
		Provider:         models.ProviderGitHub,
		ProviderID:       "github-user2",
		ProviderUsername: "user2",
		Email:            "user2@example.com",
		Name:             "User Two",
		AvatarURL:        "https://github.com/user2.png",
	}

	user2, err := store.FindOrCreateUserByOAuth(ctx, user2Info, true)
	if err != nil {
		t.Fatalf("User2 FindOrCreateUserByOAuth failed: %v", err)
	}

	// Should be DIFFERENT users
	if user1.ID == user2.ID {
		t.Errorf("Expected different users, but got same ID: %d", user1.ID)
	}

	// Each should have their own identity
	var user1IdentityCount, user2IdentityCount int
	env.DB.QueryRow(ctx, `SELECT COUNT(*) FROM user_identities WHERE user_id = $1`, user1.ID).Scan(&user1IdentityCount)
	env.DB.QueryRow(ctx, `SELECT COUNT(*) FROM user_identities WHERE user_id = $1`, user2.ID).Scan(&user2IdentityCount)

	if user1IdentityCount != 1 || user2IdentityCount != 1 {
		t.Errorf("Expected 1 identity each, got user1=%d, user2=%d", user1IdentityCount, user2IdentityCount)
	}
}

func TestFindOrCreateUserByOAuth_SameProviderDifferentIDs(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping database test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Two GitHub accounts with different provider IDs and different emails
	// These should NOT be linked even if they try to use the same provider
	account1 := models.OAuthUserInfo{
		Provider:         models.ProviderGitHub,
		ProviderID:       "github-account-1",
		ProviderUsername: "account1",
		Email:            "account1@example.com",
		Name:             "Account One",
		AvatarURL:        "https://github.com/account1.png",
	}

	user1, err := store.FindOrCreateUserByOAuth(ctx, account1, true)
	if err != nil {
		t.Fatalf("Account1 FindOrCreateUserByOAuth failed: %v", err)
	}

	account2 := models.OAuthUserInfo{
		Provider:         models.ProviderGitHub,
		ProviderID:       "github-account-2",
		ProviderUsername: "account2",
		Email:            "account2@example.com",
		Name:             "Account Two",
		AvatarURL:        "https://github.com/account2.png",
	}

	user2, err := store.FindOrCreateUserByOAuth(ctx, account2, true)
	if err != nil {
		t.Fatalf("Account2 FindOrCreateUserByOAuth failed: %v", err)
	}

	// Should be different users
	if user1.ID == user2.ID {
		t.Errorf("Different GitHub accounts should create different users")
	}
}

func TestFindOrCreateUserByOAuth_ProviderIDUniqueness(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping database test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Same provider ID can exist for different providers
	// (e.g., GitHub user "123" and Google user "123" are different people)
	providerID := "shared-provider-id-123"

	githubUser := models.OAuthUserInfo{
		Provider:         models.ProviderGitHub,
		ProviderID:       providerID,
		ProviderUsername: "githubuser",
		Email:            "github-unique@example.com",
		Name:             "GitHub Unique",
		AvatarURL:        "https://github.com/unique.png",
	}

	user1, err := store.FindOrCreateUserByOAuth(ctx, githubUser, true)
	if err != nil {
		t.Fatalf("GitHub FindOrCreateUserByOAuth failed: %v", err)
	}

	googleUser := models.OAuthUserInfo{
		Provider:         models.ProviderGoogle,
		ProviderID:       providerID,
		ProviderUsername: "",
		Email:            "google-unique@example.com",
		Name:             "Google Unique",
		AvatarURL:        "https://google.com/unique.png",
	}

	user2, err := store.FindOrCreateUserByOAuth(ctx, googleUser, true)
	if err != nil {
		t.Fatalf("Google FindOrCreateUserByOAuth failed: %v", err)
	}

	// Should be different users because emails are different
	// (same provider_id but different providers and different emails)
	if user1.ID == user2.ID {
		t.Errorf("Same provider_id across different providers with different emails should create different users")
	}

	// Verify the UNIQUE(provider, provider_id) constraint allows this
	var identityCount int
	err = env.DB.QueryRow(ctx,
		`SELECT COUNT(*) FROM user_identities WHERE provider_id = $1`,
		providerID).Scan(&identityCount)
	if err != nil {
		t.Fatalf("Failed to count identities: %v", err)
	}
	if identityCount != 2 {
		t.Errorf("Expected 2 identities with same provider_id (different providers), got %d", identityCount)
	}
}

// providerIdentityCount returns how many user_identities rows of a given
// provider exist for a user. (CreatePasswordUser already creates a 'password'
// identity, so these tests assert on the specific provider being linked.)
func providerIdentityCount(t *testing.T, env *testutil.TestEnvironment, userID int64, provider models.OAuthProvider) int {
	t.Helper()
	var n int
	if err := env.DB.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM user_identities WHERE user_id = $1 AND provider = $2`, userID, provider).Scan(&n); err != nil {
		t.Fatalf("count identities: %v", err)
	}
	return n
}

// TestFindOrCreateUserByOAuth_AutoLinkDisabled_EmailCollisionRejected is the
// core cm4f guard: with auto-link OFF, a first-time OAuth login whose email
// matches an existing (password) account must NOT link — it returns
// ErrAutoLinkDisabled and inserts no identity row (no account takeover).
func TestFindOrCreateUserByOAuth_AutoLinkDisabled_EmailCollisionRejected(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping database test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}
	ctx := context.Background()

	// Existing local password account.
	pwUser, err := store.CreatePasswordUser(ctx, "victim@example.com", "bcrypt-hash", false)
	if err != nil {
		t.Fatalf("CreatePasswordUser: %v", err)
	}

	// Attacker-controlled OAuth identity with the SAME email, auto-link OFF.
	info := models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "github-attacker",
		Email:      "victim@example.com",
		Name:       "Attacker",
	}
	_, err = store.FindOrCreateUserByOAuth(ctx, info, false)
	if !errors.Is(err, db.ErrAutoLinkDisabled) {
		t.Fatalf("expected ErrAutoLinkDisabled, got %v", err)
	}

	// The password account must have gained NO github identity (no link).
	if n := providerIdentityCount(t, env, pwUser.ID, models.ProviderGitHub); n != 0 {
		t.Errorf("expected no github identity linked to the password account, got %d", n)
	}
}

// TestFindOrCreateUserByOAuth_AutoLinkEnabled_LinksToPasswordAccount confirms
// that with the flag ON the historical behavior is preserved: an email match
// links the new OAuth identity to the existing account.
func TestFindOrCreateUserByOAuth_AutoLinkEnabled_LinksToPasswordAccount(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping database test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}
	ctx := context.Background()

	pwUser, err := store.CreatePasswordUser(ctx, "owner@example.com", "bcrypt-hash", false)
	if err != nil {
		t.Fatalf("CreatePasswordUser: %v", err)
	}

	info := models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "github-owner",
		Email:      "owner@example.com",
		Name:       "Owner",
	}
	linked, err := store.FindOrCreateUserByOAuth(ctx, info, true)
	if err != nil {
		t.Fatalf("expected link to succeed with auto-link enabled, got %v", err)
	}
	if linked.ID != pwUser.ID {
		t.Errorf("expected to link to existing account %d, got %d", pwUser.ID, linked.ID)
	}
	if n := providerIdentityCount(t, env, pwUser.ID, models.ProviderGitHub); n != 1 {
		t.Errorf("expected 1 linked github identity, got %d", n)
	}
}

// TestFindOrCreateUserByOAuth_AutoLinkDisabled_ExistingIdentityUnaffected
// confirms the flag only gates first-time email linking: a user who ALREADY
// has the OAuth identity logs in fine even with auto-link OFF (step-1 path).
func TestFindOrCreateUserByOAuth_AutoLinkDisabled_ExistingIdentityUnaffected(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping database test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}
	ctx := context.Background()

	info := models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "github-returning",
		Email:      "returning@example.com",
		Name:       "Returning User",
	}
	// First login creates the identity (auto-link irrelevant — no collision).
	first, err := store.FindOrCreateUserByOAuth(ctx, info, false)
	if err != nil {
		t.Fatalf("first login: %v", err)
	}
	// Second login with the SAME identity must still succeed with auto-link OFF.
	second, err := store.FindOrCreateUserByOAuth(ctx, info, false)
	if err != nil {
		t.Fatalf("returning login with auto-link off should succeed, got %v", err)
	}
	if first.ID != second.ID {
		t.Errorf("expected same user on return, got %d then %d", first.ID, second.ID)
	}
}

// identityUsername returns provider_username for one identity, keyed the same
// way FindOrCreateUserByOAuth looks it up: (provider, provider_id). A NULL
// username reads as "<NULL>".
func identityUsername(t *testing.T, env *testutil.TestEnvironment, provider models.OAuthProvider, providerID string) string {
	t.Helper()
	var username *string
	if err := env.DB.QueryRow(context.Background(),
		`SELECT provider_username FROM user_identities WHERE provider = $1 AND provider_id = $2`,
		provider, providerID).Scan(&username); err != nil {
		t.Fatalf("read provider_username for %s/%s: %v", provider, providerID, err)
	}
	if username == nil {
		return "<NULL>"
	}
	return *username
}

// TestFindOrCreateUserByOAuth_UpdatesOnlyLoggedInIdentityUsername (z9sc): a
// user with two identities from the same provider must have only the identity
// that logged in get its provider_username refreshed. The other identity's
// username must survive untouched.
func TestFindOrCreateUserByOAuth_UpdatesOnlyLoggedInIdentityUsername(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping database test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}
	ctx := context.Background()

	infoA := models.OAuthUserInfo{
		Provider:         models.ProviderGitHub,
		ProviderID:       "1",
		ProviderUsername: "alice-a",
		Email:            "alice@example.com",
		Name:             "Alice",
	}
	user, err := store.FindOrCreateUserByOAuth(ctx, infoA, false)
	if err != nil {
		t.Fatalf("create user via identity A: %v", err)
	}

	// Identity B: a second GitHub account on the same user.
	if _, err := env.DB.Exec(ctx,
		`INSERT INTO user_identities (user_id, provider, provider_id, provider_username, created_at)
		 VALUES ($1, $2, '2', 'alice-b', NOW())`, user.ID, models.ProviderGitHub); err != nil {
		t.Fatalf("insert identity B: %v", err)
	}

	infoA.ProviderUsername = "alice-a2"
	again, err := store.FindOrCreateUserByOAuth(ctx, infoA, false)
	if err != nil {
		t.Fatalf("log in as identity A: %v", err)
	}
	if again.ID != user.ID {
		t.Fatalf("login as identity A resolved to user %d, want %d", again.ID, user.ID)
	}

	if got := identityUsername(t, env, models.ProviderGitHub, "1"); got != "alice-a2" {
		t.Errorf("identity A provider_username = %q, want %q (the logged-in identity must be refreshed)", got, "alice-a2")
	}
	if got := identityUsername(t, env, models.ProviderGitHub, "2"); got != "alice-b" {
		t.Errorf("identity B provider_username = %q, want %q (another identity of the same provider must not be overwritten)", got, "alice-b")
	}

	// An empty username from the provider leaves the stored one unchanged.
	infoA.ProviderUsername = ""
	if _, err := store.FindOrCreateUserByOAuth(ctx, infoA, false); err != nil {
		t.Fatalf("log in as identity A with empty username: %v", err)
	}
	if got := identityUsername(t, env, models.ProviderGitHub, "1"); got != "alice-a2" {
		t.Errorf("identity A provider_username after empty-username login = %q, want %q (empty must not clear it)", got, "alice-a2")
	}
	if got := identityUsername(t, env, models.ProviderGitHub, "2"); got != "alice-b" {
		t.Errorf("identity B provider_username after empty-username login = %q, want %q", got, "alice-b")
	}
}

// TestFindOrCreateUserByOAuth_ReturnsReadOnlyAndIsAdmin pins that every
// FindOrCreateUserByOAuth path loads the full users column set (6njv), so
// read_only and is_admin are never left as ghost zero values.
func TestFindOrCreateUserByOAuth_ReturnsReadOnlyAndIsAdmin(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping database test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}
	ctx := context.Background()

	t.Run("existing identity returns read_only and is_admin", func(t *testing.T) {
		env.CleanDB(t)
		info := testutil.TestGitHubUser("flags-step1")
		created, err := store.FindOrCreateUserByOAuth(ctx, info, false)
		if err != nil {
			t.Fatalf("first FindOrCreateUserByOAuth: %v", err)
		}
		if _, err := env.DB.Exec(ctx, `UPDATE users SET is_admin = true, read_only = true WHERE id = $1`, created.ID); err != nil {
			t.Fatalf("set flags: %v", err)
		}

		got, err := store.FindOrCreateUserByOAuth(ctx, info, false)
		if err != nil {
			t.Fatalf("second FindOrCreateUserByOAuth: %v", err)
		}
		if !got.IsAdmin {
			t.Error("identity login must return IsAdmin=true for an admin row")
		}
		if !got.ReadOnly {
			t.Error("identity login must return ReadOnly=true for a read-only row")
		}
	})

	t.Run("email auto-link returns is_admin", func(t *testing.T) {
		env.CleanDB(t)
		existing, err := store.CreatePasswordUser(ctx, "link-admin@example.com", hashPassword(t, "pw"), true)
		if err != nil {
			t.Fatalf("CreatePasswordUser: %v", err)
		}

		info := testutil.TestGitHubUser("flags-step2")
		info.Email = "link-admin@example.com"
		got, err := store.FindOrCreateUserByOAuth(ctx, info, true)
		if err != nil {
			t.Fatalf("FindOrCreateUserByOAuth: %v", err)
		}
		if got.ID != existing.ID {
			t.Fatalf("linked to user %d, want %d", got.ID, existing.ID)
		}
		if !got.IsAdmin {
			t.Error("email auto-link must return IsAdmin=true for an admin row")
		}
		if got.ReadOnly {
			t.Error("email auto-link returned ReadOnly=true for a writable row")
		}
	})

	t.Run("new user returns the full row", func(t *testing.T) {
		env.CleanDB(t)
		// INSERT…RETURNING yields DB defaults (false/false) here, so this
		// can't tell "column scanned" from "column omitted"; the guard is
		// that the site uses db.UserScanTargets, pinned by its unit test.
		got, err := store.FindOrCreateUserByOAuth(ctx, testutil.TestGitHubUser("flags-step3"), false)
		if err != nil {
			t.Fatalf("FindOrCreateUserByOAuth: %v", err)
		}
		testutil.AssertUserMatchesRow(t, env, got)
	})
}
