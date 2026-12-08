package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/db"
	dbaccess "github.com/ConfabulousDev/confab-web/internal/db/access"
	"github.com/ConfabulousDev/confab-web/internal/db/dbauth"
	dbuser "github.com/ConfabulousDev/confab-web/internal/db/user"
	"github.com/ConfabulousDev/confab-web/internal/httputil"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/recapquota"
	"github.com/ConfabulousDev/confab-web/internal/validation"
)

// AdminUserListResponse is the response for GET /api/v1/admin/users
type AdminUserListResponse struct {
	Users  []AdminUserJSON `json:"users"`
	Totals AdminTotals     `json:"totals"`
}

// AdminUserJSON represents a user in the admin user list
type AdminUserJSON struct {
	ID              int64   `json:"id"`
	Email           string  `json:"email"`
	Name            *string `json:"name"`
	Status          string  `json:"status"`
	SessionCount    int     `json:"session_count"`
	RecapCacheCount int     `json:"recap_cache_count"`
	RecapsThisMonth int     `json:"recaps_this_month"`
	LastAPIKeyUsed  *string `json:"last_api_key_used"`
	LastLoggedIn    *string `json:"last_logged_in"`
	CreatedAt       string  `json:"created_at"`
	// IsAdmin is the raw users.is_admin column (runtime-toggleable). IsSuperAdmin
	// is whether the user's email is in SUPER_ADMIN_EMAILS (env, not toggleable).
	// The frontend shows a toggle for column admins and a read-only indicator for
	// env super-admins (5k4v).
	IsAdmin      bool `json:"is_admin"`
	IsSuperAdmin bool `json:"is_super_admin"`
}

// AdminTotals are system-wide aggregate stats
type AdminTotals struct {
	TotalSessions         int `json:"total_sessions"`
	NonEmptySessions      int `json:"non_empty_sessions"`
	SessionsWithCache     int `json:"sessions_with_cache"`
	ComputationsThisMonth int `json:"computations_this_month"`
}

// CreateUserRequest is the request body for POST /api/v1/admin/users
type CreateUserRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// CreateUserResponse is the response for POST /api/v1/admin/users
type CreateUserResponse struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
}

// StatusChangeResponse is the response for activate/deactivate endpoints
type StatusChangeResponse struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

// SystemShareJSON represents a system share in the admin list.
//
// Provider is the canonical session_type (one of models.CanonicalProviders),
// normalized at the DB boundary. The admin UI renders a brand chip per row so
// operators can triage shares without joining back to the sessions table (CF-370).
type SystemShareJSON struct {
	ID             int64   `json:"id"`
	SessionID      string  `json:"session_id"`
	ExternalID     string  `json:"external_id"`
	Provider       string  `json:"provider"`
	ShareURL       string  `json:"share_url"`
	ExpiresAt      *string `json:"expires_at"`
	CreatedAt      string  `json:"created_at"`
	LastAccessedAt *string `json:"last_accessed_at"`
}

// SystemSharesResponse is the response for GET /api/v1/admin/system-shares
type SystemSharesResponse struct {
	Shares []SystemShareJSON `json:"shares"`
}

// CreateSystemShareRequest is the request body for POST /api/v1/admin/system-shares
type CreateSystemShareRequest struct {
	SessionID string `json:"session_id"`
}

// CreateSystemShareResponse is the response for POST /api/v1/admin/system-shares
type CreateSystemShareResponse struct {
	ShareID    int64  `json:"share_id"`
	ExternalID string `json:"external_id"`
	ShareURL   string `json:"share_url"`
}

// HandleListUsersAPI returns the admin user list as JSON
func (h *Handlers) HandleListUsersAPI(w http.ResponseWriter, r *http.Request) {
	log := logger.Ctx(r.Context())

	ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
	defer cancel()

	userStore := &dbuser.Store{DB: h.db}

	users, err := userStore.ListAllUsers(ctx)
	if err != nil {
		log.Error("Failed to list users", "error", err)
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to list users")
		return
	}

	recapStats, err := recapquota.ListUserStats(ctx, h.db.Conn())
	if err != nil {
		log.Error("Failed to list smart recap stats", "error", err)
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to load smart recap stats")
		return
	}

	recapStatsByUser := make(map[int64]recapquota.UserStats)
	for _, stat := range recapStats {
		recapStatsByUser[stat.UserID] = stat
	}

	recapTotals, err := recapquota.GetTotals(ctx, h.db.Conn())
	if err != nil {
		log.Error("Failed to get smart recap totals", "error", err)
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to load smart recap totals")
		return
	}

	var totalSessions int
	apiUsers := make([]AdminUserJSON, 0, len(users))
	for _, user := range users {
		totalSessions += user.SessionCount
		recapStat := recapStatsByUser[user.ID]

		apiUsers = append(apiUsers, AdminUserJSON{
			ID:              user.ID,
			Email:           user.Email,
			Name:            user.Name,
			Status:          string(user.Status),
			SessionCount:    user.SessionCount,
			RecapCacheCount: recapStat.SessionsWithCache,
			RecapsThisMonth: recapStat.ComputationsThisMonth,
			LastAPIKeyUsed:  formatTimePtr(user.LastAPIKeyUsed),
			LastLoggedIn:    formatTimePtr(user.LastLoggedIn),
			CreatedAt:       user.CreatedAt.Format(time.RFC3339),
			IsAdmin:         user.IsAdmin,
			IsSuperAdmin:    isSuperAdmin(user.Email),
		})
	}

	httputil.RespondJSON(w, http.StatusOK, AdminUserListResponse{
		Users: apiUsers,
		Totals: AdminTotals{
			TotalSessions:         totalSessions,
			NonEmptySessions:      recapTotals.TotalNonEmptySessions,
			SessionsWithCache:     recapTotals.TotalSessionsWithCache,
			ComputationsThisMonth: recapTotals.TotalComputationsThisMonth,
		},
	})
}

// HandleCreateUserAPI creates a new user with password authentication
func (h *Handlers) HandleCreateUserAPI(w http.ResponseWriter, r *http.Request) {
	log := logger.Ctx(r.Context())

	var req CreateUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.RespondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	email := validation.NormalizeEmail(req.Email)
	if !validation.IsValidEmail(email) {
		httputil.RespondError(w, http.StatusBadRequest, "Invalid email address")
		return
	}

	if !validation.IsAllowedEmailDomain(email, h.allowedEmailDomains) {
		httputil.RespondError(w, http.StatusBadRequest, "Email domain not permitted")
		return
	}

	switch err := auth.ValidatePasswordLength(req.Password); {
	case errors.Is(err, auth.ErrPasswordTooShort):
		httputil.RespondError(w, http.StatusBadRequest, fmt.Sprintf("Password must be at least %d characters", auth.MinPasswordBytes))
		return
	case errors.Is(err, auth.ErrPasswordTooLong):
		httputil.RespondError(w, http.StatusBadRequest, fmt.Sprintf("Password must be at most %d bytes", auth.MaxPasswordBytes))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
	defer cancel()

	passwordHash, err := auth.HashPassword(req.Password)
	if err != nil {
		log.Error("Failed to hash password", "error", err)
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to create user")
		return
	}

	authStore := &dbauth.Store{DB: h.db}
	user, err := authStore.CreatePasswordUser(ctx, email, passwordHash, false)
	if err != nil {
		log.Error("Failed to create user", "error", err, "email", email)
		if strings.Contains(err.Error(), "already exists") {
			httputil.RespondError(w, http.StatusConflict, "User with this email already exists")
		} else {
			httputil.RespondError(w, http.StatusInternalServerError, "Failed to create user")
		}
		return
	}

	auditLog(r, ActionUserCreate, map[string]any{
		"created_user_id":    user.ID,
		"created_user_email": email,
	})

	httputil.RespondJSON(w, http.StatusOK, CreateUserResponse{
		ID:    user.ID,
		Email: user.Email,
	})
}

// HandleDeactivateUserAPI sets a user's status to inactive
func (h *Handlers) HandleDeactivateUserAPI(w http.ResponseWriter, r *http.Request) {
	h.setUserStatusAPI(w, r, models.UserStatusInactive, ActionUserDeactivate)
}

// HandleActivateUserAPI sets a user's status to active
func (h *Handlers) HandleActivateUserAPI(w http.ResponseWriter, r *http.Request) {
	h.setUserStatusAPI(w, r, models.UserStatusActive, ActionUserActivate)
}

func (h *Handlers) setUserStatusAPI(w http.ResponseWriter, r *http.Request, status models.UserStatus, action AdminAction) {
	log := logger.Ctx(r.Context())

	t, cancel, ok := h.loadUserTarget(w, r, databaseTimeout)
	defer cancel()
	if !ok {
		return
	}
	ctx, userStore, userID, targetUser := t.ctx, t.store, t.id, t.user

	// Deactivating a user removes them from the effective-admin set; refuse if it
	// would leave zero admins (g0bq). Activation is always safe.
	if status == models.UserStatusInactive {
		if h.guardLastAdmin(w, r, ctx, userStore, userID, false) {
			return
		}
		// kyrr: require a typed-confirmation echo of the target email before this
		// destructive action. Runs AFTER the last-admin guard so its 409 still wins
		// (D4: guard-first). Activation is non-destructive and stays unguarded.
		var body struct {
			Confirm string `json:"confirm"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if !verifyConfirmation(targetUser.Email, body.Confirm) {
			respondConfirmationMismatch(w)
			return
		}
	}

	if err := userStore.UpdateUserStatus(ctx, userID, status); err != nil {
		if errors.Is(err, db.ErrUserNotFound) { // deleted since loadUserTarget
			httputil.RespondError(w, http.StatusNotFound, "User not found")
			return
		}
		log.Error("Failed to update user status", "error", err, "user_id", userID, "status", status)
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to update user status")
		return
	}

	auditLog(r, action, map[string]any{
		"target_user_id":    userID,
		"target_user_email": targetUser.Email,
	})

	httputil.RespondJSON(w, http.StatusOK, StatusChangeResponse{
		ID:     userID,
		Status: string(status),
	})
}

// AdminChangeResponse is returned by the grant/revoke-admin endpoints.
type AdminChangeResponse struct {
	ID      int64 `json:"id"`
	IsAdmin bool  `json:"is_admin"`
}

// HandleGrantAdminAPI sets a user's is_admin column to true.
func (h *Handlers) HandleGrantAdminAPI(w http.ResponseWriter, r *http.Request) {
	h.setUserAdminAPI(w, r, true, ActionUserGrantAdmin)
}

// HandleRevokeAdminAPI sets a user's is_admin column to false.
func (h *Handlers) HandleRevokeAdminAPI(w http.ResponseWriter, r *http.Request) {
	h.setUserAdminAPI(w, r, false, ActionUserRevokeAdmin)
}

// setUserAdminAPI toggles the users.is_admin column (one half of the admin
// union; SUPER_ADMIN_EMAILS is unaffected). Mirrors setUserStatusAPI. Grant on
// a read-only user is rejected (D-S2, demo-site defense-in-depth). Revoke is
// guarded against orphaning the last effective admin (g0bq): it is refused with
// 409 when no other effective admin (column or env super-admin) would remain. A
// user who is also an env super-admin can still be revoked (they keep panel
// access via SUPER_ADMIN_EMAILS), preserving the env-recovery path.
func (h *Handlers) setUserAdminAPI(w http.ResponseWriter, r *http.Request, isAdmin bool, action AdminAction) {
	log := logger.Ctx(r.Context())

	t, cancel, ok := h.loadUserTarget(w, r, databaseTimeout)
	defer cancel()
	if !ok {
		return
	}
	ctx, userStore, userID, targetUser := t.ctx, t.store, t.id, t.user

	// D-S2: never grant admin to a read-only (e.g. demo) user.
	if isAdmin && targetUser.ReadOnly {
		httputil.RespondError(w, http.StatusBadRequest, "Cannot grant admin to a read-only user")
		return
	}

	// Revoking the column flag removes the target from the effective-admin set
	// UNLESS they are also an env super-admin (they keep panel access via the
	// union gate). Refuse if it would leave zero admins (g0bq).
	if !isAdmin {
		if h.guardLastAdmin(w, r, ctx, userStore, userID, isSuperAdmin(targetUser.Email)) {
			return
		}
	}

	if err := userStore.SetUserAdmin(ctx, userID, isAdmin); err != nil {
		log.Error("Failed to set user admin", "error", err, "user_id", userID, "is_admin", isAdmin)
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to update admin status")
		return
	}

	auditLog(r, action, map[string]any{
		"target_user_id":    userID,
		"target_user_email": targetUser.Email,
	})

	httputil.RespondJSON(w, http.StatusOK, AdminChangeResponse{
		ID:      userID,
		IsAdmin: isAdmin,
	})
}

// userTarget is the user a /users/{id} action targets, with the store and the
// timeout-bounded context the handler uses for the rest of the request.
type userTarget struct {
	ctx   context.Context
	store *dbuser.Store
	id    int64
	user  *models.User
}

// loadUserTarget is the shared setup of the /users/{id} mutation handlers: it
// bounds the request with timeout, parses {id} and loads that user. It answers
// 400 "Invalid user ID", 404 "User not found" or 500 "Failed to load user"
// itself and returns false; the caller must then return. The caller must always
// defer cancel, which is non-nil on every path.
func (h *Handlers) loadUserTarget(w http.ResponseWriter, r *http.Request, timeout time.Duration) (userTarget, context.CancelFunc, bool) {
	ctx, cancel := context.WithTimeout(r.Context(), timeout)

	userID, err := parseUserID(r)
	if err != nil {
		httputil.RespondError(w, http.StatusBadRequest, "Invalid user ID")
		return userTarget{}, cancel, false
	}

	store := &dbuser.Store{DB: h.db}
	user, err := store.GetUserByID(ctx, userID)
	switch {
	case err == nil:
		return userTarget{ctx: ctx, store: store, id: userID, user: user}, cancel, true
	case errors.Is(err, db.ErrUserNotFound):
		httputil.RespondError(w, http.StatusNotFound, "User not found")
	default:
		logger.Ctx(r.Context()).Error("Failed to load target user", "error", err, "user_id", userID)
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to load user")
	}
	return userTarget{}, cancel, false
}

// guardLastAdmin blocks (409 Conflict) an action that would leave the system
// with zero effective admins (g0bq, audit E5). Effective admins are active users
// who can reach the panel via the union gate (is_admin OR SUPER_ADMIN_EMAILS).
// targetRemainsEffective is true when the action does NOT remove the target from
// that set (revoke on a user who is also an env super-admin). Returns true when
// the request has already been answered (blocked or errored) and the caller must
// return without mutating.
func (h *Handlers) guardLastAdmin(w http.ResponseWriter, r *http.Request, ctx context.Context, userStore *dbuser.Store, targetUserID int64, targetRemainsEffective bool) bool {
	ids, err := userStore.ListEffectiveAdminIDs(ctx, SuperAdminEmails())
	if err != nil {
		logger.Ctx(r.Context()).Error("Failed to list effective admins for last-admin guard", "error", err)
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to verify admin protection")
		return true
	}
	if wouldOrphanLastAdmin(ids, targetUserID, targetRemainsEffective) {
		httputil.RespondError(w, http.StatusConflict, "Cannot remove the last admin")
		return true
	}
	return false
}

// userDeleteTimeout bounds HandleDeleteUserAPI, whose S3 wipe can take far
// longer than an ordinary request.
const userDeleteTimeout = 60 * time.Second

// HandleDeleteUserAPI permanently deletes a user and all their data.
func (h *Handlers) HandleDeleteUserAPI(w http.ResponseWriter, r *http.Request) {
	log := logger.Ctx(r.Context())

	// Longer timeout for S3 cleanup. k98m: extend the response write deadline
	// to match, or HTTP_WRITE_TIMEOUT (30s default) cuts the budget short: a
	// long S3 wipe completes but the client never gets the response.
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(userDeleteTimeout)); err != nil {
		log.Warn("Failed to extend write deadline", "error", err)
	}
	t, cancel, ok := h.loadUserTarget(w, r, userDeleteTimeout)
	defer cancel()
	if !ok {
		return
	}
	ctx, userStore, userID, targetUser := t.ctx, t.store, t.id, t.user

	// Last-admin guard MUST run before the irreversible S3 wipe + DB delete
	// (g0bq). Deleting a user removes them from the effective-admin set.
	if h.guardLastAdmin(w, r, ctx, userStore, userID, false) {
		return
	}

	// kyrr: require a typed-confirmation echo of the target email before this
	// irreversible action. DELETE carries no body, so the echo arrives as the
	// ?confirm= query param. After the last-admin guard (D4: guard-first), before
	// the S3 wipe.
	if !verifyConfirmation(targetUser.Email, r.URL.Query().Get("confirm")) {
		respondConfirmationMismatch(w)
		return
	}

	// Delete all S3 objects for this user (prefix: {userID}/) before DB deletion
	if err := h.storage.DeleteAllUserData(ctx, userID); err != nil {
		log.Error("Failed to delete S3 data for user", "error", err, "user_id", userID)
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to delete storage")
		return
	}

	if err := userStore.DeleteUser(ctx, userID); err != nil {
		if errors.Is(err, db.ErrUserNotFound) { // deleted since loadUserTarget
			httputil.RespondError(w, http.StatusNotFound, "User not found")
			return
		}
		log.Error("Failed to delete user from database", "error", err, "user_id", userID)
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to delete user")
		return
	}

	auditLog(r, ActionUserDelete, map[string]any{
		"target_user_id":    userID,
		"target_user_email": targetUser.Email,
	})

	w.WriteHeader(http.StatusNoContent)
}

// HandleListSystemSharesAPI returns all system-wide shares
func (h *Handlers) HandleListSystemSharesAPI(w http.ResponseWriter, r *http.Request) {
	log := logger.Ctx(r.Context())

	ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
	defer cancel()

	accessStore := &dbaccess.Store{DB: h.db}
	shares, err := accessStore.ListSystemShares(ctx)
	if err != nil {
		log.Error("Failed to list system shares", "error", err)
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to list system shares")
		return
	}

	apiShares := make([]SystemShareJSON, 0, len(shares))
	for _, share := range shares {
		apiShares = append(apiShares, SystemShareJSON{
			ID:             share.ID,
			SessionID:      share.SessionID,
			ExternalID:     share.ExternalID,
			Provider:       share.Provider,
			ShareURL:       h.frontendURL + "/sessions/" + share.SessionID,
			ExpiresAt:      formatTimePtr(share.ExpiresAt),
			LastAccessedAt: formatTimePtr(share.LastAccessedAt),
			CreatedAt:      share.CreatedAt.Format(time.RFC3339),
		})
	}

	httputil.RespondJSON(w, http.StatusOK, SystemSharesResponse{
		Shares: apiShares,
	})
}

// HandleCreateSystemShareAPI creates a new system-wide share
func (h *Handlers) HandleCreateSystemShareAPI(w http.ResponseWriter, r *http.Request) {
	if !h.sharesEnabled {
		httputil.RespondError(w, http.StatusBadRequest, "Share creation is not enabled")
		return
	}

	log := logger.Ctx(r.Context())

	var req CreateSystemShareRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.RespondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if req.SessionID == "" {
		httputil.RespondError(w, http.StatusBadRequest, "Session ID required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
	defer cancel()

	accessStore := &dbaccess.Store{DB: h.db}
	share, err := accessStore.CreateSystemShare(ctx, req.SessionID, nil)
	if err != nil {
		if err == db.ErrSessionNotFound {
			httputil.RespondError(w, http.StatusNotFound, "Session not found")
			return
		}
		log.Error("Failed to create system share", "error", err, "session_id", req.SessionID)
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to create system share")
		return
	}

	auditLog(r, ActionSystemShareCreate, map[string]any{
		"session_id":  req.SessionID,
		"share_id":    share.ID,
		"external_id": share.ExternalID,
		"provider":    share.Provider,
	})

	httputil.RespondJSON(w, http.StatusOK, CreateSystemShareResponse{
		ShareID:    share.ID,
		ExternalID: share.ExternalID,
		ShareURL:   h.frontendURL + "/sessions/" + req.SessionID,
	})
}

func parseUserID(r *http.Request) (int64, error) {
	return strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
}

func formatTimePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.RFC3339)
	return &s
}

// =============================================================================
// Smart Recap Prompt Settings
// =============================================================================

// maxPromptLength caps the custom smart recap instructions. The admin_settings
// keys are analytics.SmartRecapPromptSettingKey / SmartRecapRegenRequestedAtSettingKey,
// shared with the analytics reader.
const maxPromptLength = 50000

// SmartRecapPromptResponse is the response for GET /api/v1/admin/settings/smart-recap-prompt
type SmartRecapPromptResponse struct {
	Instructions string  `json:"instructions"`
	IsCustom     bool    `json:"is_custom"`
	UpdatedAt    *string `json:"updated_at,omitempty"`
	InputFormat  string  `json:"input_format"`
	OutputSchema string  `json:"output_schema"`
	Example      string  `json:"example"`
}

// SetSmartRecapPromptRequest is the request body for PUT
type SetSmartRecapPromptRequest struct {
	Instructions string `json:"instructions"`
}

// SetSmartRecapPromptResponse is the response for PUT
type SetSmartRecapPromptResponse struct {
	Instructions string `json:"instructions"`
	IsCustom     bool   `json:"is_custom"`
	UpdatedAt    string `json:"updated_at"`
}

// DeleteSmartRecapPromptResponse is the response for DELETE
type DeleteSmartRecapPromptResponse struct {
	Instructions string `json:"instructions"`
	IsCustom     bool   `json:"is_custom"`
}

// HandleGetSmartRecapPrompt returns the current smart recap prompt settings.
func (h *Handlers) HandleGetSmartRecapPrompt(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
	defer cancel()

	setting, err := h.settingsStore.Get(ctx, analytics.SmartRecapPromptSettingKey)
	if err != nil {
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to fetch setting")
		return
	}

	inputFormat, outputSchema, example := analytics.SmartRecapFixedSections()

	resp := SmartRecapPromptResponse{
		InputFormat:  inputFormat,
		OutputSchema: outputSchema,
		Example:      example,
	}

	if setting != nil {
		resp.Instructions = setting.Value
		resp.IsCustom = true
		ts := setting.UpdatedAt.Format(time.RFC3339)
		resp.UpdatedAt = &ts
	} else {
		resp.Instructions = analytics.DefaultSmartRecapInstructions()
		resp.IsCustom = false
	}

	httputil.RespondJSON(w, http.StatusOK, resp)
}

// HandleGetSmartRecapPromptDefault returns the hardcoded default instructions.
func (h *Handlers) HandleGetSmartRecapPromptDefault(w http.ResponseWriter, r *http.Request) {
	httputil.RespondJSON(w, http.StatusOK, map[string]string{
		"instructions": analytics.DefaultSmartRecapInstructions(),
	})
}

// HandleSetSmartRecapPrompt sets a custom smart recap prompt.
func (h *Handlers) HandleSetSmartRecapPrompt(w http.ResponseWriter, r *http.Request) {
	var req SetSmartRecapPromptRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.RespondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	// Validate: valid UTF-8, no null bytes, max length
	if !utf8.ValidString(req.Instructions) {
		httputil.RespondError(w, http.StatusBadRequest, "Instructions must be valid UTF-8")
		return
	}
	if strings.ContainsRune(req.Instructions, '\x00') {
		httputil.RespondError(w, http.StatusBadRequest, "Instructions must not contain null bytes")
		return
	}
	if len(req.Instructions) > maxPromptLength {
		httputil.RespondError(w, http.StatusBadRequest, "Instructions exceed maximum length of 50,000 bytes")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
	defer cancel()

	if err := h.settingsStore.Set(ctx, analytics.SmartRecapPromptSettingKey, req.Instructions); err != nil {
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to save setting")
		return
	}

	auditLog(r, ActionSettingUpdate, map[string]any{
		"key":        analytics.SmartRecapPromptSettingKey,
		"char_count": len(req.Instructions),
	})

	// Re-fetch to get the updated_at timestamp
	setting, err := h.settingsStore.Get(ctx, analytics.SmartRecapPromptSettingKey)
	if err != nil || setting == nil {
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to read back setting")
		return
	}

	httputil.RespondJSON(w, http.StatusOK, SetSmartRecapPromptResponse{
		Instructions: setting.Value,
		IsCustom:     true,
		UpdatedAt:    setting.UpdatedAt.Format(time.RFC3339),
	})
}

// HandleDeleteSmartRecapPrompt resets the prompt to the hardcoded default.
func (h *Handlers) HandleDeleteSmartRecapPrompt(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
	defer cancel()

	if err := h.settingsStore.Delete(ctx, analytics.SmartRecapPromptSettingKey); err != nil {
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to delete setting")
		return
	}

	auditLog(r, ActionSettingReset, map[string]any{
		"key": analytics.SmartRecapPromptSettingKey,
	})

	httputil.RespondJSON(w, http.StatusOK, DeleteSmartRecapPromptResponse{
		Instructions: analytics.DefaultSmartRecapInstructions(),
		IsCustom:     false,
	})
}

// HandleGetSmartRecapRegenerateCount returns the number of sessions with smart recap cards.
func (h *Handlers) HandleGetSmartRecapRegenerateCount(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
	defer cancel()

	count, err := h.countSmartRecapCards(ctx)
	if err != nil {
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to count smart recap cards")
		return
	}

	httputil.RespondJSON(w, http.StatusOK, map[string]int{"count": count})
}

// HandleRegenerateAllSmartRecaps triggers bulk regeneration of all smart recaps.
// This writes a timestamp to admin_settings; the worker picks up stale cards.
func (h *Handlers) HandleRegenerateAllSmartRecaps(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
	defer cancel()

	count, err := h.countSmartRecapCards(ctx)
	if err != nil {
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to count smart recap cards")
		return
	}

	// Write the regeneration timestamp. The worker's staleness query treats
	// cards with computed_at < this timestamp as stale (category 4).
	if err := h.settingsStore.Set(ctx, analytics.SmartRecapRegenRequestedAtSettingKey, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to trigger regeneration")
		return
	}

	auditLog(r, ActionSmartRecapRegenerateAll, map[string]any{
		"sessions_queued": count,
	})

	httputil.RespondJSON(w, http.StatusOK, map[string]int{"sessions_queued": count})
}

// countSmartRecapCards returns the number of sessions with smart recap cards.
func (h *Handlers) countSmartRecapCards(ctx context.Context) (int, error) {
	var count int
	err := h.db.Conn().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM session_card_smart_recap`,
	).Scan(&count)
	return count, err
}
