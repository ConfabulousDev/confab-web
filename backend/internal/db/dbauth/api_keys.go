package dbauth

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/models"
)

// ValidateAPIKey checks if an API key is valid and returns the associated
// user info. The userReadOnly flag (CF-483) lets callers stash the value
// into the request context so EnforceReadOnly can block writes from
// API-key auth as well as session auth.
func (s *Store) ValidateAPIKey(ctx context.Context, keyHash string) (userID int64, keyID int64, userEmail string, userStatus models.UserStatus, userReadOnly bool, err error) {
	query := `
		SELECT ak.id, ak.user_id, u.email, u.status, u.read_only
		FROM api_keys ak
		JOIN users u ON ak.user_id = u.id
		WHERE ak.key_hash = $1
	`

	err = s.conn().QueryRowContext(ctx, query, keyHash).Scan(&keyID, &userID, &userEmail, &userStatus, &userReadOnly)
	if err != nil {
		if err == sql.ErrNoRows {
			return 0, 0, "", "", false, fmt.Errorf("invalid API key")
		}
		return 0, 0, "", "", false, fmt.Errorf("failed to validate API key: %w", err)
	}

	return userID, keyID, userEmail, userStatus, userReadOnly, nil
}

// UpdateAPIKeyLastUsed updates the last_used_at timestamp for an API key
func (s *Store) UpdateAPIKeyLastUsed(ctx context.Context, keyID int64) error {
	query := `UPDATE api_keys SET last_used_at = NOW() WHERE id = $1`
	_, err := s.conn().ExecContext(ctx, query, keyID)
	if err != nil {
		return fmt.Errorf("failed to update API key last used: %w", err)
	}
	return nil
}

// rowQuerier is the QueryRowContext method shared by *sql.DB and *sql.Tx, so a
// helper can run either on the plain connection or inside a transaction.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// countAPIKeys returns the number of API keys for a user. q is s.conn() or the
// caller's transaction.
func countAPIKeys(ctx context.Context, q rowQuerier, userID int64) (int, error) {
	query := `SELECT COUNT(*) FROM api_keys WHERE user_id = $1`
	var count int
	err := q.QueryRowContext(ctx, query, userID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count API keys: %w", err)
	}
	return count, nil
}

// CreateAPIKeyWithReturn creates a new API key and returns the key ID and created_at
// Returns db.ErrAPIKeyLimitExceeded if the user already has db.MaxAPIKeysPerUser keys
func (s *Store) CreateAPIKeyWithReturn(ctx context.Context, userID int64, keyHash, name string) (int64, time.Time, error) {
	// Check if user has reached the limit
	count, err := countAPIKeys(ctx, s.conn(), userID)
	if err != nil {
		return 0, time.Time{}, err
	}
	if count >= db.MaxAPIKeysPerUser {
		return 0, time.Time{}, db.ErrAPIKeyLimitExceeded
	}

	query := `INSERT INTO api_keys (user_id, key_hash, name) VALUES ($1, $2, $3) RETURNING id, created_at`

	var keyID int64
	var createdAt time.Time
	err = s.conn().QueryRowContext(ctx, query, userID, keyHash, name).Scan(&keyID, &createdAt)
	if err != nil {
		if db.IsUniqueViolation(err) {
			return 0, time.Time{}, db.ErrAPIKeyNameExists
		}
		return 0, time.Time{}, fmt.Errorf("failed to create API key: %w", err)
	}

	return keyID, createdAt, nil
}

// ListAPIKeys returns all API keys for a user (without hashes)
func (s *Store) ListAPIKeys(ctx context.Context, userID int64) ([]models.APIKey, error) {
	query := `SELECT id, user_id, name, created_at, last_used_at FROM api_keys WHERE user_id = $1 ORDER BY created_at DESC`

	rows, err := s.conn().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list API keys: %w", err)
	}
	defer rows.Close()

	var keys []models.APIKey
	for rows.Next() {
		var key models.APIKey
		if err := rows.Scan(&key.ID, &key.UserID, &key.Name, &key.CreatedAt, &key.LastUsedAt); err != nil {
			return nil, fmt.Errorf("failed to scan API key: %w", err)
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating API keys: %w", err)
	}

	return keys, nil
}

// DeleteAPIKey deletes an API key
func (s *Store) DeleteAPIKey(ctx context.Context, userID, keyID int64) error {
	query := `DELETE FROM api_keys WHERE id = $1 AND user_id = $2`

	result, err := s.conn().ExecContext(ctx, query, keyID, userID)
	if err != nil {
		return fmt.Errorf("failed to delete API key: %w", err)
	}

	rows, _ := result.RowsAffected()
	if rows == 0 {
		return db.ErrAPIKeyNotFound
	}

	return nil
}

// ReplaceAPIKey atomically replaces an existing API key with the same name, or creates a new one.
// If a key with the same name exists for the user, it is deleted and a new key is created.
// If no key with the same name exists, a new key is created (subject to db.MaxAPIKeysPerUser limit).
// Returns the new key ID and created_at timestamp.
func (s *Store) ReplaceAPIKey(ctx context.Context, userID int64, keyHash, name string) (int64, time.Time, error) {
	tx, err := s.conn().BeginTx(ctx, nil)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	keyID, createdAt, err := replaceAPIKeyTx(ctx, tx, userID, keyHash, name)
	if err != nil {
		return 0, time.Time{}, err
	}

	if err = tx.Commit(); err != nil {
		return 0, time.Time{}, fmt.Errorf("failed to commit: %w", err)
	}

	return keyID, createdAt, nil
}

// replaceAPIKeyTx is ReplaceAPIKey's body, run inside the caller's
// transaction so key issuance can commit or roll back together with other
// writes (see ConsumeDeviceCodeAndReplaceKey). The caller owns commit/rollback.
func replaceAPIKeyTx(ctx context.Context, tx *sql.Tx, userID int64, keyHash, name string) (int64, time.Time, error) {
	// Check if a key with the same name already exists
	var existingKeyID int64
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM api_keys WHERE user_id = $1 AND name = $2`,
		userID, name).Scan(&existingKeyID)

	keyExists := err == nil
	if err != nil && err != sql.ErrNoRows {
		return 0, time.Time{}, fmt.Errorf("failed to check existing key: %w", err)
	}

	// If no existing key, check the limit
	if !keyExists {
		count, err := countAPIKeys(ctx, tx, userID)
		if err != nil {
			return 0, time.Time{}, err
		}
		if count >= db.MaxAPIKeysPerUser {
			return 0, time.Time{}, db.ErrAPIKeyLimitExceeded
		}
	}

	// Delete existing key if it exists
	if keyExists {
		_, err = tx.ExecContext(ctx,
			`DELETE FROM api_keys WHERE id = $1`,
			existingKeyID)
		if err != nil {
			return 0, time.Time{}, fmt.Errorf("failed to delete existing key: %w", err)
		}
	}

	// Create new key
	var keyID int64
	var createdAt time.Time
	err = tx.QueryRowContext(ctx,
		`INSERT INTO api_keys (user_id, key_hash, name) VALUES ($1, $2, $3) RETURNING id, created_at`,
		userID, keyHash, name).Scan(&keyID, &createdAt)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("failed to create API key: %w", err)
	}

	return keyID, createdAt, nil
}
