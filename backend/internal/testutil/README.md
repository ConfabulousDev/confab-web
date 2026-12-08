# Integration Test Infrastructure

This package provides infrastructure for running integration tests with **real PostgreSQL and MinIO (S3-compatible) containers** using Docker, and **real HTTP servers** using the production router.

## Prerequisites

- **Docker** must be installed and running
- On macOS with OrbStack, set `DOCKER_HOST` environment variable:
  ```bash
  export DOCKER_HOST=unix://$HOME/.orbstack/run/docker.sock
  ```

## Running Tests

### Run all tests (unit + integration)
```bash
go test ./internal/api/... -v
```

### Run only unit tests (skip integration)
```bash
go test ./internal/api/... -short
```

### Run only HTTP integration tests
```bash
go test ./internal/api/... -v -run "_HTTP_Integration"
```

### Run specific integration test
```bash
go test ./internal/api/... -v -run "TestSyncInit_HTTP_Integration/creates_new"
```

## Coverage

The canonical end-to-end coverage command is:

```bash
make coverage
# or, equivalently:
./scripts/coverage.sh
```

This runs `go test ... -coverprofile=... -coverpkg=./internal/...` one package
at a time, merges the per-package profiles into `backend/coverage.out`, and
prints a per-package coverage table. Running sequentially
avoids a cross-package docker stampede: every integration test starts fresh
Postgres + MinIO containers (see `SetupTestEnvironment`), and `go test ./...`
running many package binaries in parallel can outpace a laptop's docker
daemon and trip the MinIO health probe.

After a run:
- Merged profile: `backend/coverage.out`
- Per-package profiles: `backend/build/coverage/<slug>.cover` (gitignored,
  persist after the run for `go tool cover -html=<file>` inspection)
- Headline total: `go tool cover -func=coverage.out | tail -n 1`
- Per-package table for an existing profile, without running tests:
  `COVERAGE_SUMMARY_ONLY=coverage.out ./scripts/coverage.sh`

The plain `go test` form also works:

```bash
go test ./... -coverprofile=coverage.out -covermode=atomic -coverpkg=./internal/...
```

It is faster on a healthy machine but may occasionally flake under heavy
docker load. If it flakes, use `make coverage`.

Each container start in `SetupTestEnvironment` gets a 20s per-attempt wait
deadline and is retried up to 3 times. A healthy start is ready within a few
seconds; a rare start never becomes ready, so it is terminated and retried
rather than waited out. Each retry is logged as `retrying container start: …`
in the test output. Keep `-coverpkg`: without it
a package is credited only with its own tests, which badly under-reports
packages such as `internal/api` whose HTTP tests live in subpackages.

## Files

| File | Role |
|------|------|
| `containers.go` | `TestEnvironment`, `SetupTestEnvironment` (Postgres 16 + MinIO containers, migrations, test bucket, S3 client), `Cleanup`, `CleanDB`, and the unexported container start policy (`containerStartDeadline`, `containerStartAttempts`, `containerWait`, `startWithRetry`) and wait strategies |
| `containers_test.go` | Unit tests (no Docker) pinning the start policy: the 20s per-attempt deadline that actually applies, 3 attempts, inner wait timeouts equal to that deadline, and `startWithRetry`'s terminate-and-retry behavior |
| `helpers_test.go` | Integration test (Docker) that `CreateTestUser` and `GetUserByEmail` return the full users row, `read_only`/`is_admin` included |
| `migrate.go` | Unexported `runMigrations`: applies the embedded `db/migrations` via golang-migrate. For migration up/down tests: `env.MigrateTo(t, version)` moves the environment's DB to a version through golang-migrate (running down files as needed), and `env.NewDatabaseAtVersion(t, name, version)` returns a sibling database migrated by the real chain to that version, as a reference schema (see `db/migrations/drop_dead_tables_test.go`) |
| `server.go` | `TestServer`, `StartTestServer` (real `http.Server` on a random port; the caller's `auth.OAuthConfig` must set `InsecureDevMode: true` for cookies to round-trip over plain http) |
| `client.go` | `TestClient` (API-key / session-cookie auth, CSRF-friendly `Origin` + `Sec-Fetch-Site` headers, JSON/form helpers), `ParseJSON`, `RequireStatus`, `APIKeyWithRawToken`, `CreateTestAPIKeyWithToken`, `CreateTestWebSessionWithToken` |
| `client_test.go` | Unit tests (no Docker) for `TestClient` request building |
| `helpers.go` | DB/S3 fixture helpers (users, sessions, shares, API keys, device codes, web sessions, GitHub links, search index, tokens_v2 card, transcripts), raw-SQL read-back helpers (`GetUserByEmail`, `AssertUserMatchesRow`, `IsUserAdmin`, `UserSessionIDs`); user rows load through `db.UserColumns`/`db.UserScanTargets`, and `httptest`-recorder helpers |
| `storage.go` | `VerifyFileInS3`, `MinioCredentials`, `TestBucket` |

## Architecture

### Test Infrastructure Components

1. **TestEnvironment** - Manages Docker containers and connections
   - PostgreSQL 16 container
   - MinIO S3-compatible storage container
   - Database connection with migrations applied
   - S3 storage client configured

2. **TestServer** - Real HTTP server with production router
   - Starts server on random available port
   - Full middleware chain (auth, CSRF, rate limiting, compression)
   - Automatic cleanup on test completion

3. **TestClient** - HTTP client with authentication support
   - API key authentication (Bearer token)
   - Session cookie authentication
   - Sets the `Origin` and `Sec-Fetch-Site: same-origin` headers the CSRF middleware checks
   - JSON request/response helpers

4. **Helper Functions** - Create test data and make HTTP requests
   - `CreateTestUser()` - Insert an active user plus a GitHub identity
   - `CreateTestSession()` - Insert session into database (session_type defaults to `'claude-code'`)
   - `CreateTestSessionWithProvider()` - Insert session with explicit `session_type` (e.g. `'codex'`)
   - `CreateTestSessionLegacyClaudeCode()` - Insert session with legacy `'Claude Code'` value, for exercising read-side normalization
   - `CreateTestSessionWithGitInfo()` / `CreateTestSessionWithGitInfoMap()` - Insert session with a `repo_url`-only or caller-supplied `git_info` blob
   - `SetSessionUpstream()` - Rewrite a session's `git_info` so its tracking remote points at an upstream (fork→upstream collapse tests)
   - `CreateTestSessionFull()` (`TestSessionFullOpts`, `TestGitRemote`) - Insert a listable session with git info, summary, first user message and a sync file
   - `CreateTestSyncFile()` - Insert or update a sync file row
   - `CreateTestShare()` / `CreateTestSystemShare()` - Insert a public, recipient-only, or system share
   - `CreateTestAPIKey()` / `CreateTestAPIKeyWithToken()` - Insert an API key by hash, or generate one and return the raw token
   - `CreateTestWebSession()` / `CreateTestWebSessionWithToken()` - Insert a web session (stored hashed, like production), optionally generating the token
   - `CreateTestDeviceCode()` / `AuthorizeTestDeviceCode()` - Device-code flow rows (device code stored hashed)
   - `CreateTestGitHubLink()` - Insert a PR or commit link
   - `CreateTestSearchIndex()` - Upsert a `session_search_index` row with a weight-A tsvector at the current `analytics.SearchIndexVersion`
   - `SeedTokensV2Card()` - Upsert a `session_card_tokens_v2` row (per-model tree) at the current version, for exercising per-model cost aggregation without the analyzer
   - `SetSessionSuggestedTitle()` - Write `sessions.suggested_session_title` directly (what smart recap generation fills in)
   - `SetSessionCustomTitle()` - Write `sessions.custom_title` directly (an owner rename; `''` is stored as-is)
   - `GetUserByEmail()` - Read a user row by exact email; returns nil when absent
   - `AssertUserMatchesRow()` - Fail unless every field of a returned `models.User` equals its `users` row (guards loaders against subset-of-columns ghost fields; 6njv)
   - `IsUserAdmin()` - Read `users.is_admin` (fails the test if the user is missing)
   - `UserSessionIDs()` - List the session IDs a user owns (cascade-delete assertions)
   - `MakeSessionListable()` - Backfill a summary + synced lines onto an already-created session so it passes the `db.ListableSessionPredicate` gate (0407); use for bare `CreateTestSessionWithProvider` sessions that must surface in filter dropdowns
   - `UploadTestChunk()` / `UploadTestTranscript()` / `MinimalTranscript()` - Put transcript chunks in MinIO
   - `VerifyFileInS3()` / `MinioCredentials()` / `TestBucket` - Read back an object, or get the MinIO endpoint, credentials and bucket name
   - `TestGitHubUser()` - Build a GitHub `models.OAuthUserInfo`
   - `AuthenticatedRequest()` / `ParseJSONResponse()` / `AssertStatus()` - `httptest` request/recorder helpers for handler-level tests
   - `ParseJSON()` - Decode JSON response
   - `RequireStatus()` - Check HTTP status code

## Test Patterns

### Environment variables

Set env vars in tests with the standard library's `t.Setenv`. It restores the previous value, or unsets the variable if it was unset before, when the test (or subtest) ends. Don't hand-roll `os.Setenv` with a deferred restore, since that leaks if the test fails before the restore or restores an unset variable as `""`. `t.Setenv` panics in a test that has called `t.Parallel`, so tests that set env must not call `t.Parallel`. To simulate an unset variable read with `os.Getenv`, `t.Setenv(key, "")` is enough. Production packages under `internal/` read no env (config arrives as typed structs), so most tests set struct fields instead; env is only for test helpers that translate it into config. To test set-but-empty versus missing (such as `PRICING_SOURCE_URL`), pass a map-backed lookup to the package's loader (`pricingsource.LoadConfig`) rather than the process env.

### HTTP Integration Tests (Recommended)

HTTP integration tests exercise the full stack including:
- Real HTTP routing
- Middleware (auth, CSRF, rate limiting, compression)
- Request validation
- Response serialization

```go
func TestMyEndpoint_HTTP_Integration(t *testing.T) {
    if testing.Short() {
        t.Skip("Skipping HTTP integration test in short mode")
    }

    env := testutil.SetupTestEnvironment(t)

    t.Run("test case name", func(t *testing.T) {
        env.CleanDB(t)

        // Create test data
        user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
        apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

        // Start server with production router (internal/api/apitest)
        ts := apitest.NewServer(t, env, apitest.Options{})

        // Create authenticated client
        client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

        // Make request
        resp, err := client.Post("/api/v1/endpoint", requestBody)
        if err != nil {
            t.Fatalf("request failed: %v", err)
        }
        defer resp.Body.Close()

        // Assert response
        testutil.RequireStatus(t, resp, http.StatusOK)

        var result ResponseType
        testutil.ParseJSON(t, resp, &result)

        // Verify response data
        if result.Field != expected {
            t.Errorf("expected %v, got %v", expected, result.Field)
        }

        // Verify database state
        var count int
        row := env.DB.QueryRow(env.Ctx, "SELECT COUNT(*) FROM table WHERE ...")
        // ...
    })
}
```

`apitest.NewServer` sets the env vars the router still reads (`CSRF_SECRET_KEY`,
`ALLOWED_ORIGINS`), builds a test `auth.OAuthConfig` (with `FrontendURL`,
`CSRFSecretKey` and `InsecureDevMode: true`, so cookies work over the plain-http
test server), and calls `testutil.StartTestServer` with
`api.NewServer(...).SetupRoutes()`, registering `Server.Close` in `t.Cleanup` so
the rate limiters' cleanup goroutines stop. Tests that need a different setup
(e.g. `internal/admin`'s `setupTestServer`) build their own handler, call
`testutil.StartTestServer` directly, and register `t.Cleanup(apiServer.Close)`
themselves (`testutil` cannot import `api`).

### Authentication Methods

#### API Key Authentication (CLI endpoints)
```go
apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

resp, err := client.Post("/api/v1/sync/init", body)
```

#### Session Cookie Authentication (Web dashboard endpoints)
```go
sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

// Every request carries Origin and Sec-Fetch-Site: same-origin, so CSRF checks pass
resp, err := client.Patch("/api/v1/sessions/"+sessionID+"/title", body)
```

### Lifecycle

```
1. Test starts
   ↓
2. SetupTestEnvironment()
   - Starts PostgreSQL container (~2 seconds)
   - Runs database migrations
   - Starts MinIO container (~1 second)
   - Creates S3 bucket
   ↓
3. For each test case:
   - CleanDB() truncates the core tables (users, sessions, shares, keys, ...) with CASCADE
   - Create test data
   - Start test server (random port)
   - Make HTTP requests
   - Verify response and database state
   - Server auto-cleanup on test completion
   ↓
4. Test ends
   - Cleanup() stops containers
   - Removes volumes
```

## Best Practices

1. **Call `env.CleanDB(t)` at the start of each test case** for isolation
2. **Use HTTP tests for endpoint testing** - they exercise the full middleware chain
3. **Verify both HTTP response AND database state** to ensure correctness
4. **Test error cases** (404s, validation failures, auth failures, etc.)
5. **Keep tests focused** - one test case per scenario
6. **Use appropriate auth for each endpoint**:
   - API key for `/api/v1/sync/*` (CLI endpoints)
   - Session cookie for web dashboard endpoints
   - Session + CSRF for state-changing web endpoints

## Performance

- **Container startup**: ~3 seconds (one-time per test suite)
- **Server startup**: ~10ms per test (random port selection + ready check)
- **Test execution**: ~30-50ms per test case
- **Cleanup**: ~2 seconds (automatic on test completion)

Container startup is cached - subsequent test runs reuse pulled images.

## Troubleshooting

### "Docker not found" error

Ensure Docker is running. For OrbStack users:
```bash
export DOCKER_HOST=unix://$HOME/.orbstack/run/docker.sock
```

### "Container failed to start" error

Check Docker logs:
```bash
docker ps -a
docker logs <container_id>
```

### "CSRF validation failed" error

CSRF is Fetch Metadata/Origin based (no tokens). Send requests through
`testutil.TestClient`, which sets `Origin: http://localhost:3000` and
`Sec-Fetch-Site: same-origin` on every request; a hand-built `http.Request` needs
both headers, and the origin must be one the server trusts (`apitest.NewServer`
allows `http://localhost:3000`):
```go
client := testutil.NewTestClient(t, ts).WithSession(sessionToken)
```

### Slow test startup

First run downloads Docker images (~100MB). Subsequent runs are fast.
