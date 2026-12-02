// Package github provides CRUD for session_github_links (PR and commit links
// associated with sessions).
package github

import (
	"database/sql"

	"github.com/ConfabulousDev/confab-web/internal/db"
)

// Store provides GitHub link database operations.
type Store struct {
	DB *db.DB
}

// conn returns the underlying *sql.DB connection.
func (s *Store) conn() *sql.DB { return s.DB.Conn() }
