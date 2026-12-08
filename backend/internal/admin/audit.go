package admin

import (
	"net/http"

	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/logger"
)

// AdminAction represents the type of admin action performed
type AdminAction string

const (
	ActionUserCreate        AdminAction = "user.create"
	ActionUserDeactivate    AdminAction = "user.deactivate"
	ActionUserActivate      AdminAction = "user.activate"
	ActionUserDelete        AdminAction = "user.delete"
	ActionUserGrantAdmin    AdminAction = "user.grant_admin"
	ActionUserRevokeAdmin   AdminAction = "user.revoke_admin"
	ActionSystemShareCreate AdminAction = "system_share.create"

	ActionSettingUpdate           AdminAction = "setting.update"
	ActionSettingReset            AdminAction = "setting.reset"
	ActionSmartRecapRegenerateAll AdminAction = "smart_recap.regenerate_all"
	ActionCardInvalidate          AdminAction = "cards.invalidate"
	ActionPrecomputeRelease       AdminAction = "precompute.release"
	ActionPrecomputeReleaseAll    AdminAction = "precompute.release_all"
)

// auditLog logs an admin action with full context for security audit trail.
// Every state-changing admin handler calls it before responding. The admin's
// email comes from the user Middleware stored in the request context; without
// one (a handler mounted without Middleware) it logs "unknown" and a WARN.
func auditLog(r *http.Request, action AdminAction, details map[string]any) {
	ctx := r.Context()
	log := logger.Ctx(ctx)

	// Extract admin user ID from context (set by RequireSession middleware)
	adminUserID, ok := auth.GetUserID(ctx)
	if !ok {
		// This shouldn't happen since admin routes require session auth,
		// but log anyway with unknown admin
		log.Warn("Admin action without authenticated user",
			"action", string(action),
			"details", details)
		return
	}

	adminEmail := "unknown"
	if adminUser, ok := adminUserFrom(ctx); ok {
		adminEmail = adminUser.Email
	} else {
		log.Warn("Admin user missing from request context for audit log", "admin_user_id", adminUserID)
	}

	// Build log arguments: always include admin identity and action
	logArgs := []any{
		"audit", true, // marker for filtering audit logs
		"action", string(action),
		"admin_user_id", adminUserID,
		"admin_email", adminEmail,
	}

	// Add all details
	for k, v := range details {
		logArgs = append(logArgs, k, v)
	}

	log.Info("ADMIN_AUDIT", logArgs...)
}
