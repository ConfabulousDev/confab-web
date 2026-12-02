// Package access provides session access-control checks (owner, share,
// share-all, admin) and share CRUD over the session_shares tables.
package access

import (
	"database/sql"
	"errors"

	"github.com/ConfabulousDev/confab-web/internal/db"
)

// Store provides session access and sharing database operations.
type Store struct {
	DB *db.DB
}

// conn returns the underlying *sql.DB connection.
func (s *Store) conn() *sql.DB { return s.DB.Conn() }

// isSessionNotFound reports whether a sessions-row lookup error means the
// session does not exist for the caller: no matching row, or a session ID that
// is not a valid UUID. Callers map both to db.ErrSessionNotFound.
func isSessionNotFound(err error) bool {
	return errors.Is(err, sql.ErrNoRows) || db.IsInvalidUUIDError(err)
}
