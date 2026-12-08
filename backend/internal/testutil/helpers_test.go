package testutil

import "testing"

// TestUserHelpers_ReturnFullRow pins that CreateTestUser and GetUserByEmail
// load every users column (6njv), so tests never compare against ghost
// zero-valued read_only/is_admin fields.
func TestUserHelpers_ReturnFullRow(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := SetupTestEnvironment(t)
	defer env.Cleanup(t)

	created := CreateTestUser(t, env, "helper-full@example.com", "Helper Full")
	AssertUserMatchesRow(t, env, created)

	if _, err := env.DB.Exec(env.Ctx,
		`UPDATE users SET is_admin = true, read_only = true WHERE id = $1`, created.ID); err != nil {
		t.Fatalf("set flags: %v", err)
	}

	got := GetUserByEmail(t, env, "helper-full@example.com")
	if got == nil {
		t.Fatal("GetUserByEmail returned nil for an existing user")
	}
	if !got.IsAdmin {
		t.Error("GetUserByEmail must return IsAdmin=true for an admin row")
	}
	if !got.ReadOnly {
		t.Error("GetUserByEmail must return ReadOnly=true for a read-only row")
	}
	AssertUserMatchesRow(t, env, got)

	if GetUserByEmail(t, env, "missing@example.com") != nil {
		t.Error("GetUserByEmail must return nil for a missing email")
	}
}
