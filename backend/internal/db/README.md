# db

Core database connection, shared types, sentinel errors, and helper functions for the modular DB layer.

## Files

| File | Role |
|------|------|
| `db.go` | `DB` struct wrapping `*sql.DB`, `Options` (pool tuning resolved by `cmd/server`; the package reads no env), `Connect(dsn, opts)`/`ConnectWithRetry(ctx, dsn, opts)` constructors, connection pool tuning, `Close`, and escape-hatch methods (`Exec`, `QueryRow`, `Conn`) |
| `types.go` | Shared domain types used across sub-packages: `SessionListItem`, `SessionDetail`, `SyncFileDetail`, `SessionListParams`, `SessionListResult`, `SessionFilterOptions`, `OwnedSessionListParams`/`OwnedSessionListItem`/`OwnedSessionListResult` (API-key owned-session listing, e6e0), `SessionShare`, `ShareWithSessionInfo` (a share plus its session's `SessionTitleExpr` title), `DeviceCode`, `SyncFileState`, `SyncSessionParams`, `SessionAccessType`/`SessionAccessInfo`, plus constants (`MaxAPIKeysPerUser`, `DefaultPageSize`, `MaxCustomTitleLength`, `OwnedSessionsDefaultLimit`, `OwnedSessionsMaxLimit`) |
| `user_columns.go` | `UserColumns` + `UserScanTargets(*models.User)` — the shared `u.`-qualified column list and matching Scan-target slice for every query that fills a `models.User` (`db/user`, `db/dbauth`, `testutil`; 6njv). Queries alias the table as `u` (`FROM users u`, or `INSERT INTO users AS u … RETURNING`); callers append extra columns and pointers after the shared list. Order must match |
| `session_detail.go` | `SessionDetailColumns` + `SessionDetailScanTargets(session, &gitInfoBytes)` — the shared column list and matching Scan-target slice used by both `SessionDetail` readers (`db/session.GetSessionDetail`, `db/access.GetSessionDetailWithAccess`). Order must match; callers unmarshal `git_info` and run `models.NormalizeProvider` after Scan |
| `errors.go` | Sentinel errors for type-safe error checking with `errors.Is()`: session (`ErrSessionNotFound`, `ErrForbidden` from the `db/session` ownership checks), share (`ErrShareNotFound` from `db/access` `RevokeShare`, covering both not-found and not-owner), file (`ErrFileNotFound`), user (`ErrUserNotFound`, `ErrOwnerInactive`), API key (`ErrAPIKeyNotFound`, `ErrAPIKeyLimitExceeded`, `ErrAPIKeyNameExists`), device code (`ErrDeviceCodeNotFound`), GitHub link (`ErrGitHubLinkNotFound`), password auth (`ErrInvalidCredentials`, `ErrAccountLocked`), OAuth account linking (`ErrAutoLinkDisabled`) |
| `helpers.go` | Shared helper functions exported for sub-packages: `IsInvalidUUIDError`, `IsSessionNotFound` (the one not-found mapper for sessions-row lookups: no row or invalid UUID), `IsUniqueViolation`, `RepoNameFromURL` (the canonical git-remote → `owner/repo` extractor: HTTPS, `ssh://` and scp-style remotes, trailing slashes and `.git` stripped; byte-identical to the SQL `RepoExtractExpr`; used by the condensed-transcript `metadata.repo`) and its `*string` wrapper `ExtractRepoName` (the session list's `git_repo`), `UnmarshalSessionGitInfo`, `LoadSessionSyncFiles`, `SessionTitleExpr(alias)` (SQL display title: custom → suggested → summary → first user message, empty strings skipped, mirroring the frontend `getSessionTitle`; used by the Trends costliest-sessions card, admin Session Insights, the owned-session list and the all-shares list `ListAllUserShares`) |
| `tokenhash.go` | `HashToken(raw)` -- hex-encoded SHA-256, the single hashing primitive for tokens stored hashed at rest (API keys, web-session IDs, device codes). Lives here (not `auth`) so both `auth` and `db/dbauth` share it without an import cycle. No salt (high-entropy random tokens; preserves single-indexed exact-match lookup) (40hj). |
| `git_info_redact.go` | `SanitizeGitInfoForSharing(raw interface{}) interface{}` -- read-time redaction of the free-form `git_info` JSONB for non-owner access (recipient, system, public alike). Whitelists `branch` + a host/credential-stripped `owner/repo` display name; drops remote URLs, `tracking_remote`, author, and every other key. Fails safe (nil/non-map/unparseable → drop, never the original). Deliberately stricter than `RepoNameFromURL`/`RepoExtractExpr` (which fall back to the slash/`.git`-stripped URL) — see the doc comment before consolidating. Called by `db/access.GetSessionDetailWithAccess` (d29s). |
| `repo_filter.go` | SQL fragment helpers for repo extraction + read-time fork→upstream resolution: `RepoExtractExpr(alias)` (a session's own `owner/repo` from `git_info->>'repo_url'`, the SQL twin of `RepoNameFromURL`; used by the Trends costliest-sessions `git_repo`), `RepoRootExpr(alias)` (SELECT projection) and `RepoMatchExpr(alias, paramPlaceholder)` (WHERE clause). `RepoRootExpr` resolves a session's upstream live from its own `git_info` (`repo_url` + `remotes` + `tracking_remote`) — no stored or shared mapping. Folds CF-509 trailing-slash handling into the extraction regex. One source of truth across the call sites that filter sessions by `owner/repo` (CF-510). Also home to `ListableSessionPredicate(alias)` — the single SQL fragment defining session "listability" (synced lines > 0 AND a summary or first_user_message). The paginated session list **and** the repo/branch/owner/model filter-option queries (session-list `queryFilterOptions`, Trends `aggregateFilterOptions` + `modelFilterOptions`) all apply it, so an offered filter option can never orphan to an empty list (0407). |
| `visibility.go` | CF-495 SQL CTE helper `VisibleSessionsCTE(shareAllSessions, includeInactiveOwners)` returning `visible_sessions(id, user_id, owner_email, access_type, shared_by_email)` for the session-visibility predicate. Single source of truth used by analytics (`trends.go`, `trends_cost_by_model.go`), session-list pagination (`db/session/session.go`), and filter-options paths (`db/session`). UNION ALL — callers wrap with `SELECT DISTINCT` (analytics) or resolve one row per session by access priority owner > private_share > system_share (session list: `DISTINCT ON (id)`, or a per-session `LATERAL` probe under share-all). Every non-owner row requires the owner's `users.status = 'active'`, so a deactivated owner's sessions are invisible to everyone else (wadh); the viewer's own rows are unfiltered, and `includeInactiveOwners = true` (only the admin `scope=all` list) drops the predicate. The four variants are built once from shared branch fragments. The header comment documents the list `access_type` vocabulary against the detail one (`db.SessionAccessType`) and why share-all precedence differs from `db/access`. |
| `invalidation_targets.go` | Admin card-invalidation targets: `AllCardTableNames` (every `session_card_*` table; the per-table DELETE driver) + `IsKnownCardTableName` (the only gate for interpolating a table name into SQL), and `SessionTitleInvalidationTarget` / `AllInvalidationTargets` / `IsKnownInvalidationTarget` (card tables + `session_title`, nbrd; served verbatim by `GET /admin/cards/types`). Moved from analytics (3pfh) so `db/dbadmincardinvalidations` needs no analytics import; `analytics.TestAllCardTableNames_MatchesCardOps` keeps the list equal to the tables the card store writes. |
| `tokens_v2.go` | SQL fragments that extract a session's top-level scalars from the `session_card_tokens_v2.data` JSONB (all via the private `v2DataKeyExpr(alias, key)`): `V2TotalCostExpr` (`total_cost_usd`), plus the four token-**count** accessors `V2TotalInputExpr` / `V2TotalOutputExpr` / `V2TotalCacheCreationExpr` / `V2TotalCacheReadExpr` (pjnz). One source of truth for the per-session cost/token readers that moved off the flat v1 `session_card_tokens` table (dropped by migration 000061, x7tv): cost readers (37cg) — session list (`db/session`), org analytics + Trends costliest-sessions (`analytics`); the four-count daily time-series (pjnz) — Trends `aggregateTokens` (`analytics`). Returns nullable text — presentational LEFT-JOIN callers read it raw, aggregating INNER-JOIN callers wrap `COALESCE(<expr>, '0')::numeric` (cost) or `::bigint` (counts). |

## Sub-Package Index

| Package | Import Alias | Role |
|---------|-------------|------|
| `db/session` | `dbsession` | Session CRUD, list/paginate, sync operations, and the sync sidecar writes (`session_events`, `codex_rollouts`, `cursor_session_meta`) |
| `db/access` | `dbaccess` | Session access checks and sharing (create/list/revoke) |
| `db/dbauth` | (none needed) | OAuth, password auth, web sessions, API keys, device codes |
| `db/user` | `dbuser` | User CRUD, admin operations |
| `db/github` | `dbgithub` | GitHub link CRUD |
| `db/dbadminsettings` | (none needed) | Admin settings key-value store |
| `db/dbadmincardinvalidations` | (none needed) | Admin card-invalidation audit + smart-recap quota-bypass signal |

All sub-packages follow the same `Store` struct pattern:

```go
type Store struct {
    DB *db.DB
}

func (s *Store) conn() *sql.DB { return s.DB.Conn() }
```

Each sub-package depends on the root `db` package for the `DB` handle, shared types, and sentinel errors.

## Key Types

- **`DB`** -- Wraps `*sql.DB` with a `ShareAllSessions` flag for on-prem deployments where all sessions are visible to all authenticated users.
- **`SessionAccessType`/`SessionAccessInfo`** -- Enum + struct describing how a user can access a session (owner, recipient, system, public, admin, none), whether authentication would help, and the session owner's user id (`OwnerUserID`; internal only, never serialized). `SessionDetail.AccessType` carries it on the wire (`access_type`, canonical path only). `SessionListParams.AllSessions` switches the list to the share-all CTE (admin `scope=all`, xtrf).
- **`SessionDetail.RedactForSharing()`** -- Strips PII fields (hostname, username, cwd, transcript path) for non-owner access. Does NOT touch `git_info` (it runs before the git_info unmarshal and only nils `*string` fields) — that JSONB blob is sanitized separately via `SanitizeGitInfoForSharing`.
- **`SanitizeGitInfoForSharing(raw)`** -- Redacts the unmarshaled `git_info` for non-owner access: keeps `branch` + a host/credential-free `owner/repo` display name, drops everything else (d29s).

## How to Extend

1. **Adding a new sub-package**: Create `db/newpkg/`, define `Store` with `DB *db.DB`, add a `conn()` helper. Add shared types/errors to this root package.
2. **Adding a new sentinel error**: Add to `errors.go` and use `errors.Is()` for checking.
3. **Adding shared helpers**: Put in `helpers.go` with an exported name. Sub-packages import and call them.
4. **New shared types**: Add a type that more than one sub-package uses to `types.go`. A method's own params struct lives with the method in its sub-package (for example `dbsession.SessionEventParams`, `dbsession.CodexRolloutParams`).

## Invariants

- The `DB.conn` field is private; sub-packages access it via `DB.Conn()`.
- `ShareAllSessions` bypasses share-row checks -- every authenticated user gets system-level access.
- `SessionDetail.RedactForSharing()` must be called for all non-owner session access to strip PII. The free-form `git_info` JSONB is NOT covered by it — non-owner access must additionally run `SanitizeGitInfoForSharing`, since a raw remote URL can embed credentials. Any new `interface{}`/JSONB field on `SessionDetail` is guarded by `TestSessionDetail_InterfaceFieldsAreClassified`.
- Sentinel errors are the contract between DB layer and HTTP handlers; never return raw SQL errors to callers.

## Design Decisions

- **Modular sub-packages over monolith**: The DB layer was split from a single large package into domain-focused sub-packages to improve code organization and reduce coupling.
- **`*sql.DB` exposed via `Conn()`**: Sub-packages need the raw connection for `QueryContext`/`ExecContext`. The `DB` wrapper adds pool config and the `ShareAllSessions` flag but otherwise stays thin.
- **Connection pool tuning**: 500 max open / 100 max idle / 20-minute max lifetime. Tuned for a multi-tenant web backend with bursty sync traffic. Idle-time closing is opt-in via `Options.ConnMaxIdleTime`, which `cmd/server` fills from `DB_CONN_MAX_IDLE_TIME` for both the server and the worker (unset by default — connections never close for being idle, matching Go's zero-value behavior). Setting it lets managed Postgres providers with autosuspend (e.g. Neon) actually suspend compute between bursts; self-hosted plain Postgres has no reason to set it (8e09).
- **`ConnectWithRetry` with exponential backoff**: Allows the server to start before the database is fully ready (useful in container orchestration).
- **pgx stdlib driver**: Uses `pgx/v5/stdlib` for compatibility with `database/sql` while getting pgx performance.

## Testing

- Unit tests: `helpers_test.go` (`RepoNameFromURL` + `ExtractRepoName` over the shared `RepoNameCases` table in `repo_name_cases_test.go`, `IsInvalidUUIDError`, `IsSessionNotFound`, `IsUniqueViolation`, `UnmarshalSessionGitInfo`), `redaction_test.go` (`SessionDetail.RedactForSharing` field completeness + the `interface{}`/JSONB classification guard, via reflection), `git_info_redact_test.go` (`SanitizeGitInfoForSharing` whitelist + credential/host stripping across URL forms), `db_test.go` (`Options.connMaxIdleTime` zero/negative/positive, and no env read), `tokenhash_test.go` (`HashToken`), `session_detail_test.go` (`SessionDetailScanTargets` pointer order matches `SessionDetailColumns`), `user_columns_test.go` (`UserScanTargets` pointer order matches `UserColumns` and covers every `models.User` field), `connect_test.go` (`ConnectWithRetry` gives up on context cancellation against an unreachable DSN; no container), `session_list_golden_test.go` (the `GET /api/v1/sessions` wire bytes of a fully populated and a minimal `SessionListResult`, pinned in `testdata/sessions_list_response/*.json`. Regenerate with `go test ./internal/db -run TestSessionListResult_Golden -update`. A reflection walk (`zeroFieldPaths`) fails if any field of the full fixture is zero, so a new `SessionListItem`/`SessionListResult` field must be added to it. `frontend/src/schemas/api.test.ts` parses these files with the real Zod `SessionListResponseSchema`).
- Integration tests: `helpers_integration_test.go` (`LoadSessionSyncFiles` happy path + todo exclusion + empty result, plus a `Connect`/`Exec`/`QueryRow`/`Conn` lifecycle check), `visibility_test.go` (`VisibleSessionsCTE` owned/private/system/share-all/revoked, plus inactive owner hidden from others / keeps own rows / admin opt-out), `repo_filter_integration_test.go` (`RepoRootExpr` fork→upstream resolution table, plus `RepoExtractExpr` ↔ `RepoNameFromURL` parity over `RepoNameCases`), and `sql_fragments_integration_test.go` (`SessionTitleExpr` precedence, the `V2Total*Expr` JSONB keys, `RepoMatchExpr`, `ListableSessionPredicate`). All integration tests use `testutil.SetupTestEnvironment(t)`, which spins up containerized Postgres and MinIO via Docker/Orbstack.

## Dependencies

- `database/sql`, `github.com/jackc/pgx/v5/stdlib` -- PostgreSQL driver
- `github.com/ConfabulousDev/confab-web/internal/logger` -- Structured logging for retry warnings
- `encoding/json` -- Git info unmarshalling
