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

// TestListAllUsers_EmptyDatabase tests listing users in an empty database
func TestListAllUsers_EmptyDatabase(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}

	ctx := context.Background()

	users, err := store.ListAllUsers(ctx)
	if err != nil {
		t.Fatalf("ListAllUsers failed: %v", err)
	}

	if len(users) != 0 {
		t.Errorf("expected 0 users in empty database, got %d", len(users))
	}
}

// TestListAllUsers_WithUsers tests listing multiple users
func TestListAllUsers_WithUsers(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Create 3 users
	oauthUsers := []models.OAuthUserInfo{
		{Provider: models.ProviderGitHub, ProviderID: "gh-list-1", Email: "list1@example.com", Name: "List User 1"},
		{Provider: models.ProviderGitHub, ProviderID: "gh-list-2", Email: "list2@example.com", Name: "List User 2"},
		{Provider: models.ProviderGoogle, ProviderID: "google-list-1", Email: "list3@example.com", Name: "List User 3"},
	}

	for _, info := range oauthUsers {
		_, err := authStore.FindOrCreateUserByOAuth(ctx, info, true)
		if err != nil {
			t.Fatalf("FindOrCreateUserByOAuth failed for %s: %v", info.Email, err)
		}
	}

	users, err := store.ListAllUsers(ctx)
	if err != nil {
		t.Fatalf("ListAllUsers failed: %v", err)
	}

	if len(users) != 3 {
		t.Errorf("expected 3 users, got %d", len(users))
	}

	// Verify all users have active status
	for _, u := range users {
		if u.Status != models.UserStatusActive {
			t.Errorf("expected user %s to have active status, got %s", u.Email, u.Status)
		}
	}
}

// TestListEffectiveAdminIDs verifies the effective-admin set (g0bq): active
// column admins + active env super-admins (by email); inactive users and
// env-super-admin emails with no matching user row are excluded.
func TestListEffectiveAdminIDs(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	ctx := context.Background()

	columnAdmin := testutil.CreateTestUser(t, env, "col-admin@example.com", "Col Admin")
	envAdmin := testutil.CreateTestUser(t, env, "env-admin@example.com", "Env Admin")
	regular := testutil.CreateTestUser(t, env, "regular@example.com", "Regular")
	inactiveColAdmin := testutil.CreateTestUser(t, env, "inactive-admin@example.com", "Inactive Admin")

	if err := store.SetUserAdmin(ctx, columnAdmin.ID, true); err != nil {
		t.Fatalf("SetUserAdmin(columnAdmin): %v", err)
	}
	if err := store.SetUserAdmin(ctx, inactiveColAdmin.ID, true); err != nil {
		t.Fatalf("SetUserAdmin(inactiveColAdmin): %v", err)
	}
	if err := store.UpdateUserStatus(ctx, inactiveColAdmin.ID, models.UserStatusInactive); err != nil {
		t.Fatalf("UpdateUserStatus(inactiveColAdmin): %v", err)
	}

	// env super-admins: envAdmin (has an active row) + a ghost email (no row).
	superAdmins := []string{"env-admin@example.com", "ghost@example.com"}
	ids, err := store.ListEffectiveAdminIDs(ctx, superAdmins)
	if err != nil {
		t.Fatalf("ListEffectiveAdminIDs: %v", err)
	}

	got := map[int64]bool{}
	for _, id := range ids {
		got[id] = true
	}
	if !got[columnAdmin.ID] {
		t.Error("column admin (active, is_admin) should be effective")
	}
	if !got[envAdmin.ID] {
		t.Error("env super-admin with an active row should be effective")
	}
	if got[regular.ID] {
		t.Error("regular user must not be effective")
	}
	if got[inactiveColAdmin.ID] {
		t.Error("inactive column admin must be excluded")
	}
	if len(ids) != 2 {
		t.Errorf("effective admin count = %d, want 2 (ghost email with no user row excluded)", len(ids))
	}
}

// TestListAllUsers_IncludesInactiveUsers tests that inactive users are included
func TestListAllUsers_IncludesInactiveUsers(t *testing.T) {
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
		ProviderID: "gh-inactive-list",
		Email:      "inactive-list@example.com",
		Name:       "Inactive List User",
	}
	user, err := authStore.FindOrCreateUserByOAuth(ctx, info, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	// Deactivate the user
	err = store.UpdateUserStatus(ctx, user.ID, models.UserStatusInactive)
	if err != nil {
		t.Fatalf("UpdateUserStatus failed: %v", err)
	}

	// List should still include inactive user
	users, err := store.ListAllUsers(ctx)
	if err != nil {
		t.Fatalf("ListAllUsers failed: %v", err)
	}

	if len(users) != 1 {
		t.Errorf("expected 1 user, got %d", len(users))
	}

	if users[0].Status != models.UserStatusInactive {
		t.Errorf("expected user to have inactive status, got %s", users[0].Status)
	}
}

// TestUpdateUserStatus_Deactivate tests deactivating a user
func TestUpdateUserStatus_Deactivate(t *testing.T) {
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
		ProviderID: "gh-deactivate",
		Email:      "deactivate@example.com",
		Name:       "Deactivate User",
	}
	user, err := authStore.FindOrCreateUserByOAuth(ctx, info, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	// Verify initial status is active
	if user.Status != models.UserStatusActive {
		t.Fatalf("expected initial status to be active, got %s", user.Status)
	}

	// Deactivate the user
	err = store.UpdateUserStatus(ctx, user.ID, models.UserStatusInactive)
	if err != nil {
		t.Fatalf("UpdateUserStatus failed: %v", err)
	}

	// Verify status changed
	updatedUser, err := store.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}

	if updatedUser.Status != models.UserStatusInactive {
		t.Errorf("expected status to be inactive, got %s", updatedUser.Status)
	}
}

// TestUpdateUserStatus_Reactivate tests reactivating a deactivated user
func TestUpdateUserStatus_Reactivate(t *testing.T) {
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
		ProviderID: "gh-reactivate",
		Email:      "reactivate@example.com",
		Name:       "Reactivate User",
	}
	user, err := authStore.FindOrCreateUserByOAuth(ctx, info, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	// Deactivate first
	err = store.UpdateUserStatus(ctx, user.ID, models.UserStatusInactive)
	if err != nil {
		t.Fatalf("UpdateUserStatus (deactivate) failed: %v", err)
	}

	// Reactivate
	err = store.UpdateUserStatus(ctx, user.ID, models.UserStatusActive)
	if err != nil {
		t.Fatalf("UpdateUserStatus (reactivate) failed: %v", err)
	}

	// Verify status changed back
	updatedUser, err := store.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}

	if updatedUser.Status != models.UserStatusActive {
		t.Errorf("expected status to be active, got %s", updatedUser.Status)
	}
}

// TestUpdateUserStatus_NonExistentUser tests updating status of non-existent user
func TestUpdateUserStatus_NonExistentUser(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}

	ctx := context.Background()

	err := store.UpdateUserStatus(ctx, 99999, models.UserStatusInactive)
	if err != db.ErrUserNotFound {
		t.Errorf("expected ErrUserNotFound, got %v", err)
	}
}

// TestDeleteUser_Success tests successfully deleting a user
func TestDeleteUser_Success(t *testing.T) {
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
		ProviderID: "gh-delete",
		Email:      "delete@example.com",
		Name:       "Delete User",
	}
	user, err := authStore.FindOrCreateUserByOAuth(ctx, info, true)
	if err != nil {
		t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
	}

	// Delete the user
	if err := store.DeleteUser(ctx, user.ID); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}

	// Verify user no longer exists
	_, err = store.GetUserByID(ctx, user.ID)
	if err != db.ErrUserNotFound {
		t.Errorf("expected ErrUserNotFound after deletion, got %v", err)
	}
}

// TestDeleteUser_CascadesAPIKeys tests that deleting user cascades to API keys
func TestDeleteUser_CascadesAPIKeys(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	authStore := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Create a user with an API key
	user := testutil.CreateTestUser(t, env, "cascade-keys@example.com", "Cascade Keys User")
	testutil.CreateTestAPIKey(t, env, user.ID, "testhash123", "test-key")

	// Verify API key exists
	keys, err := authStore.ListAPIKeys(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListAPIKeys failed: %v", err)
	}
	if len(keys) != 1 {
		t.Fatalf("expected 1 API key, got %d", len(keys))
	}

	// Delete the user
	if err := store.DeleteUser(ctx, user.ID); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}

	// API keys should be gone (cascade delete)
	keys, err = authStore.ListAPIKeys(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListAPIKeys failed: %v", err)
	}
	if len(keys) != 0 {
		t.Errorf("expected 0 API keys after user deletion, got %d", len(keys))
	}
}

// TestDeleteUser_NonExistentUser tests deleting a non-existent user
func TestDeleteUser_NonExistentUser(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}

	ctx := context.Background()

	err := store.DeleteUser(ctx, 99999)
	if err != db.ErrUserNotFound {
		t.Errorf("expected ErrUserNotFound, got %v", err)
	}
}

// TestDeleteUser_CascadesSessions tests that deleting user cascades to sessions
func TestDeleteUser_CascadesSessions(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}

	ctx := context.Background()

	// Create a user with a session
	user := testutil.CreateTestUser(t, env, "cascade-sessions@example.com", "Cascade Sessions User")
	testutil.CreateTestSession(t, env, user.ID, "external-cascade")

	// Verify session exists
	sessionIDs := testutil.UserSessionIDs(t, env, user.ID)
	if len(sessionIDs) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessionIDs))
	}

	// Delete the user
	if err := store.DeleteUser(ctx, user.ID); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}

	// Sessions should be gone (cascade delete)
	sessionIDs = testutil.UserSessionIDs(t, env, user.ID)
	if len(sessionIDs) != 0 {
		t.Errorf("expected 0 sessions after user deletion, got %d", len(sessionIDs))
	}
}

// TestListAllUsers_ReturnsFullUserColumns pins that ListAllUsers loads every
// users column (6njv). It used to omit read_only, so a demo row came back
// with ReadOnly=false.
func TestListAllUsers_ReturnsFullUserColumns(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbuser.Store{DB: env.DB}
	ctx := context.Background()

	demo, _, err := store.UpsertDemoIdentity(ctx, "list-demo@example.com")
	if err != nil {
		t.Fatalf("UpsertDemoIdentity: %v", err)
	}
	admin := testutil.CreateTestUser(t, env, "list-admin@example.com", "List Admin")
	if err := store.SetUserAdmin(ctx, admin.ID, true); err != nil {
		t.Fatalf("SetUserAdmin: %v", err)
	}

	users, err := store.ListAllUsers(ctx)
	if err != nil {
		t.Fatalf("ListAllUsers: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("got %d users, want 2", len(users))
	}
	for i := range users {
		testutil.AssertUserMatchesRow(t, env, &users[i].User)
		switch users[i].ID {
		case demo.ID:
			if !users[i].ReadOnly {
				t.Error("demo row must list with ReadOnly=true")
			}
			if users[i].IsAdmin {
				t.Error("demo row listed with IsAdmin=true")
			}
		case admin.ID:
			if !users[i].IsAdmin {
				t.Error("admin row must list with IsAdmin=true")
			}
			if users[i].ReadOnly {
				t.Error("admin row listed with ReadOnly=true")
			}
		}
	}
}
