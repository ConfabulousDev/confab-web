# schemas/

Zod validation schemas and the TypeScript type system for the Confab frontend. All external data (API responses, transcript files) is validated at runtime through these schemas.

## Files

| File | Role |
|------|------|
| `api.ts` | Zod schemas for all API responses: sessions, analytics, trends, org, auth, shares, GitHub links |
| `claudeTranscript.ts` | Zod schemas for Claude Code transcript JSONL: message types, content blocks, token usage |
| `codexTranscript.ts` | Zod schemas for Codex rollout JSONL: top-level line envelopes, response_item / event_msg payload variants, forward-compat catch-all branches, and `isKnownCodexLine` / `isKnownResponseItemPayload` / `isKnownEventPayload` type predicates |
| `cursorTranscript.ts` | Zod schemas for Cursor transcript JSONL: two top-level line shapes (`{role, message:{content[]}}` and `{type:'turn_ended', status, error?}`) and two content-block types (`text`, `tool_use` — `tool_use` has **no `id`**, and there are **no `tool_result` blocks**). Exports `RawCursorLineSchema` / `RawCursorLine` plus `asCursorTextBlock` / `asCursorToolUseBlock` block-narrowing helpers (safe-parse, no `as` casts) consumed by `cursorTranscriptService` |
| `validation.ts` | Zod schemas for form input validation: share forms, API key creation, email validation |

## Key Types

### api.ts -- API Response Types

All types are inferred from Zod schemas via `z.infer<>`:

**Session types:**
- `Session` -- List item (id, title, git info, cost, access type)
- `SessionDetail` -- Full detail (adds files, cwd, hostname, git_info)
- `SessionListResponse` -- Paginated list with `filter_options`
- `SessionFilterOptions` -- Available filter values (repos, branches, owners)

**Analytics types:**
- `SessionAnalytics` -- Full analytics response with cards, errors, quota
- `AnalyticsCards` -- Map of card key to card data (all optional)
- Card data types: `SessionCardData`, `ConversationCardData`, `CodeActivityCardData`, `ToolsCardData`, `AgentsAndSkillsCardData`, `RedactionsCardData`, `SmartRecapCardData`
- `SmartRecapQuotaInfo` -- Quota tracking for AI recap generation
- `AnnotatedItem` -- List item with optional message deep-link reference

**Trends types:**
- `TrendsResponse` -- Aggregated analytics with date range, repo, provider, and owner (CF-495) filters. Includes top-level `filter_options.{owners,repos}` for dropdown sources (CF-495).
- `TrendsResponse.filter_options` (internal `TrendsFilterOptionsSchema`) -- Owner + repo + model dropdown source. Static across active filter changes (mirrors `SessionFilterOptions`).
- Card types: `TrendsOverviewCard`, `TrendsTokensCard`, `TrendsActivityCard`, `TrendsToolsCard`, `TrendsUtilizationCard`, `TrendsAgentsAndSkillsCard`, `TrendsTopSessionsCard`

**Org types:**
- `OrgAnalyticsResponse` -- Per-user analytics with date range
- `OrgUserAnalytics` -- Individual user metrics

**Other types:**
- `User` -- Current user (email, name, avatar)
- `SessionShare`, `APIKey`, `GitHubLink`, `GitInfo`

**Content blocks** (discriminated union on `type`):
- `TextBlock` -- `{ type: 'text', text: string }`
- `ThinkingBlock` -- `{ type: 'thinking', thinking: string }`
- `ToolUseBlock` -- `{ type: 'tool_use', id, name, input }`
- Tool result block -- `{ type: 'tool_result', tool_use_id, content: string | ContentBlock[], is_error? }`
- `ImageBlock` -- `{ type: 'image', source: { type, media_type, data?, url? } }`
- `UnknownBlock` -- Forward-compatibility catch-all

**Message types** (discriminated union on `type`):
- `UserMessage` -- User prompts and tool results. Its `toolUseResult` sibling validates against `ToolUseResultSchema`: a union of `string`, the typed `BashToolResultSchema` (CC ≥ 2.1.143 Bash fields — `stdout`/`stderr`/`exitCode`/`interrupted`/`isImage`/`noOutputExpected`/`returnCodeInterpretation`/`persistedOutputPath`/`persistedOutputSize`, all optional, `.passthrough()`), `unknown[]`, and an open `z.record` catch-all (last). The typed Bash variant is exported as `BashToolResult`. `ArtifactToolResultSchema` / `ArtifactToolResult` (not part of the union — parsed separately by `ClaudeTimelineMessage`) models the claude.ai `Artifact` tool's result: `url`/`title`/`path`/`seq`/`updated` plus nested `read` / `file_read` refs, all optional, `.passthrough()`.
- `AssistantMessage` -- Claude responses with token usage
- Both `UserMessage` and `AssistantMessage` carry an optional inline `permissionMode` (CC ≥ 2.1.143). It is five-valued — `default | acceptEdits | bypassPermissions | plan | auto` (`auto` is the risk-evaluating mode added in 2.1.143) — but modeled as `z.string().optional()`, not `z.enum`, so a future upstream mode keeps validating.
- `SystemMessage` -- System events (compact_boundary, api_error, turn_duration, away_summary, `informational`, etc.). The `informational` subtype (CC ≥ 2.1.143) is the once-per-entry onboarding banner — e.g. the "auto mode" notice — carrying an optional `level` ('info' | 'warning' | 'error'); the frontend renders it via `InformationalBanner`.
- `SummaryMessage`, `PRLinkMessage`, `QueueOperationMessage`, `FileHistorySnapshot`
- `AttachmentMessage` -- Side-channel rows whose inner `attachment` field is discriminated on its own `type` (hook_success, hook_blocking_error, edited_text_file, queued_command, deferred_tools_delta, mcp_instructions_delta, plus a catch-all branch for noisy/unknown subtypes)
- Unknown message -- Forward-compatibility catch-all

**Attachment subtypes** (inner discriminated union on `attachment.type`):
- `HookSuccessAttachment`, `HookBlockingErrorAttachment` -- Hook lifecycle output
- `EditedTextFileAttachment` -- Out-of-band user edits (filename + numbered snippet)
- `QueuedCommandAttachment` -- Queued prompts or background-task notifications
- `DeferredToolsDeltaAttachment`, `McpInstructionsDeltaAttachment` -- Mid-session tool/MCP availability changes

**Utility functions:**
- Type guards: `isUserMessage()`, `isAssistantMessage()`, `isTextBlock()`, `isToolUseBlock()`, `isAttachmentMessage()`, etc.
- Attachment subtype discriminators (each narrows `msg.attachment` to the matching branch): `isHookSuccessAttachment()`, `isHookBlockingErrorAttachment()`, `isEditedTextFileAttachment()`, `isQueuedCommandAttachment()`, `isDeferredToolsDeltaAttachment()`, `isMcpInstructionsDeltaAttachment()`
- Content helpers: `hasThinking()`, `usesTools()`, `isToolResultMessage()`, `isSkillExpansionMessage()`
- Command expansion: `isCommandExpansionMessage()`, `getCommandExpansionSkillName()`, `stripCommandExpansionTags()`
- Validation: `validateParsedTranscriptLine()`
- Schema drift detection: `warnIfKnownTypeCaughtByCatchall()`

### codexTranscript.ts -- Codex Rollout Types

Each on-disk Codex line has the envelope `{ timestamp, type, payload }`.
`RawCodexLineSchema` is a `z.union` of the twelve known top-level branches
(`session_meta`, `turn_context`, `response_item`, `event_msg`, `compacted`,
`token_usage_record` — pnkh, `world_state` — zgd6, and the kpqz bookkeeping
lines `inter_agent_communication_metadata`, `dynamic_tools_updated`,
`security_risk_score`, `retained_context`, `realtime_item`, built by the local
`bookkeepingLineSchema` helper with an optional unmodeled payload) plus a
catch-all `CodexUnknownLineSchema` so unfamiliar future types parse without
erroring. Only `inter_agent_communication_metadata` has been observed locally;
the other four kpqz types come from the upstream `rust-v0.172.0` source.
Top-level `inter_agent_communication` is deliberately still unknown until a
real sample exists.

**Top-level inferred types:**
- `RawCodexLine` -- union of all branches (catch-all included)
- `CodexResponseItemLine`, `CodexEventMsgLine` -- the two branches the
  normalizer destructures; the other ten (`session_meta`,
  `turn_context`, `compacted`, `token_usage_record`, `world_state` and the
  five kpqz bookkeeping lines) parse through `RawCodexLine` but their
  per-branch types are local to the schema module.

**Nested payload variants:**
- `response_item.payload` is a union with twelve known shapes
  (`message`, `function_call`, `function_call_output`,
  `custom_tool_call`, `custom_tool_call_output`, `reasoning`,
  `web_search_call`, and kpqz's `agent_message`, `additional_tools`,
  `configuration_update`, `compaction`, `context_compaction`) plus a
  catch-all. `agent_message` models `author` / `recipient` / `content`
  (the message content-block union); the four bookkeeping kpqz shapes are
  bare `{type}` passthroughs. `compaction` / `context_compaction` come from
  the upstream `rust-v0.172.0` source and haven't been observed locally;
  `local_shell_call`, `tool_search_call`, `tool_search_output` and
  `image_generation_call` deliberately stay unknown until real samples exist.
  `function_call_output` / `custom_tool_call_output` `output` is
  `CodexToolOutputSchema`: a string, or (Codex CLI >=0.149.1 exec / wait /
  js, zt7k) an array of the message content-block union.
  `CodexResponseMessage`, `CodexAgentMessage` and `CodexToolOutput` are the
  only exported branch types (used by the normalizer); the others are
  composed via schema unions and don't need exported aliases.
- `event_msg.payload` is a union with twenty known shapes plus a catch-all,
  split three ways per Codex's own `should_persist_event_msg` rollout policy
  (px58 — only these 20 of Codex's 81 `EventMsg` variants can ever reach a
  rollout file; the other 61 are transient/in-memory and stay unmodeled on
  purpose, so an unexpected one appearing is a real forward-compat signal):
  - **Render** (6): `task_started`, `task_complete`, `token_count`,
    `turn_aborted`, `patch_apply_end`, `mcp_tool_call_end`.
  - **Recognized but silent** (14 — parsed as a known shape, produce zero
    render items so they never surface as a "Unrecognized line"
    `CodexUnknownItem`): `user_message`, `agent_message`, `web_search_end`,
    `context_compacted`, `item_completed` (pnkh), plus px58's
    `thread_settings_applied`, `thread_goal_updated`, `thread_rolled_back`,
    `agent_reasoning`, `agent_reasoning_raw_content`, `sub_agent_activity`,
    `entered_review_mode`, `exited_review_mode`, `image_generation_end`.
  - **Genuinely unrecognized**: everything else falls to the catch-all.

  `CodexTokenUsageDetails` (CF-362 — typed `info.last_token_usage` /
  `info.total_token_usage` shape) is exported and consumed by the
  normalizer to attach per-call usage to assistant render items.

**Type predicates** (each narrows away the catch-all so a subsequent
`switch` on `.type` discriminates cleanly between the known branches):
- `isKnownCodexLine(line)`
- `isKnownResponseItemPayload(payload)`
- `isKnownEventPayload(payload)`

**Parse result:**
- `CodexParseResult` -- `{ rawLines, errors, totalLines, successCount, errorCount }`
  produced by `parseCodexJSONL` in `@/services/codexTranscriptService`.

The schema layer never sees a parsed `CodexRenderItem` — that's the
normalizer's output, defined separately in `@/types/codexRenderItem`.

### validation.ts -- Form Validation

- `emailSchema` -- Trimmed, non-empty, valid email, max 255 chars
- `shareFormSchema` -- Share form with public/private mode, recipients, expiration (1-365 days)
- `apiKeyNameSchema` -- Alphanumeric + spaces/hyphens/underscores, max 100 chars
- `createAPIKeySchema` -- Wraps `apiKeyNameSchema`
- `validateForm()` -- Generic schema validator returning typed success/error result
- `getFieldError()` -- Extract first error message for a field

## How to Extend

### Adding a new API response type
1. Define the Zod schema in `api.ts`
2. Export the schema (for use in `api.ts` service) and the inferred type (for consumers)
3. Add to the appropriate parent schema if it's part of a larger response (e.g., add to `AnalyticsCardsSchema`)
4. If you add a field to `SessionListResponseSchema` or `SessionAnalyticsSchema`, the Go-written golden must carry it, or `api.test.ts` fails (see Testing). Add it on the Go side and regenerate the golden with `-update`.

### Adding a new transcript message type
1. Define the message schema in `claudeTranscript.ts`
2. Add it to the `TranscriptLineSchema` union **before** `UnknownMessageSchema`
3. Add the type string to `KNOWN_MESSAGE_TYPES`
4. Export a type guard function
5. Update `claudeMessageParser.ts` to handle the new type

### Adding a new Codex top-level line type
1. Define the schema in `codexTranscript.ts` (use `.passthrough()` + `z.string()` over `z.literal()` for non-tag fields, per forward-compat conventions).
2. Add it to `KnownCodexLineSchema` (the union of known branches) and to `RawCodexLineSchema` is unchanged — it composes `KnownCodexLineSchema` plus the catch-all.
3. Add the type string to `KNOWN_LINE_TYPES` so `isKnownCodexLine` recognizes it.
4. Update `normalizeCodexLines` in `@/services/codexTranscriptService` to produce render items for the new type.

### Adding a new Codex nested payload type (response_item / event_msg)
1. Define the payload schema in `codexTranscript.ts` (`z.literal('your_type')` + `.passthrough()`).
2. Add it to `KnownResponseItemPayloadSchema` or `KnownEventPayloadSchema` accordingly.
3. Add the type string to `KNOWN_RESPONSE_ITEM_PAYLOAD_TYPES` or `KNOWN_EVENT_PAYLOAD_TYPES`.
4. Add a `case` to the matching switch in `normalizeCodexLines` so the new payload produces a render item.

### Adding a new form validation schema
1. Define the Zod schema in `validation.ts`
2. Export both the schema and the inferred `z.infer<>` type
3. Use `validateForm()` in the consuming hook/component

## Invariants / Conventions

- **Schemas validate external data**: Schemas are designed to validate data we don't control (API responses, transcript files). They use `.passthrough()` and `z.string()` (instead of `z.enum()`) for forward compatibility with new field values.
- **Union ordering matters**: In discriminated unions (`TranscriptLineSchema`, `ContentBlockSchema`, `RawCodexLineSchema`, `CodexResponseItemPayloadSchema`, `CodexEventPayloadSchema`), the catch-all branch must be last. Zod tries branches in order and returns the first match.
- **Type predicates for narrowing**: When a union has a catch-all whose discriminator is `z.string()`, TypeScript's switch-narrowing widens the payload to `unknown` because the catch-all matches any literal. The `isKnown*` predicates in `codexTranscript.ts` filter out the catch-all so a subsequent `switch (line.type)` discriminates cleanly. Same trick applies to nested payload unions.
- **Type guards re-exported from `@/types`**: The `src/types/index.ts` file re-exports all type guards and types from `schemas/claudeTranscript.ts`. Components import from `@/types`, not directly from schemas.
- **Schema drift detection**: `warnIfKnownTypeCaughtByCatchall()` logs a console warning when a message with a known `type` string falls through to the catch-all schema, indicating the specific schema needs updating.
- **`AnnotatedItem` backward compatibility**: Accepts both plain strings (legacy) and `{ text, message_id? }` objects, normalizing strings to objects via `.transform()`.

## Design Decisions

- **Zod over TypeScript-only types**: Runtime validation catches backend contract changes immediately rather than letting corrupt data flow through the app silently. Every API call and transcript line is validated.
- **Forward-compatible schemas**: New message types and content block types from future Claude Code versions won't crash the app. Unknown types render with fallback UI and trigger console warnings for developer visibility.
- **Inferred types**: Types are derived from schemas via `z.infer<>` rather than defined separately. This eliminates the possibility of types and schemas drifting apart.
- **Separated validation concerns**: `api.ts` validates server responses, `claudeTranscript.ts` validates external JSONL data, `validation.ts` validates user input. Different trust levels require different schema styles.

## Testing

- `api.test.ts` -- Targeted schema cases (`access_type` vocabularies, dropped flat analytics fields), plus the Go↔Zod wire contract: it parses every Go-written golden (`backend/internal/db/testdata/sessions_list_response/*.json`, `backend/internal/analytics/testdata/analytics_response/*.json`) with the real `SessionListResponseSchema` / `SessionAnalyticsSchema` through `validateResponse`, and checks that each `full.json` carries every key the schema declares (`missingSchemaKeys`; the analytics handler-added keys are listed as exceptions). A renamed or retyped Go JSON field fails here
- `claudeTranscript.test.ts` -- Transcript line parsing, validation error formatting, type guards
- `codexTranscript.test.ts` -- Every documented top-level type and nested payload variant, forward-compat catch-all behavior, `.passthrough()` preservation
- `validation.test.ts` -- Share form validation, email validation, API key name validation

## Dependencies

- `zod` (schema definition and validation)
