package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/ConfabulousDev/confab-web/internal/admin"
	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/db"
	dbaccess "github.com/ConfabulousDev/confab-web/internal/db/access"
	dbuser "github.com/ConfabulousDev/confab-web/internal/db/user"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/models"
)

// canonicalAccessResult contains the result of checking canonical session access.
// This is used by endpoints that support the unified access model (CF-132).
type canonicalAccessResult struct {
	// ViewerUserID is the authenticated user's ID, or nil if unauthenticated
	ViewerUserID *int64
	// AccessInfo contains the access type and related metadata
	AccessInfo *db.SessionAccessInfo
	// Session is the session detail (only set if access was granted and session was fetched)
	Session *db.SessionDetail
}

// sessionOwner locates a session's data in chunk storage: the OWNER's user
// id, the external id and the canonical provider. For a shared or admin
// viewer it is still the owner's, never the viewer's.
type sessionOwner struct {
	userID     int64
	externalID string
	provider   string
}

// owner returns the session's storage owner from the canonical read, so read
// handlers need no second session lookup (es1d). Valid only when access was
// granted (Session != nil).
func (r *canonicalAccessResult) owner() sessionOwner {
	return sessionOwner{
		userID:     r.AccessInfo.OwnerUserID,
		externalID: r.Session.ExternalID,
		provider:   r.Session.Provider,
	}
}

// checkCanonicalAccess checks session access using the unified canonical access model.
// This implements the common access control pattern used by session and sync endpoints.
//
// IMPORTANT: Routes using this function should apply auth.OptionalAuth middleware
// to set the user ID in context if authenticated.
//
// Access is determined by checking in order:
//  1. Owner - user owns the session (full access)
//  2. Recipient - user is named in a private share
//  3. System - any authenticated user via system share
//  4. Public - anyone via public share
//  5. Admin - an instance admin with none of the above (read-only, redacted)
//  6. None - no access
//
// Returns the access result. Callers should check:
//   - err != nil: Database error occurred
//   - result.AccessInfo.AccessType == db.SessionAccessNone: No access (check AuthMayHelp for 401 vs 404)
//   - result.Session != nil: Access granted, session details available
func checkCanonicalAccess(
	ctx context.Context,
	database *db.DB,
	sessionID string,
) (*canonicalAccessResult, error) {
	result := &canonicalAccessResult{}

	// Step 1: Extract viewer identity from context (set by OptionalAuth middleware)
	if userID, ok := auth.GetUserID(ctx); ok {
		result.ViewerUserID = &userID
	}

	// Step 2: Determine access type based on ownership and shares
	accessStore := &dbaccess.Store{DB: database}
	adminCheck := viewerAdminCheck(database, result.ViewerUserID)
	accessInfo, err := accessStore.GetSessionAccessType(ctx, sessionID, result.ViewerUserID, adminCheck)
	if err != nil {
		return nil, err
	}
	result.AccessInfo = accessInfo

	// Step 3: If no access, return early (caller decides 401 vs 404 based on AuthMayHelp)
	if accessInfo.AccessType == db.SessionAccessNone {
		return result, nil
	}

	// Step 4: Get session with privacy filtering based on access type
	session, err := accessStore.GetSessionDetailWithAccess(ctx, sessionID, result.ViewerUserID, accessInfo, adminCheck)
	if err != nil {
		return nil, err
	}
	result.Session = session

	return result, nil
}

// viewerAdminCheck returns a lazy, memoized dbaccess.AdminCheck for the
// viewer: it loads the user once on first call and applies
// admin.IsEffectiveAdmin, so a read that owner/share access already settles
// never pays the lookup. Returns nil for anonymous viewers (never admins).
// Build one per request; the memo is not safe for concurrent use.
func viewerAdminCheck(database *db.DB, viewerUserID *int64) dbaccess.AdminCheck {
	if viewerUserID == nil {
		return nil
	}
	var (
		done   bool
		result bool
		err    error
	)
	return func(ctx context.Context) (bool, error) {
		if !done {
			var user *models.User
			user, err = (&dbuser.Store{DB: database}).GetUserByID(ctx, *viewerUserID)
			result = err == nil && admin.IsEffectiveAdmin(user)
			done = true
		}
		return result, err
	}
}

// requireCanonicalRead checks canonical session access and writes the appropriate error response.
// Returns the access result if access was granted, or nil if an error response was already written.
// This is the standard pattern for read endpoints that follow session access — use this instead
// of manually calling checkCanonicalAccess + respondCanonicalAccessError + AccessNone check.
func requireCanonicalRead(ctx context.Context, w http.ResponseWriter, database *db.DB, sessionID string) *canonicalAccessResult {
	result, err := checkCanonicalAccess(ctx, database, sessionID)
	if respondCanonicalAccessError(ctx, w, err, sessionID) {
		return nil
	}
	if result.AccessInfo.AccessType == db.SessionAccessNone {
		if result.AccessInfo.AuthMayHelp {
			respondError(w, http.StatusUnauthorized, "Sign in to view this session")
		} else {
			respondError(w, http.StatusNotFound, "Session not found")
		}
		return nil
	}
	return result
}

// respondCanonicalAccessError writes the appropriate HTTP error response for access control failures.
// This handles the common error cases: not found, owner inactive, and internal errors.
// Returns true if an error response was written, false if no error occurred.
func respondCanonicalAccessError(ctx context.Context, w http.ResponseWriter, err error, sessionID string) bool {
	if err == nil {
		return false
	}

	switch {
	case errors.Is(err, db.ErrSessionNotFound):
		respondError(w, http.StatusNotFound, "Session not found")
	case errors.Is(err, db.ErrOwnerInactive):
		respondError(w, http.StatusForbidden, "This session is no longer available")
	default:
		log := logger.Ctx(ctx)
		log.Error("Failed to check session access", "error", err, "session_id", sessionID)
		respondError(w, http.StatusInternalServerError, "Failed to get session")
	}
	return true
}

// sessionOwnershipVerifier is the store call requireOwnedSession needs;
// *dbsession.Store satisfies it.
type sessionOwnershipVerifier interface {
	VerifySessionOwnership(ctx context.Context, sessionID string, userID int64) (externalID, provider string, err error)
}

// requireOwnedSession verifies that userID owns sessionID and returns the
// session's external_id and canonical provider. On failure it writes the
// response and returns ok=false:
//   - missing session or malformed id → 404 "Session not found"
//   - owned by another user → notOwnedStatus: 403 "Access denied", or with
//     http.StatusNotFound, 404 "Session not found" (existence not revealed)
//   - any other error is logged → 500 "Failed to verify session"
//
// notOwnedStatus is each endpoint's existing contract, kept explicit at the
// call site on purpose (3489 deduplicated the checks without changing any
// status). The sync endpoints must pass 403: see respondOwnershipError.
func requireOwnedSession(ctx context.Context, w http.ResponseWriter, store sessionOwnershipVerifier,
	sessionID string, userID int64, notOwnedStatus int) (externalID, provider string, ok bool) {
	externalID, provider, err := store.VerifySessionOwnership(ctx, sessionID, userID)
	if err == nil {
		return externalID, provider, true
	}
	if notOwnedStatus == http.StatusNotFound && errors.Is(err, db.ErrForbidden) {
		err = db.ErrSessionNotFound
	}
	if !respondOwnershipError(w, err) {
		logger.Ctx(ctx).Error("Failed to verify session ownership", "error", err, "session_id", sessionID)
		respondError(w, http.StatusInternalServerError, "Failed to verify session")
	}
	return "", "", false
}

// respondOwnershipError writes the response for the two sentinels an owner-only
// session lookup returns (db.ErrSessionNotFound → 404, db.ErrForbidden → 403)
// and reports whether it wrote one. Any other error is left to the caller,
// which logs it and picks its own 500 message.
//
// The 403 is a client contract on the CLI sync endpoints (sync/chunk,
// sync/event, sessions/{external_id}/summary): the confab daemon re-reads its
// config and re-inits on 401/403, but shuts down after 3 consecutive 404s.
// Answering "not yours" there with 404 would stop field CLIs after an account
// or API-key switch.
func respondOwnershipError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, db.ErrSessionNotFound):
		respondError(w, http.StatusNotFound, "Session not found")
	case errors.Is(err, db.ErrForbidden):
		respondError(w, http.StatusForbidden, "Access denied")
	default:
		return false
	}
	return true
}
