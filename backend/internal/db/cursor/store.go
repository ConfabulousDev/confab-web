// Package cursor provides database operations for the cursor_session_meta
// sidecar table — per-session Cursor metadata (the model name) that has no home
// on the generic sessions table and no representation in the synced JSONL.
//
// It mirrors the internal/db/codex package shape: a Store wrapping *db.DB with a
// conn() helper and one upsert with first-non-empty-wins semantics. The analytics
// step reads the row back with its own query (loadCursorSessionMeta) to populate
// the session card's models_used, so it needs no db/cursor import.
package cursor

import (
	"database/sql"

	"github.com/ConfabulousDev/confab-web/internal/db"
)

// Store provides cursor_session_meta database operations.
type Store struct {
	DB *db.DB
}

// conn returns the underlying *sql.DB connection.
func (s *Store) conn() *sql.DB { return s.DB.Conn() }
