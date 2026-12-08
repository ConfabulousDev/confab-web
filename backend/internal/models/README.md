# models

Shared domain types and provider identity used across the backend. This is a leaf package with no internal dependencies.

## Files

| File | Role |
|------|------|
| `models.go` | User, auth, and GitHub-link domain structs and string enums |
| `github.go` | `ParseGitHubURL` / `ParsedGitHubURL`: owner, repo and ref from a GitHub PR or commit URL (the one copy of the URL patterns, shared by `api/github_links.go` and the Claude PR-link intake hook in `analytics`) |
| `github_test.go` | Tests for `ParseGitHubURL` |
| `provider.go` | Session provider identity: canonical provider constants, the permanent legacy-alias layer, and normalization helpers |
| `provider_test.go` | Tests for `NormalizeProvider`, `ExpandWithAliases`, `DefaultSyncProvider`, `ProviderDisplayName`, `AllowedProviders` staying in sync with `CanonicalProviders` + `LegacyAliases`, the display-name map covering exactly `CanonicalProviders`, and `CanonicalProviders` equalling the repo-root `testdata/providers.json` (shared with the frontend's `PROVIDER_VALUES` test) |

## Key Types

### User domain

- **`User`** -- Core user record with ID, email, optional name/avatar, status, and timestamps.
- **`UserStatus`** -- String enum: `"active"` or `"inactive"`.
- **`AdminUserStats`** -- Embeds `User` with session count, last API key usage, and last login timestamps. Used by the admin UI.
- **`OAuthProvider`** -- String enum: `"github"`, `"google"`, `"oidc"`.
- **`OAuthUserInfo`** -- User info fetched from an OAuth provider during login.
- **`WebSession`** -- Browser session for OAuth-authenticated users. `UserEmail`, `UserStatus`, `ReadOnly`, and `LastActivityAt` are loaded for tracing, auth checks, read-only enforcement, and the idle timeout, and are never serialized to JSON.
- **`APIKey`** -- An API key record. `KeyHash` is tagged `json:"-"` to prevent exposure.

### GitHub integration

- **`GitHubLinkType`** -- String enum: `"commit"` or `"pull_request"`.
- **`GitHubLinkSource`** -- String enum: `"cli_hook"`, `"manual"`, `"transcript"`.
- **`GitHubLink`** -- A link between a session and a GitHub artifact (commit or PR).
- **`ParseGitHubURL(url string) (*ParsedGitHubURL, error)`** -- Extracts the link type, owner, repo and ref (PR number or commit SHA) from a `github.com` PR or commit URL; any other URL is an error.

### Provider identity (`provider.go`)

- **`ProviderClaudeCode`, `ProviderCodex`, `ProviderOpencode`, `ProviderCursor`** -- Canonical `sessions.session_type` values written for new rows.
- **`DefaultSyncProvider`** -- The provider recorded when sync init omits `provider` (`claude-code`: older CLIs only synced Claude Code). Lets `api/sync.go` stay free of provider literals.
- **`ProviderClaudeCodeLegacy`** -- `"Claude Code"`, the pre-CF-347 form older CLIs wrote. A permanent alias, never backfilled away.
- **`CanonicalProviders`** -- The closed enum exposed at the wire and in filter UIs.
- **`LegacyAliases`** -- Map from non-canonical `session_type` values to canonical ones. To deprecate a provider name, add an entry here.
- **`AllowedProviders`** -- Every `session_type` the analytics pipeline accepts (canonical + aliases), passed as `pq.Array(...)` to `session_type = ANY($N)`.
- **`NormalizeProvider(p string) string`** -- Maps a possibly-legacy value to canonical form at Scan sites. Unknown values pass through unchanged.
- **`ProviderDisplayName(p string) (string, bool)`** -- The human-facing label ("Claude Code", "Codex", "OpenCode", "Cursor") for a provider value, legacy aliases resolved; `ok` is false for unknown values. Used for share-invitation wording (`email`).
- **`ExpandWithAliases(canonical []string) []string`** -- Expands canonical values with their legacy aliases for SQL filter parameters. Returns a non-nil empty slice for empty input.

## How to Extend

### Adding a new provider

1. Add the canonical constant in `provider.go` and append it to both `CanonicalProviders` and `AllowedProviders`, and give it a label in `providerDisplayNames`.
2. Append it to the repo-root `testdata/providers.json` and to the frontend's `PROVIDER_VALUES` (`frontend/src/utils/providers.ts`). `TestCanonicalProvidersMatchSharedFixture` and the frontend `providers.test.ts` fail until all three agree, in the same order.
3. `TestAllowedProvidersInSyncWithCanonicalAndLegacy` catches a constant missing from `AllowedProviders`; `TestRegistryCoversAllowedProviders` (in `internal/analytics`) catches a provider with no analytics adapter, and the compiler requires its `Intake()` (see `analytics/PROVIDER_EXTENSION.md`).

### Adding a new domain type

1. Define the struct in `models.go` with appropriate JSON tags.
2. Use pointer types for optional fields (`*string`, `*time.Time`).
3. Use `json:"-"` for fields that must never be serialized (e.g., secrets, hashes).
4. If the type has a fixed set of values, define a string type and constants (see `UserStatus`, `OAuthProvider`).

## Invariants

- **No internal imports.** This package depends only on the standard library (`database/sql`, `fmt`, `regexp`, `time`). It is a leaf in the dependency graph, importable by any other package without risk of cycles.
- **JSON tags on all serialized fields.** Every struct field that crosses an API boundary has explicit `json` tags, including `omitempty` where appropriate.
- **Sensitive fields excluded from JSON.** `User.IsAdmin`, `APIKey.KeyHash`, and `WebSession.UserEmail`/`UserStatus`/`ReadOnly`/`LastActivityAt` use `json:"-"` to prevent accidental exposure in API responses.
- **`AllowedProviders` = `CanonicalProviders` + keys of `LegacyAliases`.** Hand-written for deterministic order; a test enforces the equality.
- **`CanonicalProviders` = frontend `PROVIDER_VALUES`, in order.** Both are tested against the repo-root `testdata/providers.json`.

## Design Decisions

**Domain structs in one file, provider identity in another.** The struct domain is small enough that one file (`models.go`) is easiest to navigate. Provider identity lives in `provider.go` because it carries logic and its own invariants.

**String enums instead of iota.** `UserStatus`, `OAuthProvider`, `GitHubLinkType`, and `GitHubLinkSource` use string constants that match their database values. This avoids the fragility of integer enums and makes database queries and JSON payloads self-documenting.

## Testing

```bash
go test ./internal/models/...
```

`provider_test.go` covers the provider helpers and `github_test.go` covers `ParseGitHubURL`. `models.go` has no tests because it contains only type definitions and constants.

## Dependencies

**Uses:** (standard library only: `database/sql`, `fmt`, `regexp`, `time`)

**Used by:** `internal/admin`, `internal/analytics`, `internal/api`, `internal/auth`, `internal/db/*`, `internal/testutil`, `internal/validation`
