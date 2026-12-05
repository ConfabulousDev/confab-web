# auth

Authentication and authorization for Confab. Supports multiple OAuth providers, password auth, session cookies, API key auth, and device code flow for headless CLI login.

## Files

| File | Role |
|------|------|
| `auth.go` | Core auth primitives: `GenerateAPIKey`, `HashAPIKey` (both delegate to `db.HashToken` — the shared sha256 primitive also used for web-session IDs and device codes, 40hj), API key context key, `RequireAPIKey` middleware, `tryAPIKeyAuth` (non-rejecting), `serveAuthenticated` (the shared middleware success path: log user ID, logger enrichment, user ID + read-only flag in context), `GetUserID` context extractor, `SetUserIDForTest` helper, `setLogUserID` for the api access-log middleware (`flyLogger`) |
| `oauth.go` | Shared OAuth/session core (3vsq): session cookie management, all auth middleware (`RequireSession`, `RequireSessionOrAPIKey`, `OptionalAuth`), `trySessionAuth`, `startWebSession` (mints a web session + sets the session cookie for password login and all three OAuth callbacks), logout, CLI authorize flow (`HandleCLIAuthorize`, `isLocalhostURL`), user cap enforcement (`CanUserLogin`, `DefaultMaxUsers`), `OAuthConfig` struct + lazy OIDC endpoint discovery method (`getOIDCEndpoints`), and the cross-provider helpers (`generatePKCE`, `setOAuthLoginCookies`, `oauthHTTPClient`, `generateRandomString`, cookie/redirect/email-mismatch helpers, plus the shared callback helpers `validateOAuthCallback` (state+PKCE+code) and `checkUserEligibility` (email-domain + user-cap, returning `errEmailDomainNotPermitted`/`errUserCapReached`) with `redirectUserIneligible` mapping those to the login-page redirect — e7py), plus `redirectInactiveUser` (w8tz) which the three OAuth callbacks use to reject a deactivated account before `CreateWebSession` (login-loop fix). The four login protocols live in their own files. |
| `oauth_github.go` | GitHub OAuth (3vsq): `HandleGitHubLogin`/`HandleGitHubCallback`, `exchangeGitHubCode`, `getGitHubUser`, `getGitHubPrimaryEmail` (separate `/user/emails` call for verified email), `githubUser`/`githubEmail` types. |
| `oauth_google.go` | Google OAuth (3vsq): `HandleGoogleLogin`/`HandleGoogleCallback`, `exchangeGoogleCode`, `getGoogleUser`, `googleUser` type. |
| `oauth_oidc.go` | Generic OIDC (3vsq): `HandleOIDCLogin`/`HandleOIDCCallback`, `discoverOIDC`, `exchangeOIDCCode`, `getOIDCUser`, `oidcEndpoints`/`oidcUser` types + `IsEmailVerified` (handles bool and string). (`getOIDCEndpoints` stays in `oauth.go` as a method on the shared `OAuthConfig`.) |
| `oauth_device.go` | Device code flow (3vsq, RFC 8628 subset): `HandleDeviceCode`/`HandleDeviceToken`/`HandleDevicePage`/`HandleDeviceVerify`, device HTML generators, `generateUserCode` (rejection sampling for an unbiased alphabet), `generateDeviceCode`, device request/response types + expiry consts. `HandleDeviceVerify` applies a per-verifier brute-force lockout (see `device_verify_throttle.go`) (8epk). |
| `device_verify_throttle.go` | `attemptLimiter` — in-memory, per-key failed-attempt lockout (count failures → lock for a window → reset on success/expiry; soft-bounded map, live lockouts never evicted). Used by `HandleDeviceVerify`, keyed by the verifier's user ID, mirroring the password-auth lockout without a DB column (8epk). |
| `password.go` | Password authentication: `HandlePasswordLogin`, `HashPassword` (bcrypt; verification lives in `dbauth.AuthenticatePassword`), the password length policy (`MinPasswordBytes`/`MaxPasswordBytes`, `ValidatePasswordLength`), `BootstrapAdmin` for initial admin user creation, `redirectWithError` helper |
| `demo.go` | CF-483 demo identity support. Single env var `DEMO_IDENTITY_EMAIL` activates: `BootstrapDemoIdentity` provisions the demo user and shared session row, `AutoImpersonateIfDemo` is the fallback called by the three session-aware middlewares when real auth fails, `enforceReadOnly` is the structured-403 middleware chained inside every auth middleware, `DemoSessionCookieID` derives the shared HMAC cookie, `RenderDemoIdentityMetaTag` renders the attribute-escaped `<meta name="confab-demo-identity">` tag that `serveSPA` injects into index.html (no inline script, so the CSP stays `script-src 'self'`), `isDemoLoginEmail` short-circuits password + OAuth callbacks for the demo email, `redirectDemoLoginRejected` is the shared OAuth-callback redirect helper, `withReadOnly`/`readOnlyFromContext` plumb the read-only flag through request context. **Inert when env var is unset.** |

## Key Types

- **`OAuthConfig`** -- central configuration struct holding credentials and feature flags for all auth providers (GitHub, Google, OIDC, password), email domain restrictions, and lazily-discovered OIDC endpoints. `cmd/server` builds it once at startup, including three fields the package used to read from the environment (caxj): `FrontendURL` (trailing-slash-trimmed `FRONTEND_URL`, used for every login/logout redirect and the device result link), `SessionIdleTimeout` (`SESSION_IDLE_TIMEOUT`, read through the `idleTimeout()` accessor, which maps zero/negative to `DefaultSessionIdleTimeout` so a hand-built `OAuthConfig{}` never disables the idle gate), and `InsecureDevMode` (`INSECURE_DEV_MODE=true`; the zero value is secure). The cookie helpers (`cookieSecure`, `clearCookie`, `startWebSession`, `setOAuthLoginCookies`, `handleCLIRedirect`, `handlePostLoginRedirect`, `checkExpectedEmailMismatch`, `validateOAuthCallback`, `redirectCLIToLogin`) are nil-safe methods on `*OAuthConfig`, and `trySessionAuth(r, db, config)` takes it too. `MaxUsers *int` (`MAX_USERS`, read through `userCap()`) completes the set. The package reads no environment at all (`internal/envguard_test.go`).
- **`contextKey` / `userIDContextKey`** -- typed context key for storing authenticated user ID. All middleware sets this; handlers read it via `GetUserID(ctx)`.
- **`apiKeyAuthResult` / `sessionAuthResult`** -- internal result types returned by `tryAPIKeyAuth` and `trySessionAuth`, carrying user ID and email for the authenticated user.

## Key API

### Middleware (mount in route groups via `r.Use(...)`)

| Middleware | Auth Mode | Behavior on Failure |
|------------|-----------|-------------------|
| `RequireAPIKey(db, allowedDomains)` | API key (Bearer token) | 401 Unauthorized (missing, malformed or unknown key); 403 Forbidden for a deactivated account or an email domain outside `allowedDomains` |
| `RequireSession(db, config)` | Session cookie | 401 Unauthorized (or demo auto-impersonate when `config.DemoIdentityEmail` is set); 403 Forbidden for an email domain not permitted |
| `RequireSessionOrAPIKey(db, config)` | Session cookie first, then API key | 401 Unauthorized (or demo auto-impersonate when configured); 403 Forbidden for an email domain not permitted |
| `OptionalAuth(db, config)` | API key first, then session cookie | Continues without user ID (unless `allowedDomains` is set, then 401; demo auto-impersonate runs first when configured); 403 Forbidden for an authenticated user whose email domain is not permitted |

These rejections are `text/plain` bodies (`http.Error`). Only the read-only 403 from `enforceReadOnly` is JSON.

All middleware functions:
1. Validate the credential (API key hash lookup or session cookie lookup)
2. Check user status (reject inactive users)
3. Enforce email domain restrictions if `allowedDomains` is non-empty
4. Set user ID + read-only flag (CF-483) in request context via `context.WithValue`
5. Enrich the request-scoped logger with `user_id`
6. Set user ID on the api access-log (`flyLogger`) response writer for access logging
7. Chain `enforceReadOnly` (CF-483) internally so mutating requests from a read-only user return the structured 403 — runs AFTER user resolution so the context has the read-only flag

### Handler factories (return `http.HandlerFunc`, registered in `api/server.go`)

| Function | Route | Description |
|----------|-------|-------------|
| `HandleGitHubLogin(config)` | `GET /auth/github/login` | Initiates GitHub OAuth, sets state + PKCE verifier cookies, redirects to GitHub |
| `HandleGitHubCallback(config, db)` | `GET /auth/github/callback` | Exchanges code for token, fetches user, creates/finds user, sets session cookie |
| `HandleGoogleLogin(config)` | `GET /auth/google/login` | Initiates Google OAuth with OpenID Connect scopes |
| `HandleGoogleCallback(config, db)` | `GET /auth/google/callback` | Same flow as GitHub but for Google, requires verified email |
| `HandleOIDCLogin(config)` | `GET /auth/oidc/login` | Initiates generic OIDC flow with lazy endpoint discovery |
| `HandleOIDCCallback(config, db)` | `GET /auth/oidc/callback` | Same flow for generic OIDC, strict email_verified check |
| `HandlePasswordLogin(db, config)` | `POST /auth/password/login` | Form-based password login with bcrypt verification and account lockout; redirects to the CLI flow, then the optional `redirect` form field, then the frontend |
| `HandleLogout(db, config)` | `GET /auth/logout` | Clears session cookie, deletes DB session, redirects |
| `HandleCLIAuthorize(db, config)` | `GET /auth/cli/authorize` | Browser-based CLI auth: requires an active, non-read-only web session in an allowed email domain, generates API key, redirects to localhost callback (`cliCallbackURL` merges `key`/`error` into the callback's query and re-encodes it); at the key limit renders a 409 page via `html/template` (`apiKeyLimitPageTmpl`), since the callback is user-controlled |
| `HandleDeviceCode(db, backendURL)` | `POST /auth/device/code` | Initiates device code flow: generates user code (XXXX-XXXX) and device code |
| `HandleDeviceToken(db, allowedDomains)` | `POST /auth/device/token` | Polls device code status, returns API key when authorized |
| `HandleDevicePage(db, config)` | `GET /auth/device` | Serves HTML device verification form (redirects to login if not authenticated) |
| `HandleDeviceVerify(db, config)` | `POST /auth/device/verify` | Processes device code verification form submission |

### Standalone functions

| Function | Description |
|----------|-------------|
| `GenerateAPIKey()` | Returns `(rawKey, hash, error)`. Key format: `cfb_` + 40 chars of base64-encoded random bytes. Hash: SHA-256 hex. |
| `HashAPIKey(rawKey)` | SHA-256 hex hash for validation lookups |
| `GetUserID(ctx)` | Extracts user ID from context. Returns `(int64, bool)`. |
| `CanUserLogin(ctx, db, email, maxUsers)` | Checks the user cap (callers pass `OAuthConfig.userCap()`). Existing users always pass; a cap of 0 or less blocks every new user. |
| `HashPassword(password)` | bcrypt hash at `BcryptCost` (12; an alias of `dbauth.BcryptCost`) |
| `ValidatePasswordLength(password)` | Enforces 8–72 bytes (`MinPasswordBytes`/`MaxPasswordBytes`). Returns `ErrPasswordTooShort` or `ErrPasswordTooLong`; callers map them to their own messages. |
| `BootstrapAdmin(ctx, db, allowedDomains, email, password)` | Creates initial admin user from the bootstrap credentials (`cmd/server` reads ADMIN_BOOTSTRAP_EMAIL/ADMIN_BOOTSTRAP_PASSWORD) if no users exist. Atomic across concurrent server starts via `dbauth.BootstrapPasswordAdmin` (advisory lock + in-lock recount); the losing start logs INFO `reason=already_bootstrapped` and no-ops (7ys0). |

## How to Extend

### Adding a new OAuth provider

1. **Add config fields to `OAuthConfig`** in `oauth.go` (e.g., `SlackEnabled`, `SlackClientID`, `SlackClientSecret`, `SlackRedirectURL`). The shared struct stays in `oauth.go`; put the new provider's handlers in their own `oauth_slack.go` (mirroring `oauth_github.go`/`oauth_google.go`/`oauth_oidc.go`).

2. **Write `HandleSlackLogin`** (in `oauth_slack.go`) -- generate random state, store in `oauth_state` cookie (HttpOnly, Secure, SameSite=Lax, 5min TTL), store optional `post_login_redirect` and `expected_email` cookies, redirect to provider's authorization URL.

3. **Write `HandleSlackCallback`** -- validate state + PKCE via `validateOAuthCallback`, exchange code for access token, fetch user info from provider API, enforce email verification, normalize email to lowercase, reject the demo email (`isDemoLoginEmail` → `redirectDemoLoginRejected`), check `AllowedEmailDomains` + user cap via `checkUserEligibility` (→ `redirectUserIneligible`), call `authStore.FindOrCreateUserByOAuth`, reject inactive users (`redirectInactiveUser`), mint the session + cookie via `startWebSession`, call `handlePostLoginRedirect`.

4. **Register routes** in `api/server.go` under the auth section with `ratelimit.HandlerFunc(s.authLimiter, ...)` and `withMaxBody(MaxBodyXS, ...)`.

5. **Add provider to `handleAuthConfig`** in `api/auth_config.go` so the frontend login page shows the new button.

6. **Add tests** following the existing patterns. Keep the provider's endpoint URLs in unexported package-level vars (like `githubTokenURL`/`googleUserinfoURL`) so unit tests can point them at `httptest` fake servers (`oauth_provider_http_test.go`), and add a `Set<Provider>EndpointsForTest` hook to `export_test.go` so the callback integration table in `oauth_callback_integration_test.go` can drive the new provider through every branch (exchange/user-fetch failure, unverified email, demo email, domain, user cap, auto-link, inactive user, happy path, email mismatch).

### Adding a new auth mode

If the new mode is neither API key nor session cookie, add a new unexported `try*Auth` function following the pattern of `tryAPIKeyAuth`/`trySessionAuth`, then create a new middleware that calls it and finishes through `serveAuthenticated` (which sets the context) behind `enforceReadOnly`. Update `OptionalAuth` to try the new mode as well.

## Invariants

- **Session cookies are always HttpOnly, SameSite=Lax.** The `Secure` flag is on by default and only disabled when the startup config sets `InsecureDevMode` (`INSECURE_DEV_MODE=true`). Login sessions (password + all OAuth callbacks) are minted and cookied only through `startWebSession`; the demo shared cookie is set by `AutoImpersonateIfDemo(w, r, db, config)`.
- **Every cookie is strictly necessary and listed in the Cookie Policy.** All cookies are set in this package (`confab_session`, `oauth_state`, `oauth_verifier`, `post_login_redirect`, `expected_email`, `cli_redirect`); none are analytics or third-party, which is why the site has no consent banner (5z5r). Adding or changing a cookie means updating the Cookie Policy (`frontend/src/legal/cookies.md`); a non-essential cookie would also need a consent mechanism.
- **OAuth state is validated via cookie, not database.** The `oauth_state` cookie is set on login initiation and checked on callback. This prevents CSRF attacks on the OAuth flow without database roundtrips.
- **Only verified emails are accepted.** GitHub requires primary+verified email from the `/user/emails` API. Google requires `verified_email=true`. OIDC requires `email_verified=true` (handles both bool and string representations). Missing `email_verified` is treated as unverified.
- **Emails are always normalized to lowercase** before storage or comparison (RFC 5321 convention).
- **Passwords are 8–72 bytes** (bytes, not characters). 72 is bcrypt's input limit: `GenerateFromPassword` rejects longer input and `CompareHashAndPassword` silently ignores bytes past 72. `ValidatePasswordLength` gates both creation paths (admin create-user API → 400, `BootstrapAdmin` → startup error) before hashing, so nothing is written. `HandlePasswordLogin` rejects over-72-byte passwords before authenticating (no failed-attempt increment), so a 72-byte password plus a suffix cannot log in. Never truncate.
- **API keys are stored as SHA-256 hashes.** The raw key (`cfb_` prefix + 40 chars) is returned to the user exactly once at creation time. Validation hashes the provided key and looks up the hash.
- **Inactive users are rejected by all auth paths.** Both API key and session middleware check `user_status` and reject inactive users. **At login**, deactivated accounts are also rejected before a session is ever minted: the password path returns `ErrInvalidCredentials` (generic "invalid email or password"), and the three OAuth callbacks check `dbUser.Status` after `FindOrCreateUserByOAuth` and redirect to `/login?error=account_inactive` via `redirectInactiveUser` instead of calling `CreateWebSession`. This breaks the app→401→login→app loop a deactivated user would otherwise hit, since re-login no longer silently succeeds (w8tz). The redirect copy is generic ("not active / contact support") and does not confirm deactivation. **The credential-issuance routes** (`/auth/cli/authorize`, `/auth/device`, `/auth/device/verify`, `/auth/device/token`) have no credential middleware, so each rechecks eligibility itself (dxys): the browser routes resolve the session through `trySessionAuth`, so an inactive account with a live session is treated as logged out and sent to login, and `HandleDeviceToken` reloads the authorizing user at poll time and, if it is now inactive, read-only, deleted or outside `AllowedEmailDomains`, deletes the code and returns `403 access_denied`.
- **Email domain restrictions apply to all auth paths.** When `AllowedEmailDomains` is configured, every middleware, OAuth callback and CLI/device credential route (`HandleCLIAuthorize`, `HandleDeviceVerify`, `HandleDeviceToken`) enforces it. `OptionalAuth` with domain restrictions requires authentication (no anonymous access).
- **Auth rejections are logged as structured WARN lines, never silently.** The session middleware emits one `log.Warn` with a stable `reason` plus request context (`client_ip` via `clientip.FromRequest`, `method`, `path`, and `user_id` where known) at each denial: `trySessionAuth`'s inactive-user branch (`reason=user_inactive`), `RequireSession`'s final 401 (`reason=no_valid_session`), and its domain 403 (`reason=email_domain_not_permitted`). Ordinary anonymous/expired traffic (no cookie, unresolvable session) stays silent in `trySessionAuth` to avoid per-request noise — the decisive line is logged once at `RequireSession`. Login-time rejections are logged separately by the callbacks (`OAuth login blocked for inactive user`) and `redirectUserIneligible`. **No session tokens or API keys appear in these logs** (xr71).
- **CLI redirect cookies are restricted to `/auth/cli/` paths** to prevent open redirect attacks.
- **Every explicit login/logout redirect target goes through `resolvePostLoginRedirect`** (`oauth.go`), the single open-redirect gate (wy7g). It rejects (caller logs `Blocked potential open redirect` at WARN and uses its default) anything that does not start with `/`, starts with `//`, contains a `\` anywhere (browsers normalize `/\evil.com` to `//evil.com`), or contains an ASCII control character (`< 0x20`, `0x7f`). Only `/auth`, `/auth/...` and `/auth?...` pass through unprefixed as backend paths; every other path (including `/authors` and `/device`) gets `config.FrontendURL` prepended. Never hand-roll this check at a new call site.
- **Post-login redirect precedence is CLI → explicit target → default `config.FrontendURL`**, identical for OAuth and password login. The explicit target differs by method: OAuth callbacks (`handlePostLoginRedirect`) read the `post_login_redirect` cookie that `setOAuthLoginCookies` sets from `?redirect=`, and append the email-mismatch params to whatever URL wins after the CLI step. `HandlePasswordLogin` reads the `redirect` form field that `LoginPage` posts, and always clears the `post_login_redirect` cookie without honoring it, so a stale cookie from an abandoned OAuth click can't hijack a later password login. `HandleLogout ?redirect=` uses the same gate with no CLI step (invalid → frontend root).
- **Device codes expire after 5 minutes** and are single-use: `HandleDeviceToken` consumes the code and issues the key in one transaction (`dbauth.ConsumeDeviceCodeAndReplaceKey`, r1j9). Concurrent polls of one authorized code yield exactly one `200`; the others get `400 invalid_grant`, as does any later replay. If issuance fails (e.g. `409 api_key_limit_exceeded`), the code stays unconsumed and can be retried until it expires.
- **Device code and token responses are never cacheable.** `HandleDeviceCode` and `HandleDeviceToken` (success and every error) write through `httputil.RespondJSON`, which sets `Cache-Control: no-store`, as RFC 6749 §5.1 requires for responses carrying credentials.
- **User codes exclude ambiguous characters** (0, O, I, L, 1) and use `XXXX-XXXX` format for readability.
- **User cap (`OAuthConfig.MaxUsers`, from `MAX_USERS` at startup; nil = `DefaultMaxUsers`, explicit 0 = block new registrations)** is enforced at login time, not registration. Existing users always pass. Checked in the three OAuth callbacks (via the `config.checkUserEligibility` method); the CLI and device routes need no check because they only serve users who already exist.
- **`ReplaceAPIKey`** semantics (via `ReplaceAPIKey`, or `ConsumeDeviceCodeAndReplaceKey` in the device flow) are used instead of `CreateAPIKey` for CLI/device flows to prevent unbounded key growth when re-authenticating from the same machine.
- **bcrypt cost is 12** (~250ms on modern hardware), balancing security and performance.
- **OIDC endpoints are lazily discovered** on first request and cached on success only. Failures are not cached so temporary IdP outages don't permanently break OIDC.
- **CF-483 demo identity** is the per-user `users.read_only=true` user named by `DEMO_IDENTITY_EMAIL`. Anonymous web visitors on session-aware routes are auto-impersonated as them via a single shared HMAC-derived cookie (one `web_sessions` row total, 100-year expiry). The demo email is rejected by `HandlePasswordLogin` AND all three OAuth callbacks. `HandleCLIAuthorize` and `HandleDeviceVerify` refuse to mint API keys when the resolved session has `read_only=true` even if the demo cookie is presented (B1). `HandleLogout` clears the demo cookie client-side but skips the DB delete so the shared row survives (B2). `FindOrCreateUserByOAuth` refuses to link new OAuth identities onto a read-only user as a store-layer backstop (D2). When `DEMO_IDENTITY_EMAIL` is unset, every demo-mode predicate short-circuits to today's behavior.

## Design Decisions

- **Per-provider OAuth callbacks** -- GitHub, Google, and OIDC each have their own `Handle*Callback` function. The code notes this duplication is intentional: each provider has different quirks (GitHub needs a separate `/user/emails` call for verified email, Google has `verified_email` as a direct field, OIDC uses `email_verified` which can be string or bool). A generic abstraction would be more complex than the duplication.
- **OAuth PKCE (S256) — verifier in a second cookie (r9zn)** -- `setOAuthLoginCookies` generates a PKCE pair via `generatePKCE()` (32 random bytes → base64url verifier; `code_challenge = base64url(SHA256(verifier))`) and stores the verifier in a dedicated HttpOnly+Secure `oauth_verifier` cookie alongside `oauth_state` (same `Path`/`MaxAge=300`/`SameSite=Lax`). Chosen over HMAC-packing the verifier into `oauth_state` or a server-side store: a second short-lived single-use cookie is the simplest browser-bound carrier and needs no key or DB. Each login handler appends `&code_challenge=…&code_challenge_method=S256` to its own auth URL; each callback reads + verifies presence of + clears the verifier cookie (rejecting absent/empty with the same `400 Invalid state parameter` shape) and threads it into the per-provider exchange. Always-on (no config flag): S256 is universally supported by conformant IdPs; a broken IdP surfaces as a token-exchange error. **GitHub caveat:** GitHub accepts the params but its PKCE *enforcement* is not guaranteed — treat it as best-effort until a one-time live wrong-verifier test against a real GitHub OAuth App confirms rejection (manual; tracked in kata `spa4`).
- **`TryAuth` + `Require` pattern** -- Authentication is split into non-rejecting `Try*Auth` functions and rejecting `Require*` middleware. This allows `OptionalAuth` and `RequireSessionOrAPIKey` to compose auth attempts without code duplication.
- **Session cookies over JWTs** -- Sessions are stored in the database with a random session ID in the cookie. This allows server-side session revocation (logout, admin deactivation) without waiting for token expiry.
- **Device code flow** -- Implements a simplified version of RFC 8628 for CLI authentication on headless/remote machines where the browser runs on a different machine. Uses human-readable codes (XXXX-XXXX) instead of long URLs.
- **Email mismatch detection** -- Share invitation links include `?email=recipient@example.com`. If the user logs in with a different email, the mismatch is propagated through cookies and query parameters so the frontend can show a warning.

## Testing

- **Unit tests** -- `auth_test.go` (API key generation/hashing, context helpers), `oauth_test.go` (OAuth config, `idleTimeout` defaulting, CSRF state validation), `oauth_helpers_test.go` (`resolvePostLoginRedirect` table, post-login redirect logic, email mismatch), `oauth_helpers_extra_test.go` (`cookieSecure`, `clearCookie`, `handleCLIRedirect` (prefix-only guard), `oauthHTTPClient`, `setOAuthLoginCookies`, `writeDeviceTokenError`), `oauth_callback_test.go` (callback handler patterns), `oauth_device_test.go` (`HandleDeviceCode` key-name validation), `oauth_inactive_test.go` (`redirectInactiveUser`), `auth_logging_test.go` (structured, secret-free rejection log lines), `demo_test.go` (`DemoSessionCookieID`, `enforceReadOnly`, read-only context round-trip), `demo_xss_test.go` (`RenderDemoIdentityMetaTag` output and attribute escaping), `device_token_eligibility_test.go` (`deviceTokenIneligibleReason`), `device_verify_throttle_test.go` (`attemptLimiter` lockout, eviction, concurrency), `oauth_extract_test.go` (the extracted `validateOAuthCallback` + `checkUserEligibility` shared helpers — e7py), `password_test.go` (package `auth_test`: `HashPassword`, password length policy, bootstrap admin, `HandlePasswordLogin`), `middleware_test.go` (RequireSession, RequireAPIKey, OptionalAuth, RequireSessionOrAPIKey), `localhost_test.go` (localhost URL validation), `oidc_test.go` (OIDC discovery, email_verified parsing), `oidc_http_test.go` (`exchangeOIDCCode` and `getOIDCUser` happy/error paths plus `getOIDCEndpoints` lazy-discovery caching against an `httptest`-backed fake IdP), `oauth_provider_http_test.go` (GitHub/Google token exchange + user fetch against `httptest` fakes, including the primary+verified GitHub email rule; overrides the unexported endpoint vars), `device_html_test.go` (device-page and device-result HTML generators). `oauth_extract_test.go` also covers `redirectUserIneligible`'s error-code mapping.
- **Integration tests** -- use `testutil.SetupTestEnvironment(t)` and live in package `auth_test` (testutil imports `auth`, so in-package tests cannot use it). `export_test.go` exposes the test-only hooks they need (`SetGitHubEndpointsForTest`, `SetGoogleEndpointsForTest`, `SessionAuthResultForTest`, `TrySessionAuthForTest`) without adding exported production API. Files: `auth_integration_test.go` (web sessions, API key validation, user cap), `middleware_integration_test.go` (`RequireSessionOrAPIKey` + `OptionalAuth`: credential precedence, anonymous path, domain allow-list, inactive users, chained read-only gate), `oauth_callback_integration_test.go` (every post-validation branch of the GitHub/Google/OIDC callbacks against fake IdPs), `cli_device_integration_test.go` (`HandleCLIAuthorize`, `HandleDevicePage`, remaining `HandleDeviceToken` branches, and the config idle window on the CLI-authorize and device paths), `password_demo_integration_test.go` (remaining `HandlePasswordLogin` branches, `AutoImpersonateIfDemo`), `device_verify_integration_test.go`, `demo_integration_test.go`, `auth_logging_integration_test.go`.
- Tests that override the package-level endpoint vars must not call `t.Parallel()`. Create test web sessions with UTC expiries (`time.Now().UTC()`): `web_sessions.expires_at` is a timezone-naive `TIMESTAMP` compared against `NOW()`.
- Run with `cd backend && go test ./internal/auth/...` (integration tests need Docker/Orbstack).
- Use `-short` to skip integration tests during development.

## Dependencies

- **`golang.org/x/crypto/bcrypt`** -- password hashing
- **`internal/db`** (and `internal/db/dbauth`, `internal/db/user`) -- database access for sessions, API keys, OAuth identities, device codes
- **`internal/logger`** -- structured logging
- **`internal/clientip`** -- client IP for audit logging on failed auth
- **`internal/httputil`** -- `RespondJSON` for the device-flow JSON responses and the read-only 403 body
- **`internal/models`** -- `User`, `OAuthUserInfo`, `UserStatus` types
- **`internal/validation`** -- email validation, domain restriction, API key name validation
