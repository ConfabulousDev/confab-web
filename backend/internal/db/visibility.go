package db

import "strings"

// CF-495 — centralized SQL fragment for the session-visibility predicate
// shared by analytics callers, session-list pagination, and filter-options
// paths. Single source of truth: every consumer that needs to know "which
// sessions can this user see" routes through this helper.
//
// Output columns (UNION ALL — NOT deduplicated by id):
//
//	visible_sessions(id uuid, user_id bigint, owner_email text,
//	                 access_type text, shared_by_email text)
//
// shared_by_email is NULL when access_type='owner' and equals the session
// owner's email otherwise. owner_email is the session owner's email in
// original case; callers wanting case-insensitive comparison apply LOWER() at
// the filter site (mirrors ListUserSessionsPaginated's owner-filter semantics).
//
// # access_type vocabulary
//
// The list vocabulary is access_type ∈ {'owner', 'private_share',
// 'system_share'}, and it is what GET /api/v1/sessions returns. The session
// detail page (db/access, GetSessionAccessType) uses a separate vocabulary,
// db.SessionAccessType ∈ {owner, recipient, system, public, admin}: list
// private_share corresponds to detail recipient and list system_share to
// detail system. Public shares never make a session listable, and admin is a
// detail-only fallback. Both vocabularies are on the wire, so neither is
// renamed (see backend/API.md).
//
// # Precedence
//
// One session can match several branches (a recipient who also has a system
// share, or any private share under share-all). Callers resolve one row per
// session at priority owner > private_share > system_share: analytics and
// filter options wrap with
//
//	SELECT DISTINCT id, user_id, owner_email FROM visible_sessions
//
// and the paginated list uses DISTINCT ON (id) by default, or a per-session
// LATERAL probe under share-all (db/session: dedupedVisibleCTE,
// visibleSessionsLateral). The share-all variant keeps a private-share branch
// so that a recipient's row is still labelled private_share in the list.
//
// The detail page differs here on purpose: under share-all it returns system
// for any authenticated viewer before looking up shares, so it carries no
// share ID and does not bump session_shares.last_accessed_at. Matching the
// list would cost an extra query on every share-all detail read; the detail
// priority is documented in db/access/README.md.
//
// # Deactivated owners (wadh)
//
// Every non-owner row requires the owner's users.status = 'active', so a
// deactivated owner's sessions are invisible to everyone else: no list row,
// no filter option, no Trends contribution. This matches the detail page,
// which refuses them with ErrOwnerInactive. A viewer's own rows carry no
// status filter. includeInactiveOwners drops the predicate; only the admin
// scope=all list passes true (admins can also open such sessions). An admin
// listing without scope=all, including under instance share-all, does not see
// them.
//
// Expects $1 = userID in every variant, so callers can keep userID as $1
// regardless of mode.
//
// Mirrors the cross-cutting pattern of db.RepoRootExpr / db.RepoMatchExpr.
func VisibleSessionsCTE(shareAllSessions, includeInactiveOwners bool) string {
	return visibleSessionsCTEs[b2i(shareAllSessions)][b2i(includeInactiveOwners)]
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// visibleSessionsCTEs holds the four variants, indexed
// [shareAll][includeInactiveOwners], built once from the shared fragments.
var visibleSessionsCTEs = [2][2]string{
	{buildVisibleSessionsCTE(false, false), buildVisibleSessionsCTE(false, true)},
	{buildVisibleSessionsCTE(true, false), buildVisibleSessionsCTE(true, true)},
}

// activeOwnerFilter gates every non-owner branch on the owner being active.
// shareAllActiveOwnerFilter is the same gate for the combined share-all
// branch, which also carries the viewer's own (unfiltered) rows.
const (
	activeOwnerFilter = `
	  AND u.status = 'active'`
	shareAllActiveOwnerFilter = `
	WHERE (s.user_id = $1 OR u.status = 'active')`
)

const ownerBranch = `
	SELECT s.id, s.user_id, u.email AS owner_email,
	       'owner' AS access_type, NULL::text AS shared_by_email
	FROM sessions s
	JOIN users u ON s.user_id = u.id
	WHERE s.user_id = $1`

// Share-all: every session is visible, so owner and system-share rows come
// from one scan of sessions.
const shareAllOwnerOrSystemBranch = `
	SELECT s.id, s.user_id, u.email AS owner_email,
	       CASE WHEN s.user_id = $1 THEN 'owner' ELSE 'system_share' END AS access_type,
	       CASE WHEN s.user_id = $1 THEN NULL ELSE u.email END AS shared_by_email
	FROM sessions s
	JOIN users u ON s.user_id = u.id`

const privateShareBranch = `
	SELECT s.id, s.user_id, u.email,
	       'private_share' AS access_type, u.email AS shared_by_email
	FROM sessions s
	JOIN session_shares sh ON s.id = sh.session_id
	JOIN session_share_recipients ssr ON sh.id = ssr.share_id
	JOIN users u ON s.user_id = u.id
	WHERE ssr.user_id = $1
	  AND (sh.expires_at IS NULL OR sh.expires_at > NOW())
	  AND s.user_id != $1`

const systemShareBranch = `
	SELECT s.id, s.user_id, u.email,
	       'system_share' AS access_type, u.email AS shared_by_email
	FROM sessions s
	JOIN session_shares sh ON s.id = sh.session_id
	JOIN session_share_system sss ON sh.id = sss.share_id
	JOIN users u ON s.user_id = u.id
	WHERE (sh.expires_at IS NULL OR sh.expires_at > NOW())
	  AND s.user_id != $1`

func buildVisibleSessionsCTE(shareAll, includeInactiveOwners bool) string {
	activeOnly, shareAllActiveOnly := activeOwnerFilter, shareAllActiveOwnerFilter
	if includeInactiveOwners {
		activeOnly, shareAllActiveOnly = "", ""
	}
	branches := []string{ownerBranch, privateShareBranch + activeOnly, systemShareBranch + activeOnly}
	if shareAll {
		branches = []string{shareAllOwnerOrSystemBranch + shareAllActiveOnly, privateShareBranch + activeOnly}
	}
	return "visible_sessions AS (" + strings.Join(branches, "\n\tUNION ALL") + "\n)"
}
