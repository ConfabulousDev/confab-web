package session

import (
	"context"
	"fmt"
)

// UpsertCursorModel records the model name for a Cursor session in the
// cursor_session_meta sidecar table.
//
// Semantics (mirrors the codex_rollouts free-form-field rule):
//   - session_id is the PK; one row per session.
//   - First non-empty model wins: a re-upsert with a different model never
//     clobbers an already-stored value (COALESCE/NULLIF). This matches the
//     wire contract — the CLI's metadata.model is best-effort, so the first
//     time it recovers a name we keep it.
//   - updated_at advances on every successful call (NOW()).
//
// The caller must pass a non-empty model — the sync handler guards on this so
// an absent/empty metadata.model never reaches the table (the NOT NULL column
// would reject "" anyway, but the guard keeps the no-op path off the DB).
func (s *Store) UpsertCursorModel(ctx context.Context, sessionID, model string) error {
	const query = `
		INSERT INTO cursor_session_meta (session_id, model)
		VALUES ($1, $2)
		ON CONFLICT (session_id) DO UPDATE SET
			model      = COALESCE(NULLIF(cursor_session_meta.model, ''), EXCLUDED.model),
			updated_at = NOW()
	`
	if _, err := s.conn().ExecContext(ctx, query, sessionID, model); err != nil {
		return fmt.Errorf("upsert cursor session meta: %w", err)
	}
	return nil
}
