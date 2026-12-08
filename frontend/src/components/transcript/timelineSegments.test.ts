// 41a9: Claude segments carry a per-turn `turnIndex` so they fit the shared
// `SpeakerSegment` contract (and the shared `TimelineBar`'s
// `data-turn-index`). Turn = count of human prompts starting at 1; a prompt's
// user thinking-gap segment and the assistant body after it share the number
// (Codex parity).

import { describe, it, expect } from 'vitest';
import { renderHook } from '@testing-library/react';
import type { TranscriptLine } from '@/types';
import { claudeAssistantText, claudeUserPrompt } from '@/test-fixtures/claudeLines';
import { useSegmentLayout } from './timelineSegments';

function segmentsOf(messages: TranscriptLine[]) {
  const { result } = renderHook(() => useSegmentLayout(messages, 0));
  return result.current.segments;
}

describe('useSegmentLayout turnIndex (41a9)', () => {
  it('numbers turns by human prompt starting at 1, shared by user and assistant segments', () => {
    const segments = segmentsOf([
      claudeUserPrompt('u0', '2026-12-01T10:00:00Z'),
      claudeAssistantText('a1', '2026-12-01T10:00:05Z'),
      claudeUserPrompt('u2', '2026-12-01T10:01:00Z'),
      claudeAssistantText('a3', '2026-12-01T10:01:05Z'),
      claudeAssistantText('a4', '2026-12-01T10:01:10Z'),
    ]);

    expect(segments.map((s) => [s.speaker, s.startIndex, s.endIndex, s.turnIndex])).toEqual([
      ['user', 0, 0, 1],
      ['assistant', 1, 1, 1],
      ['user', 2, 2, 2],
      ['assistant', 3, 4, 2],
    ]);
  });

  it('gives the first prompt (nominal 1s segment) turn 1', () => {
    const segments = segmentsOf([claudeUserPrompt('u0', '2026-12-01T10:00:00Z')]);
    expect(segments).toHaveLength(1);
    expect(segments[0]).toMatchObject({ speaker: 'user', durationMs: 1000, turnIndex: 1 });
  });

  it('advances the counter on a timestamp-less prompt even though it emits no segment', () => {
    const segments = segmentsOf([
      claudeUserPrompt('u0', '2026-12-01T10:00:00Z'),
      claudeAssistantText('a1', '2026-12-01T10:00:05Z'),
      claudeUserPrompt('u2', ''), // no timestamp: turn 2, no segment
      claudeAssistantText('a3', '2026-12-01T10:01:05Z'),
      claudeUserPrompt('u4', '2026-12-01T10:02:00Z'),
      claudeAssistantText('a5', '2026-12-01T10:02:05Z'),
    ]);

    const turnByStart = new Map(segments.map((s) => [s.startIndex, s.turnIndex]));
    expect(turnByStart.get(0)).toBe(1);
    expect(turnByStart.has(2)).toBe(false);
    expect(turnByStart.get(4)).toBe(3);
    expect(turnByStart.get(5)).toBe(3);
  });

  it('emits no segments (and so no turns) for an empty transcript', () => {
    expect(segmentsOf([])).toEqual([]);
  });
});
