// Zod schemas for Codex rollout JSONL validation.
//
// Each on-disk line has the envelope:
//   { timestamp: string, type: <top>, payload: object }
//
// Top-level `type` values:
//   session_meta            file header (model, cwd, git info)
//   turn_context            per-turn sandbox/approval policy
//   response_item           OpenAI Responses items (messages, function_call, ...)
//   event_msg               UI events (user_message, agent_message, token_count, ...)
//   compacted               context compaction replacement
//   token_usage_record      aggregate per-response/turn/thread usage telemetry
//   world_state             periodic environment/instructions/skills snapshot (zgd6)
//   inter_agent_communication_metadata, dynamic_tools_updated,
//   security_risk_score, retained_context, realtime_item
//                           bookkeeping, recognized and dropped (kpqz)
//   (anything else)         caught by UnknownCodexLineSchema for forward-compat
//
// `response_item` and `event_msg` carry a nested discriminator `payload.type`.
// Each is defined as its own union of known shapes plus an Unknown catch-all,
// so unfamiliar future variants still parse cleanly.
//
// IMPORTANT: External data — use string() over enum() and .passthrough() everywhere.

import { z } from 'zod';

// ============================================================================
// response_item payload variants
// ============================================================================

const CodexInputTextSchema = z
  .object({
    type: z.literal('input_text'),
    text: z.string(),
  })
  .passthrough();

const CodexOutputTextSchema = z
  .object({
    type: z.literal('output_text'),
    text: z.string(),
  })
  .passthrough();

// CF-388: image content blocks. `image_url` is an inlined base64 data URL
// in real Codex rollouts (verified against openai/codex
// `codex-rs/protocol/src/models.rs` — the CLI writes `image.into_data_url()`
// directly into the JSONL). We keep validation lenient (`z.string()`) so
// future schemes (http(s):, blob:, file:) parse without a schema change.
const CodexInputImageSchema = z
  .object({
    type: z.literal('input_image'),
    image_url: z.string(),
    detail: z.string().optional(), // 'low' | 'high' | 'auto' | 'original' | future
  })
  .passthrough();

const CodexOutputImageSchema = z
  .object({
    type: z.literal('output_image'),
    image_url: z.string(),
    detail: z.string().optional(),
  })
  .passthrough();

// Catch-all for unknown content-block types inside a message.
const CodexUnknownContentBlockSchema = z.object({ type: z.string() }).passthrough();

const CodexMessageContentSchema = z.union([
  CodexInputTextSchema,
  CodexOutputTextSchema,
  CodexInputImageSchema,
  CodexOutputImageSchema,
  CodexUnknownContentBlockSchema,
]);

// A tool output's `output`: a string, or — Codex CLI >=0.149.1, for exec /
// wait / js — a list of text and image content blocks (zt7k).
const CodexToolOutputSchema = z.union([z.string(), z.array(CodexMessageContentSchema)]);

// response_item.message — both user and assistant flavors use this envelope.
// `role` is a string (not enum) for forward compat; renderers branch on its value.
const CodexResponseMessageSchema = z
  .object({
    type: z.literal('message'),
    role: z.string(), // 'user' | 'assistant' | 'developer' | future values
    content: z.array(CodexMessageContentSchema),
    // Assistant-only: `'commentary' | 'final'` (or future values). Optional
    // because user/developer messages don't carry it.
    phase: z.string().optional(),
  })
  .passthrough();

const CodexFunctionCallSchema = z
  .object({
    type: z.literal('function_call'),
    name: z.string(),
    arguments: z.string(), // JSON-stringified
    call_id: z.string(),
  })
  .passthrough();

const CodexFunctionCallOutputSchema = z
  .object({
    type: z.literal('function_call_output'),
    call_id: z.string(),
    output: CodexToolOutputSchema,
  })
  .passthrough();

const CodexCustomToolCallSchema = z
  .object({
    type: z.literal('custom_tool_call'),
    call_id: z.string(),
    name: z.string(),
    input: z.string(),
    status: z.string().optional(),
  })
  .passthrough();

const CodexCustomToolCallOutputSchema = z
  .object({
    type: z.literal('custom_tool_call_output'),
    call_id: z.string(),
    output: CodexToolOutputSchema,
  })
  .passthrough();

const CodexReasoningSchema = z
  .object({
    type: z.literal('reasoning'),
    summary: z.array(z.unknown()).optional(),
    content: z.unknown().nullable().optional(),
    encrypted_content: z.string().optional(),
  })
  .passthrough();

const CodexWebSearchActionSchema = z
  .object({
    type: z.string().optional(), // 'search' | future
    query: z.string().optional(),
    queries: z.array(z.string()).optional(),
  })
  .passthrough();

const CodexWebSearchCallSchema = z
  .object({
    type: z.literal('web_search_call'),
    status: z.string().optional(),
    action: CodexWebSearchActionSchema.optional(),
  })
  .passthrough();

// kpqz: inter-agent (parent <-> subagent) message. `author` / `recipient` are
// agent paths such as `/root` and `/root/<child>`. Content reuses the message
// block union; real rollouts mix `input_text` with `encrypted_content` blocks,
// which fall through to the unknown-block catch-all and are ignored.
const CodexAgentMessageSchema = z
  .object({
    type: z.literal('agent_message'),
    author: z.string(),
    recipient: z.string(),
    content: z.array(CodexMessageContentSchema),
  })
  .passthrough();

// kpqz: bookkeeping response_item types, recognized only so they don't render
// as unrecognized lines; normalizeCodexLines drops them. Payloads are left
// unmodeled on purpose (nothing reads the tool catalog, the reasoning-effort
// update, or the encrypted compaction blobs). `additional_tools` and
// `configuration_update` were observed in Codex CLI 0.172.0 rollouts;
// `compaction` and `context_compaction` were added from the upstream source at
// `rust-v0.172.0` (codex-rs/rollout/src/policy.rs) and haven't been observed
// locally.
const CodexAdditionalToolsSchema = z
  .object({ type: z.literal('additional_tools') })
  .passthrough();

const CodexConfigurationUpdateSchema = z
  .object({ type: z.literal('configuration_update') })
  .passthrough();

const CodexCompactionSchema = z
  .object({ type: z.literal('compaction') })
  .passthrough();

const CodexContextCompactionSchema = z
  .object({ type: z.literal('context_compaction') })
  .passthrough();

// Catch-all for unknown response_item.payload.type variants.
const CodexUnknownResponseItemPayloadSchema = z
  .object({ type: z.string() })
  .passthrough();

const KnownResponseItemPayloadSchema = z.union([
  CodexResponseMessageSchema,
  CodexFunctionCallSchema,
  CodexFunctionCallOutputSchema,
  CodexCustomToolCallSchema,
  CodexCustomToolCallOutputSchema,
  CodexReasoningSchema,
  CodexWebSearchCallSchema,
  CodexAgentMessageSchema,
  CodexAdditionalToolsSchema,
  CodexConfigurationUpdateSchema,
  CodexCompactionSchema,
  CodexContextCompactionSchema,
]);

const CodexResponseItemPayloadSchema = z.union([
  KnownResponseItemPayloadSchema,
  CodexUnknownResponseItemPayloadSchema,
]);

type KnownResponseItemPayload = z.infer<typeof KnownResponseItemPayloadSchema>;

const KNOWN_RESPONSE_ITEM_PAYLOAD_TYPES = new Set<string>([
  'message',
  'function_call',
  'function_call_output',
  'custom_tool_call',
  'custom_tool_call_output',
  'reasoning',
  'web_search_call',
  'agent_message',
  'additional_tools',
  'configuration_update',
  'compaction',
  'context_compaction',
]);

export function isKnownResponseItemPayload(
  p: { type: string },
): p is KnownResponseItemPayload {
  return KNOWN_RESPONSE_ITEM_PAYLOAD_TYPES.has(p.type);
}

// ============================================================================
// event_msg payload variants
// ============================================================================

const CodexEventUserMessageSchema = z
  .object({
    type: z.literal('user_message'),
    message: z.string(),
    images: z.array(z.unknown()).optional(),
  })
  .passthrough();

const CodexEventAgentMessageSchema = z
  .object({
    type: z.literal('agent_message'),
    message: z.string(),
    phase: z.string().optional(),
  })
  .passthrough();

const CodexEventTaskStartedSchema = z
  .object({
    type: z.literal('task_started'),
    turn_id: z.string().optional(),
    started_at: z.number().optional(),
    model: z.string().optional(),
    model_context_window: z.number().optional(),
  })
  .passthrough();

const CodexEventTaskCompleteSchema = z
  .object({
    type: z.literal('task_complete'),
    turn_id: z.string().optional(),
    last_agent_message: z.string().optional(),
    completed_at: z.number().optional(),
    duration_ms: z.number().optional(),
    time_to_first_token_ms: z.number().optional(),
  })
  .passthrough();

// CF-362: per-API-call token usage. `cached_input_tokens` and
// `cache_write_input_tokens` are both SUBSETS of `input_tokens` (OpenAI
// semantics; the backend applies the same rule in
// backend/internal/analytics/analyzer_tokens_codex.go). Reasoning tokens are
// a subset of output and bill at the output rate. Total is informational; we
// don't depend on it.
const CodexTokenUsageDetailsSchema = z
  .object({
    input_tokens: z.number(),
    cached_input_tokens: z.number().optional(),
    cache_write_input_tokens: z.number().optional(),
    output_tokens: z.number(),
    reasoning_output_tokens: z.number().optional(),
    total_tokens: z.number().optional(),
  })
  .passthrough();

export type CodexTokenUsageDetails = z.infer<typeof CodexTokenUsageDetailsSchema>;

// `info` is `null` in real rollouts when the model didn't report usage (e.g.
// the first task_started before any model response). Keep the parent
// `.nullable()` so those lines still validate.
const CodexTokenCountInfoSchema = z
  .object({
    last_token_usage: CodexTokenUsageDetailsSchema.optional(),
    total_token_usage: CodexTokenUsageDetailsSchema.optional(),
  })
  .passthrough();

const CodexEventTokenCountSchema = z
  .object({
    type: z.literal('token_count'),
    info: CodexTokenCountInfoSchema.nullable().optional(),
    rate_limits: z.unknown().optional(),
  })
  .passthrough();

const CodexPatchChangeSchema = z
  .object({
    type: z.string(), // 'add' | 'update' | 'delete' | future
    content: z.string().optional(),
  })
  .passthrough();

const CodexEventPatchApplyEndSchema = z
  .object({
    type: z.literal('patch_apply_end'),
    call_id: z.string().optional(),
    turn_id: z.string().optional(),
    stdout: z.string().optional(),
    stderr: z.string().optional(),
    success: z.boolean().optional(),
    changes: z.record(z.string(), CodexPatchChangeSchema).optional(),
  })
  .passthrough();

const CodexMCPToolCallEndSchema = z
  .object({
    type: z.literal('mcp_tool_call_end'),
    call_id: z.string(),
    invocation: z
      .object({
        server: z.string().optional(),
        tool: z.string().optional(),
        arguments: z.unknown().optional(),
      })
      .passthrough()
      .optional(),
    duration: z
      .object({
        secs: z.number().optional(),
        nanos: z.number().optional(),
      })
      .passthrough()
      .optional(),
    result: z.unknown().optional(),
  })
  .passthrough();

// CF-368: `event_msg.web_search_end` is the completion sibling of
// `response_item.web_search_call` (paired by `call_id`). The response_item
// already carries everything we render, so we drop this event as noise.
// Schema mirrors openai/codex `WebSearchEndEvent` (call_id, query, action).
const CodexEventWebSearchEndSchema = z
  .object({
    type: z.literal('web_search_end'),
    call_id: z.string().optional(),
    query: z.string().optional(),
    action: z
      .object({
        type: z.string().optional(),
        query: z.string().optional(),
        queries: z.array(z.string()).optional(),
      })
      .passthrough()
      .optional(),
  })
  .passthrough();

// CF-368: `event_msg.turn_aborted` fires when the user interrupts a turn
// (Esc / kill / budget exhaustion). We emit a divider row from this.
// Schema mirrors openai/codex `TurnAbortedEvent`. `reason` is a snake_case
// enum upstream (`interrupted` | `replaced` | `review_ended` | `budget_limited`);
// we accept any string for forward-compat.
const CodexEventTurnAbortedSchema = z
  .object({
    type: z.literal('turn_aborted'),
    turn_id: z.string().optional(),
    reason: z.string().optional(),
    completed_at: z.number().optional(),
    duration_ms: z.number().optional(),
  })
  .passthrough();

// CF-368: `event_msg.context_compacted` is a pre-event for the top-level
// `compacted` rollout line (the actual divider source). Drop as noise.
// Schema mirrors openai/codex `ContextCompactedEvent` (unit struct → no fields).
const CodexEventContextCompactedSchema = z
  .object({
    type: z.literal('context_compacted'),
  })
  .passthrough();

// pnkh: `event_msg.item_completed` is a lifecycle mirror emitted for every
// item type (AgentMessage, UserMessage, Reasoning, CommandExecution,
// FileChange, Extension, ...). Drop as noise — see handleEventMsg. `item` is
// deliberately generic so future subtypes parse here instead of falling
// through to the unknown catch-all.
const CodexEventItemCompletedSchema = z
  .object({
    type: z.literal('item_completed'),
    thread_id: z.string().optional(),
    turn_id: z.string().optional(),
    item: z.object({ type: z.string() }).passthrough(),
    started_at_ms: z.number().optional(),
    completed_at_ms: z.number().optional(),
  })
  .passthrough();

// px58: `event_msg` payload types that openai/codex's own
// `should_persist_event_msg` policy (rollout/src/policy.rs) says CAN reach a
// rollout file — either always, or under the legacy history mode still present
// in older on-disk sessions — but that were previously outside
// KNOWN_EVENT_PAYLOAD_TYPES, so they surfaced as misleading "Unrecognized line"
// CodexUnknownItem rows. Recognized here and then dropped silently; the
// per-type drop rationale lives with each `case` in handleEventMsg. Only
// `thread_settings_applied` has been observed in a real session so far; the
// rest are declared defensively per Codex's source-level contract, not because
// we've seen them fire — see px58 for the full audit.

// px58: config snapshot for the thread (model, approval policy, sandbox,
// collaboration mode, ...). The nested `thread_settings` struct is large and
// volatile, so only `thread_id` is declared; `.passthrough()` keeps the rest.
const CodexEventThreadSettingsAppliedSchema = z
  .object({
    type: z.literal('thread_settings_applied'),
    thread_id: z.string().optional(),
  })
  .passthrough();

// px58: thread-goal bookkeeping. No fields we read.
const CodexEventThreadGoalUpdatedSchema = z
  .object({
    type: z.literal('thread_goal_updated'),
  })
  .passthrough();

// px58: thread-rollback bookkeeping. No fields we read.
const CodexEventThreadRolledBackSchema = z
  .object({
    type: z.literal('thread_rolled_back'),
  })
  .passthrough();

// px58: legacy-history-mode mirror of `response_item.reasoning`, redundant with
// the canonical response_item just like `user_message` / `agent_message` above.
const CodexEventAgentReasoningSchema = z
  .object({
    type: z.literal('agent_reasoning'),
  })
  .passthrough();

// px58: raw-content variant of the above.
const CodexEventAgentReasoningRawContentSchema = z
  .object({
    type: z.literal('agent_reasoning_raw_content'),
  })
  .passthrough();

// px58: subagent lifecycle telemetry. No fields we read; the parent-side
// spawn_agent / wait_agent function_calls are the analytics source (see the
// backend codex parser's SubagentSpawns).
const CodexEventSubAgentActivitySchema = z
  .object({
    type: z.literal('sub_agent_activity'),
  })
  .passthrough();

// px58: `entered_review_mode` / `exited_review_mode` — review-mode entry and
// exit markers. No fields we read.
const CodexEventEnteredReviewModeSchema = z
  .object({
    type: z.literal('entered_review_mode'),
  })
  .passthrough();

const CodexEventExitedReviewModeSchema = z
  .object({
    type: z.literal('exited_review_mode'),
  })
  .passthrough();

// px58: completion of an image-generation tool call. Its response_item sibling
// `image_generation_call` is itself unhandled today (absent from
// KNOWN_RESPONSE_ITEM_PAYLOAD_TYPES), so no callIdToDraft entry exists for this
// event to enrich.
const CodexEventImageGenerationEndSchema = z
  .object({
    type: z.literal('image_generation_end'),
  })
  .passthrough();

// Catch-all for unknown event_msg.payload.type variants.
const CodexUnknownEventPayloadSchema = z
  .object({ type: z.string() })
  .passthrough();

const KnownEventPayloadSchema = z.union([
  CodexEventUserMessageSchema,
  CodexEventAgentMessageSchema,
  CodexEventTaskStartedSchema,
  CodexEventTaskCompleteSchema,
  CodexEventTokenCountSchema,
  CodexEventPatchApplyEndSchema,
  CodexMCPToolCallEndSchema,
  CodexEventWebSearchEndSchema,
  CodexEventTurnAbortedSchema,
  CodexEventContextCompactedSchema,
  CodexEventItemCompletedSchema,
  CodexEventThreadSettingsAppliedSchema,
  CodexEventThreadGoalUpdatedSchema,
  CodexEventThreadRolledBackSchema,
  CodexEventAgentReasoningSchema,
  CodexEventAgentReasoningRawContentSchema,
  CodexEventSubAgentActivitySchema,
  CodexEventEnteredReviewModeSchema,
  CodexEventExitedReviewModeSchema,
  CodexEventImageGenerationEndSchema,
]);

const CodexEventPayloadSchema = z.union([
  KnownEventPayloadSchema,
  CodexUnknownEventPayloadSchema,
]);

type KnownEventPayload = z.infer<typeof KnownEventPayloadSchema>;

const KNOWN_EVENT_PAYLOAD_TYPES = new Set<string>([
  'user_message',
  'agent_message',
  'task_started',
  'task_complete',
  'token_count',
  'patch_apply_end',
  'mcp_tool_call_end',
  'web_search_end',      // CF-368
  'turn_aborted',        // CF-368
  'context_compacted',   // CF-368
  'item_completed',      // pnkh
  // px58 — recognized, then dropped silently (see the schemas above):
  'thread_settings_applied',
  'thread_goal_updated',
  'thread_rolled_back',
  'agent_reasoning',
  'agent_reasoning_raw_content',
  'sub_agent_activity',
  'entered_review_mode',
  'exited_review_mode',
  'image_generation_end',
]);

export function isKnownEventPayload(
  p: { type: string },
): p is KnownEventPayload {
  return KNOWN_EVENT_PAYLOAD_TYPES.has(p.type);
}

// ============================================================================
// Top-level line envelopes
// ============================================================================

const CodexSessionMetaPayloadSchema = z
  .object({
    id: z.string().optional(),
    cwd: z.string().optional(),
    originator: z.string().optional(),
    model_provider: z.string().optional(),
    model: z.string().optional(),
  })
  .passthrough();

const CodexSessionMetaLineSchema = z
  .object({
    timestamp: z.string(),
    type: z.literal('session_meta'),
    payload: CodexSessionMetaPayloadSchema,
  })
  .passthrough();

const CodexTurnContextPayloadSchema = z
  .object({
    turn_id: z.string().optional(),
    cwd: z.string().optional(),
    approval_policy: z.string().optional(),
    // CF-386: per CF-379, the canonical session model lives on turn_context
    // (older CLIs wrote it to session_meta). Declared explicitly so
    // `extractCodexModel` and any future readers don't rely on .passthrough().
    model: z.string().optional(),
  })
  .passthrough();

const CodexTurnContextLineSchema = z
  .object({
    timestamp: z.string(),
    type: z.literal('turn_context'),
    payload: CodexTurnContextPayloadSchema,
  })
  .passthrough();

const CodexResponseItemLineSchema = z
  .object({
    timestamp: z.string(),
    type: z.literal('response_item'),
    payload: CodexResponseItemPayloadSchema,
  })
  .passthrough();

const CodexEventMsgLineSchema = z
  .object({
    timestamp: z.string(),
    type: z.literal('event_msg'),
    payload: CodexEventPayloadSchema,
  })
  .passthrough();

const CodexCompactedPayloadSchema = z
  .object({
    message: z.string().optional(),
    replacement_history: z.array(z.unknown()).optional(),
  })
  .passthrough();

const CodexCompactedLineSchema = z
  .object({
    timestamp: z.string(),
    type: z.literal('compacted'),
    payload: CodexCompactedPayloadSchema,
  })
  .passthrough();

// pnkh: top-level aggregate usage telemetry, distinct from the nested
// `event_msg.token_count` that owns all usage attribution. Drop as noise —
// see normalizeCodexLines. The payload's `usage`, `turn_token_usage` and
// `thread_token_usage` counters are left undeclared on purpose: nothing reads
// them, and declaring them would invite attaching them to a render item.
const CodexTokenUsageRecordPayloadSchema = z
  .object({
    thread_id: z.string().optional(),
    turn_id: z.string().optional(),
    session_id: z.string().optional(),
    response_id: z.string().optional(),
  })
  .passthrough();

const CodexTokenUsageRecordLineSchema = z
  .object({
    timestamp: z.string(),
    type: z.literal('token_usage_record'),
    payload: CodexTokenUsageRecordPayloadSchema.optional(),
  })
  .passthrough();

// zgd6: periodic environment/instructions/skills snapshot, dropped by
// normalizeCodexLines — recognized here only so it doesn't fall through to
// CodexUnknownLineSchema and render as an unrecognized line. The payload is
// left unmodeled on purpose: nothing reads it here or in the backend (see
// backend/internal/codex/README.md), and declaring fields would invite
// attaching them to a render item.
const CodexWorldStateLineSchema = z
  .object({
    timestamp: z.string(),
    type: z.literal('world_state'),
    payload: z.object({}).passthrough().optional(),
  })
  .passthrough();

// kpqz: top-level bookkeeping lines, dropped by normalizeCodexLines and
// recognized here only so they don't fall through to CodexUnknownLineSchema.
// Payloads are unmodeled for the same reason as world_state.
// `inter_agent_communication_metadata` (`{trigger_turn}`, written just before
// each response_item.agent_message) was observed in Codex CLI 0.172.0
// rollouts; the other four were added from the upstream source at
// `rust-v0.172.0` (codex-rs/history/src/lib.rs `persisted_rollout_item`) and
// haven't been observed locally.
function bookkeepingLineSchema<T extends string>(type: T) {
  return z
    .object({
      timestamp: z.string(),
      type: z.literal(type),
      payload: z.object({}).passthrough().optional(),
    })
    .passthrough();
}

const CodexInterAgentCommunicationMetadataLineSchema = bookkeepingLineSchema(
  'inter_agent_communication_metadata',
);
const CodexDynamicToolsUpdatedLineSchema = bookkeepingLineSchema('dynamic_tools_updated');
const CodexSecurityRiskScoreLineSchema = bookkeepingLineSchema('security_risk_score');
const CodexRetainedContextLineSchema = bookkeepingLineSchema('retained_context');
const CodexRealtimeItemLineSchema = bookkeepingLineSchema('realtime_item');

// Catch-all for unknown top-level types.
const CodexUnknownLineSchema = z
  .object({
    timestamp: z.string(),
    type: z.string(),
    payload: z.unknown().optional(),
  })
  .passthrough();

/**
 * Union of the known top-level line types. Useful as the "narrowed" type
 * after `isKnownCodexLine` filters out the catch-all branch — at that point
 * each case in a `switch (line.type)` narrows to its dedicated branch.
 */
const KnownCodexLineSchema = z.union([
  CodexSessionMetaLineSchema,
  CodexTurnContextLineSchema,
  CodexResponseItemLineSchema,
  CodexEventMsgLineSchema,
  CodexCompactedLineSchema,
  CodexTokenUsageRecordLineSchema,
  CodexWorldStateLineSchema,
  CodexInterAgentCommunicationMetadataLineSchema,
  CodexDynamicToolsUpdatedLineSchema,
  CodexSecurityRiskScoreLineSchema,
  CodexRetainedContextLineSchema,
  CodexRealtimeItemLineSchema,
]);

export const RawCodexLineSchema = z.union([
  KnownCodexLineSchema,
  CodexUnknownLineSchema,
]);

export type RawCodexLine = z.infer<typeof RawCodexLineSchema>;
type KnownCodexLine = z.infer<typeof KnownCodexLineSchema>;

const KNOWN_LINE_TYPES = new Set<string>([
  'session_meta',
  'turn_context',
  'response_item',
  'event_msg',
  'compacted',
  'token_usage_record',
  'world_state',
  'inter_agent_communication_metadata',
  'dynamic_tools_updated',
  'security_risk_score',
  'retained_context',
  'realtime_item',
]);

/**
 * Type predicate: narrows away the catch-all so a subsequent `switch`
 * on `line.type` discriminates cleanly between the known branches.
 */
export function isKnownCodexLine(line: RawCodexLine): line is KnownCodexLine {
  return KNOWN_LINE_TYPES.has(line.type);
}

// ============================================================================
// Branch-level inferred types (used by the normalizer)
// ============================================================================

export type CodexResponseItemLine = z.infer<typeof CodexResponseItemLineSchema>;
export type CodexEventMsgLine = z.infer<typeof CodexEventMsgLineSchema>;

export type CodexResponseMessage = z.infer<typeof CodexResponseMessageSchema>;
export type CodexAgentMessage = z.infer<typeof CodexAgentMessageSchema>;
export type CodexToolOutput = z.infer<typeof CodexToolOutputSchema>;

// ============================================================================
// Parse-result types
// ============================================================================

// Re-export the existing validation-error shape so the Codex service doesn't
// invent a new one (it's a thin wrapper, same fields).
export type { TranscriptValidationError } from './claudeTranscript';

/**
 * Result of parsing a Codex rollout JSONL.
 */
export interface CodexParseResult {
  rawLines: RawCodexLine[];
  errors: import('./claudeTranscript').TranscriptValidationError[];
  totalLines: number;
  successCount: number;
  errorCount: number;
}
