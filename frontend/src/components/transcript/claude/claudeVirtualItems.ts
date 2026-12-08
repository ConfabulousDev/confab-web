// Pure builder for the Claude virtual-row layer (real messages + injected
// time/day separators). Extracted from ClaudeMessageTimeline.tsx (6h7m) so it
// is unit-testable without the virtualizer and keeps ClaudeMessageTimeline.tsx
// react-refresh-clean. y1rn: the divider loop is the shared
// `buildTimeDividedRows`; this file only adds Claude's `allIndex`.

import type { TranscriptLine } from '@/types';
import { buildTimeDividedRows } from '@/components/transcript/timelineUtils';

/**
 * A Claude virtual-list row. `index` is the message's position in the
 * filtered `messages` (search, skip-nav, previous message); `allIndex` is its
 * position in `allMessages` (selection, hover, cost badges, deep links, and
 * the TimelineBar / CostBar segments).
 */
export type ClaudeRow =
  | { type: 'item'; item: TranscriptLine; index: number; allIndex: number }
  | { type: 'separator'; label: string };

/**
 * Epoch ms for a `TranscriptLine`'s timestamp, or `undefined` if it has none.
 * Only some `TranscriptLine` variants carry `timestamp` (e.g. `summary` lines
 * do not — see `SummaryMessageSchema`), so guard with `in`.
 */
function timestampMs(message: TranscriptLine): number | undefined {
  if (!('timestamp' in message) || typeof message.timestamp !== 'string') return undefined;
  return Date.parse(message.timestamp);
}

/**
 * Build the Claude rows: the shared divider-injected rows over the filtered
 * `messages`, each tagged with its `allMessages` index from
 * `messageToAllIndex` (falling back to the filtered position).
 */
export function buildClaudeRows(
  messages: TranscriptLine[],
  messageToAllIndex: Map<TranscriptLine, number>,
): ClaudeRow[] {
  return buildTimeDividedRows(messages, timestampMs).map((row) =>
    row.type === 'item'
      ? { ...row, allIndex: messageToAllIndex.get(row.item) ?? row.index }
      : row,
  );
}
