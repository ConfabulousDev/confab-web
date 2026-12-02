// Package codex provides the codex_rollouts sidecar store, which records the
// Codex parent-child thread tree and per-thread metadata.
package codex

import (
	"database/sql"

	"github.com/ConfabulousDev/confab-web/internal/db"
)

// Store provides codex_rollouts database operations.
type Store struct {
	DB *db.DB
}

// conn returns the underlying *sql.DB connection.
func (s *Store) conn() *sql.DB { return s.DB.Conn() }
