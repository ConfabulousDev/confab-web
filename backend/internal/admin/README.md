# admin

Admin API handlers, middleware, and audit logging for super-admin user management.

## Files

| File | Role |
|------|------|
| `admin.go` | Super-admin handling: `ParseSuperAdminEmails` (validate + normalize + dedup, returning warnings), `SetSuperAdmins` (install the startup-validated cached set), `SuperAdminEmails` (sorted list), `SetSuperAdminsForTest` (test seam: install a set from a raw list, returning a restore func), unexported `isSuperAdmin` (reads the cached set; an uninitialized set has no members), `IsEffectiveAdmin` (the admin union, see below), and `wouldOrphanLastAdmin` (the pure last-effective-admin guard decision). The set is validated + logged once at startup in `cmd/server/main.go` (g0bq). |
| `admin_test.go` / `admin_internal_test.go` | Unit tests for `isSuperAdmin`, `IsEffectiveAdmin`, the env parser, and the last-admin guard decision |
| `export_test.go` | `IsSuperAdminForTest` and `AdminUserFromContextForTest` shims exposing `isSuperAdmin` and `adminUserFrom` to the external `admin_test` package |
| `audit_internal_test.go` | Unit tests for `auditLog` (admin email from the context user, `"unknown"` + WARN fallback, no-user WARN) and the `withAdminUser` / `adminUserFrom` round trip |
| `api_handlers.go` | JSON API handlers for user CRUD, activate/deactivate, grant/revoke-admin (5k4v), delete, system shares, and smart recap prompt settings. Every `/users/{id}` mutation starts with `loadUserTarget(w, r, timeout)`, which bounds the request, parses `{id}` and loads the target (400 "Invalid user ID", 404 "User not found" for an unknown id, 500 "Failed to load user" for any other DB error) before the guard or confirmation runs; delete passes `userDeleteTimeout` after extending the write deadline. Activate/deactivate take a typed `models.UserStatus`. Revoke/deactivate/delete run `guardLastAdmin` — 409 Conflict if the action would orphan the last effective admin (g0bq); for delete the guard runs before the S3 wipe. Deactivate (body `confirm`) and delete (`?confirm=` query param) additionally require a typed-confirmation echo of the target email, checked after the guard via `verifyConfirmation` (kyrr). |
| `api_handlers_test.go` | Full HTTP stack integration tests for admin API endpoints |
| `audit.go` | `AdminAction` constants and `auditLog` — structured audit logging for all admin actions. The admin's email comes from the user `Middleware` stored in the request context (no DB read). |
| `confirmation.go` | `verifyConfirmation` (trim + case-insensitive compare; empty expected never matches) and `respondConfirmationMismatch` (shared 400) — the typed-confirmation echo gate for destructive actions (kyrr / g0bq item #1). Reused by deactivate, delete, and card-invalidate execute. No token store, no migration. |
| `confirmation_internal_test.go` | Unit tests for `verifyConfirmation` (trim, case-fold, empty-expected guard) |
| `card_invalidations.go` | JSON API handlers for date-range card invalidation (`/admin/cards/invalidate`, `/admin/cards/invalidations`, `/admin/cards/types`). `card_types` is validated against `db.AllInvalidationTargets` (card tables + `session_title`, nbrd); the optional `providers` must be canonical (`models.CanonicalProviders`) and is alias-expanded before reaching the store. `/admin/cards/types` serves `AllInvalidationTargets`. Execute (`dry_run: false`) requires a `confirm` echo of the affected-session count; the handler re-counts and rejects on mismatch before deleting (kyrr). The audit log details include `providers`. |
| `card_invalidations_test.go` | Integration tests for the card invalidation handlers (incl. `session_title` + provider filter, unknown/legacy provider → 400) |
| `card_invalidations_internal_test.go` | Unit tests for `parseInvalidateCardsRequest` (dry-run default, reason trim/limit, end_date parsing, provider alias expansion) |
| `unpriced_models.go` | `HandleUnpricedModels` (`GET /admin/unpriced-models`) — thin read-only handler over `analytics.Store.UnpricedModels`. Lists model families seen in stored session data but absent from the active pricing table (provider, family, distinct-session count, last-seen proxy), so a newly-released unpriced model is visible without grepping the `unknown model for pricing` WARN logs (axk2). |
| `unpriced_models_test.go` | Integration tests for the unpriced-models handler (auth 401/403, gap content, empty-when-all-priced) |
| `precompute_failures.go` | Worker quarantine surface (6kbe): `HandleListPrecomputeFailures` (`GET /admin/precompute-failures`), `HandleReleasePrecomputeFailure` (`POST /admin/precompute-failures/release`, body `{session_id, bucket}`; `session_id` must be a UUID and `bucket` an `analytics.IsPrecomputeBucket` value, else 400), `HandleReleaseAllPrecomputeFailures` (`POST /admin/precompute-failures/release-all`). Thin handlers over `analytics.Store` `ListQuarantined` / `ReleaseQuarantined` / `ReleaseAllQuarantined`; both releases are audited. |
| `precompute_failures_test.go` | Integration tests for the precompute-failures handlers (auth 401/403, list wire shape, empty array, release scope + audit, input validation, release-all + audit) |
| `session_insights.go` | Session Insights tab (c3ts): `HandleSessionInsightsProviderShare` (`GET /admin/session-insights/provider-share`) and `HandleSessionInsightsPoints` (`GET /admin/session-insights/points`). Thin read-only handlers over `analytics.Store` `AdminProviderShare` / `AdminSessionPoints`, sharing `parseSessionInsightsFilter` (`from`/`to` as RFC3339 or `YYYY-MM-DD`, `all=true`, repeatable/comma `provider` validated via `validation.ValidateProvider`, positive `user_id`; 400 otherwise). Points are capped at `analytics.SessionInsightsPointLimit`. |
| `session_insights_test.go` | Integration tests for the Session Insights handlers (auth 401/403, 400 cases, wire shape incl. legacy fold, filters, `all=true`, nulls, sanitized repo, empty arrays) |
| `session_insights_internal_test.go` | Unit tests for `parseSessionInsightsFilter` (defaults, RFC3339 → UTC, inclusive date `to`, `all=true`, provider parsing, `user_id`) |
| `handlers.go` | `Handlers` struct (unexported dependency fields), `NewHandlers` constructor, and `databaseTimeout` |
| `middleware.go` | Chi middleware that gates routes to admins — the union of `SUPER_ADMIN_EMAILS` (env) OR the `users.is_admin` column (5k4v). Logs every access decision: `log.Warn("Admin access denied", reason=not_admin, …)` on the 403 and `log.Info("Admin access granted", …)` on the pass, each with `user_id`, `email`, `client_ip`, `method`, `path` (xr71). On the pass it stores the loaded admin user in the request context (`withAdminUser` / `adminUserFrom`) for `auditLog`. |
| `middleware_logging_test.go` | Integration tests for the middleware's granted/denied access log lines and the admin user it hands the next handler |

## Key Types

- **`Handlers`** -- Dependency holder (DB, storage, config flags, stores; all fields unexported, built only by `NewHandlers`) for all admin HTTP handlers.
- **`AdminAction`** -- String enum (`user.create`, `user.deactivate`, `user.activate`, `user.delete`, `user.grant_admin`, `user.revoke_admin`, `system_share.create`, `setting.update`, `setting.reset`, `smart_recap.regenerate_all`, `cards.invalidate`, `precompute.release`, `precompute.release_all`) used as audit log keys.
- **`AdminUserListResponse`**, **`AdminUserJSON`**, **`AdminTotals`** -- JSON response types for the user list endpoint.
- **`CreateUserRequest`** / **`CreateUserResponse`**, **`StatusChangeResponse`** (activate/deactivate), **`AdminChangeResponse`** (grant/revoke-admin) -- JSON types for the user mutation endpoints.
- **`SystemSharesResponse`**, **`SystemShareJSON`**, **`CreateSystemShareRequest`**, **`CreateSystemShareResponse`** -- JSON types for system shares. `SystemShareJSON.Provider` is the canonical session provider (`"claude-code"` / `"codex"`), normalized at the DB boundary so the admin UI can render a brand chip without re-normalizing (CF-370).
- **`SmartRecapPromptResponse`**, **`SetSmartRecapPromptRequest`**, **`SetSmartRecapPromptResponse`**, **`DeleteSmartRecapPromptResponse`** -- JSON request/response types for smart recap prompt settings.
- **`InvalidateCardsRequest`**, **`InvalidateCardsResponse`**, **`CardInvalidationRow`**, **`CardInvalidationsListResponse`**, **`CardTypesResponse`** -- JSON request/response types for card invalidations (CF-343).
- **`PrecomputeFailuresResponse`**, **`PrecomputeFailureJSON`**, **`ReleasePrecomputeFailureRequest`**, **`ReleasePrecomputeFailuresResponse`** -- JSON types for the precompute-failures surface (6kbe). `PrecomputeFailureJSON.Provider` is canonical; `QuarantinedAt` is RFC3339 UTC.
- **`ProviderShareResponse`**, **`ProviderShareBucketJSON`**, **`SessionPointsResponse`**, **`SessionPointJSON`** -- JSON response types for Session Insights (c3ts). Timestamps are RFC3339 UTC; card-derived point metrics are `null` until the card exists.
- **`UnpricedModelsResponse`**, **`UnpricedModelJSON`** -- JSON response types for the unpriced-models surface (axk2). `LastSeen` is RFC3339; it is the most recent analytics recompute time, a proxy for "last seen" rather than a true ingestion time.

## Key API

- **`ParseSuperAdminEmails(raw string) (map[string]struct{}, []string)`** / **`SetSuperAdmins(set)`** / **`SuperAdminEmails() []string`** -- Startup validation and caching of `SUPER_ADMIN_EMAILS` (called from `cmd/server`); `SuperAdminEmails` also feeds the last-admin guard. Tests install super-admins with **`SetSuperAdminsForTest(raw string) (restore func())`** -- `t.Cleanup(admin.SetSuperAdminsForTest("a@x.com"))`; the set is process-global, so not for `t.Parallel` tests. Membership is checked by the unexported `isSuperAdmin` (normalized: case-insensitive, trimmed); code outside this package uses `IsEffectiveAdmin`.
- **`IsEffectiveAdmin(user *models.User) bool`** -- The single definition of "admin": `isSuperAdmin(user.Email) || user.IsAdmin`; nil is never an admin. Used by `Middleware`, `/me` (`is_admin`), and canonical session access (admins can read any session, xtrf).
- **`Middleware(database *db.DB)`** -- Returns a `func(http.Handler) http.Handler` that rejects users who are not effective admins (`IsEffectiveAdmin`) with 403 (401 when no user is in context). On success it passes the loaded admin user down in the request context.
- **`auditLog(r, action, details)`** (unexported) -- Logs admin actions with admin identity (`admin_user_id` from the session, `admin_email` from the context user `Middleware` stored), action type, and arbitrary detail key-value pairs. All log lines include `"audit", true` for filtering. Without a context user (a handler mounted outside `Middleware`) `admin_email` is `"unknown"` and a WARN is logged.
- **`NewHandlers(database, store, frontendURL, allowedDomains, sharesEnabled)`** -- Constructor that wires up dependencies. Internally creates `settingsStore` (`dbadminsettings.Store`), `analyticsStore` (`analytics.Store`), and `cardInvalidationsStore` (`dbadmincardinvalidations.Store`).

### Handler methods on `Handlers`

| Method | Route pattern | Description |
|--------|--------------|-------------|
| `HandleListUsersAPI` | `GET /api/v1/admin/users` | Returns JSON user list with recap stats and totals |
| `HandleCreateUserAPI` | `POST /api/v1/admin/users` | Creates a password-authenticated user (when password auth enabled). Password length is checked with `auth.ValidatePasswordLength` (8–72 bytes) before hashing; violations are a 400. |
| `HandleDeactivateUserAPI` | `POST /api/v1/admin/users/{id}/deactivate` | Sets user status to inactive. Body `confirm` must echo the target email (kyrr). Unknown user is 404. |
| `HandleActivateUserAPI` | `POST /api/v1/admin/users/{id}/activate` | Sets user status to active. Unknown user is 404. |
| `HandleGrantAdminAPI` / `HandleRevokeAdminAPI` | `POST /api/v1/admin/users/{id}/grant-admin` \| `/revoke-admin` | Toggles the `users.is_admin` column (5k4v). Grant on a `read_only` user is rejected (D-S2); unknown user is 404. Revoke runs the last-admin guard (409 if it would orphan the last effective admin; a target who is also an env super-admin stays effective, so it is allowed) (g0bq). |
| `HandleDeleteUserAPI` | `DELETE /api/v1/admin/users/{id}?confirm=<email>` | Deletes user, their S3 objects, then DB record. `?confirm=` must echo the target email (kyrr). Unknown user is 404. |
| `HandleListSystemSharesAPI` | `GET /api/v1/admin/system-shares` | Returns all system-wide shares |
| `HandleCreateSystemShareAPI` | `POST /api/v1/admin/system-shares` | Creates a system-wide share |
| `HandleGetSmartRecapPrompt` | `GET /api/v1/admin/settings/smart-recap-prompt` | Returns current prompt (custom or default) plus fixed sections |
| `HandleGetSmartRecapPromptDefault` | `GET /api/v1/admin/settings/smart-recap-prompt/default` | Returns the hardcoded default instructions |
| `HandleSetSmartRecapPrompt` | `PUT /api/v1/admin/settings/smart-recap-prompt` | Saves custom instructions (validates UTF-8, max 50,000 bytes) |
| `HandleDeleteSmartRecapPrompt` | `DELETE /api/v1/admin/settings/smart-recap-prompt` | Resets to default by deleting the custom setting |
| `HandleGetSmartRecapRegenerateCount` | `GET /api/v1/admin/settings/smart-recap-prompt/regenerate-count` | Returns count of sessions with smart recap cards |
| `HandleRegenerateAllSmartRecaps` | `POST /api/v1/admin/settings/smart-recap-prompt/regenerate-all` | Triggers bulk regeneration via a timestamp in `admin_settings` (key `analytics.SmartRecapRegenRequestedAtSettingKey`; the prompt itself is `analytics.SmartRecapPromptSettingKey`) |
| `HandleInvalidateCards` | `POST /api/v1/admin/cards/invalidate` | Dry-run or execute DELETE of `session_card_*` rows for sessions in a date window. Writes audit rows so the smart-recap quota is bypassed on recompute. Defaults to `dry_run: true`. On execute, `confirm` must echo the affected-session count; the handler re-counts and rejects on mismatch before deleting (kyrr). |
| `HandleListCardInvalidations` | `GET /api/v1/admin/cards/invalidations` | Returns up to 500 recent audit rows; `?correlation_id=` filters to one run |
| `HandleGetCardTypes` | `GET /api/v1/admin/cards/types` | Serves `db.AllInvalidationTargets` (every card table plus `session_title`) — the source of truth for the invalidation UI's card-type checkboxes, so the frontend list can't drift (vd31). The same list backs the inbound `card_types` validation |
| `HandleUnpricedModels` | `GET /api/v1/admin/unpriced-models` | Lists model families seen in stored session data but missing from the active pricing table (provider, family, distinct-session count, last-seen recompute-time proxy), via `analytics.Store.UnpricedModels`. Read-only; surfaces a newly-released unpriced model without grepping the `unknown model for pricing` WARN logs (axk2) |
| `HandleListPrecomputeFailures` | `GET /api/v1/admin/precompute-failures` | Lists sessions the worker quarantined from a precompute bucket (6kbe), newest first |
| `HandleReleasePrecomputeFailure` | `POST /api/v1/admin/precompute-failures/release` | Deletes one quarantined (session, bucket) row so the worker retries it; audited as `precompute.release` |
| `HandleReleaseAllPrecomputeFailures` | `POST /api/v1/admin/precompute-failures/release-all` | Deletes every quarantined row (outage recovery); audited as `precompute.release_all` |
| `HandleSessionInsightsProviderShare` | `GET /api/v1/admin/session-insights/provider-share` | Instance-wide session counts per UTC time bucket (day/week/month by range span) and provider, plus uncapped totals, over every listable session. Read-only (c3ts) |
| `HandleSessionInsightsPoints` | `GET /api/v1/admin/session-insights/points` | One point per listable session (lines, tokens, cost, user turns, duration, sanitized repo, owner email, title), capped at 5,000 by a stable `md5(id)` sample with `total`/`returned`. Read-only (c3ts) |

## How to Extend

### Adding a new admin action

1. Add a new `AdminAction` constant in `audit.go`.
2. Write the handler method on `Handlers` in `api_handlers.go`.
3. Call `auditLog` with the new action and relevant details.
4. Register the route in `backend/internal/api/server.go` under the admin group.

## Invariants

- **Middleware ordering.** `Middleware` must run after `auth.RequireSession`; it reads the user ID from context via `auth.GetUserID`. Admin handlers must be mounted behind it (only `api/server.go` mounts them), or audit lines carry `admin_email: "unknown"`.
- **S3 before DB on delete.** `HandleDeleteUserAPI` deletes S3 objects first, then the database row. If S3 fails, the DB row is preserved so the operation can be retried.
- **Audit logging on every mutating action.** Every state-changing handler calls `auditLog` before responding. Payloads include enough context that the entry stays interpretable after the underlying row is deleted -- e.g. `system_share.create` records `provider` alongside `session_id` and `external_id` so the action can be attributed to Claude vs Codex even if the session row is later gone.
- **Database timeout.** All DB operations use a 5-second context timeout (`databaseTimeout`), except user deletion (`userDeleteTimeout`, 60 seconds, to allow for S3 cleanup; the handler also extends its response write deadline to 60 seconds so `HTTP_WRITE_TIMEOUT` doesn't cut the budget short, k98m) and card invalidation (`invalidateTimeout`, 5 minutes across all chunked batches).

## Design Decisions

**JSON API instead of inline HTML.** Admin UI is a React SPA (CF-322). All handlers return JSON; the old server-rendered HTML handlers have been removed.

**Env-var-based super admin list.** `SUPER_ADMIN_EMAILS` is parsed, validated, and cached once at startup (`SetSuperAdmins`, g0bq), so changing it requires a restart; runtime admin changes go through the `users.is_admin` column instead (5k4v). This package never reads the environment: an uninitialized set means no super-admins (fail closed), and tests install them with `SetSuperAdminsForTest`. The worker process never calls `SetSuperAdmins` because it never reaches admin code. The list is expected to be small (a few emails).

**Shared httputil package.** JSON response helpers (`RespondJSON`, `RespondError`) live in `internal/httputil` to avoid circular imports between `api` and `admin`.

## Testing

```bash
go test ./internal/admin/...
```

Unit tests cover `isSuperAdmin` with various env var configurations, the cached set, the last-admin decision, and the request parsers. Integration tests (`api_handlers_test.go`) exercise the full HTTP handler flow with real database, CSRF, and auth middleware.

## Dependencies

**Uses:** `internal/analytics`, `internal/auth`, `internal/clientip`, `internal/db`, `internal/db/access`, `internal/db/dbadmincardinvalidations`, `internal/db/dbadminsettings`, `internal/db/dbauth`, `internal/db/user`, `internal/httputil`, `internal/logger`, `internal/models`, `internal/recapquota`, `internal/storage`, `internal/validation`, `github.com/go-chi/chi/v5`, `github.com/google/uuid`

**Used by:** `internal/api` (server setup, routing, `IsEffectiveAdmin` for `/me` and session access), `cmd/server` (startup `SUPER_ADMIN_EMAILS` validation)
