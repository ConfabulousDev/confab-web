# session

Session CRUD, paginated listing with filtering, and incremental sync state management.

## Files

| File | Role |
|------|------|
| `store.go` | `Store` struct definition |
| `session.go` | Session listing (`ListUserSessionsPaginated`), detail retrieval, delete, ownership verification, title/summary updates, suggested-title read, ID lookups. Cursor-based pagination, search (FTS via the unexported `buildPrefixTsquery`, which strips tsquery operators and joins prefix terms with `&`; commit-SHA prefix, plus session-ID prefix matching — confab UUID `s.id` and `external_id`, gated to queries ≥ `idSearchMinLen` chars; CF-573), and filter option materialization. Visibility routes through `db.VisibleSessionsCTE` so the predicate is shared with analytics (CF-495), resolved to one row per session at priority owner > private_share > system_share: `dedupedVisibleCTE` (a `DISTINCT ON (id)` pass) by default, and `visibleSessionsLateral` (a per-session probe from `sessions`) for the paginated list under `ShareAllSessions`, where deduplicating every session before `LIMIT` does not scale. Per-session file stats and GitHub refs are `LATERAL` joins (`sessionStatsJoins`), never whole-table aggregates. `VerifySessionOwnership` and `GetSessionOwnerExternalIDAndProvider` both return the canonical provider value alongside the external_id so callers can pass it straight into chunk-storage methods. The owner-only methods (`VerifySessionOwnership`, `UpdateSessionSummary`, `UpdateSessionCustomTitle`) share one not-found vs forbidden probe, the unexported `classifyMissingSession` (keyed by the closed `sessionKeyColumn` set `id` / `external_id`, so no caller input reaches the SQL); the two UPDATEs go through `updateOwned`. |
| `owned.go` | `ListOwnedSessions` (e6e0): the lean owner-only listing behind `GET /api/v1/sessions/owned`. Plain `sessions WHERE user_id = $1` scan (uses `idx_sessions_user`), no visibility CTE, no listability gate, no filter options. Reuses `encodeCursor`, `parseCursor` and `paramBuilder`; returns `ErrInvalidCursor` for a cursor it did not issue. |
| `sync.go` | Incremental sync operations: `FindOrCreateSyncSession`, `UpdateSyncFileState`, `GetSyncFileState`, `UpdateSyncFileChunkCount`, `buildSessionLookupQuery`. Manages the `sync_files` table and session metadata updates during sync. The provider-aware lookup matches both canonical and legacy `session_type` values for `claude-code`. |

Provider value constants and the `Claude Code` → `claude-code` legacy mapping live in the `models` package (`models.ProviderClaudeCode`, `models.NormalizeProvider`) so every Scan site — including the canonical-access reader in `db/access` — can call the same helper.

## Key API

- **`ListUserSessionsPaginated(ctx, userID, params)`** -- Returns filtered, cursor-paginated sessions with pre-materialized filter dropdown values (repos, branches, owners, providers). Uses the share-all visibility path when `ShareAllSessions` is on or `params.AllSessions` is set (an admin's `scope=all`). A cursor it did not issue (undecodable, bad time, non-UUID id) returns `ErrInvalidCursor` before any query runs — the handler maps it to 400. Both listings decode through the shared `parseCursor` (decode + `uuid.Parse` + UTC).
- **`ListOwnedSessions(ctx, userID, params)`** -- The caller's own sessions only (never shared), ordered `COALESCE(last_message_at, first_seen) DESC, id DESC` with a keyset cursor on that pair. Filters: providers (alias-expanded), `Since` (inclusive). `Limit` <= 0 means `db.OwnedSessionsDefaultLimit`; the handler bounds it to `db.OwnedSessionsMaxLimit`. Title is `db.SessionTitleExpr("s")`: `custom_title` > `suggested_session_title` > `summary` > `first_user_message`, skipping empty strings (the web list's precedence).
- **`GetSessionDetail(ctx, sessionID, userID)`** -- Returns full session detail for an owner. Returns `ErrSessionNotFound` for non-owners.
- **`FindOrCreateSyncSession(ctx, userID, params)`** -- Idempotent session creation for the sync API, keyed by `(user_id, provider, external_id)`. Returns existing sync file state so the client can resume from the last checkpoint. Handles unique-violation races. The lookup uses `session_type = ANY($3)` with `models.ExpandWithAliases` so a `claude-code` request also matches pre-CF-347 rows still holding the legacy `'Claude Code'` display form (the permanent aliasing layer — see `internal/models/provider.go`).
- **`VerifySessionOwnership(ctx, sessionID, userID)`** -- Returns `(externalID, provider string, err)`. `provider` is normalized via `models.NormalizeProvider`; callers can compare against `models.ProviderCodex` / `models.ProviderClaudeCode` without worrying about legacy values.
- **Owner-only sentinel contract** (`VerifySessionOwnership`, `UpdateSessionSummary`, `UpdateSessionCustomTitle`): owned → nil; exists under another user → `db.ErrForbidden`; missing or malformed UUID → `db.ErrSessionNotFound`. `UpdateSessionSummary` is keyed by `external_id`, and its existence probe is cross-user on purpose (two users can share an external_id; the API's 403 there is the CLI re-auth signal).
- **`GetSessionOwnerExternalIDAndProvider(ctx, sessionID)`** -- Returns `(userID, externalID, provider string, err)`. Used by canonical-access read paths (analytics, sync file read, transcript download) that don't go through the owner-only `VerifySessionOwnership` route. Provider is normalized via `models.NormalizeProvider`. A missing session or malformed UUID → `db.ErrSessionNotFound`.
- **`GetSuggestedTitle(ctx, sessionID)`** -- Returns the stored `suggested_session_title` (`*string`, nil when unset) or `db.ErrSessionNotFound`. No access check; the analytics handler calls it after canonical access has passed, to fill `suggested_session_title` when no fresh recap produced one.
- **`UpdateSyncFileState(ctx, sessionID, fileName, fileType, lastSyncedLine, lastMessageAt, createdAt, summary, firstUserMessage, gitInfo)`** -- Updates the high-water mark for a file's sync state in a transaction. Also updates session-level fields (summary, first user message, git info, last message timestamp). `createdAt` (Cursor start anchor) **lowers** `first_seen` when earlier — never raised; nil for non-Cursor providers.

## How to Extend

1. **New list filter**: Add a field to `db.SessionListParams`, then add the corresponding SQL clause in `buildPushdownFilters()`. Since CF-495 the pagination query is a single SQL shape (one `buildFilteredSessionsQuery` that wraps `db.VisibleSessionsCTE`), so there's only one query path to update.
2. **New session field**: Add to `db.SessionListItem` or `db.SessionDetail` in the root `db/types.go`, then update the shared column list and Scan helper together — `sessionSelectCols` + `scanSessionListItems` for the list, `db.SessionDetailColumns` + `db.SessionDetailScanTargets` for detail (see `backend/CLAUDE.md`).
3. **New filter option dimension**: Add to `db.SessionFilterOptions`, then update `queryFilterOptions()` (a single live path over `db.VisibleSessionsCTE(showAllSessions, params.AllSessions)`).

## Invariants

- `ListOwnedSessions` deliberately skips the listability gate: the CLI joins its rows against local sessions, so a synced session with no lines or title must still appear.
- `sessions.first_seen` / `last_message_at` are `TIMESTAMP` (no zone) holding UTC. Convert bound `time.Time` params to UTC before passing them, since Postgres drops the offset when coercing a zoned literal to `TIMESTAMP`.
- Sessions are only visible ("listable") if `total_lines > 0` AND (`summary IS NOT NULL` OR `first_user_message IS NOT NULL`). This gate is the shared `db.ListableSessionPredicate` fragment (0407), applied by both the paginated list query (`buildPushdownFilters`) and the filter-option queries (`queryFilterOptions`) so the list and its dropdowns can never drift.
- Cursor pagination uses `(COALESCE(last_message_at, first_seen), id)` as the keyset. Cursors are base64-encoded `RFC3339Nano|UUID` strings.
- Access type priority during deduplication: `owner` (1) > `private_share` (2) > `system_share` (3).
- `FindOrCreateSyncSession` uses an optimistic insert with unique-violation fallback to handle concurrent syncs for the same external ID.
- On re-init, an empty `cwd`, `transcript_path`, `hostname` or `username` (or a nil `git_info`) never overwrites the stored value: each column is `COALESCE(NULLIF($n, ''), col)`. The CLI re-inits with no metadata after an upload failure, so a plain assignment would blank `cwd`. On insert, an empty `cwd`, `hostname` or `username` is stored as NULL.
- Session uniqueness is `(user_id, session_type, external_id)`. New code writes the canonical `session_type` values `'claude-code'` and `'codex'`; legacy `'Claude Code'` rows persist **permanently** in OSS self-hosted installs (no one-time backfill is run). Read paths apply `models.NormalizeProvider` so the application layer always sees canonical values; see `internal/models/provider.go`.
- `UpdateSyncFileState` increments `chunk_count` on each upsert; this is an estimate that may drift. The read path self-heals via `UpdateSyncFileChunkCount`.
- Filter option dropdowns (repos, branches, owners) derive live from the viewer's visible sessions' `git_info` via `queryFilterOptions` — there are no precomputed lookup tables. Each dimension applies `db.ListableSessionPredicate` (0407), so a shown option always maps to ≥1 listable session and never orphans to an empty list (the owners sub-select gained a `sessions` join for this).
- **CF-510 fork→upstream collapsing**: a fork session surfaces under its upstream chip because `db.RepoRootExpr`/`db.RepoMatchExpr` resolve the upstream live from that session's own `git_info` (`tracking_remote` → matching `remotes` entry's URL). Used by both the filter list (`queryFilterOptions`) and the filter match (`buildPushdownFilters`). Per-session, never shared across sessions; sessions without CLI-shipped remotes stay under their own repo. Replaced the global `session_repos.root_name` dictionary (dropped in migration 049).

## Design Decisions

- **Shared visibility CTE**: Owned, private-share, and system-share rows come from `db.VisibleSessionsCTE` (a UNION ALL, not deduplicated), then are resolved to one row per session by access-type priority — `dedupedVisibleCTE` (`DISTINCT ON (id)`) by default, `visibleSessionsLateral` in share-all mode.
- **Deactivated owners are hidden** (wadh): the list and `queryFilterOptions` pass `includeInactiveOwners = params.AllSessions` to `db.VisibleSessionsCTE`, so a non-admin (and an admin without `scope=all`) never sees another user's session whose owner is inactive, nor that owner's email, repos or branches in the dropdowns. The list never offers a session whose detail page would 403 with `ErrOwnerInactive`. The viewer's own sessions are always listed.
- **Filters**: `buildPushdownFilters` returns the filter clauses (listability, repo, branch, provider, PR, search) plus a separate owner clause on `d.owner_email`; all are applied in the outer query's `WHERE`, after visibility is resolved. Search ORs together FTS, commit-SHA prefix, and (for queries ≥ `idSearchMinLen` chars) confab-UUID/`external_id` prefix matching (CF-573); the ID branches cast the column (`s.id::text`) so a non-UUID query can't error. The provider clause uses `models.ExpandWithAliases` so a `claude-code` request also matches the legacy `'Claude Code'` display form in `session_type` (permanent aliasing — see `internal/models/provider.go`).
- **Share-all path**: With `ShareAllSessions` (or `AllSessions`), the paginated query starts from `sessions` and resolves each row's access with a per-session `LATERAL` probe of the share-all `visible_sessions` (which still includes a private-share branch, so a private share outranks `system_share`). `LIMIT` then applies before per-row work instead of after deduplicating every session.
- **`paramBuilder`**: Internal helper that tracks `$N` placeholder indices for dynamic SQL construction. Avoids off-by-one errors when building queries with variable filter clauses.

## Testing

- Unit tests: `build_prefix_tsquery_test.go` (tsquery construction)
- Integration tests: `session_test.go` (CRUD, pagination, filters, share visibility, GitHub PR columns, external-ID lookup), `sync_test.go` (sync operations, chunk count), `ownership_test.go` (the owner-only sentinel contract: owned / another user / missing / malformed id), `repo_roots_integration_test.go` (CF-510 fork→upstream repo filter and options). `ListOwnedSessions` is covered over HTTP by `api/sessions/owned_sessions_http_integration_test.go`.
- Use `testutil.CreateTestSessionFull()` for sessions visible in paginated list queries (sets `total_lines > 0` and a non-null summary/first user message).

## Dependencies

- `github.com/ConfabulousDev/confab-web/internal/db` -- Root DB package for types, errors, helpers
- `github.com/ConfabulousDev/confab-web/internal/models` -- Provider normalization and alias expansion (`NormalizeProvider`, `ExpandWithAliases`, `CanonicalProviders`)
- `github.com/lib/pq` -- `pq.Array` and `pq.StringArray` for PostgreSQL array operations
- `github.com/google/uuid` -- UUID generation for new sessions
