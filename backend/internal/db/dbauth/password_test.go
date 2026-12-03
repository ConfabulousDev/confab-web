package dbauth_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/db/dbauth"
	dbuser "github.com/ConfabulousDev/confab-web/internal/db/user"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
	"golang.org/x/crypto/bcrypt"
)

// Helper to hash a password for tests
func hashPassword(t *testing.T, password string) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("failed to hash password: %v", err)
	}
	return string(hash)
}

// TestCreatePasswordUser tests creating users with password authentication
func TestCreatePasswordUser(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	t.Run("creates user with password identity", func(t *testing.T) {
		passwordHash := hashPassword(t, "testpassword")

		user, err := store.CreatePasswordUser(ctx, "test@example.com", passwordHash, false)
		if err != nil {
			t.Fatalf("CreatePasswordUser failed: %v", err)
		}

		if user.ID == 0 {
			t.Error("expected non-zero user ID")
		}
		if user.Email != "test@example.com" {
			t.Errorf("expected email test@example.com, got %s", user.Email)
		}
		if user.Status != "active" {
			t.Errorf("expected status active, got %s", user.Status)
		}
	})

	t.Run("sets name from email prefix", func(t *testing.T) {
		passwordHash := hashPassword(t, "testpassword")

		user, err := store.CreatePasswordUser(ctx, "john.doe@example.com", passwordHash, false)
		if err != nil {
			t.Fatalf("CreatePasswordUser failed: %v", err)
		}

		if user.Name == nil || *user.Name != "john.doe" {
			t.Errorf("expected name john.doe, got %v", user.Name)
		}
	})

	t.Run("creates admin user when isAdmin is true", func(t *testing.T) {
		passwordHash := hashPassword(t, "testpassword")

		user, err := store.CreatePasswordUser(ctx, "admin@example.com", passwordHash, true)
		if err != nil {
			t.Fatalf("CreatePasswordUser failed: %v", err)
		}

		isAdmin, err := store.IsUserAdmin(ctx, user.ID)
		if err != nil {
			t.Fatalf("IsUserAdmin failed: %v", err)
		}

		if !isAdmin {
			t.Error("expected user to be admin")
		}
	})

	t.Run("creates non-admin user when isAdmin is false", func(t *testing.T) {
		passwordHash := hashPassword(t, "testpassword")

		user, err := store.CreatePasswordUser(ctx, "regular@example.com", passwordHash, false)
		if err != nil {
			t.Fatalf("CreatePasswordUser failed: %v", err)
		}

		isAdmin, err := store.IsUserAdmin(ctx, user.ID)
		if err != nil {
			t.Fatalf("IsUserAdmin failed: %v", err)
		}

		if isAdmin {
			t.Error("expected user to not be admin")
		}
	})

	t.Run("fails for duplicate email", func(t *testing.T) {
		passwordHash := hashPassword(t, "testpassword")

		_, err := store.CreatePasswordUser(ctx, "duplicate@example.com", passwordHash, false)
		if err != nil {
			t.Fatalf("first CreatePasswordUser failed: %v", err)
		}

		_, err = store.CreatePasswordUser(ctx, "duplicate@example.com", passwordHash, false)
		if err == nil {
			t.Error("expected error for duplicate email")
		}
	})

	t.Run("resolves pending share recipients", func(t *testing.T) {
		// This test verifies the share recipient resolution code path
		// The actual share recipient logic is tested in share_test.go
		passwordHash := hashPassword(t, "testpassword")

		user, err := store.CreatePasswordUser(ctx, "sharerecipient@example.com", passwordHash, false)
		if err != nil {
			t.Fatalf("CreatePasswordUser failed: %v", err)
		}

		// Verify user was created (share resolution runs but may not have any pending shares)
		if user.ID == 0 {
			t.Error("expected non-zero user ID")
		}
	})
}

// TestAuthenticatePassword tests password authentication
func TestAuthenticatePassword(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Create test user
	password := "correctpassword"
	passwordHash := hashPassword(t, password)
	createdUser, err := store.CreatePasswordUser(ctx, "auth@example.com", passwordHash, false)
	if err != nil {
		t.Fatalf("CreatePasswordUser failed: %v", err)
	}

	t.Run("succeeds with correct password", func(t *testing.T) {
		user, err := store.AuthenticatePassword(ctx, "auth@example.com", password)
		if err != nil {
			t.Fatalf("AuthenticatePassword failed: %v", err)
		}

		if user.ID != createdUser.ID {
			t.Errorf("expected user ID %d, got %d", createdUser.ID, user.ID)
		}
		if user.Email != "auth@example.com" {
			t.Errorf("expected email auth@example.com, got %s", user.Email)
		}
	})

	t.Run("fails with incorrect password", func(t *testing.T) {
		_, err := store.AuthenticatePassword(ctx, "auth@example.com", "wrongpassword")
		if err != db.ErrInvalidCredentials {
			t.Errorf("expected ErrInvalidCredentials, got %v", err)
		}
	})

	t.Run("fails for non-existent user", func(t *testing.T) {
		_, err := store.AuthenticatePassword(ctx, "nonexistent@example.com", password)
		if err != db.ErrInvalidCredentials {
			t.Errorf("expected ErrInvalidCredentials, got %v", err)
		}
	})

	t.Run("fails with empty password", func(t *testing.T) {
		_, err := store.AuthenticatePassword(ctx, "auth@example.com", "")
		if err != db.ErrInvalidCredentials {
			t.Errorf("expected ErrInvalidCredentials, got %v", err)
		}
	})

	t.Run("resets failed attempts on success", func(t *testing.T) {
		// Create a fresh user for this test
		hash := hashPassword(t, "resettest")
		_, err := store.CreatePasswordUser(ctx, "reset@example.com", hash, false)
		if err != nil {
			t.Fatalf("CreatePasswordUser failed: %v", err)
		}

		// Fail a few times
		for range 3 {
			store.AuthenticatePassword(ctx, "reset@example.com", "wrongpassword")
		}

		// Succeed
		_, err = store.AuthenticatePassword(ctx, "reset@example.com", "resettest")
		if err != nil {
			t.Fatalf("AuthenticatePassword should succeed: %v", err)
		}

		// Fail again - should not immediately lock (attempts were reset)
		_, err = store.AuthenticatePassword(ctx, "reset@example.com", "wrongpassword")
		if err == db.ErrAccountLocked {
			t.Error("account should not be locked after successful login reset")
		}
	})
}

// TestAuthenticatePasswordLockout tests account lockout after failed attempts
func TestAuthenticatePasswordLockout(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Create test user
	password := "correctpassword"
	passwordHash := hashPassword(t, password)
	_, err := store.CreatePasswordUser(ctx, "lockout@example.com", passwordHash, false)
	if err != nil {
		t.Fatalf("CreatePasswordUser failed: %v", err)
	}

	t.Run("locks account after max failed attempts", func(t *testing.T) {
		// Fail MaxFailedAttempts times
		for i := range dbauth.MaxFailedAttempts {
			_, err := store.AuthenticatePassword(ctx, "lockout@example.com", "wrongpassword")
			if i < dbauth.MaxFailedAttempts-1 {
				if err != db.ErrInvalidCredentials {
					t.Errorf("attempt %d: expected ErrInvalidCredentials, got %v", i+1, err)
				}
			} else {
				// Last attempt should trigger lockout
				if err != db.ErrAccountLocked {
					t.Errorf("attempt %d: expected ErrAccountLocked, got %v", i+1, err)
				}
			}
		}
	})

	t.Run("rejects login attempts when locked", func(t *testing.T) {
		createAndLock(t, store, "locked@example.com", "lockeduser")

		// Try with correct password - should still be locked
		_, err := store.AuthenticatePassword(ctx, "locked@example.com", "lockeduser")
		if err != db.ErrAccountLocked {
			t.Errorf("expected ErrAccountLocked even with correct password, got %v", err)
		}
	})

	t.Run("increments failed attempts counter", func(t *testing.T) {
		// Create user for this test
		hash := hashPassword(t, "counter")
		_, err := store.CreatePasswordUser(ctx, "counter@example.com", hash, false)
		if err != nil {
			t.Fatalf("CreatePasswordUser failed: %v", err)
		}

		// Fail 2 times
		for range 2 {
			_, err := store.AuthenticatePassword(ctx, "counter@example.com", "wrongpassword")
			if err != db.ErrInvalidCredentials {
				t.Errorf("expected ErrInvalidCredentials, got %v", err)
			}
		}

		// Should still be able to login (not locked yet)
		_, err = store.AuthenticatePassword(ctx, "counter@example.com", "counter")
		if err != nil {
			t.Errorf("should still be able to login after 2 failures: %v", err)
		}
	})

	t.Run("wrong password after lockout expiry does not re-lock", func(t *testing.T) {
		const email = "expired-wrong@example.com"
		createAndLock(t, store, email, "expiredwrong")
		expireLock(t, env, email)

		_, err := store.AuthenticatePassword(ctx, email, "wrongpassword")
		if err != db.ErrInvalidCredentials {
			t.Fatalf("first wrong password after expiry: expected ErrInvalidCredentials, got %v", err)
		}
		attempts, lockedUntil := readLockState(t, env, email)
		if attempts != 1 {
			t.Errorf("failed_attempts after expiry + one failure: expected 1 (count restarted), got %d", attempts)
		}
		if lockedUntil != nil {
			t.Errorf("locked_until after expiry + one failure: expected NULL, got %v", *lockedUntil)
		}

		// A fresh full set of attempts: failures 2-4 are plain rejections,
		// failure 5 locks again.
		for i := 2; i <= dbauth.MaxFailedAttempts; i++ {
			_, err := store.AuthenticatePassword(ctx, email, "wrongpassword")
			want := db.ErrInvalidCredentials
			if i == dbauth.MaxFailedAttempts {
				want = db.ErrAccountLocked
			}
			if err != want {
				t.Errorf("failure %d after expiry: expected %v, got %v", i, want, err)
			}
		}
	})

	t.Run("wrong password within the lock window stays locked", func(t *testing.T) {
		const email = "active-lock@example.com"
		createAndLock(t, store, email, "activelock")
		_, lockedBefore := readLockState(t, env, email)
		if lockedBefore == nil {
			t.Fatal("expected locked_until to be set after max failed attempts")
		}

		_, err := store.AuthenticatePassword(ctx, email, "wrongpassword")
		if err != db.ErrAccountLocked {
			t.Fatalf("wrong password during active lock: expected ErrAccountLocked, got %v", err)
		}
		_, lockedAfter := readLockState(t, env, email)
		if lockedAfter == nil || lockedAfter.Before(*lockedBefore) {
			t.Errorf("locked_until during active lock: expected unchanged or later than %v, got %v", *lockedBefore, lockedAfter)
		}
	})

	t.Run("correct password after lockout expiry succeeds and resets", func(t *testing.T) {
		const email = "expired-right@example.com"
		createAndLock(t, store, email, "expiredright")
		expireLock(t, env, email)

		user, err := store.AuthenticatePassword(ctx, email, "expiredright")
		if err != nil {
			t.Fatalf("correct password after expiry: expected success, got %v", err)
		}
		if user == nil || user.Email != email {
			t.Fatalf("correct password after expiry: expected user %s, got %+v", email, user)
		}
		attempts, lockedUntil := readLockState(t, env, email)
		if attempts != 0 || lockedUntil != nil {
			t.Errorf("after successful login: expected failed_attempts=0 and locked_until NULL, got %d and %v", attempts, lockedUntil)
		}
	})
}

// createAndLock creates a password user and fails MaxFailedAttempts logins so
// the account ends up locked.
func createAndLock(t *testing.T, store *dbauth.Store, email, password string) {
	t.Helper()
	ctx := context.Background()
	if _, err := store.CreatePasswordUser(ctx, email, hashPassword(t, password), false); err != nil {
		t.Fatalf("CreatePasswordUser failed: %v", err)
	}
	for range dbauth.MaxFailedAttempts {
		store.AuthenticatePassword(ctx, email, "wrongpassword")
	}
}

// expireLock moves the identity's lock into the past, as if LockoutDuration
// had elapsed, leaving failed_attempts untouched.
func expireLock(t *testing.T, env *testutil.TestEnvironment, email string) {
	t.Helper()
	res, err := env.DB.Exec(context.Background(), `
		UPDATE identity_passwords SET locked_until = NOW() - interval '1 minute'
		WHERE identity_id = (SELECT id FROM user_identities WHERE provider = 'password' AND provider_id = $1)`, email)
	if err != nil {
		t.Fatalf("expire lock: %v", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("expire lock: expected 1 row updated, got %d", n)
	}
}

// readLockState returns the identity's failed_attempts and locked_until.
func readLockState(t *testing.T, env *testutil.TestEnvironment, email string) (int, *time.Time) {
	t.Helper()
	var attempts int
	var lockedUntil *time.Time
	err := env.DB.QueryRow(context.Background(), `
		SELECT p.failed_attempts, p.locked_until
		FROM identity_passwords p
		JOIN user_identities i ON i.id = p.identity_id
		WHERE i.provider = 'password' AND i.provider_id = $1`, email).Scan(&attempts, &lockedUntil)
	if err != nil {
		t.Fatalf("read lock state: %v", err)
	}
	return attempts, lockedUntil
}

// burstWrongPasswords fires n wrong-password logins for email at once and
// returns each call's error.
func burstWrongPasswords(t *testing.T, store *dbauth.Store, email string, n int) []error {
	t.Helper()
	ctx := context.Background()
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-start
			_, errs[i] = store.AuthenticatePassword(ctx, email, "wrongpassword")
		})
	}
	close(start)
	wg.Wait()
	return errs
}

// assertBurstCappedAtMaxAttempts checks the outcome of a concurrent burst of
// wrong guesses against an unlocked identity: exactly MaxFailedAttempts
// guesses got a bcrypt verdict (MaxFailedAttempts-1 rejections plus the one
// that set the lock), every other guess was turned away as locked, and the
// identity ends locked with failed_attempts == MaxFailedAttempts.
func assertBurstCappedAtMaxAttempts(t *testing.T, env *testutil.TestEnvironment, email string, errs []error, compares int64) {
	t.Helper()
	var invalid, locked int
	for i, err := range errs {
		switch err {
		case db.ErrInvalidCredentials:
			invalid++
		case db.ErrAccountLocked:
			locked++
		default:
			t.Errorf("guess %d: expected ErrInvalidCredentials or ErrAccountLocked, got %v", i, err)
		}
	}
	if invalid != dbauth.MaxFailedAttempts-1 {
		t.Errorf("concurrent wrong guesses must each be counted: expected %d ErrInvalidCredentials, got %d (and %d ErrAccountLocked)",
			dbauth.MaxFailedAttempts-1, invalid, locked)
	}
	if want := len(errs) - (dbauth.MaxFailedAttempts - 1); locked != want {
		t.Errorf("guesses past the limit must be locked out: expected %d ErrAccountLocked, got %d", want, locked)
	}
	attempts, lockedUntil := readLockState(t, env, email)
	if attempts != dbauth.MaxFailedAttempts {
		t.Errorf("failed_attempts after concurrent burst: expected %d, got %d", dbauth.MaxFailedAttempts, attempts)
	}
	if lockedUntil == nil {
		t.Error("locked_until after concurrent burst: expected the identity to be locked, got NULL")
	}
	if compares != dbauth.MaxFailedAttempts {
		t.Errorf("bcrypt verdicts per lock window must be capped: expected %d password comparisons, got %d",
			dbauth.MaxFailedAttempts, compares)
	}
}

// TestAuthenticatePasswordLockout_ConcurrentBurst: concurrent wrong guesses
// for one identity must each be counted, so a parallel burst gets at most
// MaxFailedAttempts password verdicts before the lock turns the rest away.
func TestAuthenticatePasswordLockout_ConcurrentBurst(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	const email = "burst@example.com"
	if _, err := store.CreatePasswordUser(context.Background(), email, hashPassword(t, "burstpassword"), false); err != nil {
		t.Fatalf("CreatePasswordUser failed: %v", err)
	}

	compares := dbauth.CountBcryptCompares(t)
	errs := burstWrongPasswords(t, store, email, 20)
	assertBurstCappedAtMaxAttempts(t, env, email, errs, compares.Load())
}

// TestAuthenticatePasswordLockout_ConcurrentBurstAfterExpiredLock: a burst
// that arrives after a lock expired restarts the count exactly once, then is
// capped at MaxFailedAttempts verdicts like a burst against a fresh identity.
func TestAuthenticatePasswordLockout_ConcurrentBurstAfterExpiredLock(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	const email = "burst-expired@example.com"
	createAndLock(t, store, email, "burstexpired")
	expireLock(t, env, email)

	compares := dbauth.CountBcryptCompares(t)
	errs := burstWrongPasswords(t, store, email, 20)
	assertBurstCappedAtMaxAttempts(t, env, email, errs, compares.Load())
}

// TestAuthenticatePasswordUnknownEmailPaysDummyCompare: an unknown email
// still costs exactly one bcrypt comparison (the dummy hash), so timing
// doesn't reveal whether the email exists.
func TestAuthenticatePasswordUnknownEmailPaysDummyCompare(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	compares := dbauth.CountBcryptCompares(t)
	_, err := store.AuthenticatePassword(context.Background(), "nobody@example.com", "whatever")
	if err != db.ErrInvalidCredentials {
		t.Errorf("unknown email: expected ErrInvalidCredentials, got %v", err)
	}
	if n := compares.Load(); n != 1 {
		t.Errorf("unknown email must pay one dummy bcrypt comparison: expected 1, got %d", n)
	}
}

// TestAuthenticatePasswordInactiveUser tests that inactive users cannot login
func TestAuthenticatePasswordInactiveUser(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Create and deactivate user
	password := "testpassword"
	passwordHash := hashPassword(t, password)
	user, err := store.CreatePasswordUser(ctx, "inactive@example.com", passwordHash, false)
	if err != nil {
		t.Fatalf("CreatePasswordUser failed: %v", err)
	}

	// Deactivate the user
	userStore := &dbuser.Store{DB: env.DB}
	err = userStore.UpdateUserStatus(ctx, user.ID, "inactive")
	if err != nil {
		t.Fatalf("UpdateUserStatus failed: %v", err)
	}

	// Try to login
	_, err = store.AuthenticatePassword(ctx, "inactive@example.com", password)
	if err != db.ErrInvalidCredentials {
		t.Errorf("expected ErrInvalidCredentials for inactive user, got %v", err)
	}

	// The attempt is counted before the password is checked and is not
	// reset for an inactive user, even with the correct password.
	if attempts, _ := readLockState(t, env, "inactive@example.com"); attempts != 1 {
		t.Errorf("failed_attempts after inactive user's login: expected 1 (attempt stays counted), got %d", attempts)
	}
}

// TestGetUserByEmail tests email lookup
func TestGetUserByEmail(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	// Create test user
	passwordHash := hashPassword(t, "testpassword")
	createdUser, err := store.CreatePasswordUser(ctx, "lookup@example.com", passwordHash, false)
	if err != nil {
		t.Fatalf("CreatePasswordUser failed: %v", err)
	}

	t.Run("finds existing user", func(t *testing.T) {
		user, err := store.GetUserByEmail(ctx, "lookup@example.com")
		if err != nil {
			t.Fatalf("GetUserByEmail failed: %v", err)
		}

		if user.ID != createdUser.ID {
			t.Errorf("expected user ID %d, got %d", createdUser.ID, user.ID)
		}
		if user.Email != "lookup@example.com" {
			t.Errorf("expected email lookup@example.com, got %s", user.Email)
		}
	})

	t.Run("returns ErrUserNotFound for non-existent user", func(t *testing.T) {
		_, err := store.GetUserByEmail(ctx, "nonexistent@example.com")
		if err != db.ErrUserNotFound {
			t.Errorf("expected ErrUserNotFound, got %v", err)
		}
	})

	t.Run("email lookup is case sensitive", func(t *testing.T) {
		// By design, emails are stored lowercase during creation
		// but lookup should be exact match
		_, err := store.GetUserByEmail(ctx, "LOOKUP@example.com")
		if err != db.ErrUserNotFound {
			t.Error("email lookup should be case sensitive")
		}
	})
}

// TestIsUserAdmin tests admin status checking
func TestIsUserAdmin(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	t.Run("returns true for admin user", func(t *testing.T) {
		hash := hashPassword(t, "adminpwd")
		adminUser, err := store.CreatePasswordUser(ctx, "isadmin@example.com", hash, true)
		if err != nil {
			t.Fatalf("CreatePasswordUser failed: %v", err)
		}

		isAdmin, err := store.IsUserAdmin(ctx, adminUser.ID)
		if err != nil {
			t.Fatalf("IsUserAdmin failed: %v", err)
		}

		if !isAdmin {
			t.Error("expected true for admin user")
		}
	})

	t.Run("returns false for non-admin user", func(t *testing.T) {
		hash := hashPassword(t, "regularpwd")
		regularUser, err := store.CreatePasswordUser(ctx, "notadmin@example.com", hash, false)
		if err != nil {
			t.Fatalf("CreatePasswordUser failed: %v", err)
		}

		isAdmin, err := store.IsUserAdmin(ctx, regularUser.ID)
		if err != nil {
			t.Fatalf("IsUserAdmin failed: %v", err)
		}

		if isAdmin {
			t.Error("expected false for non-admin user")
		}
	})

	t.Run("returns ErrUserNotFound for non-existent user", func(t *testing.T) {
		_, err := store.IsUserAdmin(ctx, 99999)
		if err != db.ErrUserNotFound {
			t.Errorf("expected ErrUserNotFound, got %v", err)
		}
	})

	t.Run("returns false for OAuth user (default)", func(t *testing.T) {
		oauthUser, err := store.FindOrCreateUserByOAuth(ctx, testutil.TestGitHubUser("oauth-admin-check"), true)
		if err != nil {
			t.Fatalf("FindOrCreateUserByOAuth failed: %v", err)
		}

		isAdmin, err := store.IsUserAdmin(ctx, oauthUser.ID)
		if err != nil {
			t.Fatalf("IsUserAdmin failed: %v", err)
		}

		if isAdmin {
			t.Error("OAuth users should default to non-admin")
		}
	})
}

// TestPasswordCredentialsTimestamps tests that timestamps are properly set
func TestPasswordCredentialsTimestamps(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}

	ctx := context.Background()

	t.Run("user creation sets timestamps", func(t *testing.T) {
		before := time.Now().Add(-time.Second)

		hash := hashPassword(t, "timestamps")
		user, err := store.CreatePasswordUser(ctx, "timestamps@example.com", hash, false)
		if err != nil {
			t.Fatalf("CreatePasswordUser failed: %v", err)
		}

		after := time.Now().Add(time.Second)

		if user.CreatedAt.Before(before) || user.CreatedAt.After(after) {
			t.Errorf("created_at outside expected range: %v", user.CreatedAt)
		}
		if user.UpdatedAt.Before(before) || user.UpdatedAt.After(after) {
			t.Errorf("updated_at outside expected range: %v", user.UpdatedAt)
		}
	})
}

// TestBootstrapPasswordAdmin tests the store-level admin bootstrap: it creates
// an admin only when the users table is empty, and is a non-error no-op
// otherwise (7ys0).
func TestBootstrapPasswordAdmin(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	store := &dbauth.Store{DB: env.DB}
	ctx := context.Background()

	t.Run("creates admin on empty database", func(t *testing.T) {
		env.CleanDB(t)

		user, created, err := store.BootstrapPasswordAdmin(ctx, "boot@example.com", hashPassword(t, "bootpass"))
		if err != nil {
			t.Fatalf("BootstrapPasswordAdmin failed: %v", err)
		}
		if !created || user == nil {
			t.Fatalf("expected created=true with a user, got created=%v user=%v", created, user)
		}
		if user.Email != "boot@example.com" || user.Name == nil || *user.Name != "boot" {
			t.Errorf("unexpected user: email=%q name=%v", user.Email, user.Name)
		}

		isAdmin, err := store.IsUserAdmin(ctx, user.ID)
		if err != nil {
			t.Fatalf("IsUserAdmin failed: %v", err)
		}
		if !isAdmin {
			t.Error("bootstrapped user should be admin")
		}

		if _, err := store.AuthenticatePassword(ctx, "boot@example.com", "bootpass"); err != nil {
			t.Errorf("bootstrapped admin should be able to log in: %v", err)
		}
	})

	t.Run("no-op when users already exist", func(t *testing.T) {
		env.CleanDB(t)
		testutil.CreateTestUser(t, env, "existing@example.com", "Existing")

		user, created, err := store.BootstrapPasswordAdmin(ctx, "boot2@example.com", hashPassword(t, "bootpass"))
		if err != nil {
			t.Fatalf("BootstrapPasswordAdmin should not error when users exist: %v", err)
		}
		if created || user != nil {
			t.Errorf("expected created=false and nil user, got created=%v user=%v", created, user)
		}

		if _, err := store.GetUserByEmail(ctx, "boot2@example.com"); err != db.ErrUserNotFound {
			t.Errorf("expected no user created, GetUserByEmail returned %v", err)
		}
	})

	t.Run("second call is a no-op", func(t *testing.T) {
		env.CleanDB(t)

		if _, created, err := store.BootstrapPasswordAdmin(ctx, "first@example.com", hashPassword(t, "pw")); err != nil || !created {
			t.Fatalf("first bootstrap: created=%v err=%v", created, err)
		}
		user, created, err := store.BootstrapPasswordAdmin(ctx, "first@example.com", hashPassword(t, "pw"))
		if err != nil {
			t.Fatalf("second bootstrap should not error (no duplicate-email error): %v", err)
		}
		if created || user != nil {
			t.Errorf("second bootstrap: expected created=false nil user, got created=%v user=%v", created, user)
		}
	})
}
