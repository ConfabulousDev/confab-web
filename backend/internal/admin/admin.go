package admin

import (
	"fmt"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/validation"
)

// cachedSuperAdmins holds the startup-validated, normalized super-admin set.
// cmd/server parses SUPER_ADMIN_EMAILS and installs it with SetSuperAdmins.
// When nil (never initialized), there are no super-admins: this package never
// reads the environment itself, so an uninitialized set fails closed.
var cachedSuperAdmins atomic.Pointer[map[string]struct{}]

// ParseSuperAdminEmails parses a raw SUPER_ADMIN_EMAILS value (comma-separated)
// into a normalized, de-duplicated set, returning human-readable warnings for
// empty / invalid / duplicate entries so a typo is surfaced loudly rather than
// silently producing a non-matching entry (g0bq, audit E4). Pure + testable.
func ParseSuperAdminEmails(raw string) (map[string]struct{}, []string) {
	set := make(map[string]struct{})
	var warnings []string
	if strings.TrimSpace(raw) == "" {
		return set, warnings
	}
	for part := range strings.SplitSeq(raw, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			warnings = append(warnings, "SUPER_ADMIN_EMAILS: skipped empty entry (stray comma?)")
			continue
		}
		norm := validation.NormalizeEmail(trimmed)
		if !validation.IsValidEmail(norm) {
			warnings = append(warnings, fmt.Sprintf("SUPER_ADMIN_EMAILS: skipped invalid email %q", trimmed))
			continue
		}
		if _, dup := set[norm]; dup {
			warnings = append(warnings, fmt.Sprintf("SUPER_ADMIN_EMAILS: duplicate entry %q", norm))
			continue
		}
		set[norm] = struct{}{}
	}
	return set, warnings
}

// SetSuperAdmins installs the validated super-admin set. Called once at startup
// (cmd/server) after logging any parse warnings; request-time isSuperAdmin reads
// only this set.
func SetSuperAdmins(set map[string]struct{}) {
	cachedSuperAdmins.Store(&set)
}

// SetSuperAdminsForTest installs the super-admins parsed from raw (same format
// as SUPER_ADMIN_EMAILS) and returns a func restoring the previous set:
// t.Cleanup(admin.SetSuperAdminsForTest("a@x.com")). The set is
// process-global, so this is not for t.Parallel tests.
func SetSuperAdminsForTest(raw string) (restore func()) {
	set, _ := ParseSuperAdminEmails(raw)
	prev := cachedSuperAdmins.Swap(&set)
	return func() { cachedSuperAdmins.Store(prev) }
}

// SuperAdminEmails returns the normalized super-admin emails (sorted); empty
// when the set was never initialized. Used by the last-admin guard to count
// env-backed admins.
func SuperAdminEmails() []string {
	set := cachedSuperAdmins.Load()
	if set == nil {
		return []string{}
	}
	out := make([]string, 0, len(*set))
	for email := range *set {
		out = append(out, email)
	}
	sort.Strings(out)
	return out
}

// isSuperAdmin reports whether email is a configured super-admin (one half of
// the admin union with users.is_admin). Reads the startup-validated cached set;
// an uninitialized set has no members.
func isSuperAdmin(email string) bool {
	set := cachedSuperAdmins.Load()
	if set == nil {
		return false
	}
	_, ok := (*set)[validation.NormalizeEmail(email)]
	return ok
}

// IsEffectiveAdmin is the single definition of "this user is an admin": the
// UNION of SUPER_ADMIN_EMAILS (env) and the users.is_admin column (5k4v).
// Used by Middleware, /me, and the canonical session-access admin check (xtrf).
// A nil user is never an admin.
func IsEffectiveAdmin(user *models.User) bool {
	return user != nil && (isSuperAdmin(user.Email) || user.IsAdmin)
}

// wouldOrphanLastAdmin is the pure decision behind the last-effective-admin
// guard (g0bq, audit E5). effectiveAdminIDs is the set of active users that can
// still reach the admin panel (is_admin=true OR email in SUPER_ADMIN_EMAILS).
// The action is blocked only when the target IS currently an effective admin,
// NO other effective admin exists, and the action removes the target from the
// set (targetRemainsEffective=false). Revoking the column flag from a user who
// is also an env super-admin keeps them effective (targetRemainsEffective=true),
// so it is allowed.
func wouldOrphanLastAdmin(effectiveAdminIDs []int64, targetID int64, targetRemainsEffective bool) bool {
	targetIsAdmin, othersExist := false, false
	for _, id := range effectiveAdminIDs {
		if id == targetID {
			targetIsAdmin = true
		} else {
			othersExist = true
		}
	}
	if !targetIsAdmin || othersExist {
		return false
	}
	return !targetRemainsEffective
}
