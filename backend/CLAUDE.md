# Backend Development Notes

## What belongs in this file

Backend conventions Claude would get wrong by default — commands, sync rules, backend-only invariants. For architecture see `README.md`; for the package index see `internal/README.md`; for per-package conventions read the package README. Add to this file only when the rule is (a) backend-wide, (b) non-obvious from reading the code, and (c) Claude would get it wrong without the instruction.

## Running tests

Full tests (final verification — requires Docker/Orbstack):

```bash
go test ./...
```

Unit-only iteration:

```bash
go test -short ./...
```

Sharded (parallel package-at-a-time; CI's `backend-integration` matrix):

```bash
./scripts/list-test-packages.sh
# then one `go test <pkg>` per line, parallelized
```

It lists every package with tests (`./...`, including `./cmd/server`). CI also runs `go test -short ./...` in `backend-unit`.

Integration tests use `testutil.SetupTestEnvironment(t)` for a containerized Postgres + MinIO.

Golden wire fixtures (`internal/analytics/testdata/analytics_response/`, `internal/db/testdata/sessions_list_response/`) are written by Go tests with `-update` (for example `go test ./internal/db -run TestSessionListResult_Golden -update`) and parsed by `frontend/src/schemas/api.test.ts` with the real Zod schemas. Regenerate only for an intended wire change, then run the frontend tests too: a Go-only green run does not prove the frontend still parses the payload.

## Formatting

CI runs `make fmt-check` (gofmt + `go fix -diff`) in the `backend-unit` job. Run `make fmt` before pushing. When bumping the Go version (`go.mod` + `ci.yml` together), also run `make fmt`: new toolchains add modernizers that the gate will flag.

## Code intelligence (Go LSP)

If the Go LSP is available, use it when it helps — go-to-definition, find-references, and hover types beat grep for cross-file symbol and type work. Skip it when a plain read or grep is quicker.

## When adding a field to a shared DB struct

Adding a column to `db.SessionDetail`, `db.SessionListItem`, or any struct loaded from SQL in more than one place:

1. Update the shared column list (`db.SessionDetailColumns` / `sessionSelectCols` / `db.UserColumns`) AND the shared Scan-target helper (`db.SessionDetailScanTargets` / `scanSessionListItems` / `db.UserScanTargets`) — both in one edit, since their order must match.
2. Grep for every other Scan into the struct (`grep -rn 'db.SessionDetail{' .`, `grep -rn 'models.User{\|var user models.User' .`). Confirm each goes through the shared helpers, not a hand-rolled column list.
3. Where the field reaches JSON, add a wire-level assertion in the relevant `*_http_integration_test.go`: read the new field off the JSON response and check its value. Where it never does (for example `models.User.IsAdmin`, `json:"-"`), add a db-level test on every loader instead (`testutil.AssertUserMatchesRow` compares a returned `models.User` to its row). Subset-of-columns drift is invisible to type checks; these tests are the cheapest reliable guard.
4. If the new field has provider/legacy/canonical normalization (like `Provider`), include each variant in the test table.
5. For `db.SessionListItem` / `db.SessionListResult`: populate the field in `goldenFullSessionList` (`internal/db/session_list_golden_test.go`; a reflection check fails until you do) and regenerate the golden with `-update`. The frontend parses that golden with its Zod schema.

This rule exists because Go's `database/sql` silently allows Scan over a subset of columns. A parallel column list is one ghost-field bug waiting to happen.

## Updating model pricing

Prices live in **one** place: `internal/pricingsource/pricing.json` (provider-nested, embedded via `go:embed`). To add or reprice a model, edit that file and bump its `updated_at`. There is no second table to keep in sync — the backend cost compute and the frontend both read from it.

The backend serves the effective table at `GET /api/v1/pricing` and refreshes it from code.confabulous.dev at runtime, so self-hosters pick up new prices without a redeploy (see `internal/pricingsource/README.md`). Read `internal/analytics/README.md` before adding an OpenAI entry — its billing conventions (cached_input as subset, reasoning_output as subset) differ from Anthropic's. Cache writes are not free across the board: the 5.6 and 6 families bill them at 1.25x short-context input, while older families publish no price and stay at 0. The Codex analyzer bills the rollout's cache-write count (a subset of input) at that rate; OpenCode's openai fallback still zeroes cache writes (`1pcr`).

Anthropic prices: https://www.anthropic.com/pricing
OpenAI prices: https://developers.openai.com/api/docs/pricing

## Finding dead code

- `staticcheck ./...` — unused unexported code (functions, types, vars, constants).
- `deadcode -test ./...` — whole-program reachability from `main()` and tests.

Neither catches unused **exported** identifiers.

## Vulnerability scanning

CI runs `govulncheck ./cmd/server` as a required check (the `govulncheck` job in
`.github/workflows/ci.yml`). It scans only the production binary's import graph,
so test-only advisories (e.g. testcontainers' Moby chain) don't block the gate.
Run it locally before pushing: `govulncheck ./cmd/server` from `backend/`. Most
stdlib findings are cleared by a Go patch bump — update the `go` directive in
`go.mod` and the `go-version` fields in `ci.yml` together.
