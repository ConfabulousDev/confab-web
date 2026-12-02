# httputil

JSON response helpers shared by the HTTP handler packages.

## Files

| File | Role |
|------|------|
| `response.go` | `RespondJSON` and `RespondError` |
| `response_test.go` | Tests for headers, status, body shape, `nil` data, and an unencodable value |

## Key API

- **`RespondJSON(w, status int, data any)`** -- Sets `Content-Type: application/json` and `Cache-Control: no-store`, writes `status`, then JSON-encodes `data` (a trailing newline follows, as with `json.Encoder`).
- **`RespondError(w, status int, message string)`** -- `RespondJSON` with the body `{"error": message}`.

## Invariants

- **Every JSON response is `no-store`.** Handlers that need a cacheable response must write it themselves.
- **The error body shape is `{"error": "<message>"}`** (exactly one key; asserted in `response_test.go`). Clients parse this field, so changing it is an API change (`backend/API.md`).
- **Encode errors are not surfaced.** Headers and status are already written when encoding fails, so there is nothing useful to return; the body is left empty.

## Testing

```bash
go test ./internal/httputil/...
```

## Dependencies

**Uses:** (standard library only)

**Used by:** `internal/api`, `internal/admin`, `internal/auth`
