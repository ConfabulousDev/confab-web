// Service for fetching and parsing Claude Code transcripts
// All transcript data is validated with Zod schemas at parse time
import {
  type TranscriptLine,
  type TranscriptValidationError,
  type TranscriptParseResult,
  validateParsedTranscriptLine,
  formatValidationErrorsForLog,
} from '@/schemas/claudeTranscript';
import { isAssistantMessage } from '@/types';
import { normalizeClaudeUsage } from '@/utils/tokenStats';
import { createJsonlTranscriptLoader } from './jsonlTranscriptLoader';
import { reportTranscriptErrors } from './transcriptErrorReporting';

// Message types that are metadata-only and should be silently skipped during parsing.
// These are not conversation content and don't match the TranscriptLine schema.
// `attachment` is parsed via AttachmentMessageSchema (CF-346) — the categorizer
// hides noisy subtypes (task_reminder, skill_listing, command_permissions) by
// not routing them to any filter chip.
//
// kf2j: newer Claude Code versions emit per-turn metadata lines we also skip —
// `agent-name` ({agentName}), `mode` ({mode, sessionId}), `agent-color`
// ({agentColor}), `custom-title` ({customTitle}). Left unhandled they fall to the
// UnknownMessageSchema catch-all and render as spurious "Unknown" cards (hundreds
// per session). Shapes cross-checked against the open-source claude-code-log parser.
//
// k6c3: Claude Code bookkeeping rows we also skip — `atis-latch` ({atis, sessionId};
// `atis` is an opaque server-side experiment-assignment token, re-written before
// nearly every turn), `file-history-delta` (incremental form of
// `file-history-snapshot`), `cost-state` (running totalCostUSD + per-model usage),
// and `bridge-session` (Remote Control session binding).
//
// q8ah: Claude Code 2.1.300+ writes an API-request ledger that can rebuild each
// model request exactly — `api-request` (request params, base request id, tail of
// blob hashes; written just before each model call), `api-request-blob`
// (content-addressed copy of message content; its `message.role` is not a turn),
// and `api-request-shape` (system prompt and tool schemas). Other bookkeeping rows
// skipped alongside: `artifact-autoreact-ledger` and `artifact-comment-monitor`
// (per-artifact watch state), `frame-link` (artifact frame binding),
// `agent-setting` ({agentSetting}, sibling of `agent-name`), and `continued-in`
// ({continuedInSessionId}).
//
// 7ybs: Claude Code 2.1.317 bookkeeping rows we also skip — `session-owner`
// ({accountUuid, organizationUuid}; the account/org that owns the session),
// `tools-used` ({tools[]}; running list of tool names), and `fork-context-ref`
// ({agentId, parentSessionId, parentLastUuid, contextLength}; subagent files only,
// links a forked subagent to its parent context).
//
// k5k1: `data-flow-records` ({v, records[], snapshot?}) — a per-model-response
// tool/plugin data-flow ledger; each record is `{listed[], response_id}` or
// `{tool_name, event_id}`. No reader-facing content.
//
// Session bookkeeping rows, none carrying a uuid or message:
// - `api-request-route` ({provider, credential}; which provider and credential
//   kind served the session's API calls; the CLI redacts the credential).
// - `worktree-state` ({worktreeSession: {originalCwd, worktreePath,
//   worktreeBranch, …}}; the session entered a git worktree) and `relocated`
//   ({relocatedCwd}; the session's working directory moved).
// - `derived-from` ({v, sessions: [{type, id, via: compact|fork|resume}]}; the
//   parent sessions this one continues; inverse of `continued-in`).
// - `data-flow-incomplete` ({v, codes[], agentId?}; the data-flow ledger has gaps).
// - `ended-by-model` ({timestamp}; the model, not the user, ended the session).
const SKIPPED_MESSAGE_TYPES = new Set([
  'progress',
  'permission-mode',
  'ai-title',
  'last-prompt',
  'agent-name',
  'mode',
  'agent-color',
  'custom-title',
  'atis-latch',
  'file-history-delta',
  'cost-state',
  'bridge-session',
  'api-request',
  'api-request-blob',
  'api-request-shape',
  'artifact-autoreact-ledger',
  'artifact-comment-monitor',
  'agent-setting',
  'frame-link',
  'continued-in',
  'session-owner',
  'tools-used',
  'fork-context-ref',
  'data-flow-records',
  'api-request-route',
  'worktree-state',
  'relocated',
  'derived-from',
  'data-flow-incomplete',
  'ended-by-model',
]);

/**
 * Report Claude transcript validation errors to the backend for observability.
 * Thin wrapper over the shared reporter with Claude's category (c8gn).
 */
export function reportClaudeTranscriptErrors(sessionId: string, errors: TranscriptValidationError[]): void {
  reportTranscriptErrors(sessionId, errors, 'transcript_validation');
}

/**
 * Parse and validate JSONL content into transcript messages.
 * Each line is validated against the TranscriptLine schema.
 * Returns structured parse result with detailed errors for UI display.
 */
export function parseClaudeJSONL(jsonl: string): TranscriptParseResult {
  const lines = jsonl.split('\n').filter((line) => line.trim());
  const messages: TranscriptLine[] = [];
  const errors: TranscriptValidationError[] = [];

  lines.forEach((line, index) => {
    // Parse JSON once and reuse the parsed object for validation
    let parsed: unknown;
    try {
      parsed = JSON.parse(line);
    } catch (e) {
      errors.push({
        line: index + 1,
        rawJson: line.length > 200 ? line.slice(0, 200) + '...' : line,
        errors: [{
          path: '(root)',
          message: `Invalid JSON: ${e instanceof Error ? e.message : 'parse error'}`,
        }],
      });
      return;
    }

    // Skip metadata-only message types — not conversation content
    if (parsed !== null && typeof parsed === 'object' && 'type' in parsed) {
      const obj: Record<string, unknown> = parsed;
      if (typeof obj.type === 'string' && SKIPPED_MESSAGE_TYPES.has(obj.type)) {
        return;
      }
    }

    const result = validateParsedTranscriptLine(parsed, line, index);

    if (result.success) {
      // CF-418: stamp canonical TokenUsage on assistant messages so every
      // downstream consumer reads one shape, regardless of provider.
      const data = isAssistantMessage(result.data)
        ? { ...result.data, tokenUsage: normalizeClaudeUsage(result.data.message.usage) }
        : result.data;
      messages.push(data);
    } else {
      errors.push(result.error);
    }
  });

  // Log summary if there were errors
  if (errors.length > 0) {
    console.warn(formatValidationErrorsForLog(errors));
  }

  return {
    messages,
    errors,
    totalLines: lines.length,
    successCount: messages.length,
    errorCount: errors.length,
  };
}

/**
 * Fetch + cache + incremental loader for Claude transcript files (ntb2).
 * Validated `TranscriptLine`s are both the raw stream and the render items
 * (`claudeAdapter.normalize` is the identity). Parse errors are reported once
 * per session under `transcript_validation`.
 */
export const claudeTranscriptLoader = createJsonlTranscriptLoader(
  (content) => {
    const { messages, totalLines, errors } = parseClaudeJSONL(content);
    return { raw: messages, totalLines, errors };
  },
  { reportErrors: reportClaudeTranscriptErrors },
);
