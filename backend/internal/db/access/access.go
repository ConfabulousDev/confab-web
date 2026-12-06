package access

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/models"
)

// AdminCheck reports whether the authenticated viewer is an instance admin
// (SUPER_ADMIN_EMAILS ∪ users.is_admin). The API layer builds it, since this
// package cannot import internal/admin (admin imports db/access). It is
// called lazily, only when owner/share access does not already settle the
// answer, so ordinary reads pay no extra lookup. A nil AdminCheck means
// "not an admin" (xtrf).
type AdminCheck func(ctx context.Context) (bool, error)

// isAdmin evaluates check for an authenticated viewer; anonymous viewers and
// a nil check are never admins.
func isAdmin(ctx context.Context, viewerUserID *int64, check AdminCheck) (bool, error) {
	if viewerUserID == nil || check == nil {
		return false, nil
	}
	ok, err := check(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to check admin status: %w", err)
	}
	return ok, nil
}

// GetSessionAccessType determines how a user can access a session.
// Checks in order of specificity: owner, share-all (system), recipient,
// system, public, admin. Admin is the fallback before none, so an admin who
// also has owner or share access keeps those semantics.
// Returns the access type, the share ID (if applicable) and the session
// owner's user id (set for every access type, including none).
// viewerUserID can be nil for unauthenticated users.
func (s *Store) GetSessionAccessType(ctx context.Context, sessionID string, viewerUserID *int64, adminCheck AdminCheck) (*db.SessionAccessInfo, error) {
	// First, check if session exists and get owner
	var ownerUserID int64
	err := s.conn().QueryRowContext(ctx,
		`SELECT user_id FROM sessions WHERE id = $1`, sessionID).Scan(&ownerUserID)
	if err != nil {
		if db.IsSessionNotFound(err) {
			return nil, db.ErrSessionNotFound
		}
		return nil, fmt.Errorf("failed to get session: %w", err)
	}

	info, err := s.classifyAccess(ctx, sessionID, ownerUserID, viewerUserID, adminCheck)
	if err != nil {
		return nil, err
	}
	info.OwnerUserID = ownerUserID
	return info, nil
}

// classifyAccess is GetSessionAccessType after the owner lookup: it decides
// the viewer's access type for an existing session owned by ownerUserID.
func (s *Store) classifyAccess(ctx context.Context, sessionID string, ownerUserID int64, viewerUserID *int64, adminCheck AdminCheck) (*db.SessionAccessInfo, error) {
	// Check if viewer is the owner (most specific)
	if viewerUserID != nil && *viewerUserID == ownerUserID {
		return &db.SessionAccessInfo{AccessType: db.SessionAccessOwner}, nil
	}

	// ShareAllSessions: any authenticated user gets system-level access (no share rows needed)
	if s.DB.ShareAllSessions && viewerUserID != nil {
		return &db.SessionAccessInfo{AccessType: db.SessionAccessSystem}, nil
	}

	// Combined query checks all share types in one round-trip.
	// Priority: recipient (1) > system (2) > public (3)
	// Also computes auth_may_help: true if unauthenticated and non-public shares exist
	var accessType string
	var shareID int64
	var authMayHelp bool

	err := s.conn().QueryRowContext(ctx, `
		SELECT
			CASE
				WHEN ssr.user_id IS NOT NULL THEN 'recipient'
				WHEN sss.share_id IS NOT NULL AND $2::bigint IS NOT NULL THEN 'system'
				WHEN ssp.share_id IS NOT NULL THEN 'public'
				ELSE 'none'
			END as access_type,
			ss.id as share_id,
			($2::bigint IS NULL AND ssp.share_id IS NULL) as auth_may_help
		FROM session_shares ss
		LEFT JOIN session_share_recipients ssr ON ss.id = ssr.share_id AND ssr.user_id = $2
		LEFT JOIN session_share_system sss ON ss.id = sss.share_id
		LEFT JOIN session_share_public ssp ON ss.id = ssp.share_id
		WHERE ss.session_id = $1
		  AND (ss.expires_at IS NULL OR ss.expires_at > NOW())
		ORDER BY
			CASE
				WHEN ssr.user_id IS NOT NULL THEN 1
				WHEN sss.share_id IS NOT NULL AND $2::bigint IS NOT NULL THEN 2
				WHEN ssp.share_id IS NOT NULL THEN 3
				ELSE 4
			END
		LIMIT 1
	`, sessionID, viewerUserID).Scan(&accessType, &shareID, &authMayHelp)

	if errors.Is(err, sql.ErrNoRows) {
		// No shares exist for this session
		return adminOrNone(ctx, viewerUserID, adminCheck, false)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to check share access: %w", err)
	}

	switch accessType {
	case "recipient":
		return &db.SessionAccessInfo{AccessType: db.SessionAccessRecipient, ShareID: &shareID}, nil
	case "system":
		return &db.SessionAccessInfo{AccessType: db.SessionAccessSystem, ShareID: &shareID}, nil
	case "public":
		return &db.SessionAccessInfo{AccessType: db.SessionAccessPublic, ShareID: &shareID}, nil
	default:
		// "none" - has shares but viewer has no access
		return adminOrNone(ctx, viewerUserID, adminCheck, authMayHelp)
	}
}

// adminOrNone is the last step of GetSessionAccessType: admin access when the
// viewer is an admin, otherwise none.
func adminOrNone(ctx context.Context, viewerUserID *int64, adminCheck AdminCheck, authMayHelp bool) (*db.SessionAccessInfo, error) {
	ok, err := isAdmin(ctx, viewerUserID, adminCheck)
	if err != nil {
		return nil, err
	}
	if ok {
		return &db.SessionAccessInfo{AccessType: db.SessionAccessAdmin}, nil
	}
	return &db.SessionAccessInfo{AccessType: db.SessionAccessNone, AuthMayHelp: authMayHelp}, nil
}

// GetSessionDetailWithAccess returns session details for any user with access.
// Unlike session.Store.GetSessionDetail, this works for shared access (not just owners).
// Hostname and username are only returned for owners.
// Updates last_accessed_at on the share if accessed via share.
// A deactivated owner blocks every non-owner viewer except admins; adminCheck
// is consulted only in that case (xtrf).
func (s *Store) GetSessionDetailWithAccess(ctx context.Context, sessionID string, viewerUserID *int64, accessInfo *db.SessionAccessInfo, adminCheck AdminCheck) (*db.SessionDetail, error) {
	// Check owner's status to block access if deactivated
	var session db.SessionDetail
	var gitInfoBytes []byte
	var ownerStatus models.UserStatus

	// Column list and Scan targets are shared with session.GetSessionDetail
	// via db/session_detail.go so a new SessionDetail field can't land in
	// one reader and not the other (CF-347 missed this and shipped a bug
	// where Codex sessions ended up with `provider: ""` on this path).
	// `u.status` is access-path-only — used for the inactive-owner check —
	// so it's appended after the shared columns and scanned as an extra
	// trailing target.
	sessionQuery := `
		SELECT ` + db.SessionDetailColumns + `, u.status
		FROM sessions s
		JOIN users u ON s.user_id = u.id
		WHERE s.id = $1
	`
	scanTargets := append(
		db.SessionDetailScanTargets(&session, &gitInfoBytes),
		&ownerStatus,
	)
	err := s.conn().QueryRowContext(ctx, sessionQuery, sessionID).Scan(scanTargets...)
	if err != nil {
		if db.IsSessionNotFound(err) {
			return nil, db.ErrSessionNotFound
		}
		return nil, fmt.Errorf("failed to get session: %w", err)
	}
	session.Provider = models.NormalizeProvider(session.Provider)

	// Check if session owner is deactivated. Admins bypass the block, whether
	// they arrived via admin access or via a share / share-all.
	if ownerStatus == models.UserStatusInactive && accessInfo.AccessType != db.SessionAccessAdmin {
		ok, err := isAdmin(ctx, viewerUserID, adminCheck)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, db.ErrOwnerInactive
		}
	}
	session.AccessType = accessInfo.AccessType

	// Only include PII fields for owners; redact for all shared access.
	// Hostname/Username/CWD/TranscriptPath were scanned directly into
	// session above; RedactForSharing zeroes the lot for non-owners.
	isOwner := accessInfo.AccessType == db.SessionAccessOwner
	session.IsOwner = &isOwner
	if !isOwner {
		ownerEmail := session.OwnerEmail
		session.RedactForSharing()
		// Public shares are reachable by anonymous viewers, so the owner's
		// email (PII) must not leak to them — blank the always-serialized
		// owner_email field and leave SharedByEmail nil. Recipient/system
		// viewers are authenticated and entitled to know who shared with
		// them, so they keep it. (p99d)
		if accessInfo.AccessType == db.SessionAccessPublic {
			session.OwnerEmail = ""
		} else {
			session.SharedByEmail = &ownerEmail
		}
	}

	// Unmarshal git_info and load sync files
	if err := db.UnmarshalSessionGitInfo(&session, gitInfoBytes); err != nil {
		return nil, err
	}
	// git_info is a free-form JSONB passthrough that typically holds remote
	// URLs (which can embed credentials), host metadata, and the committer's
	// name/email. RedactForSharing can't reach it — it runs before the
	// unmarshal above and only nils pii-tagged *string fields. So redact it
	// here, for ALL non-owners (recipient, system, anonymous public alike —
	// none are entitled to remote URLs), keeping only branch + an owner/repo
	// display name. (d29s)
	if !isOwner {
		session.GitInfo = db.SanitizeGitInfoForSharing(session.GitInfo)
	}
	if err := db.LoadSessionSyncFiles(ctx, s.DB, &session); err != nil {
		return nil, err
	}

	// Update last_accessed_at on the share if accessed via share
	// Non-critical analytics update; ignore errors to not fail the main operation
	if accessInfo.ShareID != nil {
		_, _ = s.conn().ExecContext(ctx,
			`UPDATE session_shares SET last_accessed_at = NOW() WHERE id = $1`,
			*accessInfo.ShareID)
	}

	return &session, nil
}
