# access

Session access control and share management (create, list, revoke shares; check access type).

## Files

| File | Role |
|------|------|
| `store.go` | `Store` struct definition; session lookups map not-found via `db.IsSessionNotFound` (no row or invalid UUID → `db.ErrSessionNotFound`) |
| `access.go` | `AdminCheck` (lazy viewer-is-admin callback), `GetSessionAccessType` (determines how a user can access a session) and `GetSessionDetailWithAccess` (returns session detail with PII redaction for non-owners) |
| `shares.go` | Share CRUD: `CreateShare`, `CreateSystemShare`, `ListShares`, `ListAllUserShares`, `ListSystemShares`, `RevokeShare`, `CountUserSharesSince` (daily-quota counter), `DeleteExpiredShares` (periodic housekeeping). The two create paths share the private tx helper `insertShare` (session lookup + `session_shares` INSERT; a nil owner skips the ownership check for the admin-only `CreateSystemShare`). Both owner list paths fetch recipients in the same query through `shareRecipientsExpr` (`array_agg(email ORDER BY email)` for non-public shares; nil when there are none) |

## Key API

- **`AdminCheck`** -- `func(ctx) (bool, error)` reporting whether the authenticated viewer is an instance admin (`SUPER_ADMIN_EMAILS` ∪ `users.is_admin`). Built by the API layer (`api.viewerAdminCheck`) because this package can't import `internal/admin` (admin imports `db/access`). Called lazily, only when owner/share access doesn't settle the answer or the owner is deactivated. `nil` means "not an admin"; anonymous viewers are never admins (xtrf).
- **`GetSessionAccessType(ctx, sessionID, viewerUserID, adminCheck)`** -- Determines access level by checking, in order: owner, `ShareAllSessions` flag, then share rows (recipient > system > public), then admin (`SessionAccessAdmin`, via `adminCheck`). Returns a `SessionAccessInfo` with the access type, share ID, an `AuthMayHelp` hint for unauthenticated users, and `OwnerUserID` (the session owner, for every access type; es1d). An `adminCheck` error is returned wrapped.
- **`GetSessionDetailWithAccess(ctx, sessionID, viewerUserID, accessInfo, adminCheck)`** -- Sets `SessionDetail.AccessType` from `accessInfo`. Loads full session detail for any user with access. Redacts PII (hostname, username, cwd, transcript path) for non-owners. For **public** access (reachable anonymously) it additionally blanks `OwnerEmail` and leaves `SharedByEmail` nil so the owner's email never leaks to anonymous viewers (p99d); recipient/system viewers are authenticated and entitled to it, so they keep both. For **all** non-owners it also sanitizes the free-form `git_info` JSONB via `db.SanitizeGitInfoForSharing` — keeping only `branch` and a host/credential-stripped `owner/repo` display name, dropping remote URLs (which can embed credentials), `tracking_remote`, author, and every other key (d29s). Blocks access if the session owner is deactivated, unless the viewer is an admin (by `SessionAccessAdmin`, or `adminCheck` for an admin who arrived via a share). Updates `last_accessed_at` on the share as a non-critical analytics side effect.
- **`CreateShare(ctx, sessionID, userID, isPublic, expiresAt, recipientEmails)`** -- Creates a public or recipient-only share in a transaction. For recipient shares, batch-resolves email addresses to user IDs.
- **`CreateSystemShare(ctx, sessionID, expiresAt)`** -- Creates a system-wide share (admin operation, no ownership check). Accessible to any authenticated user. **Does not verify admin status itself** — callers must enforce admin auth before invoking (the HTTP handler sits behind `admin.Middleware`).
- **`ListShares(ctx, sessionID, userID)` / `ListAllUserShares(ctx, userID)` / `ListSystemShares(ctx)`** -- Lists shares for a session, across all of a user's sessions, or all system-wide shares (admin). Each filters out expired shares (`expires_at <= NOW()`) so owners/admins never see ghost rows for shares that no longer grant access; the owner lists also include recipient emails (CF-433 / H3). `ListAllUserShares` also returns each session's display title (`db.SessionTitleExpr`) as `SessionTitle`, so the Shares page names a session the same way the session list does (d9ks).
- **`RevokeShare(ctx, shareID, userID)`** -- Deletes a share, verified through session ownership. Returns `ErrShareNotFound` for both not-found and wrong-owner cases (deliberately indistinguishable; the API answers 404).
- **`CountUserSharesSince(ctx, userID, since)`** -- Counts shares the user has created since an instant, joining `session_shares` → `sessions` on the owning `user_id` (the table has no owner column). Backs the per-user daily share-creation quota (CF-429 / H2) enforced in the `POST /sessions/{id}/share` handler.
- **`DeleteExpiredShares(ctx, olderThan)`** -- Hard-deletes shares whose `expires_at` is older than `now - olderThan`, returning the count removed. Periodic housekeeping (reclaims storage), **not** a security control — the list/access queries already hide every expired share. A single `DELETE` on `session_shares` suffices: the join tables cascade via `ON DELETE CASCADE`. NULL `expires_at` (never-expiring) rows are excluded. Called from the background worker each cycle, gated by `WORKER_SHARE_RETENTION` (default 30 days / `720h`); see `v9mc` (deferred from 0as2 / CF-433 H3 D1).

## How to Extend

1. **New share type**: Add a new `session_share_*` join table, add a case to the combined access query in `GetSessionAccessType`, and update `CreateShare`/`ListShares` to handle the new type.
2. **New access check dimension**: Add logic between the owner check and the combined share query in `GetSessionAccessType`.
3. **Additional PII redaction fields**: Add to `SessionDetail.RedactForSharing()` in the root `db/types.go`.

## Invariants

- Access check priority: owner > `ShareAllSessions` flag > recipient share > system share > public share > admin. The session **list** resolves precedence differently under share-all (a recipient's row stays `private_share` there, while the detail returns `system` with no share ID and doesn't bump `last_accessed_at`), and uses its own `access_type` vocabulary; both are documented as intended in the `db.VisibleSessionsCTE` header (`db/visibility.go`). The list also hides a deactivated owner's sessions from non-admins, matching the `ErrOwnerInactive` block here. Admin is the last fallback, so an admin with owner/share access keeps those semantics (`share_id`, `last_accessed_at`), and under `ShareAllSessions` admins get `system`. Admin access is read-only by construction: write handlers do their own owner checks and never consult the access type (xtrf).
- Share expiration is enforced in **all** share queries via `(ss.expires_at IS NULL OR ss.expires_at > NOW())` — both the access-grant query in `GetSessionAccessType` and the three list queries (`ListShares`, `ListAllUserShares`, `ListSystemShares`). The list queries must keep this predicate so listings never surface expired ghost rows (CF-433 / H3).
- Deactivated session owners cause `ErrOwnerInactive` for all non-admin, non-owner access, preventing visibility of content from disabled accounts. Admins bypass it (xtrf).
- PII fields are never returned for non-owner access (enforced via `RedactForSharing()`).
- The owner's email is never exposed to **public** (anonymous-reachable) access: `OwnerEmail` is blanked and `SharedByEmail` stays nil for `SessionAccessPublic`. Recipient/system access keeps both — the viewer is authenticated and entitled to know who shared with them (p99d).
- `git_info` is sanitized for **all** non-owner access (recipient, system, and public alike): only `branch` and a host/credential-free `owner/repo` display name survive; remote URLs, host metadata, and committer identity are dropped. This is enforced at read time via `db.SanitizeGitInfoForSharing` after the git_info unmarshal — `RedactForSharing` can't reach it (it runs before the unmarshal and only nils pii-tagged `*string` fields). `TestSessionDetail_InterfaceFieldsAreClassified` guards against a new untagged `interface{}`/JSONB field slipping the same gap (d29s).
- `RevokeShare` uses a single `DELETE ... USING sessions` to atomically verify ownership and delete, preventing TOCTOU races.
- The share tables use a polymorphic pattern: `session_shares` is the base, with `session_share_public`, `session_share_recipients`, and `session_share_system` as type-specific join tables.
- `db.SessionShare.Provider` is always the canonical session provider. Every share-store read (`CreateShare`, `CreateSystemShare`, `ListShares`, `ListSystemShares`, `ListAllUserShares`) selects `session_type` from the joined `sessions` row and applies `models.NormalizeProvider`, so the legacy `"Claude Code"` form is never surfaced to callers (CF-370).

## Design Decisions

- **Single-query access check**: The combined share query uses LEFT JOINs across all share type tables and a CASE expression to determine the highest-priority access in one database round-trip.
- **`AuthMayHelp` flag**: When an unauthenticated user has no public share access but non-public shares exist, this flag tells the frontend to show a login prompt rather than a 404.
- **Non-critical `last_accessed_at` update**: Uses fire-and-forget error handling (`_, _ =`) because failing to record access analytics should never block session viewing.
- **Batch recipient resolution**: `CreateShare` resolves all recipient emails to user IDs in a single query, then batch-inserts all rows, minimizing round-trips.

## Testing

- Integration tests: `access_test.go` (access type resolution, detail retrieval with redaction), `admin_access_test.go` (admin fallback, precedence, lazy `AdminCheck`, redaction, inactive-owner bypass), `shares_test.go` (share lifecycle, case-insensitive recipient → user_id resolution, recipient loading on both owner list paths (sorted, and nil for public, system and zero-recipient shares), owner-scoped `CreateShare` vs unscoped `CreateSystemShare`, `ListAllUserShares` session-title precedence and wire shape, revocation, not-found / invalid-UUID mapping, and expired-share filtering on all three list endpoints)
- Tests cover all access paths: owner, recipient, system, public, admin, unauthenticated, and deactivated owner scenarios.

## Dependencies

- `github.com/ConfabulousDev/confab-web/internal/db` -- Root DB package for types, errors, helpers
- `github.com/ConfabulousDev/confab-web/internal/models` -- `UserStatus` enum for owner deactivation check; `NormalizeProvider` for canonical `SessionShare.Provider`
- `github.com/lib/pq` -- `pq.Array` to scan the aggregated recipient emails
