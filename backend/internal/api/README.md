# api

HTTP API layer for Confab. Defines all routes, middleware, and request handlers using the chi router.

## Files

| File | Role |
|------|------|
| `server.go` | `Config` (everything `NewServer` needs from the environment, built once by `cmd/server`; the package reads no env vars), `Server` struct, `NewServer(db, storage, cfg Config, email, build)`, `ParseAllowedOrigins` / `ParseTrustedProxyHeaders` (pure parsers `cmd/server` calls once), `SetupRoutes` (full route tree), middleware chain, body size limits, timeout constants, `respondJSON`/`respondError`/`respondStorageError`/`respondOwnershipError` (owner-only lookup sentinels → 404 `Session not found` / 403 `Access denied`)/`requireUserID` helpers, handler prologue helpers `sessionIDParam` (the `{id}` URL param; empty → 400 `Invalid session ID`; no UUID-format check, so a malformed id still reaches the store and 404s) and `decodeJSON` (request body; any decode error → 400 `Invalid request body`), SPA static file serving (`serveSPA` pre-processes `index.html` once at startup: it rewrites the relative `og:image`/`twitter:image` `content="/og-image.png"` to the absolute `cfg.OAuth.FrontendURL` (already trailing-slash-free from `loadConfig`) + `/og-image.png` when it is set, and (CF-483) injects `<meta name="confab-demo-identity" content="…">` when `oauthConfig.DemoIdentityEmail` is set; serves `/theme-init.js` with `Cache-Control: no-cache`), security headers (one CSP constant for both modes, `script-src 'self'` with no `'unsafe-inline'`; HSTS unless `cfg.InsecureDevMode`), www redirect (plain `http` only in dev mode), CSRF setup (the filippo.io shim ignores the auth key; `cfg.OAuth.CSRFSecretKey` is passed only for API compatibility). Dev mode is passed into both middlewares once at `SetupRoutes`, never read per request. `auth`'s read-only gate (`enforceReadOnly`, CF-483) is chained inside each auth middleware (`RequireAPIKey`/`RequireSession`/`RequireSessionOrAPIKey`/`OptionalAuth`) rather than mounted at `/api/v1` root, so it always runs AFTER user resolution. |
| `sync.go` | Sync write endpoints for CLI uploads: `POST /api/v1/sync/init`, `POST /api/v1/sync/chunk`, `POST /api/v1/sync/event`, `PATCH /api/v1/sessions/{external_id}/summary`. `handleSyncChunk` is a short orchestrator: decode, `validateSyncChunk` (request-shape 400s), ownership, the codex_rollout gate (after ownership, so another user's session gets 403, not 400), `checkChunkContinuity` (contiguous `first_line`, soft chunk cap), `scanChunkLines`, S3 upload, `chunkMetadataUpdate` → `UpdateSyncFileState`, then `persistChunkSidecars` (best-effort PR-link inserts, the codex rollout and cursor model upserts). Per-provider behaviour comes from `analytics.ProviderFor(provider).Intake()` (an `analytics.IntakeSpec`: line timestamps, first-message derivation and normalization, PR links, the codex_rollout and cursor model sidecar flags); `intakeFor` turns it into a `chunkIntake` by applying the protocol gates (line hooks on `transcript` chunks only, first-message derivation on chunk 1 only and only when the CLI sent none) and wrapping line timestamps in `clampFutureTimestamp`. A `ProviderFor` miss is a 500 (init already validated the provider). The file has no provider literals: `TestSyncGoHasNoProviderLiterals` enforces it, and init defaults a missing `provider` to `models.DefaultSyncProvider`; codex sessions also accept `agent` files (CF-389 subagent rollouts). `clampFutureTimestamp` drops timestamps more than 48h in the future. |
| `sync_read.go` | `GET /api/v1/sessions/{id}/sync/file`: incremental file reads with `line_offset` (absolute line numbers; the merged lines are streamed via `storage.WriteMergedLines` through `newFlushWriter`, never materialized) and self-healing chunk counts. `scaledDownloadTimeout` / `downloadChunksScaled` (the per-chunk scaled download budget plus write-deadline extension) live here and are shared with `external.go`'s files/download |
| `sessions_view.go` | Session view endpoints: `GET /api/v1/sessions` (paginated list with server-side filtering), `GET /api/v1/sessions/owned` (e6e0: API-key listing of the caller's own sessions for `confab list`, registered in the external API group; `provider`/`since`/`cursor`/`limit` params, advertised by the `session_list` capability), `GET /api/v1/sessions/{id}` (canonical access), `GET /api/v1/sessions/by-external-id/{external_id}` (lookup), `PATCH /api/v1/sessions/{id}/title` (custom title) |
| `analytics.go` | Analytics endpoints: `GET /api/v1/sessions/{id}/analytics` (cached card computation with smart recap LLM generation), `POST /api/v1/sessions/{id}/analytics/smart-recap/regenerate` (owner-only). CF-403 unified dispatch through the provider registry: every code path that previously branched on `session.session_type` now resolves `analytics.ProviderFor(provider)` and calls the `SessionProvider` interface (`sp.Parse → sp.ComputeCards → sp.PrepareTranscript`). Smart recap generation is shared by the GET first-view path (`attachOrGenerateSmartRecap`) and the regenerate endpoint through `generateSmartRecap`: lock precheck, `buildRecapInput` (one provider lookup → `Parse` → `PrepareTranscript`, with `GenerateInput.ClearMessageIDs` from the provider), `SmartRecapGenerator.Generate`, and release of the worker's `smart_recap` quarantine. It reports a held lock and a missing transcript as the sentinels `errRecapLockHeld` / `errRecapNoTranscript`; each caller keeps its own auth, quota gating (`recapquota.Quota.Exceeded`) and response mapping (GET: silent skip or card error; regenerate: 409 / 500). GET caching (5m68): cards valid at the current line count are served as-is; cards that `Cards.ServableStale` accepts (all present at current versions, only `UpToLine` lagging) are served stale, and a background refresh starts only when the oldest card is older than `analyticsRefreshCooldown` (2 min); anything else (first view, version bump, missing card) waits on the compute. The compute (`analyticsComputer`) is detached from the request (`context.WithoutCancel`, 5-minute `analyticsComputeTimeout`), deduped per session through the package-level `singleflight.Group`, recovers its own panics (DoChan would otherwise re-panic and crash the process), refuses to cache a compute that hit its deadline (it may be partial), and persists with a fresh `DatabaseTimeout` context created after compute. Smart recap builds its transcript lazily inside `attachOrGenerateSmartRecap`, only when a first-time generation runs. `SetAnalyticsComputeHookForTest` / `SetAnalyticsRefreshCooldownForTest` are exported seams for `api/analytics/analytics_cache_http_integration_test.go`. `TestAnalyticsGoHasNoProviderLiterals` source-scans the file and fails if provider literals or Codex-specific helpers leak back in. |
| `transcript_assembly.go` | Claude-style transcript assembly helpers used only by the condensed-transcript endpoint (`external.go::handleCondensedTranscript`): `classifySessionFiles`, `downloadMainFromFiles`, `agentInfosFromFiles`, `newAPIAgentDownloader`. Kept separate from `analytics.go` so the unified analytics dispatch stays free of these provider-shaped helpers. |
| `trends.go` | `GET /api/v1/trends` -- aggregated analytics across sessions for the authenticated user, with date range, repo, AI provider (CF-424: `?provider=` reuses `parseProviders` from `sessions_view.go`), owner (CF-495 `?owner=`), and model-family (2hh1 `?model=`, parsed/validated like `?owner=` — comma-separated, lowercased, 50-cap; session-level, AND-combined with provider) filtering. `?repos=`, `?include_no_repo=` and `?provider=` go through `parseSessionFilterParams`, shared with `org_analytics.go` (`validation.ValidateFilterValues`: 50-value cap and per-value length on repos and providers). `?top_n=` (h7xe) bounds the Costliest Sessions card; normalized to the {10,25,50} allowlist by the analytics layer. |
| `org_analytics.go` | `GET /api/v1/org/analytics` -- per-user aggregated analytics across all users. Supports `?provider=`, `?repos=`, `?include_no_repo=` filters, parsed by the same `parseSessionFilterParams` as trends. Feature-flagged via `ENABLE_ORG_ANALYTICS`. |
| `org_repos.go` | `GET /api/v1/org/repos` -- org-wide DISTINCT repo list for the date range, sorted, deduped across users; the query is `analytics.Store.ListOrgRepos`. Drives the OrgFilters repo dropdown. Feature-flagged via `ENABLE_ORG_ANALYTICS`, same privacy model as `/org/analytics`. |
| `shares.go` | Share endpoints: `POST /api/v1/sessions/{id}/share`, `GET /api/v1/sessions/{id}/shares`, `GET /api/v1/shares`, `DELETE /api/v1/shares/{shareID}`. Handles recipient validation, email invitations, share URL construction, and two abuse guards (CF-429): a per-user daily share-creation quota (`Config.ShareDailyQuota` from `SHARE_DAILY_QUOTA`, default `DefaultShareDailyQuota` = 100, parsed and validated in `cmd/server`) and an upfront email-batch rate-limit check, both returning 429 before any row is created |
| `keys.go` | API key management: `POST /api/v1/keys`, `GET /api/v1/keys`, `DELETE /api/v1/keys/{id}` |
| `user.go` | `GET /api/v1/me` -- returns authenticated user info with onboarding status (`has_own_sessions`, `has_api_keys`) |
| `deletes.go` | `DELETE /api/v1/sessions/{id}` -- deletes session from S3 and database (owner-only) |
| `github_links.go` | GitHub link CRUD: `POST /api/v1/sessions/{id}/github-links`, `GET /api/v1/sessions/{id}/github-links`, `DELETE /api/v1/sessions/{id}/github-links/{linkID}`. URLs are parsed with `models.ParseGitHubURL`; transcript PR-link extraction is the Claude provider's `Intake().PRLink` hook in `analytics` |
| `external.go` | External API endpoints (API key auth + dedicated rate limiter): condensed transcript (`GET /sessions/{id}/condensed-transcript`), session file list (`GET /sessions/{id}/files`), session file download (`GET /sessions/{id}/files/download`, streamed like sync/file, with the same scaled download timeout via `downloadChunksScaled`). Each `Server` method holds its whole handler; there are no separate `serveX` helpers. |
| `access.go` | `checkCanonicalAccess`, `requireCanonicalRead`, `respondCanonicalAccessError`, and `viewerAdminCheck` (lazy, per-request admin lookup handed to `db/access`) -- shared canonical access control logic (CF-132) used by session detail, sync file read, analytics, the GitHub-links list, and the external read endpoints |
| `auth_config.go` | `GET /api/v1/auth/config` -- public endpoint returning enabled auth providers (password first, then `auth.EnabledOAuthProviders` in its fixed github/google/oidc order), feature flags, and a `version` object (current build, latest GitHub release, `update_available`, `update_severity`). Holds the `updateStatusChecker` interface so tests can inject a canned `updatecheck.Status` without GitHub round-trips |
| `version.go` | `GET /api/v1/version` -- public, dependency-free build-info endpoint (no DB / update-checker / network). Returns `version` (or `"dev"`), `go_version`, and optional `commit` / `build_time`. Defines the `BuildInfo` type passed into `NewServer` and stored on `Server.buildInfo` |
| `client_errors.go` | `POST /api/v1/client-errors` -- accepts frontend error reports for server-side logging/observability |
| `flush_writer.go` | `newFlushWriter` -- `io.Writer` over a `ResponseWriter` that flushes (through `flyLogger` to the response compressor) about every 1MB (`syncFileFlushBytes`); used by the streamed transcript reads |
| `compression.go` | `decompressMiddleware` -- handles zstd decompression of request bodies from CLI uploads |
| `content_type.go` | `validateContentType` middleware -- enforces `application/json` Content-Type on POST/PUT/PATCH requests within `/api/v1` |
| `flylogger.go` | `flyLogger` middleware and `parseCLIUserAgent` -- structured HTTP request logging with client IP, user ID, Fly.io region, CLI version, and 4xx error body capture |
| `templates/` | `delete_account.html` (the `/help/delete-account` page), embedded into `deleteAccountHelpTmpl` via `go:embed`. |
| `fetch_metadata.go` | `crossOriginGuard` -- Fetch-Metadata (`Sec-Fetch-Site`) + `Origin` cross-origin check wrapping `/auth/cli/authorize` and `/auth/device/verify`, which sit outside the CSRF group. Unlike the CSRF library it does NOT exempt safe methods, so the state-changing GET (`cli/authorize`) is covered; trusts `Config.AllowedOrigins` (from `ParseAllowedOrigins`) (full origins with scheme, matched verbatim against `Origin`); fails closed when neither header is present (56mw). |

## Key Types

- **`Server`** -- holds all dependencies (DB, S3 storage, OAuth config, email service, rate limiters, feature flags). Created by `NewServer`, routes configured by `SetupRoutes`. `Close` stops the six rate limiters' cleanup goroutines; call it after the HTTP server shuts down (`cmd/server` does, and test servers do via `t.Cleanup`).
- **`canonicalAccessResult`** -- result of `checkCanonicalAccess`: viewer identity, access type (owner/recipient/system/public/admin/none), and session detail.
- **`Server.smartRecap`** -- `Config.SmartRecap`, the `analytics.SmartRecapConfig` that `cmd/server` loads once at startup (fatal there on an invalid provider or quota; `api` never exits). Passed to `HandleGetSessionAnalytics` and `HandleRegenerateSmartRecap`; its `Enabled` (flag + key + model) is what `/api/v1/auth/config` reports as `features.smart_recap_enabled`.
- **Request/Response types** -- `SyncInitRequest`, `SyncChunkRequest`, `SyncEventRequest`, `CreateShareRequest`, `CreateAPIKeyRequest`, etc. Each handler file defines its own request/response structs.

## How to Extend

### Adding a new endpoint

1. **Create or edit the handler file.** Group related handlers in one file (e.g., `shares.go` for all share endpoints). Define request/response structs at the top.

2. **Write the handler function.** Follow the pattern: `func HandleFoo(database *db.DB) http.HandlerFunc` (closure that captures dependencies). Inside:
   - Extract user ID with `requireUserID(w, r)`
   - Read a session `{id}` with `sessionIDParam(w, r)` (other URL params: `chi.URLParam`)
   - Decode a JSON body with `decodeJSON(w, r, &req)`
   - Create a timeout context: `ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)`
   - Call the appropriate DB store
   - Use `respondJSON(w, status, data)` or `respondError(w, status, msg)`

3. **Register the route in `SetupRoutes`** (`server.go`). Place it in the correct auth group:
   - `auth.RequireAPIKey` group -- for CLI endpoints (no CSRF)
   - `csrfMiddleware` + `auth.RequireSession` group -- for web dashboard endpoints
   - `csrfWhenSession` + `auth.RequireSessionOrAPIKey` group -- for endpoints used by both CLI and web
   - `auth.OptionalAuth` group -- for endpoints supporting unauthenticated access (public shares)
   - External API group (`auth.RequireAPIKey` + `externalReadLimiter`) -- for machine-consumable endpoints (condensed transcript)
   - `/auth` group (`ratelimit.Middleware(s.authLimiter)`) -- for every top-level `/auth/*` login, logout and device-flow route

4. **Body size limit.** GET/HEAD/DELETE routes need nothing: the router-level `limitBodyForMethods` middleware caps them at `MaxBodyXS`. A POST/PUT/PATCH route **must** wrap its handler in `withMaxBody` with the appropriate size constant (`MaxBodyXS` through `MaxBodyXL`); nothing enforces this, and an unwrapped one is uncapped.

5. **Add tests** -- integration tests go in `*_http_integration_test.go` files using `testutil.SetupTestEnvironment(t)`.

### Adding a new middleware

Add it to the middleware chain in `SetupRoutes`. Order matters -- see the numbered comments in the chain. Global middleware goes at the router level; route-specific middleware goes in the appropriate `r.Group` or `r.Route`.

## Invariants

- **All endpoints have body size limits.** `limitBodyForMethods(MaxBodyXS, GET, HEAD, DELETE)` runs right after CORS, so every GET/HEAD/DELETE (including `/install`, the SPA fallback and unmatched paths) is capped at 2KB. It cannot be raised per route (a nested `MaxBytesReader` only tightens), which is why it covers only bodiless methods. Every POST/PUT/PATCH route sets its own limit with `withMaxBody(limit, handler)`. The t-shirt sizes are: XS (2KB), S (16KB), M (128KB), L (2MB), XL (16MB).
- **All database operations use timeout contexts.** `DatabaseTimeout` (5s) for DB queries, `StorageTimeout` (30s) for S3 operations. Exception: chunk downloads for sync/file and files/download go through `downloadChunksScaled`, which allows `StorageTimeout` + 500ms per chunk (capped at 5 minutes) and extends the response write deadline to match, so `HTTP_WRITE_TIMEOUT` doesn't cut large sessions short. Never pass the raw request context to DB calls. Known exceptions that still do: `handleValidateAPIKey`, `HandleGetTrends`, `HandleGetOrgAnalytics`, `HandleGetOrgRepos`.
- **CSRF protection is applied to all web session routes.** API key routes skip CSRF because the `Authorization` header cannot be set cross-origin without CORS approval. The `csrfWhenSession` wrapper handles hybrid endpoints: it skips CSRF exactly when `auth.BearerToken` reports a Bearer header, the same predicate by which `RequireSessionOrAPIKey`/`OptionalAuth` authenticate a request by its API key alone. A CSRF-exempt request therefore never acts with the session cookie's authority; keep the two on that one helper.
- **Content-Type validation is enforced on all `/api/v1` POST/PUT/PATCH requests.** Must be `application/json`.
- **Auth checks happen in middleware, not handlers.** Handlers assume `auth.GetUserID(ctx)` will work if reached. The exception is `OptionalAuth` routes where handlers check the return value.
- **Canonical access model (CF-132) is the single access control path for session data.** Session read endpoints (detail, sync file, analytics, condensed transcript, file list/download) go through `checkCanonicalAccess`, which checks owner > recipient > system > public > admin > none. Admin access is read-only because write handlers do their own owner checks. `GET /sessions?scope=all` is the admin list counterpart (403 for non-admins).
- **JSON responses always use `respondJSON`** which sets `Content-Type: application/json` and `Cache-Control: no-store`. It delegates to `httputil.RespondJSON` (shared with `admin`), so the two packages cannot drift.
- **Errors use `respondError`** which returns `{"error": "message"}` format (delegates to `httputil.RespondError`).
- **Rate limiting is layered.** Global limiter (100 req/s) applies to all requests. Every `/auth/*` route sits in one route group behind a stricter limiter (1 req/s burst 30, per client IP), which runs before the route's own `crossOriginGuard`. Uploads are rate-limited per user ID (not IP). Validation, client error, and external read endpoints have their own limiters.
- **Compression is Brotli-preferred, gzip-fallback.** Both at level 5. Applied globally via middleware.

## Design Decisions

- **chi router** -- chosen for its lightweight middleware chain, URL parameter extraction, and route grouping. No framework magic.
- **Handler closures over methods** -- most handlers are `func HandleFoo(db *db.DB) http.HandlerFunc` rather than `Server` methods. This allows passing only the dependencies each handler needs. `Server` methods (`s.handleFoo`) are used when a handler needs several `Server` fields: sync, the external file and condensed-transcript reads, and a few small endpoints (health, version, capabilities, pricing, `/auth/config`, `/auth/validate`). The analytics handlers (`HandleGetSessionAnalytics`, `HandleRegenerateSmartRecap`) are closures too.
- **OAuth routes come from the provider table** (in `internal/auth`, mounted here) -- `SetupRoutes` registers `GET` login and callback routes for each entry of `auth.EnabledOAuthProviders(cfg)` inside the rate-limited `/auth` group, and `/auth/config` lists the same entries after password. Adding a provider is one table entry in `auth/providers.go`; nothing here changes. Each provider keeps its own exchange and fetch, and all three callbacks share one post-login tail (`auth.completeOAuthLogin`).
- **Server-rendered HTML pages use `html/template`** -- the account deletion help page (`templates/delete_account.html`, `deleteAccountHelpTmpl` in `server.go`) and the device verification pages (`internal/auth/templates/`) are `go:embed`-ed `.html` files parsed once at init, so the binary stays self-contained. Every interpolated value is escaped for its context: here `Config.SupportEmail` in the `mailto:` href and link text (p0gh). The API-key-limit page (`apiKeyLimitPageTmpl` in `internal/auth/cli_authorize.go`) is an inline `html/template` const. New pages follow the same rule: never build HTML with `fmt.Sprintf`.
- **Smart recap lock-based concurrency** -- LLM generation uses a database lock row to prevent concurrent generation for the same session, with configurable timeout for stale lock recovery.
- **Streamed transcript reads (x4ry)** -- `sync/file` and `files/download` download every chunk first (so storage errors and the merge line-limit check via `storage.ValidateMerge` still return clean 404/500s), then send headers and stream the merged lines with `storage.WriteMergedLines`. The Brotli encoder buffers about 3x its input until flushed, so the stream goes through `newFlushWriter`, which flushes about every 1MB. A write error after the headers is only logged at Warn. Any new handler that writes a multi-MB body should do the same instead of a single `w.Write`.
- **Self-healing chunk counts** -- the sync file read endpoint corrects stale DB chunk counts by comparing against actual S3 object counts on full reads.

## Testing

- **Unit tests** -- `*_test.go` files in this package for pure logic (compression, CSRF, auth config, SPA index injection, CSP headers, body size limits, PR-link extraction, filter / date-range parsing, error-response mapping, condensed-transcript helpers, etc.). These tests need access to unexported helpers (`extractPRLinkFromLine`, `extractRepoName`, `sanitizeContentDispositionFilename`, `truncateTranscriptFromStart`, `decompressMiddleware`, …).
- **Integration tests** -- HTTP integration tests live in per-feature sibling packages under `internal/api/` (one CI shard each — `list-test-packages.sh` discovers them automatically). Each sub-package uses `package <feature>_test` and exercises the router via the shared helper in `apitest`:
  - `apitest/` — exported `apitest.NewServer(t, env, apitest.Options{...})` builds a real test server (production router, DB, MinIO); `apitest.DefaultCSRFSecret` is the CSRF key it configures (the demo tests reuse it to mint demo cookies). `Options` maps onto `api.Config` (`EnableShareCreation`, `OrgAnalytics`, `SmartRecap`, demo and password settings); feature-test helpers that drive smart recap or org analytics through `t.Setenv` translate that env into `Options` themselves (`analytics/setup_test.go`, `org/setup_test.go`). The only non-`_test.go` package here. Replaces a dozen near-identical `setupXxxTestServer` helpers that used to live in this package.
  - `sessionaccess/` — canonical session URL access (CF-132) tests against `api.HandleGetSession`.
  - `sync/` — `POST /api/v1/sync/init`, `/sync/chunk` (metadata, provider, Codex rollout, Cursor, summary / first-user-message derivation, chunk-count tracking, PR-link extraction) and `/sync/event`, `GET /api/v1/sessions/{id}/sync/file` (line offset, self-healing, streamed reads), workflow files, `DELETE /api/v1/sessions/{id}`, `/health`.
  - `sessions/` — `GET /api/v1/sessions` (incl. shared sessions, title recompute), `GET /api/v1/sessions/owned`, `GET /api/v1/sessions/{id}`, title update, by-external-id lookup, admin access, shared-session privacy, storage provider path.
  - `analytics/` — `GET /api/v1/sessions/{id}/analytics` (stale-serve cache, precompute quarantine release, Cursor, Codex / OpenCode / workflow subagent aggregation), smart recap. Reads `../../codex/testdata/*.jsonl`.
  - `demo/` — CF-483 demo-mode tests (auto-impersonate, read-only enforcement, demo cookie).
  - `auth/` — API keys, device code, cross-origin guard on state-changing `/auth/*` routes, GitHub links (HTTP part), shares, `/api/v1/me`.
  - `org/` — `/api/v1/org/analytics`, `/api/v1/org/repos` (incl. repo-root resolution), `/api/v1/trends`.
  - `external/` — external API: condensed transcript, session files, file download.
- Run with `cd backend && go test ./internal/api/...` (needs Docker; see `backend/TEST.md` for `DOCKER_HOST`).
- Use `-short` to skip integration tests during development.
- **Adding a new HTTP integration test:** pick the relevant sub-package (or create one if it's a new feature group), write `package <feature>_test`, and call `apitest.NewServer(t, env, apitest.Options{...})`. Use only the exported `api.*` surface — anything unexported you need is either testable as a unit in this package, or the symbol should be exported (e.g. `MeResponse` is exported precisely so wire tests can decode into it).

## Dependencies

- **`github.com/go-chi/chi/v5`** -- HTTP router and middleware
- **`github.com/go-chi/cors`** -- CORS middleware
- **`filippo.io/csrf/gorilla`** -- CSRF protection
- **`github.com/andybalholm/brotli`** -- Brotli compression encoder
- **`github.com/klauspost/compress/zstd`** -- zstd decompression for CLI uploads
- **`internal/auth`** -- authentication middleware and API key generation
- **`internal/db`** (and sub-packages) -- database access layer
- **`internal/storage`** -- S3 storage for transcript chunks
- **`internal/analytics`** -- analytics computation and caching
- **`internal/recapquota`** -- smart recap per-user quota tracking
- **`internal/models`** -- shared domain types (`User`, `APIKey`, `GitHubLink`, etc.)
- **`internal/ratelimit`** -- rate limiting middleware
- **`internal/logger`** -- structured logging
- **`internal/clientip`** -- client IP extraction
- **`internal/email`** -- share invitation emails
- **`internal/validation`** -- input validation helpers
- **`internal/admin`** -- admin API handlers (mounted at `/api/v1/admin`) and `IsEffectiveAdmin`
- **`internal/codex`** -- `UserMessageFromLine` for deriving a codex session's `first_user_message`
- **`internal/httputil`** -- shared `RespondJSON`/`RespondError`
- **`internal/pricingsource`** -- the model price table served on `/api/v1/pricing`
- **`internal/updatecheck`** -- latest-release status on `/api/v1/auth/config`
- **`golang.org/x/sync/singleflight`** -- per-session dedup of analytics computes
