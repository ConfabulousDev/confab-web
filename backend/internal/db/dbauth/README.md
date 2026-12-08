# dbauth

Authentication and authorization database operations: OAuth identity management, password authentication with lockout, web session management, API key CRUD, and device code flow for CLI login.

## Files

| File | Role |
|------|------|
| `store.go` | `Store` struct definition |
| `oauth.go` | `FindOrCreateUserByOAuth(ctx, info, autoLinkEmail)` -- finds user by provider identity, optionally links new identities to existing accounts by email match, or creates new users. When `autoLinkEmail` is false (the default), an email match with no existing identity returns `db.ErrAutoLinkDisabled` instead of linking (cm4f — prevents account takeover). Resolves pending share recipients on user creation. |
| `password.go` | `AuthenticatePassword`, `CreatePasswordUser`, `BootstrapPasswordAdmin`, plus the shared `BcryptCost` (12; aliased as `auth.BcryptCost`, defined here because `auth` imports `dbauth`). Includes bcrypt verification, account lockout after failed attempts, and timing-attack mitigation (unexported `dummyPasswordHash`). |
| `web_sessions.go` | `CreateWebSession`, `GetWebSession`, `DeleteWebSession` -- browser session management with expiration. The `id` column stores `db.HashToken(cookieValue)` (sha256), never the raw token — callers pass the raw cookie value and the store hashes internally (40hj). `UpsertSharedSession` + `DeleteOtherSessionsForUser` (CF-483) keep the demo identity at exactly one persistent session row keyed by `auth.DemoSessionCookieID` (also hashed at rest); the demo cookie comparison stays raw-vs-raw. `GetWebSession` also returns `users.read_only` for `auth`'s `enforceReadOnly`. **Idle timeout (60j6):** `GetWebSession(ctx, id, idleTimeout)` gates on a sliding `last_activity_at` (nullable; `COALESCE(last_activity_at, created_at)`) in addition to the absolute `expires_at` cap; on a valid read it refreshes `last_activity_at` via a throttled (≤1 write / 60s) race-safe conditional `UPDATE`. A non-positive `idleTimeout` disables both the gate and the touch (the demo shared session passes `0`). The idle window is resolved once at startup (`cmd/server` reads `SESSION_IDLE_TIMEOUT`, default 48h, into `auth.OAuthConfig.SessionIdleTimeout`) and threaded in by `auth` through `OAuthConfig.idleTimeout()` — placing the gate in the store means every caller (middleware + CLI/device/demo) inherits it. |
| `api_keys.go` | `ValidateAPIKey`, `CreateAPIKeyWithReturn`, `ReplaceAPIKey`, `ListAPIKeys`, `DeleteAPIKey`, `UpdateAPIKeyLastUsed` -- API key lifecycle with per-user limits (unexported `countAPIKeys` backs the limit check in both `CreateAPIKeyWithReturn`, on the plain connection, and `replaceAPIKeyTx`, inside the transaction; it takes the small private `rowQuerier` interface that `*sql.DB` and `*sql.Tx` both satisfy). `ReplaceAPIKey`'s body is the tx-scoped `replaceAPIKeyTx` helper, which `ConsumeDeviceCodeAndReplaceKey` reuses inside its own transaction (r1j9). `ValidateAPIKey` also returns `users.read_only` (CF-483) so the auth middleware can stash the flag in request context. |
| `device_codes.go` | `CreateDeviceCode`, `GetDeviceCodeByDeviceCode`, `AuthorizeDeviceCode`, `ConsumeDeviceCodeAndReplaceKey` (returns `ConsumedDeviceCode`), `DeleteDeviceCode` -- OAuth device code flow for CLI authentication. `device_code` is stored hashed at rest (`db.HashToken`, 40hj); `user_code` stays plaintext (low-entropy, short-lived — defended by the 8epk verify throttle). |

## Key API

- **`FindOrCreateUserByOAuth(ctx, info, autoLinkEmail)`** -- Three-step flow: (1) find by provider+provider_id and refresh that identity's `provider_username` (keyed on the same pair, since a user can hold several identities from one provider; z9sc), (2) find by email and link identity, (3) create new user+identity. Step 2 only links when `autoLinkEmail` is true; otherwise it returns `db.ErrAutoLinkDisabled` (cm4f, default — prevents OAuth→existing-account takeover). The OAuth callbacks map that sentinel to a `/login?error=account_exists` redirect. Resolves pending share recipients on new user creation (step 3).
- **`AuthenticatePassword(ctx, email, password)`** -- Verifies credentials with bcrypt. Tracks failed attempts and locks accounts after 5 failures for 15 minutes; the first failure after an expired lock starts a fresh count (4ah9). Count-first (g0j9): `reservePasswordAttempt` counts the attempt (and sets the lock on the 5th) in a short transaction holding the `identity_passwords` row lock, then bcrypt runs outside any transaction through the unexported `compareHashAndPassword` var (a test seam), and a correct password resets the count (with `context.WithoutCancel`, so a disconnect can't leave it counted). For an email with no password identity it still runs a full-cost bcrypt comparison against `dummyPasswordHash` and returns `db.ErrInvalidCredentials` (yjr3).
- **`CreatePasswordUser(ctx, email, hash, isAdmin)`** -- Creates user, password identity, and credentials in one transaction. Derives display name from email prefix. Resolves pending share recipients. Body factored into the tx-scoped `createPasswordUserTx` helper so `BootstrapPasswordAdmin` reuses it under its own lock.
- **`BootstrapPasswordAdmin(ctx, email, hash)`** (7ys0) -- Atomically creates the initial admin iff no users exist. Takes a transaction-scoped `pg_advisory_xact_lock(bootstrapAdvisoryLockKey)`, re-checks `COUNT(*) FROM users` inside the lock, and only then creates the admin. Returns `(user, created=true, nil)` on the winning path and `(nil, created=false, nil)` for losers — no duplicate-email error. Called only by `auth.BootstrapAdmin` at startup.
- **`ReplaceAPIKey(ctx, userID, keyHash, name)`** -- Atomically replaces an existing key with the same name or creates a new one (subject to `MaxAPIKeysPerUser`). Used by the CLI localhost-callback flow (`HandleCLIAuthorize`).
- **`ValidateAPIKey(ctx, keyHash)`** -- Returns user info for a key hash. Used by the auth middleware on every API request.
- **`AuthorizeDeviceCode(ctx, userCode, userID)`** -- Links a device code to a user. Only succeeds if the code is unexpired and unauthorized.
- **`ConsumeDeviceCodeAndReplaceKey(ctx, deviceCode, keyHash)`** (r1j9) -- The device-flow token exchange. In one transaction: `DELETE … RETURNING user_id, key_name` claims the code (only if authorized and unexpired), then `replaceAPIKeyTx` issues the key under that user and name. Returns `*ConsumedDeviceCode{KeyID, CreatedAt, UserID, KeyName}`. A pending, expired, missing, or already-consumed code returns `db.ErrDeviceCodeNotFound`; any issuance error (incl. `db.ErrAPIKeyLimitExceeded`) rolls back the claim. Used by `HandleDeviceToken`.
- **`UpsertSharedSession(ctx, sessionID, userID, expiresAt)`** (CF-483) -- `INSERT ... ON CONFLICT (id) DO UPDATE`. Used by bootstrap and `AutoImpersonateIfDemo` to maintain exactly one persistent demo session row.
- **`DeleteOtherSessionsForUser(ctx, userID, keepSessionID)`** (CF-483) -- Prunes every other session row for the demo user; returns deleted count.

## How to Extend

1. **New OAuth provider**: No code changes needed -- `FindOrCreateUserByOAuth` is provider-agnostic. Just populate `OAuthUserInfo` with the new provider name.
2. **New auth method**: Add a new file (e.g., `saml.go`), create identity rows with a new `provider` value, and wire into the API layer.
3. **Adjusting lockout policy**: Change `MaxFailedAttempts` and `LockoutDuration` constants in `password.go`.

## Invariants

- API key limit is enforced at `MaxAPIKeysPerUser` (500) before insertion, not via database constraints.
- API key names are unique per user (enforced by database unique constraint; `ErrAPIKeyNameExists` on violation).
- Password lockout is tracked per-identity in `identity_passwords.failed_attempts`/`locked_until`. A successful login resets both. A failure after the lock has expired restarts the count at 1 and clears `locked_until` (4ah9), so only a fresh run of 5 failures locks again. Attempts are counted before the password is checked, under a `FOR UPDATE OF p` row lock (g0j9), so concurrent wrong guesses each count and at most `MaxFailedAttempts` of them get a bcrypt verdict per lock window; an active lock turns attempts away without counting or extending it. An inactive user's attempt stays counted even with the correct password.
- Every `models.User` this package returns (all three OAuth steps, password login, create and bootstrap) is loaded with `db.UserColumns`/`db.UserScanTargets`, so `ReadOnly` and `IsAdmin` are the row's real values (6njv).
- Both `FindOrCreateUserByOAuth` and `CreatePasswordUser` resolve pending share recipients (`session_share_recipients` rows with `user_id IS NULL`) for newly created users.
- Admin bootstrap is serialized by a single transaction-scoped advisory lock (`bootstrapAdvisoryLockKey`, the only advisory lock the app takes). The count-check and admin create run inside that one transaction, so concurrent server starts against an empty DB create exactly one admin (7ys0).
- Web sessions are filtered by `expires_at > NOW()` in the SELECT query, not by application-level expiry checks.
- Device codes must be both unexpired and unauthorized (`authorized_at IS NULL`) to be authorized.
- A device code is consumed atomically with its key issuance (r1j9). The `DELETE … RETURNING` claim row-locks the code, so concurrent exchanges serialize: exactly one commits, and every other caller's DELETE matches no row (`ErrDeviceCodeNotFound`). Because issuance runs in the same transaction, a failed issuance leaves the code unconsumed and mints no key, and a committed exchange never leaves a replayable code behind.
- `dummyPasswordHash` must be a well-formed bcrypt hash at `BcryptCost`. A malformed hash (the pre-yjr3 literal was 44 bytes) makes bcrypt return `ErrHashTooShort` before any key expansion, so unknown emails answer in ~1 ms versus ~250 ms for a known email with a wrong password. Regenerate the literal if `BcryptCost` changes; `password_dummy_hash_test.go` enforces both.

## Design Decisions

- **Identity table pattern**: Users can have multiple identities (OAuth providers, password). The `user_identities` table links providers to users, with `identity_passwords` as a child table for password-specific data.
- **Account linking by email**: When a new OAuth identity's email matches an existing user, the identity is linked to that user only when `autoLinkEmail` is true; by default the call returns `db.ErrAutoLinkDisabled` instead (cm4f). It never creates a duplicate account for a taken email.
- **Timing-attack mitigation**: `AuthenticatePassword` performs a full-cost bcrypt comparison against a precomputed dummy hash for nonexistent users to prevent email enumeration via response timing. The hash is a committed literal rather than generated at startup or lazily, so no request pays the generation cost.
- **Transactional user creation**: User + identity + credentials are created in a single transaction to prevent orphaned rows on partial failure.
- **`ReplaceAPIKey` atomicity**: Delete-then-insert is wrapped in a transaction so the old key is only removed if the new one is successfully created.

## Testing

- Integration tests per domain: `oauth_test.go`, `password_test.go`, `web_sessions_test.go`, `api_keys_test.go`, `device_codes_test.go`, `device_code_consume_test.go` (single-use exchange, same-name replacement, pending/expired/missing rejection, N-way concurrent exchange → exactly one success, key-limit rollback leaves the code consumable)
- Unit tests (in-package): `password_dummy_hash_test.go` — `dummyPasswordHash` parses at `BcryptCost` and compares to `ErrMismatchedHashAndPassword`, not a hash-parse error.
- `password_test.go` also covers concurrent bursts (g0j9): 20 parallel wrong guesses, on a fresh identity and right after an expired lock, yield exactly 4 `ErrInvalidCredentials`, 16 `ErrAccountLocked`, `failed_attempts` = 5 and exactly 5 bcrypt comparisons (counted via the in-package `export_test.go` hook `CountBcryptCompares`; such tests must not run in parallel), and an unknown email still pays one dummy comparison.
- Tests cover: account linking, lockout progression and reset, admin bootstrap (empty vs. populated DB), key limit enforcement, `last_used_at` tracking, device code lifecycle, web session expiry/idle timeout, and the CF-483 shared demo session (upsert, prune others).

## Dependencies

- `github.com/ConfabulousDev/confab-web/internal/db` -- Root DB package for types, errors, helpers
- `github.com/ConfabulousDev/confab-web/internal/models` -- `User`, `WebSession`, `APIKey`, `OAuthUserInfo`, `UserStatus` types
- `github.com/ConfabulousDev/confab-web/internal/logger` -- Context logger for the best-effort `last_activity_at` touch in `web_sessions.go`
- `golang.org/x/crypto/bcrypt` -- Password hashing and verification
