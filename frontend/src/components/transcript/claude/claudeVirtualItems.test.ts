// 6h7m: unit tests for the Claude virtual-row builder, extracted from
// ClaudeMessageTimeline.tsx. y1rn: rows come from the shared
// `buildTimeDividedRows`; `index` is the filtered position and `allIndex` the
// position in `allMessages`. Fixtures for day-boundary cases use
// local-time `Date` construction (not hardcoded 'Z' literals) so the tests
// are deterministic regardless of the runner's timezone.

import { describe, it, expect } from 'vitest';
import type { AssistantMessage, TranscriptLine } from '@/types';
import { buildClaudeRows } from './claudeVirtualItems';

function assistantAt(timestamp: string, uuid = 'a1'): AssistantMessage {
  return {
    type: 'assistant',
    uuid,
    timestamp,
    parentUuid: null,
    isSidechain: false,
    userType: 'external',
    cwd: '/test',
    sessionId: 'session-1',
    version: '1.0.0',
    requestId: 'req-1',
    message: {
      model: 'claude-sonnet-4-20250514',
      id: 'msg-1',
      type: 'message',
      role: 'assistant',
      content: [{ type: 'text', text: 'hello' }],
      stop_reason: 'end_turn',
      stop_sequence: null,
      usage: {
        input_tokens: 10,
        output_tokens: 10,
        cache_creation_input_tokens: 0,
        cache_read_input_tokens: 0,
      },
    },
  };
}

// `summary` lines carry no timestamp field at all (SummaryMessageSchema).
function summaryLine(leafUuid = 'leaf-1'): TranscriptLine {
  return { type: 'summary', summary: 'a summary', leafUuid };
}

function buildAndAllIndex(messages: TranscriptLine[]) {
  const messageToAllIndex = new Map<TranscriptLine, number>();
  messages.forEach((m, i) => messageToAllIndex.set(m, i));
  return buildClaudeRows(messages, messageToAllIndex);
}

describe('buildClaudeRows', () => {
  describe('time-gap separator', () => {
    it('injects a separator entry between messages >5min apart', () => {
      const messages = [assistantAt('2026-05-13T18:00:00Z', 'a'), assistantAt('2026-05-13T18:06:00Z', 'b')];
      const result = buildAndAllIndex(messages);
      expect(result).toHaveLength(3);
      expect(result[0]?.type).toBe('item');
      expect(result[1]?.type).toBe('separator');
      expect(result[2]?.type).toBe('item');
    });

    it('does not inject a separator for messages <=5min apart', () => {
      const messages = [assistantAt('2026-05-13T18:00:00Z', 'a'), assistantAt('2026-05-13T18:04:59Z', 'b')];
      const result = buildAndAllIndex(messages);
      expect(result).toHaveLength(2);
      expect(result.every((v) => v.type === 'item')).toBe(true);
    });

    it('does not inject a separator before the first message', () => {
      const result = buildAndAllIndex([assistantAt('2026-05-13T18:00:00Z', 'a')]);
      expect(result).toHaveLength(1);
      expect(result[0]?.type).toBe('item');
    });
  });

  describe('day-boundary divider', () => {
    it('injects a separator across a calendar-day change even with a <5min gap', () => {
      const messages = [
        assistantAt(new Date(2026, 4, 13, 23, 59, 0).toISOString(), 'a'),
        assistantAt(new Date(2026, 4, 14, 0, 1, 0).toISOString(), 'b'),
      ];
      const result = buildAndAllIndex(messages);
      expect(result).toHaveLength(3);
      expect(result[1]?.type).toBe('separator');
    });

    it('does not inject a separator for a same-day gap under 5min, even late at night', () => {
      const messages = [
        assistantAt(new Date(2026, 4, 13, 23, 50, 0).toISOString(), 'a'),
        assistantAt(new Date(2026, 4, 13, 23, 54, 0).toISOString(), 'b'),
      ];
      const result = buildAndAllIndex(messages);
      expect(result).toHaveLength(2);
    });
  });

  describe('last-known-timestamp fix (Decision 7)', () => {
    it('still detects a day-boundary crossing a timestamp-less summary line', () => {
      const messages = [
        assistantAt(new Date(2026, 4, 13, 23, 59, 0).toISOString(), 'a'),
        summaryLine(),
        assistantAt(new Date(2026, 4, 14, 0, 1, 0).toISOString(), 'b'),
      ];
      const result = buildAndAllIndex(messages);
      // Layout: item(a), item(summary), separator, item(b)
      expect(result.map((v) => v.type)).toEqual(['item', 'item', 'separator', 'item']);
    });

    it('does not crash on a summary line and does not treat it as a timestamp boundary', () => {
      const messages = [summaryLine(), assistantAt('2026-05-13T18:00:00Z', 'a')];
      const result = buildAndAllIndex(messages);
      expect(result.map((v) => v.type)).toEqual(['item', 'item']);
    });
  });

  describe('index axes (D1)', () => {
    it('tags index with the filtered position and allIndex with the allMessages position', () => {
      const all = [
        assistantAt('2026-05-13T18:00:00Z', 'a'),
        assistantAt('2026-05-13T18:00:01Z', 'hidden'),
        assistantAt('2026-05-13T18:00:02Z', 'b'),
        assistantAt('2026-05-13T18:10:00Z', 'c'),
      ];
      const messageToAllIndex = new Map<TranscriptLine, number>();
      all.forEach((m, i) => messageToAllIndex.set(m, i));
      const filtered = [all[0]!, all[2]!, all[3]!];

      const rows = buildClaudeRows(filtered, messageToAllIndex);

      expect(rows.map((r) => r.type)).toEqual(['item', 'item', 'separator', 'item']);
      const items = rows.flatMap((r) => (r.type === 'item' ? [r] : []));
      expect(items.map((r) => r.index)).toEqual([0, 1, 2]);
      expect(items.map((r) => r.allIndex)).toEqual([0, 2, 3]);
      expect(items.map((r) => r.item)).toEqual(filtered);
    });

    it('falls back to the filtered position when a message is missing from the map', () => {
      const m = assistantAt('2026-05-13T18:00:00Z', 'a');
      const rows = buildClaudeRows([m], new Map());
      expect(rows[0]).toMatchObject({ type: 'item', index: 0, allIndex: 0 });
    });
  });
});
