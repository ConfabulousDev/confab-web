package dbauth

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/models"
)

// Password authentication constants
const (
	MaxFailedAttempts = 5
	LockoutDuration   = 15 * time.Minute

	// BcryptCost is the cost factor for bcrypt hashing.
	// 12 is a good balance of security and performance (~250ms on modern hardware).
	// It lives here rather than in internal/auth (which aliases it as
	// auth.BcryptCost) because auth imports dbauth, and dummyPasswordHash must
	// stay at the same cost.
	BcryptCost = 12
)

// dummyPasswordHash is a real bcrypt hash at BcryptCost of a random,
// discarded string. AuthenticatePassword compares against it when no password
// identity matches the email, so an unknown email costs the same bcrypt work
// as a known email with a wrong password. It must be a well-formed hash at
// BcryptCost: bcrypt rejects a malformed hash before doing any key expansion,
// which would reopen the user-enumeration timing gap. Regenerate it if
// BcryptCost changes (TestDummyPasswordHashIsValidAtBcryptCost enforces this).
const dummyPasswordHash = "$2a$12$baXy3aUqA6YTfCrnFu9Iv.Y.fkuZA/N/tVOakmzltx87fa3xkl1GC"

// compareHashAndPassword is the bcrypt comparison AuthenticatePassword uses.
// It is a variable only so tests can count comparisons (export_test.go).
var compareHashAndPassword = bcrypt.CompareHashAndPassword

// AuthenticatePassword verifies email/password and returns the user if valid.
// After MaxFailedAttempts consecutive failures the identity is locked for
// LockoutDuration; a successful login or the first failure after the lock
// expires restarts the count.
//
// An attempt is counted when it starts, before the password is checked: a
// short transaction locks the identity_passwords row, increments
// failed_attempts and sets the lock on the MaxFailedAttempts-th attempt, then
// commits. bcrypt runs afterwards with no transaction or row lock held, and a
// correct password resets the count. Concurrent guesses therefore serialize on
// the row only for the counting step, and at most MaxFailedAttempts of them
// get a password verdict per lock window, across server instances.
func (s *Store) AuthenticatePassword(ctx context.Context, email, password string) (*models.User, error) {
	attempt, err := s.reservePasswordAttempt(ctx, email)
	if err == db.ErrInvalidCredentials {
		// No such user: still pay a full-cost bcrypt comparison so response
		// timing doesn't reveal whether the email exists. The result is
		// irrelevant; the caller always gets ErrInvalidCredentials.
		_ = compareHashAndPassword([]byte(dummyPasswordHash), []byte(password))
		return nil, db.ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}

	// The attempt is already counted, so a wrong password needs no write.
	if err := compareHashAndPassword([]byte(attempt.passwordHash), []byte(password)); err != nil {
		if attempt.setLock {
			return nil, db.ErrAccountLocked
		}
		return nil, db.ErrInvalidCredentials
	}

	// An inactive user's attempt stays counted, even with the right password.
	if attempt.user.Status == models.UserStatusInactive {
		return nil, db.ErrInvalidCredentials
	}

	// Success - reset failed attempts. A client disconnect after a correct
	// password must not leave the attempt counted, so ignore cancellation.
	resetSQL := `UPDATE identity_passwords SET failed_attempts = 0, locked_until = NULL, updated_at = NOW() WHERE identity_id = $1`
	if _, err := s.conn().ExecContext(context.WithoutCancel(ctx), resetSQL, attempt.identityID); err != nil {
		return nil, fmt.Errorf("failed to reset failed attempts: %w", err)
	}

	return attempt.user, nil
}

// passwordAttempt is a counted login attempt: what AuthenticatePassword needs
// to check the password after reservePasswordAttempt has committed.
type passwordAttempt struct {
	user         *models.User
	identityID   int64
	passwordHash string
	setLock      bool // this attempt reached MaxFailedAttempts and set the lock
}

// reservePasswordAttempt counts one login attempt against the email's
// password identity in a short transaction that holds the identity_passwords
// row lock. It returns db.ErrInvalidCredentials when no password identity
// matches the email (no row is written) and db.ErrAccountLocked, without
// counting, while a lock is active.
func (s *Store) reservePasswordAttempt(ctx context.Context, email string) (*passwordAttempt, error) {
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Find password identity and credentials by email, locking the
	// credentials row so concurrent attempts count one at a time.
	query := `
		SELECT
			u.id, u.email, u.name, u.avatar_url, u.status, u.created_at, u.updated_at,
			i.id as identity_id,
			p.password_hash, p.failed_attempts, p.locked_until
		FROM users u
		JOIN user_identities i ON u.id = i.user_id
		JOIN identity_passwords p ON i.id = p.identity_id
		WHERE i.provider = 'password' AND i.provider_id = $1
		FOR UPDATE OF p
	`

	var user models.User
	var identityID int64
	var passwordHash string
	var failedAttempts int
	var lockedUntil *time.Time

	err = tx.QueryRowContext(ctx, query, email).Scan(
		&user.ID, &user.Email, &user.Name, &user.AvatarURL, &user.Status, &user.CreatedAt, &user.UpdatedAt,
		&identityID,
		&passwordHash, &failedAttempts, &lockedUntil,
	)
	if err == sql.ErrNoRows {
		return nil, db.ErrInvalidCredentials
	}
	if err != nil {
		return nil, fmt.Errorf("failed to query password identity: %w", err)
	}

	now := time.Now()

	// An active lock turns the attempt away without counting or extending it.
	if lockedUntil != nil && now.Before(*lockedUntil) {
		return nil, db.ErrAccountLocked
	}

	// A lock that is still set here has expired (an active one returned
	// above). An expired lockout restarts the count, so the first attempt
	// after it gets a full set of attempts instead of re-locking at once.
	if lockedUntil != nil {
		failedAttempts = 0
	}
	newAttempts := failedAttempts + 1
	var newLockedUntil *time.Time
	if newAttempts >= MaxFailedAttempts {
		lockTime := now.Add(LockoutDuration)
		newLockedUntil = &lockTime
	}

	updateSQL := `UPDATE identity_passwords SET failed_attempts = $1, locked_until = $2, updated_at = NOW() WHERE identity_id = $3`
	if _, err = tx.ExecContext(ctx, updateSQL, newAttempts, newLockedUntil, identityID); err != nil {
		return nil, fmt.Errorf("failed to update failed attempts: %w", err)
	}

	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit: %w", err)
	}

	return &passwordAttempt{
		user:         &user,
		identityID:   identityID,
		passwordHash: passwordHash,
		setLock:      newLockedUntil != nil,
	}, nil
}

// bootstrapAdvisoryLockKey is a fixed, arbitrary 64-bit constant passed to
// pg_advisory_xact_lock so concurrent server starts serialize the admin
// bootstrap (count-check + create). The value is meaningless on its own; it
// only has to be stable and not collide with another advisory lock the app
// takes (this is currently the only one). Keep it constant across releases.
const bootstrapAdvisoryLockKey int64 = 7421968455123001 // "7ys0 bootstrap"

// CreatePasswordUser creates a new user with password authentication.
// Creates entries in users, user_identities, and identity_passwords tables.
func (s *Store) CreatePasswordUser(ctx context.Context, email, passwordHash string, isAdmin bool) (*models.User, error) {
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	user, err := createPasswordUserTx(ctx, tx, email, passwordHash, isAdmin)
	if err != nil {
		return nil, err
	}

	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit: %w", err)
	}

	return user, nil
}

// createPasswordUserTx performs the password-user creation (users +
// user_identities + identity_passwords, plus pending-share resolution) inside
// an existing transaction. It does NOT begin or commit the tx — the caller owns
// the transaction lifecycle. Returns an error if the email already exists.
func createPasswordUserTx(ctx context.Context, tx *sql.Tx, email, passwordHash string, isAdmin bool) (*models.User, error) {
	// Check if email already exists
	var exists bool
	checkSQL := `SELECT EXISTS(SELECT 1 FROM users WHERE email = $1)`
	if err := tx.QueryRowContext(ctx, checkSQL, email).Scan(&exists); err != nil {
		return nil, fmt.Errorf("failed to check existing user: %w", err)
	}
	if exists {
		return nil, fmt.Errorf("user with email %s already exists", email)
	}

	// Create user
	var user models.User
	insertUserSQL := `
		INSERT INTO users (email, name, status, is_admin, created_at, updated_at)
		VALUES ($1, $2, 'active', $3, NOW(), NOW())
		RETURNING id, email, name, avatar_url, status, created_at, updated_at
	`
	// Use email prefix as default name
	name, _, _ := strings.Cut(email, "@")

	err := tx.QueryRowContext(ctx, insertUserSQL, email, name, isAdmin).Scan(
		&user.ID, &user.Email, &user.Name, &user.AvatarURL, &user.Status, &user.CreatedAt, &user.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create user: %w", err)
	}

	// Create password identity
	var identityID int64
	insertIdentitySQL := `
		INSERT INTO user_identities (user_id, provider, provider_id, created_at)
		VALUES ($1, 'password', $2, NOW())
		RETURNING id
	`
	err = tx.QueryRowContext(ctx, insertIdentitySQL, user.ID, email).Scan(&identityID)
	if err != nil {
		return nil, fmt.Errorf("failed to create password identity: %w", err)
	}

	// Create password credentials
	insertCredsSQL := `
		INSERT INTO identity_passwords (identity_id, password_hash, created_at, updated_at)
		VALUES ($1, $2, NOW(), NOW())
	`
	if _, err = tx.ExecContext(ctx, insertCredsSQL, identityID, passwordHash); err != nil {
		return nil, fmt.Errorf("failed to create password credentials: %w", err)
	}

	// Resolve pending share recipients (same as OAuth)
	resolvePendingSQL := `UPDATE session_share_recipients SET user_id = $1 WHERE LOWER(email) = LOWER($2) AND user_id IS NULL`
	if _, err = tx.ExecContext(ctx, resolvePendingSQL, user.ID, email); err != nil {
		return nil, fmt.Errorf("failed to resolve pending share recipients: %w", err)
	}

	return &user, nil
}

// BootstrapPasswordAdmin atomically creates the initial admin password user iff
// no users exist yet. It serializes concurrent callers with a transaction-scoped
// Postgres advisory lock and re-checks the user count INSIDE the lock, so two
// server starts against an empty DB can't both create an admin (CF-425 A3/E1).
//
// Returns created=true with the new user when this call won the race and created
// the admin; created=false with a nil user when another caller had already
// bootstrapped (the loser path — not an error). Returns an error only on a real
// DB failure.
func (s *Store) BootstrapPasswordAdmin(ctx context.Context, email, passwordHash string) (user *models.User, created bool, err error) {
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return nil, false, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Serialize concurrent bootstraps. The lock is released automatically when
	// the transaction ends (commit or rollback), so the recheck + create below
	// run with exclusive access against any other bootstrapping transaction.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, bootstrapAdvisoryLockKey); err != nil {
		return nil, false, fmt.Errorf("failed to acquire bootstrap advisory lock: %w", err)
	}

	// Re-check inside the lock: a peer may have created the admin while we waited.
	var count int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return nil, false, fmt.Errorf("failed to count users: %w", err)
	}
	if count > 0 {
		// Lost the race (or users appeared concurrently) — no-op, not an error.
		return nil, false, nil
	}

	user, err = createPasswordUserTx(ctx, tx, email, passwordHash, true /* isAdmin */)
	if err != nil {
		return nil, false, err
	}

	if err = tx.Commit(); err != nil {
		return nil, false, fmt.Errorf("failed to commit: %w", err)
	}

	return user, true, nil
}

// GetUserByEmail retrieves a user by email address
func (s *Store) GetUserByEmail(ctx context.Context, email string) (*models.User, error) {
	query := `SELECT id, email, name, avatar_url, status, read_only, created_at, updated_at FROM users WHERE email = $1`

	var user models.User
	err := s.conn().QueryRowContext(ctx, query, email).Scan(
		&user.ID, &user.Email, &user.Name, &user.AvatarURL, &user.Status, &user.ReadOnly, &user.CreatedAt, &user.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, db.ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	return &user, nil
}

// IsUserAdmin checks if a user has admin privileges
func (s *Store) IsUserAdmin(ctx context.Context, userID int64) (bool, error) {
	query := `SELECT is_admin FROM users WHERE id = $1`

	var isAdmin bool
	err := s.conn().QueryRowContext(ctx, query, userID).Scan(&isAdmin)
	if err != nil {
		if err == sql.ErrNoRows {
			return false, db.ErrUserNotFound
		}
		return false, fmt.Errorf("failed to check admin status: %w", err)
	}

	return isAdmin, nil
}
