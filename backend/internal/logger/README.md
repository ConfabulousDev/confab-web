# logger

Process-wide structured JSON logging (`log/slog`) plus a request-scoped logger carried in context.

## Files

| File | Role |
|------|------|
| `logger.go` | Package logger set up in `init` from `LOG_LEVEL`; `Info` / `Warn` / `Error` / `Fatal`; `SetOutputForTest` |
| `context.go` | `Middleware`, `Ctx`, `WithLogger` for the request-scoped logger |
| `logger_test.go` | JSON output, levels, `LOG_LEVEL` parsing, output redirection, `slog.Default` sync |
| `context_test.go` | `Ctx` fallback, `WithLogger` round trip, `Middleware` with and without a request ID |

## Key API

- **`Info` / `Warn` / `Error(msg string, args ...any)`** -- Log through the package logger with slog key/value pairs.
- **`Fatal(msg string, args ...any)`** -- Logs at error level, then `os.Exit(1)`.
- **`Middleware(next http.Handler) http.Handler`** -- Stores `slog.Default()` (plus `req_id` when chi's `RequestID` middleware has set one) in the request context. Must run after `RequestID`.
- **`Ctx(ctx) *slog.Logger`** -- The request-scoped logger, or `slog.Default()` when none is stored.
- **`WithLogger(ctx, *slog.Logger) context.Context`** -- Stores an enriched logger (e.g. with `user_id`) for downstream handlers.
- **`SetOutputForTest(w *os.File) func()`** -- Tests only: redirects output to `w` and returns a restore func.

## Invariants

- **JSON to stdout.** `init` builds a `slog.JSONHandler` on `os.Stdout` and installs it with `slog.SetDefault`, so direct `slog` calls share the same format and level.
- **`LOG_LEVEL`** is `debug`, `info`, `warn`/`warning`, or `error`, case-insensitive. Unset or unknown values mean `info`.
- **Prefer `Ctx(r.Context())` in request paths** so log lines carry `req_id` and any fields added with `WithLogger`.

## Testing

```bash
go test ./internal/logger/...
```

## Dependencies

**Uses:** `github.com/go-chi/chi/v5/middleware` (request ID lookup)

**Used by:** `cmd/server`, `internal/admin`, `internal/analytics`, `internal/api`, `internal/auth`, `internal/db`, `internal/db/dbauth`, `internal/email`, `internal/pricingsource`, `internal/ratelimit`, `internal/updatecheck`
