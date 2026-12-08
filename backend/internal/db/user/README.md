# user

User CRUD and admin operations: lookup, listing with stats, status management, and deletion.

## Files

| File | Role |
|------|------|
| `store.go` | `Store` struct definition |
| `user.go` | All user operations: `GetUserByID`, `CountUsers`, `ListEffectiveAdminIDs` (active users with `is_admin=true` OR an email in `SUPER_ADMIN_EMAILS`; powers the last-effective-admin guard, g0bq), `UserExistsByEmail`, `ListAllUsers`, `UpdateUserStatus`, `DeleteUser`, `SetUserAdmin`, `HasOwnSessions`, `HasAPIKeys`, `UpsertDemoIdentity` + `DeletePasswordIdentitiesForUser` (CF-483 demo bootstrap helpers) |

## Key API

- **`GetUserByID(ctx, userID)`** -- Returns a `models.User` or `ErrUserNotFound`.
- **`ListAllUsers(ctx)`** -- Returns all users with admin stats (session count, last API key usage, last login). Used by the admin panel.
- **`UpdateUserStatus(ctx, userID, status)`** -- Sets a user's status to active or inactive. Returns `ErrUserNotFound` if the user does not exist.
- **`DeleteUser(ctx, userID)`** -- Permanently deletes a user. Cascading foreign keys handle associated sessions, shares, keys, etc. S3 objects must be deleted separately before calling this.
- **`HasOwnSessions(ctx, userID)` / `HasAPIKeys(ctx, userID)`** -- Existence checks used by admin UI to show warnings before destructive operations.
- **`CountUsers(ctx)` / `UserExistsByEmail(ctx, email)`** -- Simple lookup helpers.
- **`UpsertDemoIdentity(ctx, email)`** (CF-483) -- `INSERT ... ON CONFLICT (email) DO UPDATE` that provisions or refreshes the demo user row (name='Demo', status='active', is_admin=false, read_only=true). Returns `(*User, preExisted, error)` so the caller can WARN-log when an existing real user got flipped.
- **`DeletePasswordIdentitiesForUser(ctx, userID)`** (CF-483) -- Removes every password-provider identity row for the user (cascades to `identity_passwords`). Called from demo bootstrap so the demo identity cannot be logged in via password even if it inherited a hash from a pre-existing real user. Idempotent.

## How to Extend

1. **New user field**: Add to `models.User`, then append the column to `db.UserColumns` and its pointer to `db.UserScanTargets` (same position). Every loader picks it up: here `GetUserByID`, `UpsertDemoIdentity` and `ListAllUsers`; in `db/dbauth` the three `FindOrCreateUserByOAuth` steps, `reservePasswordAttempt` and `createPasswordUserTx`; in `testutil` `CreateTestUser` and `GetUserByEmail`. Never hand-write a users column list into a `models.User` Scan.
2. **New admin stat**: Add to `models.AdminUserStats`, update the aggregate query in `ListAllUsers`.
3. **New pre-deletion check**: Add a `Has*` method following the pattern of `HasOwnSessions`/`HasAPIKeys`.

## Invariants

- `DeleteUser` relies on PostgreSQL `ON DELETE CASCADE` for all associated data. The only exception is S3 objects, which must be cleaned up separately before calling `DeleteUser`.
- `UpdateUserStatus` returns `ErrUserNotFound` when 0 rows are affected (not a silent no-op).
- Every query that fills a `models.User` selects `db.UserColumns` and scans `db.UserScanTargets`, so all paths return the full row, `read_only` and `is_admin` included (6njv). `ListAllUsers` can `GROUP BY u.id` alone because `id` is the primary key.
- `ListAllUsers` uses LEFT JOINs and GROUP BY to compute stats without excluding users who have no sessions/keys/logins.

## Design Decisions

- **Admin stats in a single query**: `ListAllUsers` joins sessions, API keys, and web sessions in one query with aggregates rather than making N+1 queries per user.
- **S3 cleanup separation**: S3 object deletion is the caller's responsibility because it requires the storage client, which the DB layer does not depend on. `admin.HandleDeleteUserAPI` deletes the user's whole `{userID}/` prefix before calling `DeleteUser`.
- **No soft-delete**: `DeleteUser` is a hard delete. Deactivation is handled separately via `UpdateUserStatus` with the `inactive` status.

## Testing

- Integration tests: `user_test.go` (lookup, counts, existence checks, `SetUserAdmin`, CF-483 demo helpers), `user_admin_test.go` (admin listing incl. full-row `read_only`/`is_admin`, effective-admin IDs, status updates, deletion, session IDs)
- Tests use `testutil.SetupTestEnvironment(t)` for containerized Postgres.

## Dependencies

- `github.com/ConfabulousDev/confab-web/internal/db` -- Root DB package for types, sentinel errors and the shared `UserColumns`/`UserScanTargets`
- `github.com/ConfabulousDev/confab-web/internal/models` -- `User`, `AdminUserStats`, `UserStatus` types
- `github.com/lib/pq` -- `pq.Array` for the super-admin email list in `ListEffectiveAdminIDs`
