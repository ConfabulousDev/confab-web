# envparse

The one parse rule for numeric and duration environment values (caxj). Every function takes the variable's name and its raw value and reads no environment itself (packages under `internal/` never do; see `internal/envguard_test.go`).

## Rule

- An empty value means unset and returns the caller's default.
- A set value that does not parse, or is out of range, returns an `*Error` naming the variable (`Key`), the raw value (`Value`) and the expected form (`Want`). Callers treat it as fatal at startup. Nothing falls back to the default silently.
- Durations use Go syntax and need a unit (`30s`, `90m`, `48h`). There is no `d` unit.

## Files

| File | Contents |
|---|---|
| `envparse.go` | `Error`, `Int(key, raw, def, min)`, `Float(key, raw, def, min, max)` (rejects NaN/Inf), `Duration(key, raw, def, min)` (`>= min`), `PositiveDuration(key, raw, def)` (`> 0`). |
| `envparse_test.go` | Table tests: empty → default, valid values, unparseable / below-minimum / unit-less values → `*Error` naming the var and value. |

## Callers

- `cmd/server/env.go` — `envInt` / `envFloat` / `envDuration` / `envPositiveDuration` wrap these and turn an `*Error` into `logFatal("invalid env var", "var", …, "value", …, "want", …)`. Every numeric/duration server and worker var goes through them.
- `analytics.LoadSmartRecapConfig` — `SMART_RECAP_QUOTA_LIMIT` and the `SMART_RECAP_MAX_*_TOKENS` caps (`Int`, min 0).
- `pricingsource.LoadConfig` — `PRICING_REFRESH_INTERVAL` (`PositiveDuration`).

Adding a numeric or duration env var: parse it with one of these (through the `cmd/server` wrappers, or return the error from a pure loader). Never hand-roll `strconv`/`time.ParseDuration` with a silent fallback.
