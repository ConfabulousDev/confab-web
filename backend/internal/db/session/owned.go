package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/models"
)

// ErrInvalidCursor is returned by ListOwnedSessions for a cursor it did not
// issue (bad encoding, format, timestamp or session id).
var ErrInvalidCursor = errors.New("invalid cursor")

// ownedLastActivityExpr is the owned listing's order key — the same
// COALESCE the web list orders by.
const ownedLastActivityExpr = "COALESCE(s.last_message_at, s.first_seen)"

// ListOwnedSessions returns the user's own sessions (never shared ones),
// newest activity first, keyset-paginated on (last_activity_at, id). Unlike
// the web list it applies no listability gate and computes no filter options:
// the CLI joins these rows against local sessions, so every synced session
// counts. sessions.session_type holds the provider, so the provider filter is
// the only type filter.
func (s *Store) ListOwnedSessions(ctx context.Context, userID int64, params db.OwnedSessionListParams) (*db.OwnedSessionListResult, error) {
	limit := params.Limit
	if limit <= 0 {
		limit = db.OwnedSessionsDefaultLimit
	}

	pb := newParamBuilder(userID)
	query := `
		SELECT s.id, s.external_id, s.session_type,
			COALESCE(s.custom_title, s.suggested_session_title, s.summary, s.first_user_message),
			` + ownedLastActivityExpr + `
		FROM sessions s
		WHERE s.user_id = $1`

	if len(params.Providers) > 0 {
		providersP := pb.addArray(models.ExpandWithAliases(params.Providers))
		query += `
		AND s.session_type = ANY(` + providersP + `)`
	}
	// first_seen / last_message_at are TIMESTAMP (no zone) holding UTC, and
	// Postgres drops the offset when it coerces a zoned literal to TIMESTAMP,
	// so every bound time is converted to UTC first.
	if params.Since != nil {
		sinceP := pb.add(params.Since.UTC())
		query += `
		AND ` + ownedLastActivityExpr + ` >= ` + sinceP
	}
	if params.Cursor != "" {
		cursorTime, cursorID, err := decodeCursor(params.Cursor)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidCursor, err)
		}
		if _, err := uuid.Parse(cursorID); err != nil {
			return nil, fmt.Errorf("%w: bad session id", ErrInvalidCursor)
		}
		cursorTimeP := pb.add(cursorTime.UTC())
		cursorIDP := pb.add(cursorID)
		query += `
		AND (` + ownedLastActivityExpr + `, s.id) < (` + cursorTimeP + `, ` + cursorIDP + `::uuid)`
	}
	limitP := pb.add(limit + 1)
	query += `
		ORDER BY ` + ownedLastActivityExpr + ` DESC, s.id DESC
		LIMIT ` + limitP

	rows, err := s.conn().QueryContext(ctx, query, pb.args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query owned sessions: %w", err)
	}
	defer rows.Close()

	sessions := make([]db.OwnedSessionListItem, 0)
	for rows.Next() {
		var item db.OwnedSessionListItem
		if err := rows.Scan(&item.ID, &item.ExternalID, &item.Provider, &item.Title, &item.LastActivityAt); err != nil {
			return nil, fmt.Errorf("failed to scan owned session: %w", err)
		}
		item.Provider = models.NormalizeProvider(item.Provider)
		item.LastActivityAt = item.LastActivityAt.UTC()
		sessions = append(sessions, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating owned sessions: %w", err)
	}

	result := &db.OwnedSessionListResult{Sessions: sessions}
	if len(sessions) > limit {
		result.Sessions = sessions[:limit]
		last := result.Sessions[limit-1]
		result.HasMore = true
		result.NextCursor = encodeCursor(last.LastActivityAt, last.ID)
	}
	return result, nil
}
