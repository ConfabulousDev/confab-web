# validation

Input validation and sanitization utilities for field length limits, email format checks, and domain restrictions.

## Files

| File | Role |
|------|------|
| `input.go` | Field length constants (matching DB constraints), filter/search query limits, validation functions, `TruncateToByteLimit`, provider validator (`models.CanonicalProviders`), `git_info` remotes validator, Codex/Cursor metadata validators |
| `input_test.go` | Tests for `ValidateExternalID`, `ValidateHostname`, `ValidateUsername`, `ValidateProvider`, `ValidateCodexRolloutMetadata` (incl. self-parent across UUID spellings), `ValidateGitInfo`, `TruncateToByteLimit`, the shared single-field length validators (at-max / over-max / exact error text), `ValidateFilterValues`, `ValidateSearchQuery` |
| `email.go` | Email format validation, domain allowlist checking, email normalization, and domain list validation |
| `email_test.go` | Tests for email format validation, domain allowlist logic, `NormalizeEmail`, and domain list validation |

## Key API

### Email validation (`email.go`)

- **`IsValidEmail(email string) bool`** -- Validates email format using a regex that requires a TLD. Also rejects consecutive dots in the local part and enforces a 254-character maximum.
- **`NormalizeEmail(email string) string`** -- Lowercases and trims whitespace.
- **`IsAllowedEmailDomain(email string, allowedDomains []string) bool`** -- Checks if the email's domain is in the allowed list. Returns `true` if the list is empty (no restriction). Performs exact, case-insensitive domain match (no subdomain matching).
- **`ValidateDomainList(domains []string) error`** -- Validates that each domain entry has correct format with a TLD. Returns an error describing the first invalid entry.

### Field validation (`input.go`)

Each function returns `nil` if valid, or an error describing the violation:

- **`ValidateExternalID(externalID string) error`** -- Checks non-empty, length between 1-512, and valid UTF-8.
- **`ValidateCWD(cwd string) error`** -- Max 8192 bytes.
- **`ValidateTranscriptPath(path string) error`** -- Max 8192 bytes.
- **`ValidateSyncFileName(fileName string) error`** -- Max 512 bytes.
- **`ValidateSummary(summary string) error`** -- Max 2048 bytes.
- **`ValidateFirstUserMessage(msg string) error`** -- Max 8192 bytes.
- **`ValidateAPIKeyName(name string) error`** -- Max 255 bytes.
- **`ValidateHostname(hostname string) error`** -- Max 255 bytes.
- **`ValidateUsername(username string) error`** -- Max 255 bytes.
- **`ValidateCursorModel(model string) error`** -- Cursor sync-chunk `metadata.model`; max 255 bytes (`MaxCursorModelLength`). Empty is valid.
- **`ValidateFilterValues(name string, values []string) error`** -- Session-list/Trends filter params: at most `MaxFilterCount` (50) values, each at most `FilterMaxLen` (512) bytes.
- **`ValidateSearchQuery(q string) error`** -- Max `MaxSearchQueryLen` (1024) bytes.
- **`ValidateGitInfo(gitInfo []byte) error`** -- CF-494 wire caps on `git_info.remotes` (max `MaxGitRemotesCount` entries; each needs a `name` and a `fetch_url` or `push_url`; per-field length caps) and `tracking_remote`. Empty or unparseable JSON is tolerated (returns nil).
- **`ValidateProvider(provider string) error`** -- Strict exact-match against `models.CanonicalProviders` (`"claude-code"`, `"codex"`, `"opencode"`, `"cursor"`). No trimming, no case folding. An empty string is rejected — the HTTP handler is responsible for defaulting a missing API field to `ProviderClaudeCode` before calling.
- **`ValidateCodexRolloutMetadata(m CodexRolloutMetadata) error`** -- The `codex_rollout` sub-block of `POST /api/v1/sync/chunk`. `CodexRolloutMetadata` has the same field names and types as `api.SyncCodexRolloutMetadata` (without JSON tags), so the handler passes `validation.CodexRolloutMetadata(*cr)` and a field added to one struct but not the other fails to compile. `thread_uuid` is required and must parse as a UUID; `parent_thread_uuid` is optional (nil = root), but an empty string, an unparseable value, or the same UUID as `thread_uuid` is rejected. The self-parent check compares parsed `uuid.UUID` values, not strings, so case, unhyphenated, braced and URN spellings of one UUID count as equal. `rollout_path` is required, and every field has a `MaxCodex*Length` byte cap.

### Truncation (`input.go`)

- **`TruncateToByteLimit(s string, limit int) string`** -- Clips `s` to at most `limit` bytes, backing off to a rune boundary so the result stays valid UTF-8. Returns `s` unchanged when it already fits or when `limit <= 0`. For **server-derived** values that must fit a column rather than be rejected (e.g. the codex `first_user_message` derived in `internal/api/sync.go`) — client-supplied input is still refused outright by the `Validate*` functions.

### Provider validation (`input.go`)

`ValidateProvider(p string) error` accepts only values in `models.CanonicalProviders` (`"claude-code"`, `"codex"`, `"opencode"`, `"cursor"`). Legacy DB display forms like `"Claude Code"` are NOT accepted at the wire; they exist only at the persistence layer and are translated by `models.NormalizeProvider`. Canonical constants and the aliasing layer live in `internal/models/provider.go`.

### Field size constants (`input.go`)

All `Max*Length` constants match `VARCHAR` column widths: the session/sync/API-key ones in migrations 000010 and 000011, `MaxCodex*Length` in 000044 (`codex_rollouts`), `MaxCursorModelLength` in 000055 (`cursor_session_meta`). The CF-494 `git_info` caps (`MaxGitRemotesCount`, `MaxRemote*Length`, `MaxTrackingRemoteLength`) and the filter/search limits are wire-only (JSONB / query params), not column widths. These are the source of truth for field size limits.

## How to Extend

### Adding a new field validation

1. Add a `Max*Length` constant in `input.go` matching the DB column constraint.
2. Write a `Validate*` function following the existing pattern (check `len(s) > Max*Length`, return descriptive error).
3. Call the validation function from the relevant API handler or sync endpoint.

## Invariants

- **Constants match database constraints.** The `Max*Length` constants must stay in sync with the `VARCHAR` sizes in the database migrations. The comment in `input.go` references migrations 000010 and 000011.
- **Email normalization is consistent.** `NormalizeEmail` is used by `admin`, `auth`, and `cmd/server` to ensure case-insensitive email comparison everywhere.
- **Domain matching is exact.** `IsAllowedEmailDomain` does not match subdomains. `example.com` does not match `sub.example.com`.

## Design Decisions

**Validation returns errors, not booleans.** Validation functions return descriptive `error` values so callers can pass them directly to HTTP error responses without constructing their own messages. The exception is `IsValidEmail` and `IsAllowedEmailDomain` which return booleans because the caller typically constructs a custom error message.

**Byte-length validation, not rune-length.** Length checks use `len(s)` (byte count) because PostgreSQL `VARCHAR(n)` counts characters but the Go-side check is conservative -- byte count is always >= character count for UTF-8 strings. The shared error text (`errMaxLength`) therefore says `<field> exceeds maximum length of N bytes`. The CLI and frontend never match on it.

## Testing

```bash
go test ./internal/validation/...
```

Tests cover every exported validator: email format (valid/invalid addresses, edge cases), domain allowlist logic, `NormalizeEmail`, domain list validation, the field-length validators, filter/search limits, provider, `git_info`, Codex rollout metadata, and `TruncateToByteLimit`.

## Dependencies

**Uses:** `internal/models` (canonical provider list), `github.com/google/uuid` (Codex thread UUID parsing), and the standard library

**Used by:** `internal/admin`, `internal/analytics`, `internal/api`, `internal/api/sync`, `internal/auth`, `internal/storage`, `cmd/server`
