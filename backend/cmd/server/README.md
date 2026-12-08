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

## Server env vars

### Auth — at least one method must be enabled (otherwise the server refuses to start)
| Var | Purpose |
|---|---|
| `AUTH_PASSWORD_ENABLED` | `"true"` enables password auth. Bootstraps an admin on first start if no users exist. |
| `GITHUB_CLIENT_ID` / `GITHUB_CLIENT_SECRET` / `GITHUB_REDIRECT_URL` | All three required to enable GitHub OAuth. |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` / `GOOGLE_REDIRECT_URL` | All three required to enable Google OAuth. |
| `OIDC_ISSUER_URL` / `OIDC_CLIENT_ID` / `OIDC_CLIENT_SECRET` / `OIDC_REDIRECT_URL` | All four required to enable generic OIDC (Okta, Auth0, Azure AD, Keycloak, …). |
| `OIDC_DISPLAY_NAME` | Optional label shown on the SSO button. Defaults to `"SSO"`. |
| `ALLOWED_EMAIL_DOMAINS` | Comma-separated list (e.g. `acme.com,acme.co.uk`). Whitespace and case are normalized. Invalid entries, or a non-empty value with no domains (e.g. `,` or spaces), fail loudly at startup. |
| `OAUTH_AUTO_LINK_EMAIL` | `"true"` auto-links a first-time OAuth login to an existing account with the same email. Off by default (cm4f). |
| `DEMO_IDENTITY_EMAIL` | Optional read-only demo identity (CF-483). Trimmed and lowercased; an invalid address fails startup. `main()` provisions it via `auth.BootstrapDemoIdentity`. |
| `SUPER_ADMIN_EMAILS` | Comma-separated env super-admins. Parsed once at startup by `admin.ParseSuperAdminEmails`; malformed entries are logged as warnings, not fatal. |

### Required
| Var | Default | Purpose |
|---|---|---|
| `CSRF_SECRET_KEY` | (required, ≥ 32 chars) | Required server secret, despite the name not a CSRF token key: `api.SetupRoutes` passes it to the `filippo.io/csrf/gorilla` shim, which ignores its auth key (CSRF is Fetch Metadata/Origin based). Its real uses: the ≥ 32-char startup check, the insecure-default guard below, and the HMAC key for the demo shared-session cookie (`auth.DemoSessionCookieID`). |
| `DATABASE_URL` | (required) | Postgres DSN. |
| `FRONTEND_URL` | (required) | Public origin of the frontend, used in emails, CORS and the absolute `og:image` URL. `loadConfig` strips trailing slashes once and stores the result on `auth.OAuthConfig.FrontendURL` (it no longer writes it back to the environment); the api server, email service and security guard all use that value. A value of only slashes is fatal. |
| `ALLOWED_ORIGINS` | (required) | Comma-separated CORS allow-list. A `*` entry fails startup (credentials are allowed, so origins must be explicit). |

### Startup safety guard (`security_guard.go`)

`INSECURE_DEV_MODE=true` relaxes cookie/HSTS requirements for local HTTP dev (a
warning is logged). To stop an operator from accidentally exposing an instance
that still uses the public template defaults, `loadConfig` refuses to start when
**production intent** is detected — `INSECURE_DEV_MODE` is not `true`, *or*
`FRONTEND_URL` is `https://…` — *and* `CSRF_SECRET_KEY` or
`ADMIN_BOOTSTRAP_PASSWORD` is one of the well-known values shipped in
`docker-compose.yml` / `.env.example`. Local eval (`INSECURE_DEV_MODE=true` + an
`http://localhost` URL) is unaffected. The known-default sets and the
`insecureDefaultReason` predicate live in `security_guard.go`.

### Networking / HTTP
| Var | Default | Purpose |
|---|---|---|
| `PORT` | `8080` | HTTP listen port. |
| `HTTP_READ_TIMEOUT` | `30s` | Server read timeout. |
| `HTTP_WRITE_TIMEOUT` | `30s` | Server write timeout. |

**One parse rule for every numeric and duration var** (server and worker, `env.go` over `internal/envparse`): unset keeps the default; a set-but-invalid value (unparseable, below its minimum, or a duration without a unit) is fatal at startup via `logFatal("invalid env var", "var", …, "value", …, "want", …)`. Minimums: `PORT` ≥ 1; `HTTP_*_TIMEOUT`, `SESSION_IDLE_TIMEOUT`, `PRICING_REFRESH_INTERVAL` > 0; `EMAIL_RATE_LIMIT_PER_HOUR`, `MAX_USERS`, `SHARE_DAILY_QUOTA` ≥ 0; `DB_CONN_MAX_IDLE_TIME` ≥ 0. A partially configured GitHub/Google/OIDC provider logs one WARN naming the missing vars (`warnPartialProvider`, 0gz5) and stays disabled.

### Email (optional — both must be set to enable)
| Var | Default | Purpose |
|---|---|---|
| `RESEND_API_KEY` | (off) | Resend API key. |
| `EMAIL_FROM_ADDRESS` | (off) | Sender address. |
| `EMAIL_FROM_NAME` | `Confabulous Code` | Sender display name. |
| `EMAIL_RATE_LIMIT_PER_HOUR` | `100` | Per-user hourly cap. |

### Storage (S3 / MinIO — all required)
| Var | Default | Purpose |
|---|---|---|
| `S3_ENDPOINT` | (required) | S3-compatible endpoint. |
| `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY` | (required) | Credentials. |
| `BUCKET_NAME` | (required) | Bucket name. |
| `S3_USE_SSL` | `true` | Set to literal `"false"` to disable TLS (MinIO local dev). Any other value keeps SSL on. |

### Feature flags
| Var | Purpose |
|---|---|
| `SHARE_ALL_SESSIONS_TO_AUTHENTICATED` | `"true"` makes every session visible to all signed-in users. On-prem use. |
| `ENABLE_SHARE_CREATION` | `"true"` enables share-link creation (gated in `internal/api`); `main()` logs it at startup. |
| `SHARE_DAILY_QUOTA` | Per-user cap on shares created in a rolling 24h window (default `100`). The share-creation endpoint returns 429 once exceeded; `0` disables the cap. Invalid/negative values fail startup. |
| `ENABLE_SAAS_FOOTER` | SaaS-only UI toggle. `ENABLE_SAAS_FOOTER=true` also disables the GitHub-release update check (SaaS users can't self-upgrade). |
| `DISABLE_UPDATE_CHECK` | `"true"` suppresses the in-product "Update available" badge by skipping the periodic GitHub release fetch. Useful for air-gapped deployments. |
| `ENABLE_PPROF` | `"true"` exposes `pprof` on `127.0.0.1:6060` (use `fly proxy 6060:6060`). |

### Observability
| Var | Purpose |
|---|---|
| `LOG_LEVEL` | `debug` / `info` / `warn` / `error`. Default `info`. Read by `internal/logger`; output is always JSON. |

## Worker env vars

| Var | Default | Purpose |
|---|---|---|
| `WORKER_MAX_SESSIONS` | (required) | Max sessions to scan per cycle for regular cards, smart recap, and session title recompute (each bucket separately). |
| `WORKER_MAX_SEARCH_INDEX_SESSIONS` | `200` | Max sessions to scan per cycle for search index; an integer ≥ 1 (else fatal). |
| `WORKER_POLL_INTERVAL` | `30m` | Cycle interval; must be a duration > 0 (else fatal). |
| `WORKER_DRY_RUN` | (off) | `"true"` or `"1"` logs intended work without doing it. Case-sensitive. |
| `WORKER_SHARE_RETENTION` | `720h` (30d) | Each cycle, hard-delete shares expired longer than this. Go duration units only (`h`/`m`/`s` — not `30d`); must be > 0 (else fatal). Skipped in dry-run. |
| `DATABASE_URL`, S3 vars | (required) | Same as server. |

### Smart recap (LLM-backed)
| Var | Default | Purpose |
|---|---|---|
| `SMART_RECAP_ENABLED` | (off) | `"true"` enables. Disabled with a startup warning naming the missing var if the active provider's API key or `SMART_RECAP_MODEL` is missing. |
| `SMART_RECAP_LLM_PROVIDER` | `anthropic` | `anthropic` or `openai`. Any other value is fatal at startup (even when smart recap is disabled). Loaded with the other smart recap vars by `analytics.LoadSmartRecapConfig`, shared with the API server (one lock timeout, `analytics.SmartRecapLockTimeoutSecs`, for the card lock both contend on). |
| `ANTHROPIC_API_KEY` / `OPENAI_API_KEY` / `SMART_RECAP_MODEL` | (off) | The active provider's key plus the model are required to actually enable. |
| `SMART_RECAP_QUOTA_LIMIT` | unlimited | Per-user-per-month cap. `0` = unlimited. Negative or non-integer fails loudly. |
| `SMART_RECAP_MAX_OUTPUT_TOKENS` | `1000` | Output token cap. `0` or unset means the default (`analytics.DefaultMaxOutputTokens`); negative or non-integer is fatal. |
| `SMART_RECAP_MAX_TRANSCRIPT_TOKENS` | `50000` | Input transcript token cap. `0` or unset means the default (`analytics.DefaultMaxTranscriptTokens`); negative or non-integer is fatal. |

### Staleness thresholds — `WORKER_REGULAR_*` for regular cards, `WORKER_RECAP_*` for smart recap

Each prefix supports the same five suffixes. Unset values use the per-bucket defaults from `analytics.DefaultRegularCardsThresholds()` / `analytics.DefaultSmartRecapThresholds()`. Out-of-range or unparseable values are fatal at startup, naming the prefixed var.

| Suffix | Type | Purpose |
|---|---|---|
| `_THRESHOLD_PCT` | float in [0, 1] | Percentage growth to consider stale. |
| `_BASE_MIN_LINES` | int ≥ 0 | Absolute minimum line gap. |
| `_BASE_MIN_TIME` | duration ≥ 0 | Absolute minimum elapsed time. |
| `_MIN_INITIAL_LINES` | int ≥ 0 | Lines required before any first compute. |
| `_MIN_SESSION_AGE` | duration ≥ 0 | After this age, compute even with few lines. |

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
