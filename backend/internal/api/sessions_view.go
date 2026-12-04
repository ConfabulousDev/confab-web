package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/db"
	dbsession "github.com/ConfabulousDev/confab-web/internal/db/session"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/validation"
	"github.com/go-chi/chi/v5"
)

// parseCommaSeparated splits a comma-separated query parameter into trimmed non-empty values.
func parseCommaSeparated(value string) []string {
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// parseProviders parses the `?provider=` filter into canonical values.
// Accepts case-insensitive input (e.g. `Claude-Code`, `CODEX`) and lowercases
// before strict-enum validation. The legacy DB form `Claude Code` (with a
// space) is intentionally rejected — it is a DB artifact, not a wire value.
// Returns nil for an empty/missing param.
func parseProviders(value string) ([]string, error) {
	raw := parseCommaSeparated(value)
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		canonical := strings.ToLower(v)
		if err := validation.ValidateProvider(canonical); err != nil {
			return nil, err
		}
		out = append(out, canonical)
	}
	return out, nil
}

// HandleListSessions lists all sessions visible to the authenticated user.
// Supports server-side filtering, cursor-based pagination, and returns pre-materialized filter options.
func HandleListSessions(database *db.DB) http.HandlerFunc {
	sessionStore := &dbsession.Store{DB: database}

	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		// Get user ID from context (set by auth.RequireSession)
		userID, ok := requireUserID(w, r)
		if !ok {
			return
		}

		// Parse filter query parameters
		providers, perr := parseProviders(r.URL.Query().Get("provider"))
		if perr != nil {
			respondError(w, http.StatusBadRequest, perr.Error())
			return
		}
		params := db.SessionListParams{
			Repos:     parseCommaSeparated(r.URL.Query().Get("repo")),
			Branches:  parseCommaSeparated(r.URL.Query().Get("branch")),
			Owners:    parseCommaSeparated(r.URL.Query().Get("owner")),
			PRs:       parseCommaSeparated(r.URL.Query().Get("pr")),
			Providers: providers,
			Cursor:    r.URL.Query().Get("cursor"),
			PageSize:  db.DefaultPageSize,
		}

		// Parse search query
		if q := r.URL.Query().Get("q"); q != "" {
			params.Query = &q
		}

		// Validate filter param bounds
		for name, values := range map[string][]string{
			"repo": params.Repos, "branch": params.Branches,
			"owner": params.Owners, "pr": params.PRs,
			"provider": params.Providers,
		} {
			if err := validation.ValidateFilterValues(name, values); err != nil {
				respondError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if params.Query != nil {
			if err := validation.ValidateSearchQuery(*params.Query); err != nil {
				respondError(w, http.StatusBadRequest, err.Error())
				return
			}
		}

		// Create context with timeout for database operation
		ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
		defer cancel()

		// scope=all (xtrf): admins list every session on the instance. Explicit
		// 403 for non-admins rather than silently falling back to the default.
		switch scope := r.URL.Query().Get("scope"); scope {
		case "":
		case "all":
			isAdmin, err := viewerAdminCheck(database, &userID)(ctx)
			if err != nil {
				log.Error("Failed to check admin status", "error", err)
				respondError(w, http.StatusInternalServerError, "Failed to list sessions")
				return
			}
			if !isAdmin {
				respondError(w, http.StatusForbidden, "scope=all requires admin")
				return
			}
			params.AllSessions = true
		default:
			respondError(w, http.StatusBadRequest, "scope must be 'all' or omitted")
			return
		}

		// Get cursor-paginated sessions with filter options
		result, err := sessionStore.ListUserSessionsPaginated(ctx, userID, params)
		if errors.Is(err, dbsession.ErrInvalidCursor) {
			respondError(w, http.StatusBadRequest, "Invalid cursor")
			return
		}
		if err != nil {
			log.Error("Failed to list sessions", "error", err)
			respondError(w, http.StatusInternalServerError, "Failed to list sessions")
			return
		}

		respondJSON(w, http.StatusOK, result)
	}
}

// HandleListOwnedSessions lists the API-key caller's own sessions (e6e0) for
// the confab CLI: no shares, no filter options. Query params: provider (comma
// list), since (RFC3339, inclusive on last_activity_at), cursor, and limit
// (1..db.OwnedSessionsMaxLimit, default db.OwnedSessionsDefaultLimit).
func HandleListOwnedSessions(database *db.DB) http.HandlerFunc {
	sessionStore := &dbsession.Store{DB: database}

	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := requireUserID(w, r)
		if !ok {
			return
		}

		q := r.URL.Query()
		providers, err := parseProviders(q.Get("provider"))
		if err != nil {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := validation.ValidateFilterValues("provider", providers); err != nil {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}
		params := db.OwnedSessionListParams{Providers: providers, Cursor: q.Get("cursor")}

		if v := q.Get("since"); v != "" {
			since, err := time.Parse(time.RFC3339, v)
			if err != nil {
				respondError(w, http.StatusBadRequest, "since must be an RFC3339 timestamp")
				return
			}
			params.Since = &since
		}

		if v := q.Get("limit"); v != "" {
			limit, err := strconv.Atoi(v)
			if err != nil || limit < 1 || limit > db.OwnedSessionsMaxLimit {
				respondError(w, http.StatusBadRequest, fmt.Sprintf("limit must be an integer between 1 and %d", db.OwnedSessionsMaxLimit))
				return
			}
			params.Limit = limit
		}

		ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
		defer cancel()

		result, err := sessionStore.ListOwnedSessions(ctx, userID, params)
		if errors.Is(err, dbsession.ErrInvalidCursor) {
			respondError(w, http.StatusBadRequest, "Invalid cursor")
			return
		}
		if err != nil {
			logger.Ctx(r.Context()).Error("Failed to list owned sessions", "error", err)
			respondError(w, http.StatusInternalServerError, "Failed to list sessions")
			return
		}

		respondJSON(w, http.StatusOK, result)
	}
}

// HandleGetSession returns detailed information about a specific session.
// Supports unified canonical access (CF-132):
// - Owner access: authenticated user who owns the session
// - Public share: anyone (no auth required)
// - System share: any authenticated user
// - Recipient share: authenticated user who is a share recipient
//
// This handler supports optional authentication - it extracts user ID from
// the session cookie if present, but doesn't require it.
func HandleGetSession(database *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessionID := chi.URLParam(r, "id")
		if sessionID == "" {
			respondError(w, http.StatusBadRequest, "Invalid session ID")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
		defer cancel()

		result := requireCanonicalRead(ctx, w, database, sessionID)
		if result == nil {
			return
		}

		respondJSON(w, http.StatusOK, result.Session)
	}
}

// SessionLookupResponse is the response for looking up a session by external_id
type SessionLookupResponse struct {
	SessionID string `json:"session_id"`
}

// HandleLookupSessionByExternalID looks up a session's internal ID by external_id.
// This is an authenticated endpoint - users can only look up their own sessions.
// Supports both session cookie auth and API key auth (via auth.RequireSessionOrAPIKey).
func HandleLookupSessionByExternalID(database *db.DB) http.HandlerFunc {
	sessionStore := &dbsession.Store{DB: database}

	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		// Get user ID from context (set by auth.RequireSessionOrAPIKey)
		userID, ok := requireUserID(w, r)
		if !ok {
			return
		}

		// Get external_id from URL
		externalID := chi.URLParam(r, "external_id")
		if externalID == "" {
			respondError(w, http.StatusBadRequest, "Missing external_id")
			return
		}

		// Create context with timeout
		ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
		defer cancel()

		// Look up session
		sessionID, err := sessionStore.GetSessionIDByExternalID(ctx, externalID, userID)
		if err != nil {
			if errors.Is(err, db.ErrSessionNotFound) {
				respondError(w, http.StatusNotFound, "Session not found")
				return
			}
			log.Error("Failed to lookup session by external_id", "error", err, "external_id", externalID)
			respondError(w, http.StatusInternalServerError, "Failed to lookup session")
			return
		}

		respondJSON(w, http.StatusOK, SessionLookupResponse{SessionID: sessionID})
	}
}

// UpdateSessionTitleRequest is the request body for updating a session's custom title
type UpdateSessionTitleRequest struct {
	// CustomTitle is the new title. Use nil/null to clear and revert to auto-derived title.
	CustomTitle *string `json:"custom_title"`
}

// HandleUpdateSessionTitle updates the custom title for a session
func HandleUpdateSessionTitle(database *db.DB) http.HandlerFunc {
	sessionStore := &dbsession.Store{DB: database}

	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		// Get user ID from context
		userID, ok := requireUserID(w, r)
		if !ok {
			return
		}

		// Get session ID from URL (UUID)
		sessionID := chi.URLParam(r, "id")
		if sessionID == "" {
			respondError(w, http.StatusBadRequest, "Invalid session ID")
			return
		}

		// Parse request body
		var req UpdateSessionTitleRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		// Validate custom title length if provided
		if req.CustomTitle != nil && len(*req.CustomTitle) > db.MaxCustomTitleLength {
			respondError(w, http.StatusBadRequest, fmt.Sprintf("Custom title exceeds maximum length of %d characters", db.MaxCustomTitleLength))
			return
		}

		// Create context with timeout for database operation
		ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
		defer cancel()

		// Update the custom title
		err := sessionStore.UpdateSessionCustomTitle(ctx, sessionID, userID, req.CustomTitle)
		if err != nil {
			if errors.Is(err, db.ErrSessionNotFound) {
				respondError(w, http.StatusNotFound, "Session not found")
				return
			}
			if errors.Is(err, db.ErrForbidden) {
				respondError(w, http.StatusForbidden, "You don't have permission to modify this session")
				return
			}
			log.Error("Failed to update session title", "error", err, "session_id", sessionID)
			respondError(w, http.StatusInternalServerError, "Failed to update session title")
			return
		}

		// Return the updated session
		session, err := sessionStore.GetSessionDetail(ctx, sessionID, userID)
		if err != nil {
			// Title was updated but failed to fetch - return success without body
			w.WriteHeader(http.StatusNoContent)
			return
		}

		respondJSON(w, http.StatusOK, session)
	}
}
