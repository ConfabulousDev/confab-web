// Package access provides session access-control checks (owner, share,
// share-all, admin) and share CRUD over the session_shares tables.
package access

import (
	"database/sql"

	"github.com/ConfabulousDev/confab-web/internal/db"
)

// Store provides session access and sharing database operations.
type Store struct {
	DB *db.DB
}

// conn returns the underlying *sql.DB connection.
func (s *Store) conn() *sql.DB { return s.DB.Conn() }
