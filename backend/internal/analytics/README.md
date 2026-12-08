# analytics

Session analytics engine: parses Claude Code, Codex, OpenCode, and Cursor transcripts, then computes, caches, and serves analytics cards.

## Per-card / per-provider naming convention

Claude and Codex card logic lives in `analyzer_<card>_<provider>.go`, one file per (card, provider) pair, so `ls analyzer_*.go` shows the grid. OpenCode and Cursor use the consolidated layout instead (inline `compute<Provider><Card>` functions in `<provider>_compute.go`).

| Card | Claude file | Codex file |
|---|---|---|
| Tokens | `analyzer_tokens_claude.go` | `analyzer_tokens_codex.go` |
| Session | `analyzer_session_claude.go` | `analyzer_session_codex.go` |
| Tools | `analyzer_tools_claude.go` | `analyzer_tools_codex.go` |
| Code Activity | `analyzer_code_activity_claude.go` | `analyzer_code_activity_codex.go` |
| Conversation | `analyzer_conversation_claude.go` | `analyzer_conversation_codex.go` |
| Agents and Skills | `analyzer_agents_and_skills_claude.go` (two `FileProcessor`s feeding one card) | `analyzer_agents_and_skills_codex.go` |
| Redactions | `analyzer_redactions_claude.go` | `analyzer_redactions_codex.go` |
| Workflows | `analyzer_workflows.go` (Claude-only; not a `FileProcessor`) | — |
| Smart Recap | `analyzer_smart_recap.go` (shared) + `smart_recap_llm.go` (LLM-vendor seam) + `analyzer_smart_recap_claude.go` | `analyzer_smart_recap_codex.go` |

The orchestrators follow the same convention: `claude_compute.go` ↔ `codex_compute.go`, with the shared `ComputeResult` in `compute_result.go`.

## Files

| File | Role |
|------|------|
| `parser.go` | JSONL line parser: `TranscriptLine`, `MessageContent`, `TokenUsage`, `ContentBlock`, `ToolUseResult` and helper predicates (`IsHumanMessage`, `GetToolUses`, …). `ToolUseResult` is decoded by plain json tags in `ParseLine`, so a new field needs only its tag (`TestParseLine_ToolUseResult`). |
| `transcript_file.go` | `TranscriptFile`, `ParseTranscriptFile` (main transcript) and `parseTranscriptFile(content, agentID)`. Parsing never fails the file: invalid or oversized lines (over `maxLineBytes`) become `LineValidationError`s. Counts `[REDACTED:TYPE]` markers per file at parse time; `AssistantMessageGroups()` deduplicates assistant messages. |
| `file_processor.go` | `FileProcessor` interface (`ProcessFile` + `Finalize`), implemented by the Claude analyzers. |
| `claude_compute.go` | Claude orchestration: `AgentProvider` type and `computeStreaming` (main file, streamed agents, finalize; plus `WorkflowsAnalyzer` when given `WorkflowInputs`). An agent file the provider fails to deliver is logged and skipped, never an error. |
| `compute_result.go` | `ComputeResult`, the provider-agnostic aggregate every orchestrator returns and `store.go` maps onto card records. `TokensV2` is its only token/cost output. `newComputeResult()` initializes every map; all non-Claude orchestrators start from it so map-valued card columns are stored as `{}`, never `null`. |
| `tokens_v2_tree.go` | The `tokens_v2` tree builder shared by Claude and Codex (`v2ModelAgg`, `buildV2Tree`, `emptyTokensV2()`). OpenCode builds its own tree (frozen). |
| `conversation_timing.go` | `turnTimer`, the Conversation card's timing walk shared by Claude and Codex, summarized into `ConversationTiming` (field order = wire key order). OpenCode keeps its own walk (frozen); Cursor has no timestamps. |
| `analyzer_tokens_claude.go` | `TokensAnalyzer`: per-model `tokens_v2` tree under `claude-code`, fast turns under `"<family> · fast"`. Falls back to `toolUseResult.usage` for agents without files. `syntheticModelKey` turns never enter the stored tree. |
| `analyzer_session_claude.go` | `SessionAnalyzer`: message counts and breakdown, duration, models used, compaction stats. |
| `analyzer_tools_claude.go` | `ToolsAnalyzer`: per-tool success/error counts. Deduplicates `tool_use` blocks by id across the pass (id-less blocks always count); attributes `tool_result` errors to the originating tool. |
| `code_activity.go` | `codeActivityAcc`, the Code Activity counting rule shared by Claude, Codex and Cursor: one accumulator per session across every rollout; files count as **distinct** `filepath.Clean`ed paths; languages per distinct file. Also `languageFromPath` and `countLines` (shared with OpenCode). **OpenCode is not on the accumulator** (frozen), so its numbers are not comparable. |
| `analyzer_code_activity_claude.go` | `CodeActivityAnalyzer`: feeds `Read`/`Write`/`Edit`/`Glob`/`Grep` inputs from every file into one `codeActivityAcc`. |
| `analyzer_conversation_claude.go` | `ConversationAnalyzer`: turn counts (deduplicated by message id) and timing via `turnTimer`, in stream order. Main file only. |
| `analyzer_agents_and_skills_claude.go` | `AgentsAnalyzer` (Agent/Task calls by `subagent_type`) and `SkillsAnalyzer` (Skill calls plus `<command-name>` expansions). Main file only; one combined card. |
| `analyzer_redactions_claude.go` | `RedactionsAnalyzer` (sums parse-time counts) and `countRedactionsInString`, the single marker-counting rule that the Codex and OpenCode redaction cards also call. |
| `analyzer_workflows.go` | `WorkflowsAnalyzer`: per-run workflow subagent aggregates. Driven explicitly by `computeStreaming`. `Result` orders runs by start time then run id, never by map iteration. |
| `analyzer_smart_recap.go` | Shared smart recap infrastructure: `smartRecapAnalyzer`, `prepareStats`, response parsing, system-prompt assembly (`buildSmartRecapSystemPrompt`, `DefaultSmartRecapInstructions`, `SmartRecapFixedSections`) and `FormatConfig` (`defaultFormatConfig` for every provider; `UnlimitedFormatConfig` for `api/external.go`). |
| `analyzer_smart_recap_claude.go` | Claude recap transcript prep: `TranscriptBuilder` (streamed one file at a time by `claudeProvider.PrepareTranscript`) and the `formatLine` helpers. |
| `smart_recap_generator.go` | `SmartRecapGenerator.Generate`: LLM client, lock, LLM call, quota increment, card save and suggested-title update. Resolves the custom prompt at generation time. Used by the precomputer and the on-demand API handler. |
| `smart_recap_llm.go` | LLM-vendor seam: `ResolveSmartRecapLLMConfig`, the unexported `recapLLM` interface and its `anthropicRecapLLM` / `openaiRecapLLM` adapters. Both JSON schemas come from `smartRecapResultSchema` and must mirror `SmartRecapResult`/`AnnotatedItem` json tags (drift-tested). Empty/NULL provider means anthropic (`llmProviderOrDefault`). |
| `agent_provider.go` | `AgentFileInfo`, `AgentDownloader`, `NewAgentProvider()`: streams agent files one at a time, capped at `maxAgents` (0 = unlimited). |
| `smart_recap_config.go` | `LoadSmartRecapConfig(getenv)`, the one smart recap env loader, shared by the API server and the worker so both hold the same `SmartRecapConfig` (incl. the single lock timeout). `GeneratorConfig()` is the only mapping to `SmartRecapGeneratorConfig`. |
| `cards.go` | `CardHeader` and its `isValid` check, per-card `XCardData` / `XCardRecord` types, the `Cards` struct, version constants, `SmartRecapCardRecord.SearchText`, and the registry-driven `Cards.AllValid` / `Cards.ServableStale`. Admin invalidation targets live in `db/invalidation_targets.go`. |
| `card_registry.go` | The regular-card registry `regularCards`: one `newRegularCard` entry per card, **in `ToResponse`'s `ComputedAt` fallback order** (tokens_v2 first). Drives `GetCards`/`UpsertCards`, `AllValid`/`ServableStale`, `ToResponse` and the staleness SQL fragments. The `Cards` field, `ToCards` line and `db.AllCardTableNames` entry are still hand-written; registry tests fail until all three exist. |
| `models.go` | `AnalyticsResponse` (API envelope: `Cards` map plus response-level metadata). |
| `store.go` | `Store`: search-index and smart-recap DB ops, plus `ToCards` / `ToResponse`. |
| `store_cards.go` | Generic `session_card_*` get/upsert from a `cardTable` descriptor. Scan and bind share one pointer target list, so a nil pointer binds as NULL. `GetCards`/`UpsertCards` fan out in parallel. |
| `precompute.go` | `Precomputer` (background worker entry points) and `PrecomputeConfig`. The `Find*` staleness queries are built at init from `regularCards` and scan through `scanStaleSessions` (provider normalization); compute dispatches through `ProviderFor`. `TestStalenessQueries_EveryRegularCard` gates every card against Postgres. The smart-recap quota bypass honors only audit rows that list `session_card_smart_recap`. |
| `session_title_recompute.go` | Worker bucket 4: `FindTitleRecomputeSessions` / `RecomputeSessionTitle` rebuild titles marked by the admin `session_title` invalidation (Codex: fill a NULL `first_user_message`; Cursor: unwrap `<user_query>`). Every write is guarded on the marker read at start and on the prior title; transient errors keep the marker. Stored objects are read-only. |
| `provider.go` | `SessionProvider`, `ParseInput`, `RegisterProvider`, `ProviderFor`. `ComputeCards`, `SearchText` and `PrepareTranscript` require the non-nil rollout `Parse` returned (callers nil-check first). Shared parse helpers `ParseInput.download` and `listMainAndAgentSyncFiles`. |
| `intake.go` | `IntakeSpec`, a provider's declaration of how `api/sync.go` reads its lines (hooks are pure parsers; the api layer applies gates, clamps and truncation). `TestProviderIntake` pins every provider's spec. |
| `claude_intake.go` | `claudePRLinkFromLine`: a `pr-link` event becomes a `models.GitHubLink` after a `ParseGitHubURL` cross-check. |
| `opencode_intake.go` | `openCodeLineTimestamp`: `info.time.created` (epoch ms). |
| `claude_provider.go` | `claudeProvider` (`claude-code` plus legacy `Claude Code`). Lists files `ORDER BY id` so the `MaxAgentFiles` cap always keeps the same agents. `claudeRollout` never memoizes agent files: each traversal streams (and re-downloads) them. |
| `codex_provider.go` | `codexProvider` (`codex`). `codexRollout.materialize` lazily downloads and caches subagent rollouts; a per-subagent failure appends a synthetic `ValidationError` to main and never aborts the rollout. |
| `codex_compute.go` | `computeFromCodexRollout`: per-card aggregation rules across main + subagent rollouts (Conversation is main-only); the rules are documented on the function. |
| `analyzer_tokens_codex.go` | `computeCodexTokens`: OpenAI-aware token math under `codex` (see "Codex mapping notes"). Unknown models WARN once per session. |
| `analyzer_session_codex.go` | `computeCodexSession`: message counts, breakdown, models, duration, compactions (all "auto"). `HumanPrompts == UserMessages` by construction. |
| `analyzer_tools_codex.go` | `computeCodexTools`: per-tool counts. Failed calls count as errors; orphan `<unknown>` tools are dropped and surface as validation errors; `spawn_agent` / `wait_agent` never reach it. |
| `analyzer_code_activity_codex.go` | `computeCodexCodeActivity`: feeds `codeActivityAcc` from both Codex wire eras (see "Codex mapping notes"). |
| `analyzer_conversation_codex.go` | `computeCodexConversation`: turn counts plus timing via `turnTimer`; reasoning extends the assistant window. |
| `analyzer_agents_and_skills_codex.go` | `computeCodexAgentsAndSkills`: `AgentStats` from subagent spawns by `agent_role` (success iff `wait_agent` reported completed); `SkillStats` by skill name (always success). |
| `analyzer_redactions_codex.go` | `computeCodexRedactions`: counts markers in parser-surfaced strings and `Turn.FileEdits` via the shared `countRedactionsInString`. Relies on the Confab CLI redacting at upload time. |
| `codex_search.go` | `extractCodexUserMessagesText`: Codex Weight C search text across all rollouts, capped via `searchTextBuilder`. |
| `analyzer_smart_recap_codex.go` | `prepareCodexTranscript`: recap XML, main turns then each subagent's inline. Its synthetic ids are zeroed after the LLM call (`ClearMessageIDs()` is true). |
| `analyzer_smart_recap_opencode.go` | `PrepareOpenCodeTranscript`: `[main, ...subagents]` inline; ids anchor to stable message ULIDs (`ClearMessageIDs()` is false). |
| `analyzer_smart_recap_cursor.go` | `prepareCursorTranscript`: main thread only, empty id map; each `tool_use` renders as one `<tool>` summary. |
| `opencode_search.go` | `extractOpenCodeSearchText`: OpenCode Weight C text across all rollouts, capped via `searchTextBuilder`. |
| `cursor_search.go` | `extractCursorSearchText`: Cursor Weight C text (user/assistant `text` blocks, cleaned per role) across all rollouts. |
| `search_text.go` | `searchTextBuilder`: newline-joined accumulator with a byte cap and UTF-8-safe truncation; never glues text onto the previous chunk. Shared by every provider's search extractor. |
| `search_index.go` | `extractSearchContent` (Weights A, B, C plus the metadata hash), `userMessagesBuilder` (Claude's Weight C: human messages only) and `sanitizeSearchText`, applied to all three weights so the write never carries invalid UTF-8 or NUL bytes. |
| `precompute_failures.go` | Worker failure quarantine: `Bucket*` constants, `QuarantineAfterAttempts`, the `Store` claim/record/release/sweep methods and the admin list/release methods. Every worker `Find*` query must add `notQuarantinedClause` (pass a qualified outer column). Worker semantics are in [`cmd/server/README.md`](../../cmd/server/README.md#precompute-failure-quarantine-6kbe). |
| `pricing.go` | `ModelPricing`, `LookupPricing`, `pricingForModel`, `CalculateCost`, `CalculateTotalCost`, `SetActivePricing`. The active table is an `atomic.Pointer` the worker swaps. Pricing is a pure function of the model name and never varies by session date (see "never encode a future price change" in [`pricingsource/README.md`](../pricingsource/README.md)). `fastModeMultiplier` and `webSearchPricePerRequest` must match the frontend constants (parity-tested via `testdata/pricing_constants.json`). |
| `validation.go` | Schema validation for every Claude transcript line type. |
| `trends.go` | `Store.GetTrends`: parallel Trends aggregations over the caller's visible sessions (deactivated owners excluded; see `db.VisibleSessionsCTE`). Uses a plain `errgroup.Group`, not `WithContext`, so one failure never cancels its siblings. Every aggregation goes through `buildTrendsQuery`, the one place for visibility, owner, provider and `?model=` narrowing; `aggregateFilterOptions` is the only path that bypasses `filtered_sessions`, so dropdowns stay static; options are gated on `db.ListableSessionPredicate`. `repoFilterPredicate` is shared with `org_analytics.go`. |
| `trends_cost_by_model.go` | Per-model cost card: sums `tokens_v2` costs as `decimal.Decimal` in Go keyed by normalized (provider, model); excludes `syntheticModelKey`. Times out to an empty `TimedOut` card with a PII-safe WARN rather than failing the page. Also `sessionsMatchingModels` (the `?model=` set) and `modelFilterOptions`. |
| `trends_cost_distribution.go` | Per-session cost histogram with dynamic log10 bands and decimal p50/p90/p99/avg stats. Sub-cent data points (`< costDistributionMinCost`) are excluded entirely. Degrades like the cost-by-model card. |
| `v2_model_key.go` | `normalizeV2ModelKey`: OpenCode raw keys → `getModelFamily`; Claude/Codex keys (incl. `"· fast"`) pass through; `""` stays Unknown. |
| `unpriced_models.go` | `Store.UnpricedModels`: model families seen in stored `tokens_v2` trees but missing from the active pricing table, computed in Go because the table lives in memory. Backs `GET /api/v1/admin/unpriced-models`. |
| `admin_session_insights.go` | Admin Session Insights reads, instance-wide over listable sessions: `AdminProviderShare` (bucketed provider counts) and `AdminSessionPoints` (a stable `md5(id)` sample capped at `SessionInsightsPointLimit`), sharing one `SessionInsightsFilter`. |
| `trends_types.go` | Trends request/response types. |
| `org_analytics.go` | `Store.GetOrgAnalytics` (per-user aggregates for the admin Org view; cost from `session_card_tokens_v2`) and `Store.ListOrgRepos` (always a non-nil slice). Shares `resolveProviderFilter` and `repoFilterPredicate` with Trends. |
| `org_analytics_types.go` | Org analytics request/response types. |
| `utils.go` | `ExtractAgentID` (matches the path basename, so nested workflow paths resolve), `ExtractWorkflowRunID`, and the shared `avgAndTotal`, `sortedKeys`, `xmlEscape`. |
| `trends_shared.go` | `localDateRange`, `isTimeoutErr` (deadline or Postgres `query_canceled`) and the PII-safe `logTrendsCardTimeout`, shared by Trends and org analytics. |
| `opencode_provider.go` | `opencodeProvider` (`opencode`): eager main transcript, lazy subagents, and `parseOpenCodeJSONL`, which records per-line errors without dropping schema-invalid messages. |
| `opencode_types.go` | `opencodeRollout` and the `OpenCodeMessage` wire types. |
| `opencode_validation.go` | `ValidateOpenCodeLine`: `{info, parts}` schema; unknown part types and fields pass. |
| `opencode_compute.go` | `ComputeFromOpenCodeRollout` and the inline `computeOpenCode*` cards. Cost prefers OpenCode's reported per-message `cost`, else `pricing.go`. |
| `cursor_provider.go` | `cursorProvider` (`cursor`): main transcript, lazy subagents, session window and model sidecar. See "Cursor". |
| `cursor_types.go` | Cursor wire types, `cleanCursorAssistantText`, `parseCursorUserPrompt` and its exported wrapper `ExtractCursorUserPrompt` (sync handler). |
| `cursor_validation.go` | `parseCursorJSONL` (tolerates `turn_ended` markers, surfacing error turns as validation entries) and `validateCursorLine`. |
| `cursor_compute.go` | `computeFromCursorRollout`, `cursorSessionMeta` and the inline `computeCursor*` cards. |

## Key Types

### Card Records and Card Data

Each regular card's fields are declared once:

- **`*CardData`** (e.g. `SessionCardData`): the card's API wire shape. It is the record's `Data`, is embedded in `ComputeResult`, and is what each Claude 1:1 analyzer's `Result()` returns.
- **`*CardRecord`** (e.g. `SessionCardRecord`): the database row, `struct { CardHeader; Data SessionCardData }`, stored in a `session_card_*` table.

Go and json spellings differ in four places: `ToolsCardData.TotalToolCalls` is `total_calls`, `ToolErrorCount` is `error_count`, and `AgentsAndSkillsCardData.TotalAgentInvocations` / `TotalSkillInvocations` are `agent_invocations` / `skill_invocations`. Grep the json name when tracing a wire key.

`ToCards()` stamps one `CardHeader` per card and copies the result's Data. `ToResponse()` serves each present record's `Data` as a **value** (`prepareStats` type-asserts value types) through its registry `serve` hook: nil maps become `{}` and nil `models_used` becomes `[]`, **on copies**, because the cached `*Cards` is shared; tokens_v2, redactions and workflows are hidden when empty. `TestToResponse_Golden` pins the wire bytes (`testdata/analytics_response/*.json`; regenerate with `-update` only for an intended wire change), and `frontend/src/schemas/api.test.ts` parses every file there with the real Zod schema.

### FileProcessor Interface

```go
type FileProcessor interface {
    ProcessFile(file *TranscriptFile, isMain bool)
    Finalize(hasAgentFile func(string) bool)
}
```

Every Claude analyzer except `WorkflowsAnalyzer` implements it. `ProcessFile` is called once per file (main first, then agents); `Finalize` runs after all files, and `hasAgentFile` lets analyzers fall back to `toolUseResult` data for agents whose files were unavailable.

### Analyzer Result Types

The Claude 1:1 analyzers return their card's Data from `Result()`. `TokensResult`, `AgentsResult` and `SkillsResult` remain: tokens feed `TokensV2`, and Agents + Skills merge into one card in `computeStreaming`. `ComputeResult` embeds each card's Data type, so providers write promoted fields flat (`out.TotalMessages`); `TestComputeResult_NoPromotedNameCollisions` fails if two embedded types declare the same field name.

### TranscriptFile and AssistantMessageGroup

`AssistantMessageGroups()` merges lines that share a `message.id` (one JSONL line per content block, plus context replay). It is the canonical way to count tokens, models and assistant responses without over-counting: token counts come from the last occurrence, boolean flags are OR-merged.

### Precomputer

Four independent staleness query / compute pairs:

1. `FindStaleSessions` / `PrecomputeRegularCards`: the deterministic regular cards. Pairs 2 and 3 run only once every regular card is current (an INNER JOIN on each card table).
2. `FindStaleSmartRecapSessions` / `PrecomputeSmartRecapOnly`: the LLM recap (missing, version mismatch, threshold, admin-triggered regeneration).
3. `FindStaleSearchIndexSessions` / `BuildSearchIndexOnly`: the full-text tsvector.
4. `FindTitleRecomputeSessions` / `RecomputeSessionTitle`: admin title invalidations.

Every `Find*` query excludes sessions quarantined from its bucket before `ORDER BY` / `LIMIT`, so failing sessions can't starve the rest.

## How to Extend

### Adding a New Analytics Card

Follow the `/add-session-card` skill (`.claude/skills/add-session-card/SKILL.md`). In summary:

1. **Migration**: `session_card_foo` with the four header columns plus `data JSONB NOT NULL DEFAULT '{}'`; add the table to `db.AllCardTableNames`.
2. **Types** (`cards.go`): `FooCardVersion = 1`, `FooCardData`, `FooCardRecord`, and a `Foo` field on `Cards`.
3. **Analyzers**: Claude `analyzer_foo_claude.go` (a `FileProcessor` registered in `computeStreaming`), Codex `analyzer_foo_codex.go`, Cursor in `cursor_compute.go`. OpenCode is frozen: no analyzer; its sessions keep `newComputeResult`'s zero Data (initialize any map there).
4. **`ComputeResult`**: embed `FooCardData` (no promoted-name collisions) and add the `ToCards` line in `store.go`.
5. **Registry**: one `newRegularCard` entry in `card_registry.go`, with a `serve` hook for any hide-when-empty rule. Everything else follows from it.
6. **Goldens + frontend**: add the card to `goldenFullCards` (`to_response_golden_test.go`), regenerate with `-update`, then add the Zod schema, component and frontend registry entry.

### Adding a New Analyzer (Without a Card)

Implement `FileProcessor` and add it to the `processors` slice in `computeStreaming`. No DB or API changes.

### Adding a New Provider

See `PROVIDER_EXTENSION.md`.

## Invariants

### Card Staleness

A card is **valid** when `Version` equals its current constant AND `UpToLine` equals the session's current line count (`CardHeader.isValid`; a missing card is invalid). `Cards.AllValid` and the worker's staleness SQL apply the same rule from the same registry. `TestCardsAllValid_Exhaustive` fails if a `*CardRecord` field is added to `Cards` without a registry entry.

**Bump a card's version constant whenever its compute logic changes.** `FindStaleSessions` then recomputes every session.

**Always-written cards.** `workflows` (empty `runs`) and `tokens_v2` (empty `by_provider`) are written for every session, so they take part in `AllValid` and the staleness gates uniformly; `ToResponse` hides them when empty. `tokens_v2` is the only tokens card.

**Cost and token readers use `tokens_v2`.** Every per-session cost/token reader (session list, org analytics, Trends) reads `session_card_tokens_v2` through the shared `db.V2*Expr` fragments. A session with no v2 card drops out of these readers until it is recomputed.

**Recap search text.** `SmartRecapCardRecord.SearchText()` is the only place the recap is flattened for the search index. A new `string` or `[]AnnotatedItem` field on `SmartRecapCardRecord` must be consumed there or listed in `searchTextExcludedFields`; `TestSmartRecapSearchTextCoversAllFields` enforces it.

**Smart recap staleness.** `HasValidVersion()` checks only the version; `IsUpToDate()` also requires `UpToLine >= currentLineCount`. Admin-triggered regeneration marks a card stale when `computed_at < regen_requested_at` (`SmartRecapRegenRequestedAtSettingKey`), shown as a non-nil `StaleSession.RegenRequestedAt`.

### Pricing

The single price source is `internal/pricingsource/pricing.json`; to change a price, edit it and bump `updated_at`. The worker refreshes the active table each cycle via `SetActivePricing(pricingsource.Effective(ctx))`, so self-hosters get new prices without a redeploy.

A token source with no model name (file-less Claude sub-agents) is priced at the main session model (`TokensAnalyzer.Finalize`). An empty model that still reaches `pricingForModel` costs $0 and logs at DEBUG, never WARN; WARN is reserved for an unknown non-empty model and carries `session_id` + `provider`.

### AgentProvider Contract

`AgentProvider` is `func(ctx context.Context) (*TranscriptFile, error)` and returns `io.EOF` when done. Errors on individual agent files are logged and skipped; they must not fail the computation.

### Graceful Degradation

The deterministic cards have no per-card failure mode: `ComputeCards` always returns a full `ComputeResult` and `ToCards` writes every card. Only Smart Recap has per-card errors (`AnalyticsResponse.CardErrors["smart_recap"]`); the other cards are still served.

### Smart Recap Lock and Quota

An optimistic lock (`computing_started_at`) prevents concurrent LLM calls for one session. `AcquireSmartRecapLock` sets it atomically; locks older than the shared `SmartRecapLockTimeoutSecs` are overridden. The lock is cleared on error or replaced by the upsert on success.

Quota is incremented **before** the card is saved; if quota tracking fails, the recap is discarded, so usage is never under-counted. Admin-triggered regeneration bypasses quota, as does a per-session `admin_card_invalidations` row listing `session_card_smart_recap` that the recap hasn't been recomputed past.

### Smart Recap System Prompt

Four sections: input format, output schema, instructions, example. Only the instructions are admin-customizable (`SmartRecapPromptSettingKey`): `nil` uses `DefaultSmartRecapInstructions()`, an empty string omits the section, anything else replaces it. `SmartRecapFixedSections()` returns the other three for the admin API.

The prompt is **provider-agnostic**: it describes the transcript categorically and names no agent-specific tags or config filenames, so adding a provider never requires touching it.

## Design Decisions

### Card-per-Table Architecture

Each card has its own table. New cards use one `data JSONB` column holding the card's Data (as `tokens_v2` does); older cards keep per-field columns, with their registry `cols` pointing into `r.Data`. This gives independent schema evolution, parallel reads/writes, and new cards without altering existing tables.

### Precompute vs On-Demand

A background worker precomputes regular cards for stale sessions, with percentage-based thresholds (`PrecomputeConfig.RegularCardsThresholds`, and more conservative `SmartRecapThresholds`). The API handler computes on demand via `ProviderFor(provider).ComputeCards` when the cache is stale and a user is viewing the session.

### Streaming Agent Processing

`computeStreaming` processes agent files one at a time, keeping peak memory at `O(main) + O(largest agent)`. To keep that true, `claudeRollout` holds no parsed agents between or after traversals, and `TranscriptLine` holds no generic `map[string]any` copy of its JSON (redactions are counted at parse time).

### Search Index Weights

PostgreSQL tsvector weights: **A** session metadata (titles, summary, first user message), **B** smart recap, **C** transcript text. Title matches rank above body matches.

### Provider Registry

The precompute worker and the on-demand API handlers resolve the provider with `ProviderFor` and dispatch through `SessionProvider`:

- `Parse(ctx, ParseInput) (Rollout, error)`: loads provider data; nil for empty sessions.
- `ComputeCards(ctx, Rollout) *ComputeResult`
- `SearchText(ctx, Rollout) string`: Weight C text.
- `PrepareTranscript(ctx, Rollout) (string, map[int]string, error)`: recap XML and message-id map.
- `ClearMessageIDs() bool`: whether recap annotations drop frontend anchors.
- `Intake() IntakeSpec`: sync-intake hooks, resolved by `api/sync.go`.

Providers register at init with `RegisterProvider` (Claude also under legacy `Claude Code`). Duplicate registrations panic; unknown providers return `unsupported provider for analytics`. `TestRegistryCoversAllowedProviders` fails if a `models.AllowedProviders` entry has no registered provider, so a provider's registration and its `AllowedProviders` entry must land together. The stale-session queries filter `session_type = ANY(AllowedProviders)` and normalize the provider at the Scan site. `TestPrecomputeGoHasNoProviderSwitchOrLiterals` and `TestAnalyticsGoHasNoProviderLiterals` (`internal/api/`) keep provider literals out of the two dispatch boundaries.

**Lazy materialization.** The Codex, OpenCode and Cursor rollouts cache subagent files parsed on first traversal (`materialize`), so later calls replay the cache. `claudeRollout` caches nothing, because a long session can carry hundreds of agent files. Traverse a rollout once where you can. Rollouts are not safe for concurrent use.

**Subagent aggregation (Codex, OpenCode, Cursor).** The main transcript loads eagerly; subagent files (capped at `MaxAgentFiles`) load lazily. A failed subagent download or parse becomes a validation error, never an aborted rollout. Tokens, Session, Tools, Code Activity, Agents/Skills, Redactions and search text aggregate across all rollouts; the Conversation card stays main-only (it reflects user-perceived structure). Cursor also keeps session counts, duration and `models_used` main-only, and only Codex and OpenCode render subagent turns in the recap transcript.

### Cursor

Cursor follows the consolidated layout. Its JSONL is **not** Claude Code JSONL: `{role, message.content[]}` rows with `text` / `tool_use` blocks, interleaved with `turn_ended` markers. It carries **no per-line timestamps, tokens, model or tool outputs**, so:

- `tokens_v2` is always written empty; no invented dollars.
- `DurationMs` is estimated from the session window (`first_seen` to `last_message_at` ?? `last_sync_at`), nil when an anchor is missing; conversation timing stays nil.
- `models_used` comes from the `cursor_session_meta` sidecar, else `[]`: never invented, never null.
- Tools are classified per the verified mapping in `computeFromCursorRollout` (path field is `path`; `WebSearch` is not a code search).
- `cleanCursorAssistantText` strips Cursor's bare `[REDACTED]` placeholder (scaffolding noise, so there is no Cursor redactions card) but leaves Confab `[REDACTED:TYPE]` markers. `parseCursorUserPrompt` unwraps `<user_query>` envelopes and falls back to the raw text, so content is never dropped.
- `ClearMessageIDs()` is true (no stable anchors).

### Workflows

Claude workflow subagents upload `subagents/workflows/<runId>/agent-<id>.jsonl` (`file_type=agent`) plus an append-only `subagents/workflows/<runId>/journal.jsonl` (`file_type=workflow_journal`). This path is a **load-bearing contract** written verbatim by the CLI. Their tokens flow through `TokensAnalyzer` like any agent file (no double count: the main `Workflow` tool_result has no usage). `WorkflowsAnalyzer` needs a runId per agent plus the journal, so `computeStreaming` drives it explicitly. A run's success count comes from journal `result` lines. Journal lines are excluded from `total_lines`, so journal-only growth doesn't trigger a recompute.

### Codex mapping notes

Per-card Codex decisions are documented on `computeFromCodexRollout`. The ones that differ from Anthropic semantics:

- OpenAI `cached_input_tokens` and `cache_write_input_tokens` are SUBSETS of `input_tokens` (unlike Anthropic). `computeCodexTokens` subtracts both before the uncached input rate and bills cache writes at the table's `cacheWrite` rate (0 where no price is published, with no fallback). The rollout has no 30m/12h split, so 12-hour writes are billed at the 30-minute rate. OpenCode's OpenAI fallback still zeroes cache writes.
- `reasoning_output_tokens` is a SUBSET of `output_tokens`; it is informational, never added, so `total_tokens = (input - cached) + cached + output` holds.
- Files read and searches are era-dependent: ≤0.130.0 rollouts report zero (the shell line says nothing about what it did; guessing from command text is ruled out), ≥0.149.1 rollouts use Codex's own `parsed_cmd` types. `unknown` and `list_files` entries are deliberately uncounted.
- Tool names are reported raw, per era (`exec_command` / `apply_patch` vs `exec` / `wait`); no normalization table.
- `AssistantTurns` counts user-prompt-triggered sequences, not `task_started`→`task_complete` cycles, for parity with Claude.
- Recap items get an empty `MessageID` (Codex has no stable per-message id); `SmartRecapCard.tsx` renders them as plain text.

## Testing

- **Unit tests** (`go test -short`): analyzers, pricing, parsing, validation, transcript prep.
- **Integration tests** (Docker via `testutil.SetupTestEnvironment`): store, staleness queries, smart recap end to end, search index, Trends, org analytics.
- `testdata_helpers_test.go` holds shared fixtures and the `ComputeFromJSONL` / `ComputeFromFileCollection` harnesses; the test-only `FileCollection` is in `file_collection_test.go`, and each Claude analyzer's `Analyze(fc)` entry point in `analyzers_test.go` (production drives analyzers only through `computeStreaming`).
- `TestGetModelFamily_Parity` checks `getModelFamily` against the repo-root `testdata/model_family_parity.json`, shared with the frontend's `tokenStats.test.ts`.
- `cursor_fixture_test.go` smoke-parses the sanitized Cursor fixtures `testdata/cursor/main.jsonl` and `subagent.jsonl` (see `../../docs/cursor-integration-architecture.md`).
- `smart_recap_live_compare_test.go` (`TestSmartRecapLiveCompare`) is an **opt-in, billed** side-by-side run of both LLM vendors on one real transcript, used before a vendor/model switch. It skips unless all of `SMART_RECAP_LIVE_COMPARE=1`, `ANTHROPIC_API_KEY`, `OPENAI_API_KEY` and `SMART_RECAP_COMPARE_JSONL` are set (CI sets none); override models with `SMART_RECAP_COMPARE_ANTHROPIC_MODEL` / `SMART_RECAP_COMPARE_OPENAI_MODEL`.

  ```bash
  SMART_RECAP_LIVE_COMPARE=1 ANTHROPIC_API_KEY=… OPENAI_API_KEY=… \
    SMART_RECAP_COMPARE_JSONL=~/.claude/projects/<proj>/<session>.jsonl \
    go test ./internal/analytics -run TestSmartRecapLiveCompare -v
  ```

## Dependencies

### Imports (what this package uses)

| Dependency | Purpose |
|------------|---------|
| `github.com/shopspring/decimal` | Precise cost arithmetic (avoids floating-point rounding) |
| `github.com/lib/pq` | PostgreSQL array parameters in trends queries |
| `golang.org/x/sync/errgroup` | Trends and org analytics query fan-out (plain `errgroup.Group`) |
| `github.com/ConfabulousDev/confab-web/internal/anthropic` | Anthropic LLM client for smart recap generation (`anthropicRecapLLM`) |
| `github.com/ConfabulousDev/confab-web/internal/openai` | OpenAI LLM client for smart recap generation (`openaiRecapLLM`) |
| `github.com/ConfabulousDev/confab-web/internal/db/dbadminsettings` | Custom smart recap prompt retrieval |
| `github.com/ConfabulousDev/confab-web/internal/recapquota` | Monthly smart recap quota tracking |
| `github.com/ConfabulousDev/confab-web/internal/storage` | `S3Storage`, `DownloadAndMergeChunks` for transcript/agent file retrieval |
| `github.com/ConfabulousDev/confab-web/internal/codex` | Codex rollout parser (`ParseRollout`, `ParsedRollout`) consumed by the Codex cards, search text, and title recompute |
| `github.com/ConfabulousDev/confab-web/internal/models` | Canonical provider ids (`ProviderClaudeCode`, …), `NormalizeProvider`, `AllowedProviders` |
| `github.com/ConfabulousDev/confab-web/internal/pricingsource` | Embedded + remote pricing document behind `SetActivePricing` |
| `github.com/ConfabulousDev/confab-web/internal/logger` | `logger.Ctx` — the session-scoped logger threaded into pricing warnings |
| `github.com/ConfabulousDev/confab-web/internal/db` | Shared SQL fragments and helpers (`VisibleSessionsCTE`, `ListableSessionPredicate`, `RepoMatchExpr`, `SessionTitleExpr`, `V2*Expr`, `SanitizeGitInfoForSharing`, …) for trends, org analytics, admin insights, and precompute |
| `github.com/ConfabulousDev/confab-web/internal/validation` | `TruncateToByteLimit` (Codex title recompute, precompute-failure `last_error` cap) and `MaxFirstUserMessageLength` |
| `github.com/jackc/pgx/v5/pgconn` | `PgError` code check in `isTimeoutErr` (query_canceled) |

### Consumers (what imports this package)

| Consumer | Usage |
|----------|-------|
| `internal/api/analytics.go`, `internal/api/server.go` | HTTP handler for session analytics (GET cards, on-demand compute via `ProviderFor`, smart recap via `SmartRecapGenerator`); `NewServer` loads `LoadSmartRecapConfig` once |
| `internal/api/trends.go` | HTTP handler for the trends dashboard |
| `internal/api/org_analytics.go`, `internal/api/org_repos.go` | Admin org analytics handlers (`GetOrgAnalytics`, `ListOrgRepos`); `DateRange` |
| `internal/api/external.go` | External transcript export (`NewTranscriptBuilder(UnlimitedFormatConfig())`, `NewAgentProvider` capped at `MaxAgentFiles`) and card reads |
| `internal/api/transcript_assembly.go` | Transcript assembly (`ParseTranscriptFile`, `AgentFileInfo`, `AgentDownloader`, `ExtractAgentID`) |
| `internal/api/sync.go` | `ProviderFor(...).Intake()` for per-provider chunk intake (line timestamps, first-message derivation and normalization, PR links, sidecar flags) |
| `internal/admin/api_handlers.go` | Smart recap prompt settings endpoints (reads `DefaultSmartRecapInstructions`, `SmartRecapFixedSections`) |
| `internal/admin/session_insights.go`, `precompute_failures.go`, `card_invalidations.go`, `unpriced_models.go`, `handlers.go` | Session Insights (`SessionInsightsFilter`, `AdminProviderShare`/`AdminSessionPoints`), quarantine admin (`IsPrecomputeBucket`, `ListQuarantined`, …), `UnpricedModels` |
| `internal/testutil/helpers.go` | `TokensV2CardVersion` for seeded cards |
| `cmd/server/worker.go` | Background worker: `NewPrecomputer`, the four `Find*` / compute pairs, quarantine buckets, `SetActivePricing`, `LoadSmartRecapConfig` |
