// Pure builder for the Codex virtual-item layer (real items + injected
// time-gap separators, from the shared `buildTimeDividedRows`). Lives in its
// own file so it can be unit-tested without spinning up the virtualizer, and so
// `CodexMessageTimeline.tsx` satisfies react-refresh's "only-export-components"
// rule.
//
// Also hosts `skipNavKey` (CF-360): pure mapping from a render item to the
// chain key used by next-of-same-kind / prev-of-same-kind navigation. Lives
// here for testability.

import type { CodexRenderItem } from '@/types/codexRenderItem';
import { buildTimeDividedRows } from '@/components/transcript/timelineUtils';

/** Virtual-list row layer: real Codex items + injected time/day separators. */
type VirtualItem =
  | { type: 'item'; item: CodexRenderItem; index: number; isNewSpeaker: boolean }
  | { type: 'separator'; label: string };

/**
 * Chain key for skip-to-next / skip-to-prev same-kind navigation (CF-360).
 *
 * Returns null for kinds that do not participate in skip nav (turn_separator,
 * reasoning_hidden, compacted, turn_aborted, unknown). `agent_message` (kpqz)
 * gets its own chain, separate from `user`. Splits assistant by `phase` so users
 * can jump between final answers without stopping at commentary, and tool_call
 * by `toolName` so users can jump between exec_command rows past intervening
 * apply_patch rows.
 */
export function skipNavKey(item: CodexRenderItem): string | null {
  switch (item.kind) {
    case 'user':
      return 'user';
    case 'assistant':
      return `assistant:${item.phase}`;
    case 'agent_message':
      return 'agent_message';
    case 'tool_call':
      return `tool_call:${item.toolName}`;
    default:
      return null;
  }
}

/** Human-readable label for `skipNavKey` output (used in aria-label/title). */
export function skipNavLabel(item: CodexRenderItem): string {
  switch (item.kind) {
    case 'user':
      return 'user prompt';
    case 'assistant':
      return item.phase === 'commentary' ? 'assistant commentary' : 'assistant answer';
    case 'agent_message':
      return 'agent message';
    case 'tool_call':
      switch (item.toolName) {
        case 'exec_command':
          return 'exec command';
        case 'apply_patch':
          return 'apply_patch';
        case 'web_search_call':
          return 'web search';
        default:
          return item.toolName;
      }
    default:
      return 'row';
  }
}

/**
 * Build the virtual-list layer from a render-item stream: the shared
 * divider-injected rows (`buildTimeDividedRows`, y1rn; an unparseable
 * timestamp gets no divider and doesn't swallow a later boundary), with every
 * item tagged `isNewSpeaker` per the speaker-continuity rule.
 *
 * Speaker rule: track the last user/assistant kind seen. Mark the current
 * item as newSpeaker iff its kind is user|assistant AND a previous speaker
 * exists AND the previous speaker kind differs. tool_call, agent_message,
 * reasoning_hidden, turn_separator, compacted, and unknown items do NOT update
 * the tracked speaker — so user → tool_call → user is the same speaker
 * (Codex-specific carveout; Claude has no analog because tool_use is a
 * content block, not a separate timeline item).
 */
export function buildVirtualItems(items: CodexRenderItem[]): VirtualItem[] {
  let lastSpeaker: 'user' | 'assistant' | null = null;
  return buildTimeDividedRows(items, (item) => Date.parse(item.timestamp)).map((row) => {
    if (row.type === 'separator') return row;
    const kind = row.item.kind;
    const isSpeaker = kind === 'user' || kind === 'assistant';
    const isNewSpeaker = isSpeaker && lastSpeaker !== null && lastSpeaker !== kind;
    if (isSpeaker) lastSpeaker = kind;
    return { ...row, isNewSpeaker };
  });
}
