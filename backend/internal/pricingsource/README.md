# pricingsource

Owns the model price table. There is exactly one source of price data in the
repo: **`pricing.json`** (embedded here via `go:embed`). This package serves
that table — and an optional fresher copy pulled from code.confabulous.dev — to the
frontend (`GET /api/v1/pricing`) and to the analytics cost compute.

Modeled on [`internal/updatecheck`](../updatecheck/): a lazy, TTL-cached,
best-effort fetch that never blocks and always returns a valid document.

## Why

Model prices change often. Baking them into the binary meant a self-hosted
backend had to redeploy to pick up a new price (or a new model in an existing
provider). Now a self-hosted backend pulls the freshest table from
code.confabulous.dev at runtime; only the canonical instance ships the authoritative
`pricing.json`. New providers and new billing *mechanics* still need code.

## Files

| File | Contents |
|------|----------|
| `pricing.json` | The single source of truth: `{ schema_version, updated_at, pricing }`, provider-nested (`claude-code` / `codex` / `opencode` → family → rates, USD per million tokens). Each rate has `input`, `output`, `cacheWrite` (5-minute cache writes), `cacheWrite1h` (1-hour cache writes, 2x input; `0` ⇒ consumers fall back to `cacheWrite`), and `cacheRead`. **Edit this and bump `updated_at` to change a price.** `cacheWrite1h` is additive/optional — do **not** bump `schema_version` for it. |
| `source.go` | `Rate`, `Document`, `Source`; `Embedded()`, `NewSource`, `Config`, `LoadConfig`, `New`, `Effective`, `RefreshInterval`; validation + fetch. |
| `source_test.go` | Freshest-wins, fallback, validation, TTL, and `LoadConfig` tests (map-backed lookup, never the process env). |

## Key exports

- `Embedded() Document` — the compiled-in floor table (validated at `init`; a broken artifact panics at startup).
- `NewSource(embedded, url, refresh)` — testable core. **An empty `url` disables fetching** (never egresses).
- `Config{URL, RefreshInterval}` — the zero value is a disabled source (no egress) on the default TTL.
- `LoadConfig(lookup, forceDisabled) (Config, error)` — pure loader over an `os.LookupEnv`-shaped `lookup` (the package reads no env itself): `PRICING_SOURCE_URL` present-but-empty disables fetching, absent uses the canonical URL; `PRICING_REFRESH_INTERVAL` unset keeps the default, and a set value must be a duration > 0 (`envparse.PositiveDuration`) or the error is returned (`cmd/server` makes it fatal); `forceDisabled` blanks the URL.
- `New(cfg Config) *Source` — `NewSource` over the embedded floor.
- `(*Source).Effective(ctx) Document` — the freshest valid table: a remote document when reachable, valid, and strictly newer than the embedded floor; otherwise the embedded floor (or the last-good remote). Lazy refresh (2h success / 15m failure), keeps last-good, never blocks beyond the request timeout.
- `(*Source).RefreshInterval()` — success TTL, used for the endpoint's `Cache-Control: max-age`.

## Rate conventions

`Rate` is a single flat set of numbers per family (`input`, `output`,
`cacheWrite`, `cacheWrite1h`, `cacheRead`). Real vendor pricing carries
dimensions that shape cannot express, so the table follows fixed conventions.
Read these before adding or repricing a row.

- **Never encode a future price change.** A rate that is scheduled to change,
  and a promotional rate with a known expiry, are both stored as the flat rate
  in effect *today*. Put a calendar reminder to edit the table on the date; do
  not write code that switches price on a timer. We shipped exactly that once —
  a Sonnet 5 increase encoded ahead of time, then cancelled by the vendor, which
  overcharged every Sonnet 5 session by 50% from the day the cutover fired.
  Rates currently promotional: `gemini-3.6/3.7/3.8-flash` ($0.75/$3.75 through
  Dec 31 2026, reverting to $1.50/$7.50 with a $0.15 cache read), and with them
  `gemini-3.5-flash` and `gemini-2.5-pro`, which are served by those models.
  Announced but not stored: from Jan 12 2027 all Gemini 4 models bill cache
  writes at 1.25x input (no cache-write price today, so `cacheWrite` is 0).
- **Context-tiered models take the low/short-context tier.** Every Gemini Pro,
  every Grok model, the OpenAI long-context tiers, and Claude Haiku 5.5 bill
  more above a token threshold (200k for Gemini/Grok, 272k for OpenAI, 100k for
  Haiku 5.5 — where every column is 5x, $0.50/$2.50 against $0.10/$0.50). The
  family key derives from the model name, so nothing in the compute path could
  pick a tier per request.
  The ≤200k / short-context rate is stored, which understates requests above the
  threshold — sharpest on `gpt-6-astra`, whose 1.05M context makes >272k requests
  routine and where the long-context tier is 2x input / 1.5x output, with a
  $25/MTok cache write against the short-context $12.50. Fixing the class needs
  per-turn token accounting; tracked separately.
- **Cache reads are 0.1x base input — except Fable and Mythos 5.1 and 5.2, Opus 5.5,
  Sonnet 5.5, GPT-6.1 Sol, GPT-6.1 Terra, GPT-6.2 Astra, GPT-6.2 Sol, GPT-6.3 Astra
  and all of Gemini 4.** Fable 5.1 and Mythos 5.1 bill
  cache hits at 0.025x ($0.25/MTok against $10 input), as do Fable 5.2 and
  Mythos 5.2 ($0.20/MTok against $8 input); Claude Opus 5.5 bills them at 0.05x
  ($0.20/MTok against $4 input); Claude Sonnet 5.5 bills them at 0.05x
  ($0.10/MTok against $2 input — halved from $0.20 on 2026-10-07, while
  `sonnet-5` stays at 0.1x); OpenAI's `gpt-6.1-sol` bills them at 0.05x
  ($0.10/MTok against $2 input — half of `gpt-6-sol`'s $0.20), and
  `gpt-6.1-terra` likewise ($0.05/MTok against $1 input), as do
  `gpt-6.2-astra` ($0.40/MTok against $8 input — `gpt-6-astra` stays at 0.1x,
  $1.00), `gpt-6.3-astra` (priced like `gpt-6.2-astra`) and `gpt-6.2-sol` ($0.10/MTok against $2
  input). Every `gemini-4-*` row is also 0.05x, while Gemini 3.x and 2.5 stay at
  0.1x. The 5.0
  generation (`fable-5`, `mythos-5`) stays at 0.1x ($1.00). Cache reads
  dominate token volume in agentic sessions, so "normalizing" any exception is
  a silent overcharge: 4x for the 5.1 rows at $1.00 and the 5.2 rows at $0.80, 2x for Opus 5.5 at $0.40
  and for Sonnet 5.5, `gpt-6.1-sol` and `gpt-6.2-sol` at $0.20, `gpt-6.1-terra`
  at $0.10, `gpt-6.2-astra` and `gpt-6.3-astra` at $0.80, and every Gemini 4 row.
  Pinned by tests in `internal/analytics/pricing_test.go`.
- **OpenAI cache writes are 1.25x short-context input on the 5.6 and 6
  families** — the 30-minute retention tier, stored in `cacheWrite`
  (`gpt-6.3-astra` and `gpt-6.2-astra` $10.00, `gpt-6.2-sol` $2.50, `gpt-6-astra` $12.50,
  `gpt-6-cyber` $25.00, `gpt-6.1-sol` $2.50, `gpt-6.1-terra` $1.25,
  `gpt-6-sol` $2.50, `gpt-6-luna` $0.125, `gpt-5.6-sol` $6.25, `gpt-5.6-terra` $2.50,
  `gpt-5.6-luna` $0.25, `gpt-5.6-cyber` $15.625). Older OpenAI families publish
  no cache-write price and stay at 0 pending verification; the `-pro` models
  offer no caching at all, so both cache columns are 0 for them. `cacheWrite1h`
  is 0 on every OpenAI row — OpenAI has no 1-hour tier, and consumers fall back
  to `cacheWrite`. OpenAI's 12-hour retention tier (since 2026-10-20, 2.5x
  input) is not stored: it maps to neither column. The Codex analyzer bills the
  wire's cache-write token count at `cacheWrite`; the rollout carries no
  30m/12h split, so 12-hour writes bill at the 30-minute rate. OpenCode's
  OpenAI fallback still zeroes its cache writes (`1pcr`).
- **DeepSeek is stored at off-peak rates.** DeepSeek bills peak during
  01:00–04:00 and 06:00–10:00 UTC Mon–Fri and half that otherwise — 35 of 168
  hours, so off-peak covers ~79% of wall-clock time and is the better
  single-value estimate. Peak equivalents are exactly 2x: `deepseek-flash`
  $0.30/$1.20 with a $0.006 cache read, `deepseek-v4-pro` $1.32/$3.96 with
  $0.044.
- **Mistral rows carry `cacheRead: 0`.** Mistral advertises cached input at up to
  90% off but publishes no per-model cached rate, so cache hits bill at the full
  input rate. That errs high, never low.
- **Gemini Flash rows take the text/image/video tier.** Audio input is priced
  higher and the transcript gives us no way to tell the modalities apart.
- **Retired models keep their rows.** Historical sessions still reference them,
  and deleting a key silently reprices those sessions to $0 rather than failing
  loudly.
- **A name the vendor reroutes takes the rate of the model that serves it.** When
  a retired id still works but is served and billed as another model, its row
  carries that model's rate and the two must change together: `gemini-2.5-pro` →
  `gemini-3.8-flash`, `gemini-3.7-flash` → `gemini-3.8-flash`, `gemini-3.5-flash`
  → `gemini-3.6-flash`, `gemini-2.5-flash` → `gemini-3.5-flash-lite`,
  `gemini-4-argon` → `gemini-4-carbon`, `deepseek-v4-flash` and
  `deepseek-v4-flash-vision-exp` → `deepseek-flash`. The cost is that a recompute
  of a session from before the reroute uses the new rate. A retired id that no
  longer works keeps its last rate.
- **Keys must match the wire string byte for byte.** For non-Claude, non-OpenAI
  names `getModelFamily` passes the model id straight through, so a key that
  misspells the vendor's API model id is invisible: no error, no distinct
  warning, the model just stays unpriced at $0. Use the exact API model id from
  vendor docs (`mistral-medium-3504`, not `mistral-medium-3.5`). After adding
  rows, check `GET /api/v1/admin/unpriced-models` — anything still listed there
  is a spelling mismatch, not a missing price.

## Invariants

- **No app-layer deps.** Imports only `internal/logger`; must not import `internal/analytics` or `internal/api`. It is app-agnostic: it reads only the `PRICING_*` env vars and takes a `forceDisabled` bool — it does **not** know about `ENABLE_SAAS_FOOTER` (the composition roots pass that in).
- **Freshest-wins, whole-document swap, no merge.** A remote table is adopted only when strictly newer (`updated_at`) than embedded; ties and older remotes keep embedded. Remote can only ever move a backend forward.
- **Tolerant reader.** Unknown JSON fields are dropped; a `schema_version` higher than `maxSchemaVersion` (0) is rejected → embedded. Invalid (malformed, empty, negative/non-finite rate) → embedded/last-good.
- **Never blocks the data path.** Fetch failures fall back; the embedded floor is always valid.

## Wiring

- **API server** (`internal/api`): `cmd/server` (`loadPricingConfig`) puts `LoadConfig(os.LookupEnv, saas)` on `api.Config.Pricing`; `NewServer` builds `New(cfg.Pricing)` and serves `Effective()` on `/api/v1/pricing`.
- **Worker** (`cmd/server`): constructs `New(loadPricingConfig(lookup))` (the same loader), calls `analytics.SetActivePricing(Effective(ctx))` at the top of each precompute cycle so new cards cost out at the freshest prices.
- **code.confabulous.dev** runs as SaaS → fetch disabled → serves its own embedded table (the root); it never fetches from itself.

## Config

| Env var | Default | Description |
|---------|---------|-------------|
| `PRICING_SOURCE_URL` | `https://code.confabulous.dev/api/v1/pricing` | Where to pull the freshest table. Set to empty (`""`) to disable fetching and serve the embedded table only (air-gapped). |
| `PRICING_REFRESH_INTERVAL` | `2h` | Success-cache TTL (Go duration > 0 with a unit; an invalid value stops startup). Failures are retried after 15m. |
