# cmd/server

Entry point for the Confab backend. The same binary serves two roles depending on `os.Args[1]`:

| Invocation | Role | What runs |
|---|---|---|
| `server` | HTTP API | `main()` in `main.go` — wires up DB, S3, email, auth, and serves the API on `PORT`. |
| `server worker` | Background precompute worker | `runWorker()` in `worker.go` — polls for stale sessions and recomputes analytics. |

```bash
# API server
go run ./cmd/server

# Background worker
go run ./cmd/server worker
```

This package is intentionally thin. Request handlers live in [`internal/api`](../../internal/api), and precompute logic lives in [`internal/analytics`](../../internal/analytics).

## Configuration

Every env var, its default and which process reads it is documented once, on the docs site: [configuration reference](https://code-docs.confabulous.dev/self-hosting/configuration/) (source: [`docs/src/content/docs/self-hosting/configuration.md`](../../../docs/src/content/docs/self-hosting/configuration.md)). This section keeps only the behaviour a contributor needs that the catalogue doesn't spell out.

- **Who reads what.** `main()` reads the server set through `loadConfig` (including `ENABLE_PPROF` as `Config.PprofEnabled`; pprof starts on `127.0.0.1:6060` only after the config loads). `main()` hands `server worker` to `runWorker()` before any of that; the worker reads only DB, S3, smart recap, worker and pricing vars (`loadWorkerConfig`, `loadPrecomputeConfig`, `loadStalenessThresholds`); it never reads `FRONTEND_URL`, auth or `ENABLE_PPROF`. Shared loaders: `loadDBOptions` (`DB_CONN_MAX_IDLE_TIME`), `loadS3Config`, `loadPricingConfig` and `analytics.LoadSmartRecapConfig` (one lock timeout, `analytics.SmartRecapLockTimeoutSecs`, for the card lock both processes contend on). `LOG_LEVEL` is read by `internal/logger` in both.
- **Required set.** The server exits via `logFatal("missing required env var", …)` without `CSRF_SECRET_KEY` (also ≥ 32 chars), `DATABASE_URL`, `FRONTEND_URL` (trailing slashes stripped once, stored on `auth.OAuthConfig.FrontendURL`; only slashes is fatal) or `ALLOWED_ORIGINS` (a `*` entry is fatal: credentials are allowed, so origins must be explicit). It exits with `no authentication method configured` unless password auth or one fully configured OAuth/OIDC provider is on. A partially configured provider logs one WARN naming the missing vars (`warnPartialProvider`) and stays disabled. The worker requires `DATABASE_URL` and `WORKER_MAX_SESSIONS`.
- **One parse rule for every numeric and duration var** (server and worker, `env.go` over `internal/envparse`): unset keeps the default; a set-but-invalid value (unparseable, below its minimum, or a duration without a unit) is fatal at startup via `logFatal("invalid env var", "var", …, "value", …, "want", …)`. The staleness vars are `WORKER_REGULAR_*` / `WORKER_RECAP_*` plus five suffixes, built by `loadStalenessThresholds`; an invalid one is fatal naming the prefixed var.
- **Startup safety guard (`security_guard.go`).** `INSECURE_DEV_MODE=true` relaxes cookie/HSTS requirements for local HTTP dev (a warning is logged). `loadConfig` refuses to start when **production intent** is detected (`INSECURE_DEV_MODE` is not `true`, *or* `FRONTEND_URL` is `https://…`) *and* `CSRF_SECRET_KEY` or `ADMIN_BOOTSTRAP_PASSWORD` is one of the well-known values shipped in `docker-compose.yml` / `.env.example`. Local eval (`INSECURE_DEV_MODE=true` plus an `http://localhost` URL) is unaffected. The known-default sets and the `insecureDefaultReason` predicate live in `security_guard.go`.
- **`CSRF_SECRET_KEY` is not a CSRF key.** `api.SetupRoutes` passes it to the `filippo.io/csrf/gorilla` shim, which ignores its auth key (CSRF is Fetch Metadata/Origin based). Its real uses: the ≥ 32-char check, the guard above, and the HMAC key for the demo shared-session cookie (`auth.DemoSessionCookieID`).
- **`ENABLE_SAAS_FOOTER` couples three things.** Besides the footer and legal pages, it disables the GitHub-release update check (`api.NewServer`) and forces the pricing fetch off in both processes (`loadPricingConfig` passes it to `pricingsource.LoadConfig` as `forceDisabled`), because the managed instance is the price source.
- **Adding a var.** Read it in the loader for the process that uses it (never `os.Getenv` in `internal/`; `internal/envguard_test.go` enforces it), add a `testEnv`-based test, then add the row to the docs-site page and the relevant `.env.example`.

## Precompute failure quarantine (6kbe)

Every worker bucket goes through `processSessions`, which tracks each attempt per (session, bucket) in `session_precompute_failures` through the `precomputeFailureTracker` interface (`*analytics.Store` in production):

- Before an attempt: `ClaimAttempt` sets `in_progress_since`.
- After it: success → `RecordSuccess` (deletes the row, resetting the count); `ErrQuotaExceeded` or a canceled ctx (shutdown) → `ReleaseAttempt` (not counted); any other error → `RecordFailure`.
- Panics: `runRecovered` recovers a panic in one session's `process` call, logs it with the stack, and turns it into an ordinary failure (`last_error` is `precompute <label> panicked: <value>`), so the cycle continues. Goroutines that `process` spawns are not covered.
- After `analytics.QuarantineAfterAttempts` (5) consecutive failures, the session is quarantined: that bucket's `Find*` query excludes it in SQL, so it no longer fills `LIMIT`. The worker logs one WARN, `session quarantined from precompute`, with `session_id`, `bucket`, `attempts` and `last_error`. There is no backoff before that: one attempt per cycle, about 2.5h at the default 30m poll.
- Crashes: `runWorker` calls `sweepCrashedAttempts` once before the first cycle, which counts every claim still open as a failed attempt (the previous process died mid-attempt: OOM, hard kill, or a panic outside `runRecovered`). This stops a session that crashes the worker from being picked first after every Fly restart. It relies on the worker being a **single process** (`fly.toml` runs one `worker` machine); a second concurrent worker would have its in-flight claims counted as crashes.
- Bookkeeping is best-effort: its writes use a context detached from shutdown with a 5s timeout, and an error is logged and never aborts the cycle. Dry-run writes nothing.
- Release paths: the admin **Precompute Failures** tab (`/admin/precompute-failures`, per row or **Release all**, both audited), or a successful on-view compute (`GET /sessions/{id}/analytics` releases `regular_cards` and `smart_recap`). `search_index` and `session_title` have no on-view path. There is no time-based expiry.
- A global outage (S3, DB or LLM down for 2.5h+) can quarantine many sessions at once. Recover with **Release all** once it is fixed.

## Where to extend

- Adding a new API endpoint: handler in [`internal/api`](../../internal/api); register in `SetupRoutes`; document in [`backend/API.md`](../../API.md).
- Adding analytics cards: follow `/add-session-card` skill — touches `internal/analytics`, migrations, and the frontend.
- Adding a new worker bucket: add its `Find*` and process methods to `precomputerAPI` in `worker.go` (and to the `fakePrecomputer` in tests), then add one `bucketSpec` row to `Worker.buckets()` (bucket constant, log label, dry-run message, limit, find, process, pacing). `runOnce` loops over the rows, so nothing else in the worker changes. The bucket also needs its own `analytics.Bucket*` constant (add it to `precomputeBuckets`, and the frontend's bucket labels) whose `notQuarantinedClause` goes in the new `Find*` query. Current buckets: 1 regular cards, 2 smart recap, 3 search index, 4 session title recompute (`FindTitleRecomputeSessions` / `RecomputeSessionTitle`, nbrd).
- Cycle log keys are derived from the bucket constant: `found stale sessions` carries `<bucket>_found`, `precomputation cycle complete` carries `<bucket>_processed` and `<bucket>_errors`, and the dry-run summary carries `would_process_<bucket>` (for example `regular_cards_found`, `search_index_errors`). A failed `Find*` logs `failed to find stale sessions` with a `bucket` key.

## Tests

Unit-only (`go test -short` skips integration tests elsewhere; `cmd/server` has no integration tests of its own):

```bash
go test ./cmd/server/...
```

`logFatal` (in `main.go`) is a test seam over `logger.Fatal` so the validation branches are reachable without `os.Exit(1)`. Tests serialize on `logFatal` — do not parallelize.

**Config loading.** This package is the only place that reads the environment (packages under `internal/` take typed config; `internal/envguard_test.go` enforces it). Every loader takes a `lookupFunc` (`os.LookupEnv`-shaped): `loadConfig`, `loadDBOptions`, `loadS3Config`, `loadWorkerConfig`, `loadPrecomputeConfig`, `loadStalenessThresholds`. `main` and `runWorker` pass `os.LookupEnv`; tests pass a map-backed `testEnv` (`testhelpers_test.go`), so they never touch the process environment and need no list of keys to clear. `loadConfig` returns `Config`, including `API` (the `api.Config` for `api.NewServer`, with `ALLOWED_ORIGINS` parsed once via `api.ParseAllowedOrigins` and `SHARE_DAILY_QUOTA` / smart recap errors fatal here), `DB` (`db.Options`), and the bootstrap/super-admin values `main` uses.
