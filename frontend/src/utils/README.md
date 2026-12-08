# utils/

Utility functions for formatting, computation, and data transformation, with no React dependencies (except `index.ts` barrel exports). Mostly pure; the exceptions are listed under Invariants.

## Files

| File | Role |
|------|------|
| `formatting.ts` | Date/time formatting, duration formatting, model name extraction, repo name formatting, count pluralization |
| `tokenStats.ts` | Token cost calculation, runtime pricing table (installed via `setPricingTable` from the backend), per-message cost computation |
| `sessionMeta.ts` | Session duration and date computation from transcript timestamps, shared by the Claude, Codex and Cursor adapters |
| `compactionStats.ts` | Compaction event counting, average compaction time, and response time formatting |
| `highlightSearch.ts` | Search match highlighting in HTML and plain text |
| `renderHighlight.tsx` | React-JSX companion to `highlightSearch.ts`: `renderTextWithHighlight(text, query, isActiveMatch) => ReactNode` for text-node surfaces (command lines, file paths, chips, divider labels) where `dangerouslySetInnerHTML` is overkill. Stays in its own `.tsx` file so plain-text utilities can keep React out of their import graph |
| `sorting.ts` | Generic array sorting by key with type support |
| `dateRange.ts` | Date range types, presets (This Week, Last 30 Days, etc.), URL parsing |
| `git.ts` | Git URL conversion (SSH to HTTPS, branch URLs) |
| `sessionTitle.ts` | `getSessionTitle(session)` — display title: custom → suggested → summary → first user message, skipping null **and** empty strings (mirrors the backend `db.SessionTitleExpr`), else `null`. `getAutoSessionTitle(session)` — the same chain without the custom title (the header's "revert to" title). Callers add their own final fallback (`Session <id8>` in `SessionViewer`/`SessionDetailPage`, `Untitled` in `SessionsPage`) |
| `sessionErrors.ts` | Session error types, messages, icons, and 401 redirect skip list |
| `agentSkillChart.ts` | Agent/skill styling for the Agents & Skills success/error bar charts: `AGENT_SKILL_COLORS`, plus `agentSkillColors(row)` / `agentSkillBadge(row)` for `SuccessErrorBarChart`'s `colorsFor` / `badgeFor` (rows tagged `type: 'skill'` are skills, anything else agents) |
| `chartLabels.ts` | `truncateName` — cap long bar-chart axis labels to "prefix...suffix" form. `truncatedYAxisWidth(labels, minChars)` — px-width for a Recharts YAxis sized off the *truncated* form so one long MCP/agent name can't shove bars off-screen. Pairs with `TruncatedYAxisTick` (Agents & Skills, Tools). `formatToolName` — short axis label for an MCP tool (`mcp__linear-server__create_issue` → `create_issue`; built-ins unchanged). `formatChartDate` / `formatChartTooltipDate` — a wire day (`YYYY-MM-DD`, read as local midnight) as `Jan 8` / `Mon, Jan 8` for daily Trends charts |
| `utils.ts` | Low-level utilities: `stripAnsi`, `isRecord` (runtime guard for plain objects, used wherever an `unknown` needs its fields read without an `as` cast), `formatBytes`, `clampToViewportX` (left edge that keeps a floating box inside the viewport; used by `Tooltip` and `ThreadListDropdown`), `toggleValue(arr, v)` (multi-select toggle: a new array with `v` removed if present, else appended; never mutates; used by the filter dropdowns, `useURLFilters` and admin Session Insights; also exported from the `@/utils` barrel) |
| `markdown.ts` | `renderMarkdownToHtml` — GFM markdown to sanitized HTML via `marked` + `DOMPurify` (global `marked` config with `breaks: true`, ANSI stripped; for transcripts). `renderLegalMarkdown` — the legal documents' renderer: its own `Marked` instance (GFM, no `breaks`), every heading gets a slug `id` from its text (duplicates `-2`, `-3`, …), output through `DOMPurify`; used by `LegalDocPage`. `tryParseAsJson` — if a string is a JSON object/array, return a pretty-printed version (used as the JSON fallback before markdown rendering). Used by `ContentBlock`, the Codex message renderers, `AwaySummary`, and `QueuedCommand` |
| `providers.ts` | CF-416 — `PROVIDER_METADATA` registry (icon, label, brandDisplayName, brandColor, resumeCommand) keyed by `ProviderId` (`'claude-code' \| 'codex' \| 'opencode' \| 'cursor'`). `getProviderMetadata(id)` strict canonical lookup; `getProviderMetadataOrFallback(value, 'claude' \| 'neutral')` codifies the unknown-provider policy in one place. `providerChartColor(value)` is the chart-series fill (brandColor, or a neutral gray for unknown values) shared by the Trends activity/tokens cards and admin Session Insights. `PROVIDER_VALUES`, `providerLabel(value)` preserved for back-compat with surfaces that render arbitrary backend values. `isProviderId(value)` (exact canonical-id guard) and `normalizeProvider(value)` (mirrors backend `NormalizeProvider` for the legacy "Claude Code" form) are the shared copies; `providers/registry.ts` and `contexts/fetchPricing.ts` import them. `providers.test.ts` asserts `PROVIDER_VALUES` equals the repo-root `testdata/providers.json`, which the backend's `models/provider_test.go` asserts against `CanonicalProviders` (order-sensitive). Used by `providerIcon`, `SessionHeader`, `CopyIdDropdown`, `TrendsTopSessionsCard`, `FilterChipsBar`, `HomePage` |
| `externalLinks.ts` | CF-571 — canonical external URLs surfaced from inside the app: `DOCS_URL` (docs site) and `GITHUB_ISSUES_URL` (issue tracker). Point at the hosted project on every deployment, including self-hosted. CF-574 adds `buildGitHubIssueUrl(title, body, labels?)` — builds a prefilled `…/issues/new?title=&body=&labels=` URL via `URLSearchParams` (generic plumbing; the redaction layer lives in `reportUnknown.ts`). Used by `Header`, `Footer`, `SessionEmptyState`, `ErrorBoundary`, `LoginPage`, `ReportUnknownButton`. |
| `reportUnknown.ts` | CF-574 — privacy-conscious "Report bug" plumbing for UNKNOWN transcript rows. `UnknownDescriptor` is a normalized fingerprint (`provider`, `surface`, `type`, optional `reason`, `keyFingerprint`; `provider` is a canonical `ProviderId` and leads the issue title, as in `[parser-gap] claude-code: …`) carrying key *names* and a type string, **never** payload values. `computeKeyFingerprint(obj)` lists top-level key names plus one nesting level (`parent.child`); arrays/non-objects contribute no index spam. `buildUnknownReportIssue(descriptor, appVersion?)` / `buildUnknownReportUrl(...)` render the prefilled issue (Confab version line only when non-empty; no label, no payload). Centralizes the redaction contract for all four unknown surfaces. |
| `demoIdentity.ts` | CF-483 demo-mode helpers. `getDemoIdentity(): string \| null` defensively reads the backend-injected `<meta name="confab-demo-identity" content="…">` tag (missing or empty → `null`). Tests and stories toggle demo mode with `setDemoIdentityMeta`/`clearDemoIdentityMeta` (`src/test/demoIdentityMeta.ts`). `isDemoViewer(email): boolean` returns true when demo mode is on AND `email` matches the demo identity — used by `Header`, `HomePage`, `LoginPage` to branch UI for the read-only viewer (skip `?owner=` pre-filter, show "Log in as yourself", skip post-login redirect). `notifyReadOnlyDemo()` dispatches the `confab:read-only` CustomEvent that `ReadOnlyToast` listens for; called from `services/api.ts` when a request returns `{"error":"read_only_user"}`. `READ_ONLY_EVENT` is the documented event-name constant. |
| `index.ts` | Barrel re-exports of commonly used functions |

## Key Functions

### formatting.ts

| Function | Signature | Description |
|----------|-----------|-------------|
| `formatDateString` | `(dateStr: string) => string` | Locale-formatted date string |
| `formatRelativeTime` | `(dateStr: string) => string` | Relative time ("5m ago", "2d ago", "just now") |
| `formatDuration` | `(ms: number, opts?: { precision?, decimalSeconds? }) => string` | The one human-readable duration formatter. `precision` `'seconds'` (default: rounds, rolls into days, "1d 2h" / "5m 30s"; `decimalSeconds` → "4.2s"), `'ms'` (floors, no days, "500ms" under 1s: transcript tooltips, thread tabs, subagent cards, Conversation card) or `'minutes'` (floors, no days, "5m" with no seconds: Session card). The doc comment holds the table and lists the deliberate variants (kqta) |
| `formatLocalDate` | `(date: Date) => string` | YYYY-MM-DD using local date components |
| `formatDateTime` | `(date: Date) => string` | "Mar 7, 2026, 02:30 PM" format |
| `formatModelDisplayName` | `(model: string) => string` | User-friendly label ("Opus 4.1", "GPT-5 Codex"). Handles full ids, bare tokens_v2 family keys, legacy version-first ids ("claude-3-5-sonnet-20241022" → "Sonnet 3.5") and bare families ("opus" → "Opus"); unknown ids pass through. Shared by the session header and the Session + TokensV2 cards (mp4e, kqta) |
| `formatRepoName` | `(repoUrl: string) => string` | Extract "owner/repo" from a git remote (HTTPS, `ssh://`, scp-style; trailing `/` and `.git` stripped) — same algorithm as the backend `db.RepoNameFromURL` |
| `formatCalendarDate` | `(isoDate: string) => string` | `YYYY-MM-DD` → "January 9, 2026", formatted in UTC so it never shifts a day |
| `plural` | `(count: number, singular: string, pluralForm?: string) => string` | "1 edit" / "2 edits"; `pluralForm` (default `singular + 's'`) for irregular plurals. Shared by the transcript cards (SubagentCard, ArtifactTool, server-tool badges) |

### tokenStats.ts

CF-418 made the cost surface provider-agnostic. Both transcript services
normalize their wire shape into the canonical `TokenUsage` at parse time;
components and arithmetic all read one shape downstream.

| Export | Signature | Description |
|--------|-----------|-------------|
| `TokenUsage` (type) | `{ input, output, cacheWrite, cacheWrite1h, cacheRead }` | Canonical per-message token usage. `input` is uncached; `output` includes reasoning where applicable; `cacheWrite` is the 5-minute cache-creation count and `cacheWrite1h` the 1-hour count (split by tier for billing — Anthropic charges 2x input for 1h). Both are `0` for Codex/OpenCode. Use `cacheWriteTotal(usage)` for display surfaces that show a single cache-write number. |
| `calculateCost` | `(provider: ProviderId, model: string, usage: TokenUsage) => number` | Base arithmetic. Pure: no fast multiplier, no server-tool add-on (those live on the provider adapter). Throws on unknown provider; warns and returns 0 on unknown model within a known provider. |
| `getModelFamily` | `(provider: ProviderId, modelName: string) => string` | Strip date suffixes / `claude-` prefix to produce a pricing-table key. Claude branch matches `opus\|sonnet\|haiku-N(-N)?`; Codex branch strips OpenAI's pinned `-YYYY-MM-DD` suffix. A cross-language parity test in `tokenStats.test.ts` loads the repo-root `testdata/model_family_parity.json` (shared with the backend's `pricing_test.go`) so this and the Go `getModelFamily` can't silently drift (nrxr / 5x6e F7). |
| `buildCostTooltip` | `(adapter, usage, cost, message) => string` | Cost-badge tooltip. Base lines (`$cost`, blank, input, output) plus the adapter's optional `extendCostTooltip` (Claude: Cache/Speed/Tier/Web-search; Codex: rebuilds the body to show gross input + interleaved cached / reasoning sub-lines for byte-identical pre-refactor formatting). |
| `normalizeClaudeUsage` | `(wire) => TokenUsage` | Bridge from Claude's wire shape (`input_tokens`, `cache_creation_input_tokens`, …) to canonical `TokenUsage`. Used by `claudeTranscriptService` at parse time and as the fallback for cached entries written before the parse-time stamping. |
| `formatCost` | `(usd: number) => string` | Format as "$0.42" or "<$0.01". |
| `formatTokenCount` | `(count: number) => string` | Format as "500", "1.5k", "1.5M". |

**Active pricing table** (`activePricing`, `PricingTable`): provider-keyed
nested `Record<ProviderId, Record<family, ModelPricing>>`. The frontend bundles
**no** price data — the table is empty until `setPricingTable(...)` installs the
table fetched from the backend (`GET /api/v1/pricing`) at bootstrap (CF-515).
The single source is `backend/internal/pricingsource/pricing.json`. Unknown
families fall back to zero pricing with a warning.

**Server tool pricing**: `WEB_SEARCH_COST_PER_REQUEST = $0.01`, applied by
the Claude adapter's `calculateMessageCost`. Not multiplied by fast mode.

**Fast mode**: `FAST_MODE_MULTIPLIER = 2` applied by the Claude adapter when
`message.message.usage.speed === 'fast'`. Anthropic publishes fast mode at
$10/$50 per million against the $5/$25 standard rate on the models that offer
it (Opus 5, Opus 4.8) — a flat 2x, with the caching multipliers stacking on top
of the fast base price. Mirrors the backend's `fastModeMultiplier`
(`analytics/pricing.go`); the two must move together. Codex has no equivalent
toggle.

Both constants are parity-tested in `tokenStats.test.ts` against the repo-root
`testdata/pricing_constants.json`, which the backend's `pricing_test.go` also
loads, so a change on one side alone fails a test.

### sessionMeta.ts

| Function | Signature | Description |
|----------|-----------|-------------|
| `sessionMetaFromEpochs` | `(epochs: Iterable<number>, fallback: SessionMetaFallback) => SessionMetaResult` | y1rn: duration = earliest → latest epoch; with fewer than two distinct epochs, the `firstSeen` → `lastSyncAt` span. Date = earliest epoch, else `firstSeen`. NaN epochs and unparseable bounds count as missing. Used by the Codex (raw-line timestamps) and Cursor (no epochs) adapters |
| `computeSessionMeta` | `(messages, fallback) => SessionMetaResult` | Claude wrapper: `sessionMetaFromEpochs` over user/assistant message timestamps |

### highlightSearch.ts

| Function | Signature | Description |
|----------|-----------|-------------|
| `getHighlightClass` | `(isActiveMatch: boolean) => string` | CSS class name for search highlight mark elements |
| `highlightTextInHtml` | `(html, query, className) => string` | Wrap search matches in `<mark>` tags, only in text nodes |
| `splitTextByQuery` | `(text, query) => Segment[]` | Split plain text into match/non-match segments for React rendering |
| `escapeHtml` | `(text: string) => string` | HTML entity escaping |
| `escapeRegExp` | `(str: string) => string` | Regex special character escaping |

### renderHighlight.tsx

| Function | Signature | Description |
|----------|-----------|-------------|
| `renderTextWithHighlight` | `(text, query, isActiveMatch) => ReactNode` | Wraps `splitTextByQuery` with React `<mark>` elements; no-op when `query` is falsy so callers can pipe through unconditionally |

### dateRange.ts

| Function | Signature | Description |
|----------|-----------|-------------|
| `getDefaultDateRange` | `() => DateRange` | Returns "Last 7 Days" ending today |
| `getDateRangeLabel` | `(startDate, endDate) => string` | Infer a human-readable label for a date range, falling back to "start - end" |
| `getDatePresets` | `() => DateRange[]` | Standard presets: This Week, Last Week, Last 7 Days, This Month, Last Month, Last 30/90 Days |

### sessionErrors.ts

| Function | Signature | Description |
|----------|-----------|-------------|
| `statusToErrorType` | `(status: number) => SessionErrorType` | Map HTTP status to typed error |
| `getErrorMessage` | `(type) => string` | User-facing error message |
| `getErrorIcon` | `(type) => string` | Emoji icon for error type |
| `getErrorDescription` | `(type) => string \| undefined` | Optional extended description for error type |
| `shouldSkip401Redirect` | `(endpoint: string) => boolean` | Check if endpoint handles 401 gracefully |

## How to Extend

### Adding a new utility function
1. Add to the appropriate file by category, or create a new file if it doesn't fit
2. Export from the file; add to `index.ts` if it's widely used
3. Add a `.test.ts` file with test cases

### Updating model pricing
Edit the single source — `backend/internal/pricingsource/pricing.json` — and bump its `updated_at`. The frontend has no bundled table to update; it fetches the effective table from the backend at runtime. Look up current prices on the Anthropic pricing page or OpenAI's developer pricing page. For OpenAI entries put the documented cached-input rate in `cacheRead` and leave `cacheWrite1h` at `0` (there is no 1-hour tier); `cacheWrite` takes the documented cache-write rate — 1.25x short-context input on the 5.6 and 6 families, `0` on older families that publish none. For Claude entries set `cacheWrite1h` to 2x input (the 1-hour cache-write rate).

## Invariants / Conventions

- **Mostly pure functions**: No React hooks. Exceptions with state or side effects: `tokenStats.ts` holds the module-level active pricing table (replaced via `setPricingTable`), `demoIdentity.ts` reads the injected `<meta>` tag and dispatches a `window` event, and `escapeHtml` uses `document.createElement`
- **One duration formatter**: use `formatDuration()` with the `precision` that matches the view; don't add a local copy. The only deliberately different variants (Codex `M:SS` turn separators in `codexFormat.formatDurationMs`, hook timings in `HookOutput`) are listed in its doc comment.
- **Zero pricing for unknown models**: `tokenStats.ts` returns zero cost for unrecognized model names rather than guessing, so cost is underreported but never silently wrong.
- **Date handling normalizes to UTC**: `formatRelativeTime` and `formatDateString` append 'Z' to date strings that lack timezone info to ensure consistent UTC interpretation.

## Design Decisions

- **Frontend cost calculation**: Token costs are computed client-side from the pricing table + transcript token usage data. This avoids adding cost computation to the backend transcript parser and allows instant cost display as messages stream in.
- **HTML-aware search highlighting**: `highlightTextInHtml` splits HTML into tag/text segments and only applies highlighting to text nodes. This prevents breaking HTML structure when highlighting inside rendered markdown.
- **Model family extraction over full name matching**: `getModelFamily(provider, modelName)` normalizes names like "claude-opus-4-5-20251101" to "opus-4-5" or "gpt-5-2026-05-01" to "gpt-5" so pricing works regardless of date suffix or "claude-" prefix variations.
- **Parse-layer normalization to a canonical token shape** (CF-418): both transcript services stamp `TokenUsage` (`input`/`output`/`cacheWrite`/`cacheWrite1h`/`cacheRead`) on assistant messages at parse time. Downstream components and cost arithmetic read one shape. Provider-specific cost adjustments (Claude fast multiplier, web-search dollars; Codex reasoning-token display) live on the `ProviderAdapter` (`providers/types.ts`).

## Testing

- `formatting.test.ts` -- Date/time formatting, duration formatting, model name extraction
- `markdown.test.ts` -- `renderLegalMarkdown` heading ids, tables, no `<br>` on single newlines, sanitizing; `renderMarkdownToHtml` unaffected
- `tokenStats.test.ts` -- Cost calculation, model family extraction, formatting
- `sessionMeta.test.ts` -- Duration computation from messages and epochs, fallback behavior
- `compactionStats.test.ts` -- Compaction event counting, average time calculation
- `highlightSearch.test.ts` -- HTML highlighting, text splitting, edge cases
- `dateRange.test.ts` -- Date range presets, URL parsing
- `git.test.ts` -- Repo/branch URL conversion across SSH, HTTPS, GitHub, GitLab
- `sorting.test.ts` -- Generic sort by string/number/date with null handling and filter
- `utils.test.ts` -- ANSI stripping, byte formatting
- `providers.test.ts` -- Registry drift guard, canonical/fallback lookups, legacy `'Claude Code'` normalization, `providerLabel` passthrough

## Dependencies

- `@/types` (type imports for `TranscriptLine`, `AssistantMessage`, `GitInfo`)
- `marked` (GFM markdown parser, used by `markdown.ts`; `renderLegalMarkdown` uses a separate `Marked` instance)
- `dompurify` (HTML sanitization, used by `markdown.ts`)
