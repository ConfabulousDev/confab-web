package session

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/models"
)

// paramBuilder tracks $N indices for dynamic SQL parameter construction.
type paramBuilder struct {
	args    []any
	nextIdx int
}

// newParamBuilder creates a paramBuilder with $1 = userID.
func newParamBuilder(userID int64) *paramBuilder {
	return &paramBuilder{
		args:    []any{userID},
		nextIdx: 2,
	}
}

// add appends a value and returns its $N placeholder.
func (pb *paramBuilder) add(val any) string {
	placeholder := fmt.Sprintf("$%d", pb.nextIdx)
	pb.args = append(pb.args, val)
	pb.nextIdx++
	return placeholder
}

// addArray appends a string slice as pq.Array and returns its $N placeholder.
func (pb *paramBuilder) addArray(vals []string) string {
	return pb.add(pq.Array(vals))
}

func nonNilSlice(ss []string) []string {
	if ss == nil {
		return []string{}
	}
	return ss
}

// lowercaseSlice returns a new slice with all strings lowercased.
func lowercaseSlice(ss []string) []string {
	result := make([]string, len(ss))
	for i, s := range ss {
		result[i] = strings.ToLower(s)
	}
	return result
}

// scanSessionListItems scans rows projected by sessionSelectCols plus the
// trailing access columns (is_owner, access_type, shared_by_email,
// owner_email). The Scan order must match that projection.
func scanSessionListItems(rows *sql.Rows) ([]db.SessionListItem, error) {
	sessions := make([]db.SessionListItem, 0)
	for rows.Next() {
		var session db.SessionListItem
		var gitRepoURL *string
		var githubPRs pq.StringArray
		var githubCommits pq.StringArray
		if err := rows.Scan(
			&session.ID, &session.ExternalID, &session.FirstSeen,
			&session.FileCount, &session.LastSyncTime, &session.CustomTitle,
			&session.SuggestedSessionTitle, &session.Summary, &session.FirstUserMessage,
			&session.Provider, &session.TotalLines, &gitRepoURL, &session.GitBranch,
			&githubPRs, &githubCommits, &session.EstimatedCostUSD,
			&session.IsOwner, &session.AccessType, &session.SharedByEmail, &session.OwnerEmail,
		); err != nil {
			return nil, fmt.Errorf("failed to scan session: %w", err)
		}
		session.Provider = models.NormalizeProvider(session.Provider)
		if gitRepoURL != nil && *gitRepoURL != "" {
			session.GitRepo = db.ExtractRepoName(*gitRepoURL)
			session.GitRepoURL = gitRepoURL
		}
		if len(githubPRs) > 0 {
			session.GitHubPRs = []string(githubPRs)
		}
		if len(githubCommits) > 0 {
			session.GitHubCommits = []string(githubCommits)
		}
		sessions = append(sessions, session)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating sessions: %w", err)
	}
	return sessions, nil
}

// showAllSessions reports whether the list should use the share-all
// visibility CTE: instance-wide ShareAllSessions, or an admin's scope=all
// (xtrf). In both, non-owned rows without a private share are tagged
// system_share.
func (s *Store) showAllSessions(params db.SessionListParams) bool {
	return s.DB.ShareAllSessions || params.AllSessions
}

// ListUserSessionsPaginated returns filtered, cursor-paginated sessions with pre-materialized filter options.
func (s *Store) ListUserSessionsPaginated(ctx context.Context, userID int64, params db.SessionListParams) (*db.SessionListResult, error) {
	if params.PageSize == 0 {
		params.PageSize = db.DefaultPageSize
	}

	// Validate the cursor before any query so a bad one is a cheap 400.
	var cursorTime time.Time
	var cursorID string
	if params.Cursor != "" {
		var err error
		cursorTime, cursorID, err = parseCursor(params.Cursor)
		if err != nil {
			return nil, err
		}
	}

	filterOptions, err := s.queryFilterOptions(ctx, userID, s.showAllSessions(params), params.AllSessions)
	if err != nil {
		return nil, err
	}

	sessions, hasMore, nextCursor, err := s.queryPaginatedSessions(ctx, userID, params, cursorTime, cursorID)
	if err != nil {
		return nil, err
	}

	return &db.SessionListResult{
		Sessions:      sessions,
		HasMore:       hasMore,
		NextCursor:    nextCursor,
		PageSize:      params.PageSize,
		FilterOptions: filterOptions,
	}, nil
}

// queryFilterOptions derives the repo/branch/owner filter dropdowns live from
// the viewer's visible sessions. CF-495: routes through db.VisibleSessionsCTE
// so the visibility predicate has a single source of truth (and, with
// ShareAllSessions, the share-all variant returns every session — no separate
// global path or lookup tables). The wrapper SELECT DISTINCT collapses the
// UNION-ALL duplicates emitted by the helper (e.g. a recipient who also has a
// system share to the same session). The listable set is materialized once so
// the per-session listability probe runs once rather than per dropdown.
// includeInactiveOwners mirrors the list (true only for admin scope=all), so
// a deactivated owner's email, repos and branches are offered exactly when
// their sessions are listed (wadh).
func (s *Store) queryFilterOptions(ctx context.Context, userID int64, allSessions, includeInactiveOwners bool) (db.SessionFilterOptions, error) {
	query := `
		WITH ` + db.VisibleSessionsCTE(allSessions, includeInactiveOwners) + `,
		visible AS (
			SELECT DISTINCT vs.id, vs.user_id, vs.owner_email FROM visible_sessions vs
		),
		listable AS MATERIALIZED (
			SELECT s.git_info, v.owner_email
			FROM visible v JOIN sessions s ON v.id = s.id
			WHERE ` + db.ListableSessionPredicate("s") + `
		)
		SELECT
			COALESCE(r.repos, ARRAY[]::text[]) as repos,
			COALESCE(b.branches, ARRAY[]::text[]) as branches,
			COALESCE(o.owners, ARRAY[]::text[]) as owners
		FROM
			(SELECT array_agg(DISTINCT ` + db.RepoRootExpr("s") + ` ORDER BY ` + db.RepoRootExpr("s") + `) as repos
			 FROM listable s
			 WHERE s.git_info->>'repo_url' IS NOT NULL) r,
			(SELECT array_agg(DISTINCT s.git_info->>'branch' ORDER BY s.git_info->>'branch') as branches
			 FROM listable s
			 WHERE s.git_info->>'branch' IS NOT NULL) b,
			(SELECT array_agg(DISTINCT LOWER(s.owner_email) ORDER BY LOWER(s.owner_email)) as owners
			 FROM listable s) o
	`

	var repos, branches, owners []string
	err := s.conn().QueryRowContext(ctx, query, userID).Scan(pq.Array(&repos), pq.Array(&branches), pq.Array(&owners))
	if err != nil {
		return db.SessionFilterOptions{}, fmt.Errorf("failed to query scoped filter options: %w", err)
	}
	return db.SessionFilterOptions{
		Repos:     nonNilSlice(repos),
		Branches:  nonNilSlice(branches),
		Owners:    nonNilSlice(owners),
		Providers: models.CanonicalProviders,
	}, nil
}

func encodeCursor(t time.Time, id string) string {
	raw := t.Format(time.RFC3339Nano) + "|" + id
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(cursor string) (time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("invalid cursor encoding: %w", err)
	}
	parts := strings.SplitN(string(raw), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, "", fmt.Errorf("invalid cursor format")
	}
	t, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, "", fmt.Errorf("invalid cursor time: %w", err)
	}
	return t, parts[1], nil
}

// ErrInvalidCursor is returned by ListUserSessionsPaginated and
// ListOwnedSessions for a cursor the server did not issue (bad encoding,
// format, timestamp or session id); handlers map it to 400.
var ErrInvalidCursor = errors.New("invalid cursor")

// parseCursor decodes a keyset cursor for both session listings. The time is
// converted to UTC because first_seen / last_message_at are TIMESTAMP (no zone)
// holding UTC and Postgres drops the offset when it coerces a zoned literal;
// the id must be a UUID so it can't fail the s.id comparison with a 500.
func parseCursor(cursor string) (time.Time, string, error) {
	t, id, err := decodeCursor(cursor)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("%w: %v", ErrInvalidCursor, err)
	}
	if _, err := uuid.Parse(id); err != nil {
		return time.Time{}, "", fmt.Errorf("%w: bad session id", ErrInvalidCursor)
	}
	return t.UTC(), id, nil
}

// buildPushdownFilters returns SQL fragments appended to the outer query.
// CF-495: owner filter now applies uniformly to d.owner_email (post-dedup
// from db.VisibleSessionsCTE), so the historical owned/shared split is gone.
func buildPushdownFilters(pb *paramBuilder, params db.SessionListParams) (commonFilters, ownerFilter, searchJoin string) {
	// 0407: the listability gate is the shared db.ListableSessionPredicate so
	// the list and the filter-option dropdowns can never drift. The sf_stats
	// join is still used for the SELECT columns (file_count / total_lines).
	commonFilters = "\n\t\t\t\tAND " + db.ListableSessionPredicate("s")

	if len(params.Repos) > 0 {
		p := pb.addArray(params.Repos)
		commonFilters += "\n\t\t\t\tAND " + db.RepoMatchExpr("s", p)
	}
	if len(params.Branches) > 0 {
		p := pb.addArray(params.Branches)
		commonFilters += "\n\t\t\t\tAND s.git_info->>'branch' = ANY(" + p + ")"
	}
	if len(params.Providers) > 0 {
		p := pb.addArray(models.ExpandWithAliases(params.Providers))
		commonFilters += "\n\t\t\t\tAND s.session_type = ANY(" + p + ")"
	}
	if len(params.Owners) > 0 {
		p := pb.addArray(lowercaseSlice(params.Owners))
		ownerFilter = "\n\t\t\t\tAND LOWER(d.owner_email) = ANY(" + p + ")"
	}
	if len(params.PRs) > 0 {
		p := pb.addArray(params.PRs)
		commonFilters += "\n\t\t\t\tAND EXISTS (SELECT 1 FROM session_github_links sgl WHERE sgl.session_id = s.id AND sgl.link_type = 'pull_request' AND sgl.ref = ANY(" + p + "))"
	}
	if params.Query != nil && *params.Query != "" {
		tsquery := buildPrefixTsquery(*params.Query)
		if tsquery != "" {
			tsqueryParam := pb.add(tsquery)
			rawQueryParam := pb.add(*params.Query)
			searchJoin = "\n\t\t\tLEFT JOIN session_search_index ssi ON s.id = ssi.session_id"
			searchPredicate := "ssi.search_vector @@ to_tsquery('english', " + tsqueryParam + ")" +
				" OR EXISTS (SELECT 1 FROM session_github_links sgl WHERE sgl.session_id = s.id AND sgl.link_type = 'commit' AND LOWER(sgl.ref) LIKE LOWER(" + rawQueryParam + ")||'%')"
			// CF-573: also match session identifiers by prefix — the confab UUID
			// (s.id) and the agent-assigned external_id. Gated to queries >=
			// idSearchMinLen chars so short prefixes don't surface unrelated IDs.
			// Casting the column (s.id::text) rather than the user input means the
			// cast can never error on a non-UUID query.
			if len(*params.Query) >= idSearchMinLen {
				searchPredicate += " OR LOWER(s.external_id) LIKE LOWER(" + rawQueryParam + ")||'%'" +
					" OR s.id::text LIKE LOWER(" + rawQueryParam + ")||'%'"
			}
			commonFilters += "\n\t\t\t\tAND (" + searchPredicate + ")"
		}
	}
	return
}

// idSearchMinLen is the minimum query length before session-ID prefix matching
// (confab UUID + external_id) kicks in. Below it, only FTS and commit-SHA search
// apply. The 8-char external_id chip prefix and full UUIDs comfortably exceed it.
const idSearchMinLen = 4

var tsquerySpecialChars = regexp.MustCompile(`[&|!<>():'\\]`)

// buildPrefixTsquery builds a tsquery string with prefix matching from a search query.
func buildPrefixTsquery(query string) string {
	words := strings.Fields(query)
	if len(words) == 0 {
		return ""
	}
	terms := make([]string, 0, len(words))
	for _, w := range words {
		escaped := tsquerySpecialChars.ReplaceAllString(w, "")
		if escaped == "" {
			continue
		}
		terms = append(terms, escaped+":*")
	}
	if len(terms) == 0 {
		return ""
	}
	return strings.Join(terms, " & ")
}

// sessionSelectCols ends with the per-session estimated cost, sourced from the
// tokens_v2 card (session_card_tokens_v2) via the shared db.V2TotalCostExpr
// fragment (37cg). It is read raw (nullable text) so a session without a v2 card
// yields a nil cost — the same shape the flat v1 card produced when absent.
var sessionSelectCols = `
				s.id, s.external_id, s.first_seen,
				COALESCE(sf_stats.file_count, 0) as file_count,
				s.last_message_at, s.custom_title, s.suggested_session_title,
				s.summary, s.first_user_message, s.session_type,
				COALESCE(sf_stats.total_lines, 0) as total_lines,
				s.git_info->>'repo_url' as git_repo_url,
				s.git_info->>'branch' as git_branch,
				COALESCE(gpr.prs, ARRAY[]::text[]) as github_prs,
				COALESCE(gcr.commits, ARRAY[]::text[]) as github_commits,
				` + db.V2TotalCostExpr("v")

// sessionStatsJoins attaches per-session file stats and GitHub refs as LATERAL
// subqueries keyed on s.id, so each costs one index probe per returned row
// rather than aggregating all of sync_files / session_github_links up front.
var sessionStatsJoins = `
			LEFT JOIN LATERAL (
				SELECT COUNT(*) as file_count, SUM(sf.last_synced_line) as total_lines
				FROM sync_files sf WHERE sf.session_id = s.id
			) sf_stats ON true
			LEFT JOIN LATERAL (
				SELECT array_agg(sgl.url ORDER BY sgl.created_at) as prs
				FROM session_github_links sgl
				WHERE sgl.session_id = s.id AND sgl.link_type = 'pull_request'
			) gpr ON true
			LEFT JOIN LATERAL (
				SELECT array_agg(sgl.ref ORDER BY sgl.created_at DESC) as commits
				FROM session_github_links sgl
				WHERE sgl.session_id = s.id AND sgl.link_type = 'commit'
			) gcr ON true
			LEFT JOIN session_card_tokens_v2 v ON s.id = v.session_id`

// dedupedVisibleCTE wraps db.VisibleSessionsCTE with a DISTINCT ON (id) pass
// that picks the highest-priority access_type per session: owner > private_share > system_share.
// The aliased columns become d.id, d.access_type, d.shared_by_email, d.owner_email
// for the outer query. Used by the paginated list outside share-all mode.
const dedupedVisibleCTE = `
		deduped_visible AS (
			SELECT DISTINCT ON (vs.id)
				vs.id, vs.owner_email, vs.access_type, vs.shared_by_email
			FROM visible_sessions vs
			ORDER BY vs.id, CASE vs.access_type
				WHEN 'owner' THEN 1
				WHEN 'private_share' THEN 2
				WHEN 'system_share' THEN 3
				ELSE 4
			END
		)`

// visibleSessionsLateral is the share-all counterpart to deduped_visible: it
// resolves each session's highest-priority access with a per-session probe of
// visible_sessions, so LIMIT applies before any per-row work instead of after
// deduplicating every session in the org. With per-user visibility the visible
// set is small and deduped_visible stays the cheaper starting side.
const visibleSessionsLateral = `
			FROM sessions s
			CROSS JOIN LATERAL (
				SELECT vs.owner_email, vs.access_type, vs.shared_by_email
				FROM visible_sessions vs
				WHERE vs.id = s.id
				ORDER BY CASE vs.access_type
					WHEN 'owner' THEN 1
					WHEN 'private_share' THEN 2
					WHEN 'system_share' THEN 3
					ELSE 4
				END
				LIMIT 1
			) d`

// CF-495: paginated session listing routes visibility through
// db.VisibleSessionsCTE, so both default and share-all modes share one
// predicate and column projection; only the join that resolves each session's
// access differs (deduped_visible vs visibleSessionsLateral). Owner filter
// applies to d.owner_email in both. cursorID is empty on the first page;
// otherwise the pair was already validated by parseCursor.
func (s *Store) buildFilteredSessionsQuery(userID int64, params db.SessionListParams, cursorTime time.Time, cursorID string) (string, []any) {
	pb := newParamBuilder(userID)
	commonFilters, ownerFilter, searchJoin := buildPushdownFilters(pb, params)
	limitP := pb.add(params.PageSize + 1)

	visibleCTEs := db.VisibleSessionsCTE(false, params.AllSessions) + `,` + dedupedVisibleCTE
	from := `
			FROM deduped_visible d
			JOIN sessions s ON d.id = s.id`
	if s.showAllSessions(params) {
		visibleCTEs = db.VisibleSessionsCTE(true, params.AllSessions)
		from = visibleSessionsLateral
	}

	query := `
		WITH ` + visibleCTEs + `
		SELECT` + sessionSelectCols + `,
				(d.access_type = 'owner') as is_owner,
				d.access_type,
				d.shared_by_email,
				d.owner_email` + from + sessionStatsJoins + searchJoin + `
			WHERE 1=1` + commonFilters + ownerFilter

	if cursorID != "" {
		cursorTimeP := pb.add(cursorTime)
		cursorIDP := pb.add(cursorID)
		query += `
				AND (COALESCE(s.last_message_at, s.first_seen), s.id) < (` + cursorTimeP + `, ` + cursorIDP + `)`
	}

	query += `
			ORDER BY COALESCE(s.last_message_at, s.first_seen) DESC, s.id DESC
			LIMIT ` + limitP

	return query, pb.args
}

func (s *Store) queryPaginatedSessions(ctx context.Context, userID int64, params db.SessionListParams, cursorTime time.Time, cursorID string) ([]db.SessionListItem, bool, string, error) {
	query, args := s.buildFilteredSessionsQuery(userID, params, cursorTime, cursorID)

	rows, err := s.conn().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, "", fmt.Errorf("failed to query paginated sessions: %w", err)
	}
	defer rows.Close()

	sessions, err := scanSessionListItems(rows)
	if err != nil {
		return nil, false, "", err
	}

	hasMore := len(sessions) > params.PageSize
	if hasMore {
		sessions = sessions[:params.PageSize]
	}

	var nextCursor string
	if hasMore && len(sessions) > 0 {
		last := sessions[len(sessions)-1]
		cursorTime := last.FirstSeen
		if last.LastSyncTime != nil {
			cursorTime = *last.LastSyncTime
		}
		nextCursor = encodeCursor(cursorTime, last.ID)
	}

	return sessions, hasMore, nextCursor, nil
}

// GetSessionDetail returns detailed information about a session by its UUID primary key
func (s *Store) GetSessionDetail(ctx context.Context, sessionID string, userID int64) (*db.SessionDetail, error) {
	var session db.SessionDetail
	var gitInfoBytes []byte
	// Column list and Scan targets live in db/session_detail.go so this
	// reader stays in lockstep with access.GetSessionDetailWithAccess —
	// see SessionDetailColumns for why.
	sessionQuery := `
		SELECT ` + db.SessionDetailColumns + `
		FROM sessions s
		JOIN users u ON s.user_id = u.id
		WHERE s.id = $1 AND s.user_id = $2
	`
	err := s.conn().QueryRowContext(ctx, sessionQuery, sessionID, userID).Scan(
		db.SessionDetailScanTargets(&session, &gitInfoBytes)...,
	)
	if err != nil {
		if db.IsSessionNotFound(err) {
			return nil, db.ErrSessionNotFound
		}
		return nil, fmt.Errorf("failed to get session: %w", err)
	}
	session.Provider = models.NormalizeProvider(session.Provider)

	if err := db.UnmarshalSessionGitInfo(&session, gitInfoBytes); err != nil {
		return nil, err
	}
	if err := db.LoadSessionSyncFiles(ctx, s.DB, &session); err != nil {
		return nil, err
	}

	return &session, nil
}

// DeleteSessionFromDB deletes a session the user owns. Its dependent rows
// (sync files, shares, cards, links, ...) go with it via ON DELETE CASCADE.
func (s *Store) DeleteSessionFromDB(ctx context.Context, sessionID string, userID int64) error {
	result, err := s.conn().ExecContext(ctx, `DELETE FROM sessions WHERE id = $1 AND user_id = $2`, sessionID, userID)
	if err != nil {
		return fmt.Errorf("failed to delete session: %w", err)
	}

	rows, _ := result.RowsAffected()
	if rows == 0 {
		return db.ErrSessionNotFound
	}

	return nil
}

// sessionKeyColumn names the sessions column an owner-only method looks a
// session up by. It is a closed set of constants, so classifyMissingSession
// never interpolates caller input into SQL.
type sessionKeyColumn string

const (
	sessionByID         sessionKeyColumn = "id"
	sessionByExternalID sessionKeyColumn = "external_id"
)

// classifyMissingSession is called after an owner-scoped query matched no row
// (or failed on a malformed id). It returns db.ErrForbidden if a session with
// column = value exists for any user (so it belongs to someone else), and
// db.ErrSessionNotFound if none does or value is not a valid UUID. It is the
// one not-found vs forbidden probe behind every owner-only method here.
func (s *Store) classifyMissingSession(ctx context.Context, column sessionKeyColumn, value string) error {
	var exists bool
	query := `SELECT EXISTS(SELECT 1 FROM sessions WHERE ` + string(column) + ` = $1)`
	if err := s.conn().QueryRowContext(ctx, query, value).Scan(&exists); err != nil {
		if db.IsSessionNotFound(err) {
			return db.ErrSessionNotFound
		}
		return fmt.Errorf("failed to check session existence: %w", err)
	}
	if exists {
		return db.ErrForbidden
	}
	return db.ErrSessionNotFound
}

// VerifySessionOwnership checks if a session exists and is owned by the user.
// It returns the session's external_id and the canonical provider value
// (legacy 'Claude Code' rows are normalized to 'claude-code' here). Errors:
// db.ErrForbidden when another user owns it, db.ErrSessionNotFound when it is
// missing or sessionID is malformed.
func (s *Store) VerifySessionOwnership(ctx context.Context, sessionID string, userID int64) (externalID string, provider string, err error) {
	query := `SELECT external_id, session_type FROM sessions WHERE id = $1 AND user_id = $2`
	err = s.conn().QueryRowContext(ctx, query, sessionID, userID).Scan(&externalID, &provider)
	if err != nil {
		if db.IsSessionNotFound(err) {
			return "", "", s.classifyMissingSession(ctx, sessionByID, sessionID)
		}
		return "", "", fmt.Errorf("failed to verify session ownership: %w", err)
	}
	return externalID, models.NormalizeProvider(provider), nil
}

// UpdateSessionSummary updates the summary field for a session identified by
// external_id and owned by userID. Errors: db.ErrForbidden when the
// external_id exists only under other users (the probe is deliberately
// cross-user; the sync API's 403 is the CLI re-auth signal),
// db.ErrSessionNotFound when no session has it.
func (s *Store) UpdateSessionSummary(ctx context.Context, externalID string, userID int64, summary string) error {
	query := `UPDATE sessions SET summary = $1 WHERE external_id = $2 AND user_id = $3`
	return s.updateOwned(ctx, query, sessionByExternalID, externalID, summary, externalID, userID)
}

// UpdateSessionCustomTitle updates the custom_title field for a session
// identified by UUID and owned by userID. Errors: db.ErrForbidden when another
// user owns it, db.ErrSessionNotFound when it is missing or sessionID is
// malformed.
func (s *Store) UpdateSessionCustomTitle(ctx context.Context, sessionID string, userID int64, customTitle *string) error {
	query := `UPDATE sessions SET custom_title = $1 WHERE id = $2 AND user_id = $3`
	return s.updateOwned(ctx, query, sessionByID, sessionID, customTitle, sessionID, userID)
}

// updateOwned runs an owner-scoped UPDATE and, when it touches no row,
// classifies why via classifyMissingSession (column = key).
func (s *Store) updateOwned(ctx context.Context, query string, column sessionKeyColumn, key string, args ...any) error {
	result, err := s.conn().ExecContext(ctx, query, args...)
	if err != nil {
		if db.IsSessionNotFound(err) {
			return s.classifyMissingSession(ctx, column, key)
		}
		return fmt.Errorf("failed to update session: %w", err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return s.classifyMissingSession(ctx, column, key)
	}
	return nil
}

// GetSessionOwnerExternalIDAndProvider returns the user_id, external_id, and
// canonical provider for a session. Legacy 'Claude Code' rows are normalized
// to models.ProviderClaudeCode via models.NormalizeProvider so callers can
// pass the returned provider straight into the chunk-storage methods without
// further massaging. Used by canonical-access read paths (analytics, sync
// file read, transcript download) that don't go through the owner-only
// VerifySessionOwnership route.
func (s *Store) GetSessionOwnerExternalIDAndProvider(ctx context.Context, sessionID string) (userID int64, externalID string, provider string, err error) {
	query := `SELECT user_id, external_id, session_type FROM sessions WHERE id = $1`
	err = s.conn().QueryRowContext(ctx, query, sessionID).Scan(&userID, &externalID, &provider)
	if err != nil {
		if db.IsSessionNotFound(err) {
			return 0, "", "", db.ErrSessionNotFound
		}
		return 0, "", "", fmt.Errorf("failed to get session: %w", err)
	}
	provider = models.NormalizeProvider(provider)
	return userID, externalID, provider, nil
}

// GetSessionIDByExternalID looks up the internal session ID by external_id for a specific user.
func (s *Store) GetSessionIDByExternalID(ctx context.Context, externalID string, userID int64) (sessionID string, err error) {
	query := `SELECT id FROM sessions WHERE external_id = $1 AND user_id = $2`
	err = s.conn().QueryRowContext(ctx, query, externalID, userID).Scan(&sessionID)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", db.ErrSessionNotFound
		}
		return "", fmt.Errorf("failed to get session: %w", err)
	}
	return sessionID, nil
}

// GetSuggestedTitle returns the session's suggested_session_title (written by
// smart recap generation), or nil when none is stored. Returns
// db.ErrSessionNotFound when the session doesn't exist. No access check: the
// caller must already have authorized the read.
func (s *Store) GetSuggestedTitle(ctx context.Context, sessionID string) (*string, error) {
	var title sql.NullString
	err := s.conn().QueryRowContext(ctx,
		`SELECT suggested_session_title FROM sessions WHERE id = $1`, sessionID,
	).Scan(&title)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, db.ErrSessionNotFound
		}
		return nil, fmt.Errorf("failed to get suggested title: %w", err)
	}
	if !title.Valid {
		return nil, nil
	}
	return &title.String, nil
}
