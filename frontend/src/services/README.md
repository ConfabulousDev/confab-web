# services/

API client and business logic services. Every backend call goes through `api.ts`'s `APIClient` and every JSON response is Zod-validated. The one documented exception is the fire-and-forget telemetry POST in `transcriptErrorReporting.ts` (see Invariants).

## Files

| File | Role |
|------|------|
| `api.ts` | Centralized API client with Zod-validated endpoints, error classes, and auth handling |
| `jsonlTranscriptLoader.ts` | `createJsonlTranscriptLoader(parse, { reportErrors? })` (ntb2) — the one fetch + cache + incremental loader behind the Claude, Codex and Cursor services. Each service supplies only a parse mapping (`content → { raw, totalLines, errors? }`); the loader owns the per-loader cache keyed `${sessionId}-${fileName}` (`skipCache` refetches), the empty-poll short-circuit, the `line_offset` arithmetic (`totalLines` counts lines that failed to parse), and the validation-error report — once per session per loader, on the initial load or a poll, whichever sees an error first. Returns `{ fetchInitial → { raw, totalLines }, fetchIncremental → { newRaw, newTotalLineCount }, _resetForTest }`; the adapters assign the two fetch methods directly. OpenCode v1 keeps its own loader in `opencodeTranscriptService.ts` (frozen, zk9n) |
| `claudeTranscriptService.ts` | Claude Code transcript: JSONL parsing + validation, and `claudeTranscriptLoader` (the shared loader wired to `parseClaudeJSONL`, reporting under `transcript_validation`) |
| `codexTranscriptService.ts` | Codex rollout transcript: parses the Codex JSONL shape, normalizes raw lines into render items, and exports `codexTranscriptLoader` (the shared loader, reporting under `codex_transcript_validation`). CF-574: each fall-through that produces a `CodexUnknownItem` now sets `reason` (`CodexUnknownReason`) + the precise `unrecognizedType` for the "Report bug" affordance |
| `codexContextBlocks.ts` | `isCodexContextBlock(text)` (z63s) — true when one user-role `input_text` block is context Codex injected into the model history rather than typed by the human. Port of `CONTEXTUAL_USER_FRAGMENT_MATCHERS` in openai/codex @ `rust-v0.172.0` (`codex-rs/core/src/context/contextual_user_message.rs`): AGENTS.md (`# AGENTS.md instructions` … `</INSTRUCTIONS>`), `<environment_context>`, `<external_KEY>`, `<agent_message_board_notification>`, `<skill>`, `<user_shell_command>`, `<turn_aborted>`, `<subagent_notification>`, `<codex_internal_context source="…">` / legacy `<goal_context>`, `<recommended_plugins>`, and three legacy `Warning: …` texts. Uses Rust `str::trim` whitespace and ASCII-only case folding. Kept equivalent to the backend's `isContextBlock` (`backend/internal/codex/contextblocks.go`); both table-test against the repo-root `testdata/codex_contextual_user_blocks.json` |
| `opencodeTranscriptService.ts` | OpenCode transcript: parses the per-message `{ info, parts }` JSONL, normalizes into `OpenCodeRenderItem[]`, and keeps its own fetch / cache / poll code (OpenCode v1 is frozen, zk9n — it is not on the shared `jsonlTranscriptLoader`). CF-574: the accumulated stream is `OpenCodeRawEntry[]` (`RawOpenCodeLine \| OpenCodeInvalidLine`) — malformed lines are kept (not dropped) and, alongside unrecognized message roles and unrecognized part types (outside `KNOWN_OPENCODE_PART_TYPES`), surface as `kind:'unknown'` render items. Non-terminal tool statuses and known-but-ignored part types are deliberate skips, not unknowns |
| `cursorTranscriptService.ts` | Cursor transcript: parses the two-shape Cursor JSONL (`{role, message:{content[]}}` / `{type:'turn_ended', …}`), normalizes into `CursorRenderItem[]`, and exports `cursorTranscriptLoader` (the shared loader; no error reporter). `parseCursorJSONL` keeps malformed lines as `CursorInvalidLine` so line offsets stay aligned for incremental fetch; the normalizer drops `turn_ended` and invalid entries (Cursor MVP has no `unknown` render row), emits one `assistant` item per line plus one `tool` item per `tool_use` block (no output — Cursor records inputs only), and assigns synthetic line-based ids (`${lineIndex}` / `${lineIndex}-${blockIndex}`) since the wire format has no stable id. `cleanCursorAssistantText` (exported, fa3h) strips Cursor's native bare `[REDACTED]` placeholder from assistant text — a trailing bare suffix is removed and a block whose whole content was `[REDACTED]` becomes `""`, so a `[REDACTED]`-only tool turn drops its assistant bubble while its tool rows still render; Confab CLI `[REDACTED:TYPE]` markers are never touched. `parseCursorUserText` (exported, nfbe) splits a user `text` block into `{ prompt, sections }`: `prompt` is the concatenated, trimmed `<user_query>` content (falling back to the raw text when no well-formed envelope is present, so content is never dropped); `sections` is every other recognized top-level tagged block (injected context — rules / attached files / manually attached skills) carried for the collapsible-context UI (0rcv). The normalizer emits the user row with `text = prompt` (envelope tags never render) and `sections` attached; an empty query emits no row. `attachCursorTimestamps` (exported, ce79) attaches ESTIMATED per-row `timestamp`s (ISO 8601) by linear interpolation over `CursorTimestampBounds` (`start` = session `firstSeen`, `end` = `lastSyncAt`): each distinct wire line is one conversation row spaced evenly across `[start, end]` (first row = start, last = end), tool items inherit their parent line's time (shared line-index prefix on the synthetic id), a single row gets `start`, and a missing/unparseable/inverted bound returns the items unchanged (no `timestamp` → row header omits the time). `extractCursorModel()` is always `undefined` |
| `claudeMessageParser.ts` | Extracts display-ready data from raw Claude transcript messages |
| `transcriptErrorReporting.ts` | Shared `reportTranscriptErrors(sessionId, errors, category)` — builds the `/api/v1/client-errors` payload (slice to 50, 500-char raw preview) and fire-and-forgets the POST with a raw `fetch` — deliberately not `APIClient` (see Invariants). The Claude/Codex services are thin wrappers passing their own `category`; per-session dedup lives in `createJsonlTranscriptLoader` (c8gn, ntb2) |

## Key Components

### api.ts -- API Client

A singleton `APIClient` class that wraps `fetch` with:

- **Zod validation**: All responses are validated at runtime. Methods like `getValidated()`, `postValidated()`, `patchValidated()` parse responses through Zod schemas from `@/schemas/api.ts`. Additional helpers: `deleteVoid()` for DELETE operations, `getString()` for plain text responses, and `getValidatedIfModified()` for conditional GETs (resolves `null` on 304 Not Modified; used by `analyticsAPI.get`). Any `RequestInit` field (`cache`, `signal`, …) passes through the options.
- **Auth handling**: 401 responses trigger `handleAuthFailure()` (redirect to `/`) unless the endpoint is in the skip list (e.g., `/me`, `/sessions/:id`).
- **Error classes**: `APIError`, `AuthenticationError`, `NetworkError` with status codes and backend error message extraction. `APIValidationError` (a Zod-schema mismatch on a 200 body) is defined in `@/schemas/api.ts` and re-exported here so UI can `instanceof`-distinguish it from an HTTP `APIError` (cd3z).
- **Credential management**: All requests include `credentials: 'include'` for cookie-based auth.
- **Read-only demo**: a 403 `{"error":"read_only_user"}` on any call fires the CF-483 read-only toast before the `APIError` is thrown.
- **`apiErrorMessage(err, fallback)`**: the message to show for a failed call: the backend message of an `APIError` (incl. `AuthenticationError`), else `fallback`. Use it instead of hand-writing `err instanceof APIError ? err.message : …`.
- **Query helpers**: `rangeParams(sp, {startDate, endDate})` sets `start_ts` (local midnight), `end_ts` (exclusive, +1 day) and always `tz_offset`; `setList(sp, key, values)` sets a comma-joined list only when non-empty. Shared by `sessionsAPI.list`, `trendsAPI`, `orgAnalyticsAPI` and `orgReposAPI`.

#### Exported API namespaces

| Namespace | Methods | Description |
|-----------|---------|-------------|
| `sessionsAPI` | `list(filters, cursor = '', {signal})`, `get`, `updateTitle`, `delete`, `getShares`, `createShare`, `revokeShare` | Session CRUD and sharing. `list` owns the filter wire format (`repo`/`branch`/`owner`/`provider` comma-joined, `q`, `scope`, `cursor`) |
| `authAPI` | `me`, `config` | Current user info; public `/auth/config` (providers, feature flags, version), read once by `AppConfigProvider` |
| `pricingAPI` | `get` | Public `/pricing` model price table, installed at bootstrap by `contexts/fetchPricing.ts` |
| `syncFilesAPI` | `getContent` | File content retrieval with optional `line_offset` |
| `keysAPI` | `list`, `create`, `delete` | API key management |
| `sharesAPI` | `list` | List user's share links |
| `githubLinksAPI` | `list`, `create`, `delete` | GitHub link management |
| `analyticsAPI` | `get`, `regenerateSmartRecap` | Session analytics with 304 support (`getValidatedIfModified`; `cache: 'no-store'` when there is no `as_of_line`) |
| `trendsAPI` | `get` | Aggregated trends with epoch-based date params |
| `orgAnalyticsAPI` | `get` | Organization-level analytics |
| `orgReposAPI` | `get` | Repo filter options for org analytics |
| `adminAPI` | `listUsers`, `createUser`, `deactivateUser`, `activateUser`, `grantAdmin`, `revokeAdmin`, `deleteUser`, `listSystemShares`, `createSystemShare`, smart-recap prompt get/set/delete and regenerate, card invalidation, unpriced models, session insights, precompute failures | Admin console (`/api/v1/admin/*`) |

#### Error classes

```typescript
class APIError extends Error { status: number; statusText: string; data?: unknown }
class AuthenticationError extends APIError { /* always status 401 */ }
class NetworkError extends Error { /* fetch TypeError */ }
class APIValidationError extends Error { endpoint: string; zodError: z.ZodError } // 200 body failed Zod (re-exported from @/schemas/api)
```

### claudeTranscriptService.ts -- Transcript Processing

Handles the full lifecycle of transcript data:

1. **Fetching**: `claudeTranscriptLoader` (from `createJsonlTranscriptLoader`) retrieves JSONL via `syncFilesAPI.getContent()`
2. **Parsing**: `parseClaudeJSONL()` splits on newlines, validates each line with Zod, and pre-filters metadata-only records listed in `SKIPPED_MESSAGE_TYPES` (currently `progress`, `permission-mode`, `ai-title`, `last-prompt`, `agent-name`, `mode`, `agent-color`, `custom-title`, `atis-latch`, `file-history-delta`, `cost-state`, `bridge-session`, `api-request`, `api-request-blob`, `api-request-shape`, `artifact-autoreact-ledger`, `artifact-comment-monitor`, `agent-setting`, `frame-link`, `continued-in`, `session-owner`, `tools-used`, `fork-context-ref`, `data-flow-records`). `attachment` rows are no longer pre-skipped — they parse via `AttachmentMessageSchema` and the categorizer hides noisy subtypes (CF-346)
3. **Caching**: In-memory cache keyed by `sessionId-fileName`, with `skipCache` option for fresh loads
4. **Incremental updates**: `claudeTranscriptLoader.fetchIncremental()` fetches only lines after a given offset
5. **Error reporting**: Validation errors from the initial load or a poll are reported to `/api/v1/client-errors` (fire-and-forget, deduplicated per session)

Key exports:
- `claudeTranscriptLoader` -- `fetchInitial(sessionId, fileName, skipCache?) → { raw, totalLines }` and `fetchIncremental(sessionId, fileName, currentLineCount) → { newRaw, newTotalLineCount }`; assigned directly to `claudeAdapter`
- `reportClaudeTranscriptErrors(sessionId, errors)` -- Sends to `/api/v1/client-errors` with `category: 'transcript_validation'`
- `parseClaudeJSONL(jsonl)` -- Parse JSONL string into validated `TranscriptLine[]`

### codexTranscriptService.ts -- Codex Transcript Processing

Provider-specific parser for the Codex rollout JSONL (`{ timestamp, type, payload }`
envelopes with nested `payload.type` discriminators). Splits the work into two
passes so the React layer can re-derive items from raw lines in `useMemo`
without re-fetching:

1. **`parseCodexJSONL(jsonl)`** -- Validates each line against
   `RawCodexLineSchema` from `@/schemas/codexTranscript`. Returns
   `{ rawLines, errors, totalLines, successCount, errorCount }`. Bad lines are
   recorded but do not abort the parse. `totalLines` reflects non-empty input
   lines so the line-offset incremental fetch stays in sync.
2. **`normalizeCodexLines(rawLines)`** -- Pure synchronous transform that
   collapses the rich, partially-redundant Codex stream into a clean
   `CodexRenderItem[]` for the timeline. Responsibilities:
   - Drop noise: `session_meta`, `turn_context`,
     `event_msg.task_started`, `event_msg.user_message`,
     `event_msg.agent_message`, `response_item.message[role=developer]`,
     `event_msg.web_search_end`, `event_msg.context_compacted` (CF-368),
     `event_msg.item_completed` (every item subtype — the `AgentMessage` case
     mirrors the canonical `response_item.message` emitted moments later; no
     other subtype has a distinct row), the top-level `token_usage_record`
     (aggregate telemetry; usage attribution stays solely on
     `event_msg.token_count`, below — pnkh), and the top-level `world_state`
     (periodic environment/instructions/skills snapshot; no analyzer or UI
     consumes it — zgd6).
   - **kpqz — Codex CLI 0.172.0 record types.** Silently dropped:
     `response_item.additional_tools` (tool catalog),
     `response_item.configuration_update` (reasoning-effort control),
     `response_item.compaction` / `context_compaction` (encrypted blobs), and
     the top-level `inter_agent_communication_metadata` (`{trigger_turn}`,
     written just before each agent message), `dynamic_tools_updated`,
     `security_risk_score`, `retained_context` and `realtime_item`.
     `response_item.agent_message` (parent ↔ subagent message, whose text
     appears nowhere else in the rollout) emits a `CodexAgentMessageItem`
     (`kind: 'agent_message'`, `author`, `recipient`, `text`, optional
     `images`) via the shared `joinMessageText` (`joinContentBlocks` with
     `trim: true`); it's dropped only when it has
     neither text nor images.
     (`session_meta` and `turn_context` are dropped from the render stream
     but their `payload.model` is plucked first — see below.)
   - **px58 — 9 more recognized-but-silent `event_msg` types**, whitelisted
     per Codex's own `should_persist_event_msg` rollout policy so they no
     longer fall through to a misleading "Unrecognized line"
     `CodexUnknownItem`: `thread_settings_applied` (config snapshot, not
     conversation content — the originally reported bug),
     `thread_goal_updated` / `thread_rolled_back` (internal thread
     bookkeeping), `agent_reasoning` / `agent_reasoning_raw_content`
     (legacy-history-mode mirrors of `response_item.reasoning`),
     `sub_agent_activity` (subagent lifecycle telemetry; the parent-side
     `spawn_agent`/`wait_agent` function_calls remain the analytics source),
     `entered_review_mode` / `exited_review_mode` (review-mode markers, no
     dedicated divider), and `image_generation_end` (its
     `response_item.image_generation_call` sibling is itself unhandled today,
     so there's no tool-call draft to enrich — real rendering is a separate
     follow-up).
   - **CF-362 — `event_msg.token_count`**: never emits a render item, but
     walks `items` backwards to find the most-recent assistant item whose
     `usage` is still undefined and attaches `info.last_token_usage` to it
     (handles multi-API-call turns: each `token_count` binds to its own
     assistant message). No-op if the delta is missing or no assistant has
     been emitted yet.
   - **z63s — injected context in user messages.** For `role: user`
     messages only, drop every `input_text` block `isCodexContextBlock`
     classifies as injected context (AGENTS.md, `<environment_context>`,
     `<skill>`, `<turn_aborted>`, `<user_shell_command>`, …) before joining
     the rest. A message left with no text and no images emits no row, so the
     first `user` row is the human's real prompt. Assistant messages and
     `response_item.agent_message` are not filtered.
   - Strip the Codex exec output preamble (`Chunk ID:`, `Wall time:`,
     `Process exited with code:`) and surface the parsed exit code + wall
     time as `execMetadata`.
   - Pair `function_call` ↔ `function_call_output` by `call_id`.
   - **zt7k — list-shaped tool outputs.** Codex CLI >=0.149.1 writes exec /
     wait / js `output` as a list of content blocks. `readToolOutput` runs it
     through `joinContentBlocks` with `trim: false` (command output keeps its
     exact text): text blocks join into `rawOutput`, image URLs into the
     item's `images`. An `exec` / `wait` output opening with `Script failed`
     sets `status: 'failed'` (over an `exec`'s inline `completed`), mirroring
     the backend parser so the transcript and the Tools card agree.
   - Pair `custom_tool_call` ↔ `custom_tool_call_output` ↔
     `event_msg.patch_apply_end` (merges structured patch info into the
     existing draft).
   - Track the running model from `session_meta.model`,
     `turn_context.model`, and `task_started.model`; attach it to each
     assistant render item. Codex CLI ~0.130+ (CF-379) writes the model
     per-turn into `turn_context`; older CLIs put it on `session_meta` or
     `task_started`. Mirrors the backend parser's fallback chain
     (`handleSessionMeta`, `handleTurnContext` and the `task_started` case of
     `handleEventMsg` in `backend/internal/codex/parser.go`).
   - Emit `CodexReasoningHiddenItem` placeholders for encrypted reasoning
     lines, `CodexTurnSeparatorItem` per `task_complete` (with
     `durationMs` + `timeToFirstTokenMs`), and `CodexCompactedItem` per
     `compacted` line.
   - Fall back to `CodexUnknownItem` for any top-level or nested type that
     isn't recognized, so forward-compat additions are visible instead of
     silently dropped.
   - **CF-360 — `lineId`**: stamps every emitted item with `String(idx)`,
     where `idx` is the item's position in the input `rawLines` array. The
     id is monotonic, unique per item, and stable across re-renders of the
     same append-only `rawLines` stream. (CF-360's `?msg=<lineId>` deep link
     relied on it; CF-475 moved deep links to the row's ISO 8601 timestamp, so
     `lineId` is now the row identity that maps filtered rows back to the
     unfiltered stream.) Multi-line items (tool_call + output pairing,
     compaction) keep the `lineId` of the line that *created* them; output
     mutations preserve `lineId` through the existing spread-update pattern.
     See `@/types/codexRenderItem` for the full invariant doc.

Key exports:
- `codexTranscriptLoader` -- The shared JSONL loader wired to
  `parseCodexJSONL`: `fetchInitial` returns `{ raw, totalLines }` (cached),
  `fetchIncremental` returns `{ newRaw, newTotalLineCount }`. `useTranscriptData`
  appends raw lines to its accumulated state and re-derives items via
  `codexAdapter.normalize`.
- `extractCodexModel(rawLines)` -- Pure helper (CF-386). Walks parsed rollout
  lines and returns the first non-empty `payload.model` from a `session_meta`
  or `turn_context` envelope, matching the backend Codex parser's fallback
  chain (`handleSessionMeta` / `handleTurnContext` in
  `backend/internal/codex/parser.go`). Called by `codexAdapter.extractModel`,
  which `SessionViewer` uses to derive the Codex session header's model name.
  Returns `undefined` when no envelope carries a non-empty string model.
  Replaces CF-383's `fetchCodexSessionMeta`, which read only the first line
  and missed the canonical `turn_context` source.
- `parseCodexJSONL`, `normalizeCodexLines` -- Used directly by tests and
  Storybook stories; exposed so consumers don't need to re-fetch to re-derive.
- `reportCodexTranscriptErrors(sessionId, errors)` -- Sends to
  `/api/v1/client-errors` with `category: 'codex_transcript_validation'`
  (separate from Claude's `transcript_validation` for independent triage).

### claudeMessageParser.ts -- Message Display

Transforms raw `TranscriptLine` objects into display-ready `ParsedMessageData`:
- Determines role (`user`, `assistant`, `system`, `unknown`)
- Extracts content blocks, timestamp, model name
- Classifies message subtypes (tool result, thinking, tool use)
- Handles all message types: user, assistant, system, summary, file-history-snapshot, queue-operation, pr-link, unknown

Key exports:
- `parseClaudeMessage(message)` -- Returns `ParsedMessageData`
- `extractClaudeTextContent(content)` -- Plain text extraction for search indexing and clipboard
- `extractClaudeMessageText(message)` -- CF-359 — bridges a `TranscriptLine` to the generic `useTranscriptSearch` hook (composes `parseClaudeMessage` + `extractClaudeTextContent`). Stable module reference so passing it as an effect-dependency doesn't churn the search index
- `stringifyUnknownClaudeMessage(message)` -- btxt — 2-space-indented JSON for an unrecognized line, with a `String(value)` fallback if serialization throws. Used by `parseClaudeMessage` (the unknown branch embeds the raw payload after the `Unknown message type: …` line so it is searchable) and by `ClaudeTimelineMessage`'s raw-JSON view. Local twin of Codex's `stringifyForDisplay` (`components/transcript/codex/codexFormat.ts`)

## How to Extend

### Adding a new API endpoint
1. Add the Zod schema to `@/schemas/api.ts`
2. Add the endpoint method to the appropriate namespace in `api.ts`
3. Use `getValidated()`, `postValidated()`, `patchValidated()`, `putValidated()` or `deleteValidated()` for type-safe responses, `deleteVoid()` for body-less deletes, or `getValidatedIfModified()` for a conditional GET that may return 304
4. Pass per-request fetch options (`cache`, `signal`) through the method's options; never call `fetch` directly

### Adding a new message type
1. Add the schema to `@/schemas/claudeTranscript.ts`
2. Add a type guard in the same file
3. Add a rendering branch in `claudeMessageParser.ts`'s `parseClaudeMessage()` function
4. Update `extractClaudeTextContent()` if the new type has searchable text

## Invariants / Conventions

- All API responses are Zod-validated at runtime -- schema mismatches throw an `APIValidationError` (wrapping the `ZodError`) via `validateResponse()`
- No raw `fetch` outside `APIClient`, with one exception: `transcriptErrorReporting.ts` POSTs `/api/v1/client-errors` directly. That endpoint requires a session, so through `APIClient` an anonymous public-share viewer would be redirected to `/` on 401 and a demo user would get a read-only toast, both for invisible telemetry. Keep it raw and fire-and-forget.
- The API client is a singleton (`const api = new APIClient()`)
- 401 handling is centralized: all endpoints redirect to `/` on 401 unless explicitly skipped
- Transcript `line_offset` tracking uses total JSONL lines (not parsed message count) to stay in sync with the backend
- Backend error messages follow `{"error": "message"}` format and are extracted by `APIError`

## Design Decisions

- **Zod-validated responses**: Every API response is parsed through a Zod schema. This catches backend contract changes at runtime rather than letting invalid data silently corrupt the UI.
- **Conditional analytics requests**: `analyticsAPI.get()` sends `as_of_line` to get 304 Not Modified when data hasn't changed, reducing bandwidth for polling.
- **Fire-and-forget error reporting**: Transcript validation errors are reported to the backend for observability but never block the user. The UI gracefully skips invalid lines.
- **Epoch-based date parameters**: `trendsAPI` and `orgAnalyticsAPI` convert local dates to epoch seconds with timezone offset to ensure correct daily grouping regardless of server timezone.

## Testing

- `api.test.ts` -- API client error handling, auth flow, response validation
- `jsonlTranscriptLoader.test.ts` -- Shared loader spec (ntb2): cache hit / `skipCache` / per-file keys / per-loader isolation, empty-poll short-circuit, offset arithmetic counting failed lines, once-per-session error reporting across load and poll
- `claudeTranscriptService.test.ts` -- JSONL parsing, validation error handling, `claudeTranscriptLoader` wiring (offsets, `transcript_validation` reports)
- `codexTranscriptService.test.ts` -- Codex JSONL parsing + normalization, fixture-driven (`src/test-fixtures/codex-rollout.jsonl`); `codexTranscriptLoader` wiring (`codex_transcript_validation` reports)
- `codexContextBlocks.test.ts` -- `isCodexContextBlock` parity table against the repo-root `testdata/codex_contextual_user_blocks.json`, which the backend's `contextblocks_test.go` also loads (z63s)
- `claudeMessageParser.test.ts` -- Message parsing for all message types, text extraction

## Dependencies

- `zod` (runtime response validation)
- `@/schemas/api` (response schemas and types)
- `@/schemas/claudeTranscript` (transcript line schemas)
- `@/schemas/codexTranscript` (Codex rollout schemas + `isKnown*` type predicates)
- `@/types/codexRenderItem` (Codex render-item types)
- `@/utils/sessionErrors` (401 redirect skip list)
- `@/utils/utils` (`isRecord` for safe shape inspection without `as` casts)
