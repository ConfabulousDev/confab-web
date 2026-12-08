import type { TranscriptLine, UserMessage, AssistantMessage, AttachmentMessage, SystemMessage } from '@/types';
import {
  isToolResultMessage,
  isToolResultBlock,
  isSkillExpansionMessage,
  isUserMessage,
  isAssistantMessage,
  isSystemMessage,
  isAttachmentMessage,
  isHookSuccessAttachment,
  isHookBlockingErrorAttachment,
  isEditedTextFileAttachment,
  isQueuedCommandAttachment,
  isDeferredToolsDeltaAttachment,
  isMcpInstructionsDeltaAttachment,
  isTextBlock,
  isThinkingBlock,
  isToolUseBlock,
} from '@/types';

// Message categories for filtering - matches top-level transcript types plus
// the synthetic categories introduced in CF-346.
export type ClaudeCategory =
  | 'user'
  | 'assistant'
  | 'system'
  | 'file-history-snapshot'
  | 'summary'
  | 'queue-operation'
  | 'pr-link'
  | 'attachment'
  | 'away-summary'
  | 'unknown';

// Subcategory types for hierarchical filtering
export type ClaudeUserSubcategory = 'prompt' | 'tool-result' | 'skill';
export type ClaudeAssistantSubcategory = 'text' | 'tool-use' | 'thinking';
export type ClaudeAttachmentSubcategory =
  | 'hook'
  | 'file-edit'
  | 'queued-command'
  | 'deferred-tools'
  | 'mcp-instructions';

// Subcategory counts for hierarchical categories
export interface ClaudeUserSubcategoryCounts {
  prompt: number;
  'tool-result': number;
  skill: number;
}

export interface ClaudeAssistantSubcategoryCounts {
  text: number;
  'tool-use': number;
  thinking: number;
}

export interface ClaudeAttachmentSubcategoryCounts {
  hook: number;
  'file-edit': number;
  'queued-command': number;
  'deferred-tools': number;
  'mcp-instructions': number;
}

// Hierarchical counts structure
export interface ClaudeHierarchicalCounts {
  user: { total: number } & ClaudeUserSubcategoryCounts;
  assistant: { total: number } & ClaudeAssistantSubcategoryCounts;
  attachment: { total: number } & ClaudeAttachmentSubcategoryCounts;
  system: number;
  'file-history-snapshot': number;
  summary: number;
  'queue-operation': number;
  'pr-link': number;
  'away-summary': number;
  unknown: number;
}

// Filter state - tracks which subcategories are visible
export interface ClaudeFilterState {
  user: { prompt: boolean; 'tool-result': boolean; skill: boolean };
  assistant: { text: boolean; 'tool-use': boolean; thinking: boolean };
  attachment: {
    hook: boolean;
    'file-edit': boolean;
    'queued-command': boolean;
    'deferred-tools': boolean;
    'mcp-instructions': boolean;
  };
  system: boolean;
  'file-history-snapshot': boolean;
  summary: boolean;
  'queue-operation': boolean;
  'pr-link': boolean;
  'away-summary': boolean;
  unknown: boolean;
}

// Default filter state: user and assistant visible with all subs; attachments,
// away-summary, and the other side-channel categories all hidden (opt-in).
export const DEFAULT_CLAUDE_FILTER_STATE: ClaudeFilterState = {
  user: { prompt: true, 'tool-result': true, skill: true },
  assistant: { text: true, 'tool-use': true, thinking: true },
  attachment: {
    hook: false,
    'file-edit': false,
    'queued-command': false,
    'deferred-tools': false,
    'mcp-instructions': false,
  },
  system: false,
  'file-history-snapshot': false,
  summary: false,
  'queue-operation': false,
  'pr-link': false,
  'away-summary': false,
  unknown: true,
};

/**
 * Get the subcategory for a user message.
 * Priority: skill > tool-result > prompt
 */
function categorizeUserMessage(message: UserMessage): ClaudeUserSubcategory {
  if (isSkillExpansionMessage(message)) return 'skill';
  if (isToolResultMessage(message)) return 'tool-result';
  return 'prompt';
}

/**
 * Get the subcategory for an assistant message.
 * Priority: thinking > tool-use > text (a message can have multiple block types)
 */
function categorizeAssistantMessage(message: AssistantMessage): ClaudeAssistantSubcategory {
  const content = message.message.content;

  if (content.some(isThinkingBlock)) return 'thinking';
  if (content.some(isToolUseBlock)) return 'tool-use';
  return 'text';
}

/**
 * Get the sub-chip an attachment row belongs to, or null for noisy / unknown
 * subtypes that no filter chip routes to (task_reminder, skill_listing,
 * command_permissions, or any future subtype). Returning null means the row
 * is parsed but never rendered.
 */
function categorizeAttachmentMessage(message: AttachmentMessage): ClaudeAttachmentSubcategory | null {
  if (isHookSuccessAttachment(message) || isHookBlockingErrorAttachment(message)) return 'hook';
  if (isEditedTextFileAttachment(message)) return 'file-edit';
  if (isQueuedCommandAttachment(message)) return 'queued-command';
  if (isDeferredToolsDeltaAttachment(message)) return 'deferred-tools';
  if (isMcpInstructionsDeltaAttachment(message)) return 'mcp-instructions';
  return null;
}

/**
 * `system` rows where `subtype === 'away_summary'` are surfaced under their own
 * chip; this helper centralizes the test so counters and the filter agree.
 * Exported as a type guard so the timeline renderer dispatches off the same
 * predicate and gets the `SystemMessage` narrowing the AwaySummary view needs.
 */
export function isAwaySummaryMessage(message: TranscriptLine): message is SystemMessage {
  return isSystemMessage(message) && message.subtype === 'away_summary';
}

/**
 * `system` rows where `subtype === 'informational'` are Claude Code's
 * onboarding banners (CC >= 2.1.143), e.g. the "auto mode" notice. They render
 * as a styled callout (InformationalBanner) and carry their own role label, but
 * stay bucketed under the `system` filter chip — no separate chip at MVP.
 * Exported as a type guard so the timeline renderer dispatches off the same
 * predicate and gets the `SystemMessage` narrowing the InformationalBanner view
 * needs.
 */
export function isInformationalMessage(message: TranscriptLine): message is SystemMessage {
  return isSystemMessage(message) && message.subtype === 'informational';
}

type ClaudeFlatCategory = Exclude<ClaudeCategory, 'user' | 'assistant' | 'attachment'>;

/** The one filter chip (leaf) a row is shown by. */
type ClaudeFilterKey =
  | { cat: 'user'; sub: ClaudeUserSubcategory }
  | { cat: 'assistant'; sub: ClaudeAssistantSubcategory }
  | { cat: 'attachment'; sub: ClaudeAttachmentSubcategory }
  | { cat: ClaudeFlatCategory };

/**
 * The single Claude classifier (etfx): the chip a row belongs to, or null for a
 * noisy/unknown attachment subtype that no chip routes to. The unknown check
 * reads it directly; counts, the filter matcher and the deep-link reveal go
 * through `claudeFilterKeyOf`, which also drops empty-content rows, so they
 * can't drift. Precedence: away-summary before `system`; unknown types fall
 * through to `unknown`.
 */
function claudeCategoryKeyOf(message: TranscriptLine): ClaudeFilterKey | null {
  if (isUserMessage(message)) return { cat: 'user', sub: categorizeUserMessage(message) };
  if (isAssistantMessage(message)) return { cat: 'assistant', sub: categorizeAssistantMessage(message) };
  if (isAttachmentMessage(message)) {
    const sub = categorizeAttachmentMessage(message);
    return sub === null ? null : { cat: 'attachment', sub };
  }
  if (isAwaySummaryMessage(message)) return { cat: 'away-summary' };
  switch (message.type) {
    case 'system':
    case 'file-history-snapshot':
    case 'summary':
    case 'queue-operation':
    case 'pr-link':
      return { cat: message.type };
    default:
      return { cat: 'unknown' };
  }
}

/** The chip that shows a row, or null when no filter state can (noise, empty content). */
function claudeFilterKeyOf(message: TranscriptLine): ClaudeFilterKey | null {
  return hasDisplayableContent(message) ? claudeCategoryKeyOf(message) : null;
}

/**
 * Count messages in each category with hierarchical subcategories. Counts only
 * rows a chip can show (`claudeFilterKeyOf`), so a chip's count equals the rows
 * it reveals: noise attachments and empty-content rows (e.g. an interrupted
 * "\n\n" reply) are left out, not even counted toward the parent total.
 */
export function countClaudeCategories(messages: TranscriptLine[]): ClaudeHierarchicalCounts {
  const counts: ClaudeHierarchicalCounts = {
    user: { total: 0, prompt: 0, 'tool-result': 0, skill: 0 },
    assistant: { total: 0, text: 0, 'tool-use': 0, thinking: 0 },
    attachment: {
      total: 0,
      hook: 0,
      'file-edit': 0,
      'queued-command': 0,
      'deferred-tools': 0,
      'mcp-instructions': 0,
    },
    system: 0,
    'file-history-snapshot': 0,
    summary: 0,
    'queue-operation': 0,
    'pr-link': 0,
    'away-summary': 0,
    unknown: 0,
  };

  for (const message of messages) {
    const key = claudeFilterKeyOf(message);
    if (!key) continue;
    switch (key.cat) {
      case 'user':
        counts.user.total++;
        counts.user[key.sub]++;
        break;
      case 'assistant':
        counts.assistant.total++;
        counts.assistant[key.sub]++;
        break;
      case 'attachment':
        counts.attachment.total++;
        counts.attachment[key.sub]++;
        break;
      default:
        counts[key.cat]++;
    }
  }

  return counts;
}

/**
 * Get role label for display (used by TimelineMessage header and skip navigation)
 */
export function getClaudeRoleLabel(message: TranscriptLine): string {
  if (isUserMessage(message)) {
    const content = message.message.content;
    if (Array.isArray(content)) {
      if (content.some(isToolResultBlock)) return 'Tool';
    }
    return 'User';
  }
  if (isAttachmentMessage(message)) return 'Attachment';
  if (isAwaySummaryMessage(message)) return 'Resume Summary';
  if (isInformationalMessage(message)) return 'Notice';
  switch (message.type) {
    case 'assistant':
      return 'Assistant';
    case 'system':
      return 'System';
    case 'summary':
      return 'Summary';
    case 'file-history-snapshot':
      return 'File Snapshot';
    case 'queue-operation':
      return 'Queue';
    case 'pr-link':
      return 'PR Link';
    default:
      return 'Unknown';
  }
}

/**
 * CF-574: true only when a message's type lands in the catch-all "unknown"
 * bucket of `claudeCategoryKeyOf` — a genuine parser gap, not a recognized
 * type. The "Report this message" affordance only appears on these rows.
 */
export function isUnknownClaudeMessage(message: TranscriptLine): boolean {
  return claudeCategoryKeyOf(message)?.cat === 'unknown';
}

/**
 * Check if a message has any displayable content.
 * Messages with only whitespace text (e.g. interrupted assistant responses
 * with content: [{type: "text", text: "\n\n"}]) render as empty cards.
 */
function hasDisplayableContent(message: TranscriptLine): boolean {
  if (isAssistantMessage(message)) {
    const content = message.message.content;
    if (content.length === 0) return false;
    // Has displayable content if any block has non-empty content
    return content.some((block) => {
      if (isTextBlock(block)) return block.text.trim().length > 0;
      if (isThinkingBlock(block)) return block.thinking.trim().length > 0;
      return true;
    });
  }
  if (isUserMessage(message)) {
    const content = message.message.content;
    if (typeof content === 'string') return content.trim().length > 0;
    if (content.length === 0) return false;
    return content.some((block) => {
      if (isTextBlock(block)) return block.text.trim().length > 0;
      return true;
    });
  }
  return true;
}

/**
 * Check if a message matches the current filter state. Rows with no
 * displayable content (e.g. interrupted empty responses) and noisy attachment
 * subtypes are hidden regardless of chip state.
 */
export function claudeItemMatchesFilter(message: TranscriptLine, filterState: ClaudeFilterState): boolean {
  const key = claudeFilterKeyOf(message);
  if (!key) return false;
  switch (key.cat) {
    case 'user':
      return filterState.user[key.sub];
    case 'assistant':
      return filterState.assistant[key.sub];
    case 'attachment':
      return filterState.attachment[key.sub];
    default:
      return filterState[key.cat];
  }
}

/**
 * The filter state a `?msg=` deep link switches to so its hidden target shows
 * (etfx): the current state plus the target's own chip, nothing else. Null for
 * a row no state shows (noise attachment, empty content). Always satisfies
 * `next === null || claudeItemMatchesFilter(message, next)`.
 */
export function revealClaudeFilterFor(
  message: TranscriptLine,
  state: ClaudeFilterState,
): ClaudeFilterState | null {
  const key = claudeFilterKeyOf(message);
  if (!key) return null;
  switch (key.cat) {
    case 'user':
      return { ...state, user: { ...state.user, [key.sub]: true } };
    case 'assistant':
      return { ...state, assistant: { ...state.assistant, [key.sub]: true } };
    case 'attachment':
      return { ...state, attachment: { ...state.attachment, [key.sub]: true } };
    default:
      return { ...state, [key.cat]: true };
  }
}
