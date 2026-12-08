# Backend Package Index

Internal packages for the Confab backend server. All packages live under
`backend/internal/` and are not importable by external Go modules.

## Package Index

| Package | Purpose | Change this when... |
|---------|---------|---------------------|
| `admin` | Super-admin handlers (user management, system shares, settings, audit) | Adding admin actions, changing admin authorization rules, adding admin settings |
| `analytics` | Session analytics computation, card storage, trends, search index, smart recaps | Adding analytics cards, changing cost/token calculations, modifying analyzers |
| `anthropic` | HTTP client for the Anthropic Messages API (smart recap vendor) | Changing Anthropic model calls, updating API version |
| `api` | HTTP handlers, routing (chi), middleware wiring, request/response helpers | Adding/changing API endpoints, adjusting rate limits, modifying middleware stack |
| `api/apitest` | Shared HTTP test-server helper (`DefaultCSRFSecret`, server setup) for the `internal/api/<feature>/` integration test packages. A production file only so those packages can import it; nothing in the server binary does | Changing how API integration tests build their server |
| `auth` | Authentication middleware, OAuth flows (GitHub/Google/OIDC), password auth, API key validation | Adding auth providers, changing session/token logic |
| `clientip` | Middleware to extract real client IPs (Fly.io, Cloudflare, nginx) | Supporting new reverse proxy headers |
| `codex` | Parser for OpenAI Codex CLI rollout JSONL — `ParseRollout` returns a normalized `ParsedRollout` (turns, tool calls, token usage, compactions) consumed by analytics | Changing how Codex rollouts are interpreted, adding new event types |
| `db` | Database connection, shared types (`SessionListItem`, `SessionDetail`), error sentinels, helpers | Changing connection pooling, adding shared DB types |
| `db/access` | Session access checks and share CRUD | Changing share permissions, access control rules |
| `db/codex` | Codex rollout sidecar store (`codex_rollouts` table): `UpsertRollout` (write-only; no read API yet). Records the parent-child thread tree without modifying `sessions` | Changing Codex parent-child thread storage, adding sidecar fields |
| `db/cursor` | Cursor session metadata sidecar store (`cursor_session_meta` table): `UpsertModel` persists the model name the CLI sends as `metadata.model` (first non-empty wins) | Changing Cursor per-session metadata storage, adding sidecar fields |
| `db/dbadmincardinvalidations` | Admin card invalidation audit table + smart-recap quota-bypass signal (CF-343); `session_title` target marking + provider filter (nbrd) | Changing card invalidation semantics, audit shape, title candidate predicate |
| `db/dbadminsettings` | Admin settings key-value store (`admin_settings` table) | Adding new admin-configurable settings |
| `db/dbauth` | OAuth accounts, password hashes, web sessions, API keys, device codes | Adding auth storage, changing token/session schema |
| `db/events` | Session event insertion (e.g., sync events) | Adding new event types |
| `db/github` | GitHub link CRUD | Changing GitHub integration storage |
| `db/migrations` | Embedded SQL migration files | Adding schema changes (new tables, columns, indexes) |
| `db/session` | Session CRUD, list/paginate, sync, full-text search | Changing session queries, filters, pagination |
| `db/user` | User CRUD, admin user listing | Changing user schema, adding user fields |
| `envparse` | The one startup parse rule for numeric/duration env values (`Int`, `Float`, `Duration`, `PositiveDuration` → `*envparse.Error` naming the var); pure, reads no env. Used by `cmd/server`, `analytics.LoadSmartRecapConfig` and `pricingsource.LoadConfig` | Changing how config numbers/durations are validated |
| `email` | Email service interface + Resend implementation (share invitations) | Adding email types, changing email provider |
| `httputil` | JSON response helpers shared by `api`, `admin`, and `auth` (`RespondJSON`, `RespondError`) | Adding new shared response/render helpers |
| `logger` | Structured JSON logging (slog), request-scoped context logger | Changing log format, adding log fields |
| `models` | Domain types shared across packages (`User`, `OAuthProvider`) and provider identity (`ProviderClaudeCode`, `ProviderCodex`, `LegacyAliases`, `AllowedProviders`, `NormalizeProvider`, `ExpandWithAliases` in `provider.go`) | Adding domain-wide types, adding/renaming a provider, or registering a permanent legacy alias |
| `openai` | HTTP client for the OpenAI Responses API (smart recap vendor) | Changing OpenAI model calls, request parameters, or structured-output handling |
| `pricingsource` | Owns the model price table: the embedded `pricing.json` (single source of truth) + a lazy, best-effort refresh from code.confabulous.dev with freshest-wins fallback. Serves `/api/v1/pricing`; feeds analytics cost compute | Changing the price data, the document schema, TTLs, the source URL, or the fallback semantics |
| `ratelimit` | Rate limiter interface + in-memory token bucket implementation | Changing rate limit strategies, adding distributed limiter |
| `recapquota` | Per-user monthly smart recap quota tracking | Changing quota rules, billing logic |
| `storage` | MinIO/S3 client, chunk operations (download, merge, parse keys) | Changing object storage, chunk format |
| `testutil` | Test helpers: Docker containers (Postgres/MinIO), test server, fixtures | Adding test infrastructure, changing test patterns |
| `updatecheck` | Lazy GitHub-release fetch + TTL cache; reports whether the running backend is behind the latest release for the in-product "Update available" badge on `/api/v1/auth/config` | Changing the GitHub source, TTLs, semver semantics, or the response shape |
| `validation` | Input validation (email normalization, field size limits, external ID) | Adding validation rules, changing DB constraints |

## Configuration

Packages under `internal/` read no environment variables. `cmd/server` reads the environment once (through an `os.LookupEnv`-shaped lookup) and passes typed config: `auth.OAuthConfig`, `api.Config`, `db.Options`, `pricingsource.Config`, `analytics.SmartRecapConfig`. `envguard_test.go` in this directory fails on any non-test `os.Getenv`/`os.LookupEnv`/`os.Setenv` under `internal/`; its allowlist is `logger` only (`LOG_LEVEL` in `init`).

## Dependency Map

Arrows point from **importer** to **dependency** (production files only; test
files may import anything). Leaf packages at the bottom have no internal
dependencies. `import_graph_test.go` in this directory enforces this map and the
Layering Rules below: its `allowedImports` map is the source of truth and must
match `go list` exactly, so a new edge and a stale entry both fail. When you
add or remove an import edge or a package, update `allowedImports` and this
map in the same change.

```
  api          ─→ admin, auth, analytics, ratelimit, email, storage,
                  db, db/access, db/codex, db/cursor, db/dbauth, db/events,
                  db/github, db/session, db/user, models, recapquota,
                  validation, clientip, httputil, logger, pricingsource,
                  updatecheck

  api/apitest  ─→ api, analytics, auth, testutil  (integration-test helper)

  admin        ─→ analytics, auth, db, db/access, db/dbadmincardinvalidations,
                  db/dbadminsettings, db/dbauth, db/user, models, recapquota,
                  storage, validation, clientip, httputil, logger

  auth         ─→ db, db/dbauth, db/user, models,
                  clientip, httputil, logger, validation

  analytics    ─→ codex, storage, anthropic, openai, db, db/dbadminsettings, recapquota,
                  envparse, logger, models, pricingsource, validation

  ratelimit    ─→ clientip, logger

  validation   ─→ models  (canonical provider list for ValidateProvider)

  storage      ─→ validation, logger  (ValidateProvider for object-key provider segments)

  db           ─→ logger, models  (db.UserScanTargets fills models.User)

  updatecheck  ─→ logger

  pricingsource ─→ envparse, logger

  email        ─→ logger, models  (models.ProviderDisplayName for share-invitation
                                   wording; ERROR log on unknown providers)

  db/access                    ┐
  db/codex                     │
  db/cursor                    │
  db/dbadmincardinvalidations  │
  db/dbadminsettings           ├─→ db (sub-packages do NOT import each other)
  db/dbauth                    │
  db/events                    │
  db/github                    │
  db/session                   │
  db/user                      ┘
    also: models (access, dbadmincardinvalidations, dbauth, github,
          session, user); logger (dbauth)

  Leaf packages (zero internal deps):
    clientip, httputil, logger, models, anthropic, openai,
    recapquota, codex, envparse, db/migrations

  Test-only:
    testutil   ─→ analytics, auth, db, db/migrations, models, storage
```

### Import Aliases

The codebase uses consistent import aliases for `db` sub-packages:

```go
dbsession "github.com/ConfabulousDev/confab-web/internal/db/session"
dbaccess   "github.com/ConfabulousDev/confab-web/internal/db/access"
dbuser     "github.com/ConfabulousDev/confab-web/internal/db/user"
dbgithub   "github.com/ConfabulousDev/confab-web/internal/db/github"
dbevents   "github.com/ConfabulousDev/confab-web/internal/db/events"
dbcodex    "github.com/ConfabulousDev/confab-web/internal/db/codex"
dbcursor   "github.com/ConfabulousDev/confab-web/internal/db/cursor"
// dbauth and dbadminsettings have no alias — the package names already carry the prefix
```

## Data Flow

How a request flows through the system, from HTTP to storage and back:

```
Client (browser / CLI)
  │
  ▼
┌─────────────────────────────────────────────────────┐
│  api.SetupRoutes()  — chi router                    │
│                                                     │
│  Middleware chain (in order):                        │
│  1. Recoverer (panic recovery)                      │
│  2. ClientIP (extract real IP from proxy headers)   │
│  3. RateLimit (reject abusive requests early)       │
│  4. RequestID                                       │
│  5. Logger (request-scoped structured logging)      │
│  6. Redirects + Security headers                    │
│  7. Compression (Brotli / gzip)                     │
│  8. flyLogger                                       │
│  9. CORS                                            │
│  10. CSRF (session-based routes only)               │
│  11. Auth (RequireSession / RequireAPIKey /          │
│          OptionalAuth — per route group)             │
└──────────────────────┬──────────────────────────────┘
                       │
                       ▼
              ┌────────────────┐
              │  HTTP Handler  │  e.g., HandleGetSession
              │   (api pkg)    │
              └───────┬────────┘
                      │
        ┌─────────────┼─────────────┐
        v             v             v
  ┌──────────┐  ┌──────────┐  ┌──────────┐
  │    db    │  │ analytics│  │ storage  │
  │ (SQL)   │  │ (compute)│  │ (S3/MinIO│
  └────┬─────┘  └─────┬────┘  └─────┬────┘
       │              │              │
       v              v              v
   PostgreSQL   Anthropic/OpenAI  MinIO / S3
```

### Key Request Paths

| Path | Handler → Dependencies |
|------|----------------------|
| `GET /api/v1/sessions` | `api` → `auth` → `db/session` (list + paginate) |
| `GET /api/v1/sessions/{id}` | `api` → `auth` (optional) → `db/access` (access check) → `db/session` (detail) |
| `POST /api/v1/sync/chunk` | `api` → `auth` (API key) → `db/session` (upsert) → `storage` (S3 upload) |
| `GET /api/v1/sessions/{id}/analytics` | `api` → `auth` → `db/access` → `analytics` (compute/cache) → `storage` (JSONL download) |
| `GET /auth/github/callback` | `auth` (OAuth) → `db/dbauth` (upsert OAuth account) → `db/user` (find/create user) |
| `GET /api/v1/admin/users` | `api` → `auth` (session) → `admin` (middleware + handlers) → `db/user` |

## Layering Rules

1. **`api` and `admin`** are the top-level HTTP layers. They may import any other package.
2. **`auth`** handles authentication concerns. It imports `db`, `db/dbauth`, `db/user`, `models`, `clientip`, `httputil`, `logger`, `validation`.
3. **`analytics`** handles computation. It imports `storage`, `anthropic`, `openai`, `recapquota` but NOT `api` or `auth`.
4. **`db` sub-packages** (`access`, `codex`, `cursor`, `dbadmincardinvalidations`, `dbadminsettings`, `dbauth`, `events`, `github`, `migrations`, `session`, `user`) may import only `db` root (for the `DB` struct and shared types), `models` and `logger`. They do NOT import each other. Shared knowledge a sub-package needs goes in `db` root (for example the admin invalidation targets in `db/invalidation_targets.go`), not in a higher layer.
5. **Leaf packages** (`logger`, `clientip`, `httputil`, `models`, `anthropic`, `openai`, `recapquota`, `codex`, `envparse`, `db/migrations`) have zero internal dependencies. `storage` imports `validation` and `logger`. `validation` imports `models` for the canonical provider list. `ratelimit` has minimal deps (`clientip`, `logger`); `db` (root) imports `logger` and `models` (the shared `models.User` column list); `updatecheck` imports only `logger`; `pricingsource` imports `envparse` and `logger`; `email` imports `logger` and `models`. None of these, and no `db` sub-package, may import `api`, `auth`, `admin`, or `analytics`.
6. **`testutil`** is test infrastructure. Production code must not import it; the only non-test importer is `api/apitest`, itself a test helper.
7. **No circular imports.** If two packages need to share a type, put it in `db/types.go` or `models/models.go`.

Rules 4, 5 and 6 are checked by `TestImportGraph_LayeringRules` (`import_graph_test.go`) on the real graph of the whole module (including `cmd/server`, which is otherwise unconstrained), independently of `allowedImports`, so re-adding a reversed edge needs a visible rule change in that test, not just a map entry.
