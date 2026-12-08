# codex

Parser for OpenAI Codex CLI rollout JSONL files.

## Purpose

Codex sessions are uploaded to Confab as JSONL rollouts emitted by the Codex
CLI. This package normalizes those files into a structured representation
(`ParsedRollout`) that the `analytics` package consumes for cards, smart
recap, and the search index — the analogue of how `analytics.parser` parses
Claude Code transcripts.

The package also exposes a standalone user-message extractor (`firstuser.go`)
for callers that need only the human prompt off a single line, without parsing
the whole rollout — the sync ingest path uses it to derive `first_user_message`.

The frontend has its own Codex parser (`frontend/src/services/codexTranscriptService.ts`)
for transcript rendering. The Go parser here is independent and serves the
backend pipelines.

## Files

| File | Role |
|------|------|
| `parser.go` | `ParseRollout([]byte) (*ParsedRollout, error)` plus the streaming state machine, line dispatch, tool-call pairing, list-shaped tool output decoding (`toolOutputText`), per-payload decode-failure recording (`decode`), exec_command output-preamble parsing, subagent spawn/wait routing, `<skills_instructions>` catalog and `<skill>` invocation extraction, per-block dropping of injected context from user messages (`dropContextBlocks`), and the >=0.149.1 `item_completed` item dispatch (`handleItemCompleted`). |
| `contextblocks.go` | `isContextBlock(text) bool` (z63s) — true when one user-role `input_text` block is context Codex injected rather than typed by the human. Port of `CONTEXTUAL_USER_FRAGMENT_MATCHERS` in openai/codex @ `rust-v0.172.0` (`codex-rs/core/src/context/contextual_user_message.rs`, generic `matches_marked_text` in `codex-rs/context-fragments/src/fragment.rs`). Also `isSkillBlock`, used to record `SkillInvocation`s. Kept equivalent to the frontend's `isCodexContextBlock` (`frontend/src/services/codexContextBlocks.ts`). |
| `contextblocks_test.go` | Parity table against the repo-root `testdata/codex_contextual_user_blocks.json` (also loaded by the frontend's `codexContextBlocks.test.ts`, so the two classifiers can't drift), plus parser-level cases: the AGENTS.md + env-context first message yields no user message, each context kind is dropped, a prompt block next to a `<skill>` block survives while the skill is still recorded, and assistant text is never classified. |
| `types.go` | `ParsedRollout`, `Turn`, `Message`, `ToolCall`, `TokenUsage`, `CompactionEvent`, `ValidationError`, plus `SkillInvocation`, `SubagentSpawn`, `SkillAvailable` (CF-443) and `FileEdit` (m2ky). Pure data types — no imports beyond `time`. |
| `firstuser.go` | `UserMessageFromLine(string) string` (exported) and its payload-level helper `eventMsgUserText(json.RawMessage) string` — extract the human-typed prompt from an `event_msg` line across both wire eras (`user_message` on <=0.130.0, `item_completed` → `UserMessage` on >=0.149.1). Reads the event_msg stream only; the user-role `response_item` stream is injected context (`<environment_context>`, AGENTS.md), never the prompt. Returns `""` for anything underivable. |
| `firstuser_test.go` | Unit tests for the two extractors against wire shapes captured from real rollouts: both eras, mixed `text`/`skill` content parts, and the response_item / non-UserMessage lines that must yield `""`. |
| `itemcompleted_test.go` | Unit tests for the >=0.149.1 `item_completed` dispatch (m2ky): FileChange → sorted `FileEdits`, CommandExecution → `ParsedCommands` (kind + path), Extension `web.search` → synthesized tool call, unobserved Extension kinds and unhandled item types skipped, UserMessage/AgentMessage deliberately not double-recorded, a mixed-era rollout, and malformed items. Fixture lines reproduce real captured wire shapes. |
| `parser_test.go` | Unit tests against the fixtures below. Covers the legacy parser scenarios plus CF-443 (session_meta field extraction for every real `source` shape, which the parser ignores, `<skills_instructions>` catalog, `<skill>` invocation extraction + dropping, `spawn_agent` / `wait_agent` routing, `<subagent_notification>` stripping, completion-text truncation). |
| `parser_lines_test.go` | Unit tests for line splitting and the 32 MiB line cap (e9qd): a 5 MiB tool output parses in full, a line one byte over the cap is skipped as one `ValidationError` while later lines still parse, a line exactly at the cap is kept, and CRLF / no-trailing-newline / blank-line / empty inputs keep the old scanner's counts and line numbers. |
| `parser_edges_test.go` | Branch-level edge cases: an output arriving after its call's turn closed attaches to the original call (no orphan), an inline terminal status survives a later `*_output`, `parseExecOutput` with/without preamble or sentinel, `payload.type` decode failures recorded with line + type, a failed `web_search_call`, `task_complete` with no `task_started`, unix-seconds conversion (fractional, zero → nil), and a spawn output without `agent_id` that a `wait_agent` cannot resolve. |
| `listoutput_test.go` | zt7k: list-shaped tool outputs (text joined, images → `[image]`, empty / unknown blocks skipped, empty list and `null` → `""`), an object output recorded with the call left unchanged, the `Script failed` verdict on `exec` / `wait` only (no double count for a yielded script), orphan outputs typed by payload type with their line, a decode failure recorded for each of the 14 typed payloads, and the content-string decodes that stay silent. |
| `testdata/sample_rollout.jsonl` | Legacy fixture: session_meta, three completed turns (turn 3 carries an inline-failed `custom_tool_call` per CF-438), function_call + custom_tool_call, web_search_call, encrypted reasoning, non-null `token_count.info`, a compacted line, an unknown top-level type (forward-compat), and a trailing orphan `function_call_output`. |
| `testdata/sample_rollout_with_skill_invocation.jsonl` | CF-443: developer message with `<skills_instructions>` catalog plus a user message wrapping a single `<skill>` invocation. |
| `testdata/sample_rollout_parent_with_spawns.jsonl` | CF-443: parent-side rollout with two `spawn_agent` calls (one completed, one failed) and a `wait_agent` reporting both outcomes, plus a `<subagent_notification>` user-message artifact. |
| `testdata/sample_rollout_modern.jsonl` | m2ky: a >=0.149.1-era rollout — session_meta without `model`, `item_completed` items (UserMessage, Reasoning, two CommandExecutions with `parsed_cmd`, an `Extension` web.search, a FileChange with one `update` and one `add`, AgentMessage), plus the response_item twins (`custom_tool_call` name `exec` whose `input` is JavaScript, and the user/assistant messages) that prove the two streams both carry the conversation. |
| `testdata/sample_rollout_code_mode.jsonl` | zt7k: hand-built, redacted >=0.149.1 "code mode" tool outputs cloned from captured shapes: `exec` with two text blocks (one holding a `[REDACTED:API_KEY]` marker), an `exec` `Script failed`, an `exec` with text + an empty text block + a 1×1 PNG `input_image`, a yielded `exec` (string `Script running …`) whose `wait` reports `Script failed`, a `js` list output, and an orphan list `custom_tool_call_output`. |

## Parser contract

`ParseRollout` consumes the rollout bytes, splits lines with no buffering
limit, skips lines over 32 MiB as `ValidationError`s, and applies the
following rules:

1. **Unreadable lines**: a JSON-decode failure, or a line over the 32 MiB
   `maxLineBytes` cap, skips the line, records a `ValidationError` (with
   `Line` set and `Type` empty) and continues. ParseRollout never fails the
   whole rollout because of one line; its error return is always nil. The cap
   is twice the 16 MB upload body bound, so it only guards input from other
   paths.
2. **Top-level types**: `session_meta`, `turn_context`, `response_item`,
   `event_msg`, `compacted`. Unknown top-level types are skipped silently
   (forward-compat); they are NOT recorded as errors. `turn_context` is
   inspected only for its `model` field — Codex CLI ~0.130+ moved `model`
   out of `session_meta` into `turn_context`, so the first `turn_context`
   fills session-level `Model` when `session_meta.model` is absent, and
   fills `Turn.Model` when `task_started` carried no model.
3. **Turn boundaries**: a new turn begins on `event_msg.task_started` (or
   implicitly on the first response_item if no task_started has fired).
   Closes on `event_msg.task_complete`. Files ending mid-turn leave the last
   turn open with nil `CompletedAt`/`DurationMs`.
4. **Tool-call pairing**: each `call_id` is indexed; `function_call` and
   `custom_tool_call` create the entry; `*_output` populates `Output` and
   `Status` (see rule 5 for the output shapes); `event_msg.patch_apply_end` overrides `Status` to `"failed"`
   when `success: false`. A `custom_tool_call` carrying `status: "completed"`
   or `status: "failed"` inline (e.g. `apply_patch` reporting failure on the
   call rather than via a later `patch_apply_end`) propagates that status
   onto the open ToolCall immediately; unknown statuses fall through to
   `"pending"` for a later `*_output` to resolve (CF-438). **Orphan outputs**
   (a `*_output` with no matching call) create a synthetic ToolCall named
   `"<unknown>"` in an implicit turn so transcript and search still surface
   the output text, and append a `ValidationError` per occurrence (with the
   line and the output's payload type) so downstream consumers can detect the
   anomaly.
5. **Tool output shapes** (zt7k): `output` is a string, or — on Codex CLI
   >=0.149.1, for `exec`, `wait` and `js` — a list of content blocks.
   `toolOutputText` joins the non-empty `input_text` / `output_text` blocks
   with `"\n"` and writes each `input_image` / `output_image` as an `[image]`
   line in place; the image data is never kept. `null` is `""`; any other
   JSON kind fails the payload decode (rule 14) and leaves the call as it was.
   - **exec_command output preamble** (`Chunk ID:`, `Wall time:`, `Process
     exited with code N`, `Output:\n`): parsed into `ExitCode`, `WallTimeMs`,
     and the body. Mirrors the frontend's `parseExecOutput`.
   - **Code-mode verdict**: an `exec` or `wait` output starting with
     `Script failed` sets `Status` to `"failed"`, overriding the inline
     `"completed"` an `exec` custom_tool_call carries. The header stays in
     `Output`. A yielded script's `exec` prints `Script running …` and stays
     completed; only the `wait` that reports the failure counts it. Mirrored
     by the frontend's `codexTranscriptService`.
6. **`compacted`**: append a `CompactionEvent`; do NOT drop prior turns.
   The rollout file is the source of truth; `replacement_history` is for
   CLI resume, not analytics.
7. **Encrypted reasoning**: increment `ReasoningCount` (per turn); no
   displayable text is recorded.
8. **TokenUsage**: the rollout's **own** usage, summed per request — not the
   wire's running `total_token_usage` (23h5). For each `event_msg.token_count`
   whose `info` and `info.total_token_usage` are non-null (`addTokenCount`):
   1. If the total equals the previous such event's total in **every** field,
      skip it. Codex re-emits `token_count` with an unchanged total; counting
      those would over-count.
   2. Otherwise add `info.last_token_usage` (the usage of the one request
      behind the event), per field. If `last_token_usage` is absent, add
      `this total − previous total`; for the first event, or when any field
      went down (a restart), add the whole total.
   3. Remember this total as the previous one.

   Why not the last running total:
   - **Forks.** A forked user thread (`codex fork`, "branch in new chat";
     `session_meta.forked_from_id`) has its counter seeded with the parent's
     total. Sample (0.170.0): parent 17,270; the fork's only event has total
     39,851 and last 22,581. The fork reports 22,581, so the parent's tokens
     are not counted in both sessions. Subagent forks start at zero and are
     unaffected.
   - **Restarts.** The running total restarts on resume, and at a compaction
     on 0.130.0 it becomes all-zero categories with `total_tokens` set to the
     context window. The last total then under-reports (one resumed 0.153.2
     rollout: 11,478,836 by last total, 15,201,231 by summed deltas).

   When the total never restarts and the thread is not a fork, the sum equals
   the final running total.

   **Known gap:** an older Codex is reported to copy the parent's history,
   `token_count` events included, into the fork's rollout instead of
   referencing it via `history_base`. Those events would count as the fork's
   own. Not reproduced and no sample exists (follow-up ticket filed from
   23h5).

   CachedInputTokens and `CacheWriteInputTokens` (from
   `cache_write_input_tokens`) are both SUBSETS of InputTokens (OpenAI
   semantics) — callers that bill them separately must subtract both before
   applying the uncached rate.
9. **Developer-role messages**: dropped after first scanning for a
   `<skills_instructions>` block. The first such block populates
   `AvailableSkills` (parsed from `### Available skills` bullets); subsequent
   blocks are ignored.
10. **Injected context in user messages** (z63s): every user-role
    `input_text` block that `isContextBlock` classifies as Codex-injected
    context (AGENTS.md, `<environment_context>`, `<skill>`, `<turn_aborted>`,
    `<user_shell_command>`, `<subagent_notification>`,
    `<codex_internal_context>`, …) is dropped before the remaining blocks are
    joined. Classification is per block, as upstream does it: a wrapper
    embedded inside a block the human typed stays in the text. Each dropped
    `<skill>` block appends one `SkillInvocation` per wrapper.
    `<subagent_notification>` data is sourced from `wait_agent` output
    instead. If nothing but whitespace remains, the message is dropped, so
    AGENTS.md no longer counts toward `UserMessages`, the Session card's
    prompt counts, recap or search text. Cards computed before z63s keep the
    old counts until they recompute for another reason (no card-version bump).
11. **`spawn_agent` / `wait_agent` function_calls** (CF-443): routed out of
    `Turn.ToolCalls`. `spawn_agent` appends a `SubagentSpawn` with
    `agent_type`, `message`, `reasoning_effort`, `fork_context`; its
    `function_call_output` fills `ResultAgentID` + `ResultNickname` and
    indexes the spawn by agent_id. A later `wait_agent` output (matched via
    that index) sets `Completed` (true iff status key is `"completed"`),
    `CompletionStatus`, and `CompletionText` (truncated to 1000 chars).
    Orphan spawns (no `wait_agent` in the rollout) remain `Completed=false`.

12. **`event_msg.item_completed`** (>=0.149.1): dispatched by `item.type`.
    `CommandExecution` appends each `parsed_cmd[]` entry's `type` and `path`
    to `Turn.ParsedCommands`; `FileChange` flattens `item.changes` into
    `Turn.FileEdits`, **sorted by path** so downstream accumulation never
    depends on JSON map order; `Extension` with `kind: "web.search"`
    synthesizes a `ToolCall` named `web.search` (mirroring the <=0.130.0
    `web_search_call` synthesis). `UserMessage`, `AgentMessage`, `Reasoning`,
    `ImageView` and unknown item types are deliberately **not** recorded — see
    "Wire-format eras" below. Items are never recorded as tool calls apart from
    that one synthesis.
13. **`handleEventMsg`'s top-level `default:` branch** (px58): every other
    `event_msg.payload.type` the parser sees falls here and is silently
    ignored — no crash, no analytics impact. Mirrors the frontend's
    `KNOWN_EVENT_PAYLOAD_TYPES` recognize-but-silent set: redundant with the
    response_item stream (`user_message`, `agent_message`,
    `agent_reasoning`, `agent_reasoning_raw_content`); redundant with the
    top-level `compacted` line (`context_compacted`); redundant with a
    call_id-paired response_item already resolved above (`web_search_end`,
    `mcp_tool_call_end`); or internal thread bookkeeping with no analytics
    use today (`thread_settings_applied`, `thread_goal_updated`,
    `thread_rolled_back`, `sub_agent_activity`, `entered_review_mode`,
    `exited_review_mode`, `image_generation_end`). Anything not on this list
    also lands here — Codex's own `should_persist_event_msg` rollout policy
    says nothing else should ever reach a rollout file, so an unrecognized
    arrival here is a forward-compat signal, not a bug.
14. **Payload decode failures** (zt7k): every known payload (`session_meta`,
    `turn_context`, `payload.type` itself, each response_item and event_msg
    type the switches handle, `item_completed`, `compacted`) decodes through
    `parser.decode`, which records a failure as a `ValidationError` with the
    line, the top-level type and a `"<kind> decode: …"` reason, and skips the
    line. Two exceptions: a `compacted` line still records its
    `CompactionEvent` (count 0), and an `item_completed` whose `item` is
    missing or `null` is skipped silently. Strings *inside* tool payloads
    (`spawn_agent` arguments, `spawn_agent` / `wait_agent` results) are tool
    content rather than rollout schema, so their decode failures stay silent.

## Wire-format eras

Codex reshaped its rollout format at **0.149.1** (~2026-08-25). Old rollouts
live in the object store forever, so both shapes are supported permanently; the
pre-0.149 shape is frozen, so this does not grow over time. Handling is
**per-event, with no rollout-level era switch** — a session started before a CLI
upgrade and resumed after it contains both shapes in one file.

What moved:

| Signal | <=0.130.0 | >=0.149.1 |
|--------|-----------|-----------|
| File edits | `apply_patch` custom_tool_call, `*** Begin Patch` envelope | `item_completed` → `FileChange`, per-path map of `{type, unified_diff}` (update) or `{type, content}` (add) |
| Shell runs | `exec_command` function_call, arguments are JSON | `exec` custom_tool_call whose `input` is **JavaScript**; the structured form (`command`, `cwd`, `parsed_cmd`, `status`) is on `item_completed` → `CommandExecution` |
| Web search | `web_search_call` response_item + `web_search_end` event | `item_completed` → `Extension`, `kind: "web.search"` |
| User / assistant text | `event_msg.user_message` / `agent_message`, plus response_item `message` | `item_completed` → `UserMessage` / `AgentMessage`, plus response_item `message` |
| Patch status | `event_msg.patch_apply_end` | carried inline on the `FileChange` item |
| `model` | `session_meta.model` | absent from session_meta; `turn_context` / `task_started` only |

**The two streams inverted, and cannot be merged.** For a modern shell run the
response_item carries JavaScript (`const r = await tools.exec_command({cmd:"…"})`)
while the structured data is on the event side. Their ids never overlap
(`call_…` vs `exec-…`) and their counts diverge (one sampled rollout: 122
`custom_tool_call` vs 42 `CommandExecution`), so there is no dedupe-on-merge
design available. Each consumer reads whichever stream carries its signal.

**Why UserMessage / AgentMessage items are dropped.** Modern rollouts carry the
conversation in *both* streams — verified across every captured >=0.149.1
rollout — and the parser already reads `response_item`, so recording the event
copy would double every message count. The one consumer that needs the
event-stream user text is server-side `first_user_message` derivation, which
runs before parsing and reads it through `UserMessageFromLine` in `firstuser.go`
— the single home for that shape.

### Present in modern rollouts, deliberately unconsumed

- **`token_usage_record`** (new top-level type, 380 occurrences across the
  sampled rollouts). Per-response token accounting, richer than
  `event_msg.token_count`:
  `payload.{thread_id, turn_id, session_id, root_turn_id, response_id}` plus
  three identical-shaped blocks — `usage`, `turn_token_usage` and
  `thread_token_usage` — each
  `{input_tokens, cached_input_tokens, cache_write_input_tokens, output_tokens, reasoning_output_tokens, total_tokens}`.
  Token analytics are **not** broken (`token_count` survives in modern
  rollouts), so adopting this is a feature, not a fix — it is the per-turn
  substrate ticket 90c3 needs.
- **`world_state`** (carries `agents_md` text) and **`item.ImageView`** — no
  analyzer consumes either.
- **Codex CLI 0.172.0 record types (kpqz)**, skipped by the `default:` arm of
  the response_item switch (`parser.go`) or, for top-level types, by contract:
  `response_item.additional_tools` (tool catalog),
  `response_item.configuration_update` (`{reasoning:{effort}}`),
  `response_item.agent_message` (`{author, recipient, content[]}` parent ↔
  subagent message; the frontend renders it, but no analyzer counts
  inter-agent messages yet) and the top-level
  `inter_agent_communication_metadata` (`{trigger_turn}`, written just before
  each agent message).

### Open question

`compacted` / `context_compacted` appear in **no** captured >=0.149.1 rollout.
Either the representation changed again or none of the sampled sessions
compacted. There is no modern sample to design against, so `handleCompacted` is
left keyed on the old shape rather than guessed at. Modern compaction handling
is unverified.

## Invariants

- `ParseRollout` returns `(*ParsedRollout, error)` — the error is always nil
  (kept for API stability). Unreadable lines, payload decode failures (rule
  14) and orphan outputs appear in `ValidationErrors`, each with its line.
- `ParsedRollout.Turns` may end with an open turn (no `CompletedAt`) when
  the rollout was truncated mid-stream.
- `ToolCall.Status` is one of `"pending"`, `"completed"`, `"failed"`.
- `ToolCall.Output` never holds image data: image blocks become `[image]`.
- `Message.Phase` is `"final"` for assistant messages with no explicit phase
  and is empty for user messages.
- `Turn.FileEdits` is sorted by `Path`. It and `Turn.ParsedCommands` are
  always empty for <=0.130.0 rollouts.
- `ParsedCommand.Kind` values are Codex's own open-ended vocabulary. Consumers
  must bucket recognized kinds explicitly and treat an unrecognized kind as
  uncounted — `"unknown"` is the majority of real entries. `ParsedCommand.Path`
  is as Codex wrote it (often cwd-relative) and empty when the entry names none.

## Dependencies

| Dependency | Purpose |
|------------|---------|
| stdlib only (`bytes`, `encoding/json`, `errors`, `fmt`, `regexp`, `sort`, `strconv`, `strings`, `time`) | The parser intentionally avoids project imports so it can be used as a leaf package by `analytics` without cycles. |

## Consumers

| Consumer | Usage |
|----------|-------|
| `internal/analytics/codex_provider.go` | `codexProvider.Intake().FirstUserMessage` is `codex.UserMessageFromLine`; `internal/api/sync.go` runs it over a codex transcript chunk 1 to derive `first_user_message` when the CLI omitted the metadata field. Codex sessions have no summary, so a NULL `first_user_message` makes the session invisible in the list and in Trends (tgxn). |
| `internal/analytics/session_title_recompute.go` | `firstCodexUserMessage` runs `codex.UserMessageFromLine` over a codex session's chunk 1 (the same derivation as `internal/api/sync.go`) when the title-recompute worker re-derives `first_user_message` (nbrd). |
| `internal/analytics/codex_compute.go` | `computeFromCodexRollout([]*ParsedRollout)` maps the rollout slice (main + subagents) onto `ComputeResult` for card upsert. |
| `internal/analytics/codex_search.go` | `extractCodexUserMessagesText([]*ParsedRollout)` flattens user / assistant-final / tool-call text across all rollouts into the search index Weight C content. |
| `internal/analytics/analyzer_smart_recap_codex.go` | `prepareCodexTranscript([]*ParsedRollout)` builds the XML transcript fed to the smart recap LLM (main turns first, then each subagent's turns inline). |
| `internal/analytics/codex_provider.go` | `codexProvider.Parse` → `codexRollout.materialize` discovers subagent rollouts via `sync_files` (`file_type='agent'`), downloads + parses each on first use (`codex.ParseRollout` once per file), caches the result, and prefixes their `ValidationError` reasons with the file name. |
| `internal/analytics/precompute.go` + `internal/api/analytics.go` | Both dispatch through `analytics.ProviderFor("codex")` → `codexProvider` (CF-402, CF-403). No provider literals at the dispatch boundary. |
