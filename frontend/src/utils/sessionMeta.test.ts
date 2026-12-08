import { describe, it, expect } from 'vitest';
import { computeSessionMeta, sessionMetaFromEpochs } from './sessionMeta';
import type { TranscriptLine, UserMessage, AssistantMessage } from '@/types';

// Helper to create a minimal user message with a timestamp
function createUserMessage(timestamp: string, uuid = 'test-uuid'): UserMessage {
  return {
    type: 'user',
    uuid,
    timestamp,
    parentUuid: null,
    isSidechain: false,
    userType: 'human',
    cwd: '/test',
    sessionId: 'test-session',
    version: '1.0',
    message: {
      role: 'user',
      content: 'test message',
    },
  };
}

// Helper to create a minimal assistant message with a timestamp
function createAssistantMessage(timestamp: string, uuid = 'test-uuid'): AssistantMessage {
  return {
    type: 'assistant',
    uuid,
    timestamp,
    parentUuid: null,
    isSidechain: false,
    userType: 'human',
    cwd: '/test',
    sessionId: 'test-session',
    version: '1.0',
    requestId: 'req-123',
    message: {
      model: 'claude-sonnet-4-20250514',
      id: 'msg-123',
      type: 'message',
      role: 'assistant',
      content: [],
      stop_reason: 'end_turn',
      stop_sequence: null,
      usage: {
        input_tokens: 100,
        output_tokens: 50,
        cache_creation_input_tokens: 0,
        cache_read_input_tokens: 0,
      },
    },
  };
}

describe('computeSessionMeta', () => {
  describe('duration calculation from messages', () => {
    it('computes duration from first to last message timestamp', () => {
      const messages: TranscriptLine[] = [
        createUserMessage('2024-01-15T10:00:00Z'),
        createAssistantMessage('2024-01-15T10:05:00Z'),
        createUserMessage('2024-01-15T10:10:00Z'),
        createAssistantMessage('2024-01-15T10:15:00Z'),
      ];

      const result = computeSessionMeta(messages, {});

      // 15 minutes = 900,000 ms
      expect(result.durationMs).toBe(15 * 60 * 1000);
    });

    it('handles messages in non-chronological order', () => {
      // Messages might not be in timestamp order in the array
      const messages: TranscriptLine[] = [
        createUserMessage('2024-01-15T10:10:00Z'), // middle
        createAssistantMessage('2024-01-15T10:00:00Z'), // earliest
        createUserMessage('2024-01-15T10:20:00Z'), // latest
      ];

      const result = computeSessionMeta(messages, {});

      // Should find min and max correctly regardless of order
      expect(result.durationMs).toBe(20 * 60 * 1000);
      expect(result.sessionDate?.toISOString()).toBe('2024-01-15T10:00:00.000Z');
    });

    it('returns undefined duration for single message', () => {
      const messages: TranscriptLine[] = [
        createUserMessage('2024-01-15T10:00:00Z'),
      ];

      const result = computeSessionMeta(messages, {});

      // Can't compute duration with just one timestamp
      expect(result.durationMs).toBeUndefined();
    });

    it('returns undefined duration for empty messages array', () => {
      const result = computeSessionMeta([], {});

      expect(result.durationMs).toBeUndefined();
      expect(result.sessionDate).toBeUndefined();
    });

    it('ignores non-user/assistant message types', () => {
      // Create a summary message inline (not user/assistant, so won't have timestamp used)
      const summaryMessage: TranscriptLine = {
        type: 'summary',
        summary: 'test summary',
        leafUuid: 'leaf-123',
      };

      const messages: TranscriptLine[] = [
        createUserMessage('2024-01-15T10:00:00Z'),
        summaryMessage,
        createAssistantMessage('2024-01-15T10:30:00Z'),
      ];

      const result = computeSessionMeta(messages, {});

      // Should only use user/assistant timestamps
      expect(result.durationMs).toBe(30 * 60 * 1000);
    });
  });

  describe('fallback to session metadata', () => {
    it('falls back to session bounds for duration when there is a single message (D2)', () => {
      const result = computeSessionMeta([createUserMessage('2024-01-15T10:00:00Z')], {
        firstSeen: '2024-01-15T09:00:00Z',
        lastSyncAt: '2024-01-15T10:00:00Z',
      });

      expect(result.durationMs).toBe(60 * 60 * 1000);
      expect(result.sessionDate?.toISOString()).toBe('2024-01-15T10:00:00.000Z');
    });

    it('falls back to session timestamps when no messages', () => {
      const result = computeSessionMeta([], {
        firstSeen: '2024-01-15T09:00:00Z',
        lastSyncAt: '2024-01-15T17:00:00Z',
      });

      // 8 hours = 28,800,000 ms
      expect(result.durationMs).toBe(8 * 60 * 60 * 1000);
    });

    it('prefers message timestamps over session metadata', () => {
      const messages: TranscriptLine[] = [
        createUserMessage('2024-01-15T10:00:00Z'),
        createAssistantMessage('2024-01-15T18:00:00Z'), // 8 hours span
      ];

      const result = computeSessionMeta(messages, {
        // Session metadata suggests only 1 hour (should be ignored)
        firstSeen: '2024-01-15T17:00:00Z',
        lastSyncAt: '2024-01-15T18:00:00Z',
      });

      // Should use message timestamps (8 hours), not session metadata (1 hour)
      expect(result.durationMs).toBe(8 * 60 * 60 * 1000);
    });

    it('handles missing lastSyncAt in session metadata', () => {
      const result = computeSessionMeta([], {
        firstSeen: '2024-01-15T09:00:00Z',
        lastSyncAt: null,
      });

      expect(result.durationMs).toBeUndefined();
    });
  });

  describe('sessionDate calculation', () => {
    it('uses earliest message timestamp for sessionDate', () => {
      const messages: TranscriptLine[] = [
        createUserMessage('2024-01-15T10:30:00Z'), // not the earliest
        createAssistantMessage('2024-01-15T10:00:00Z'), // earliest
        createUserMessage('2024-01-15T11:00:00Z'),
      ];

      const result = computeSessionMeta(messages, {});

      expect(result.sessionDate?.toISOString()).toBe('2024-01-15T10:00:00.000Z');
    });

    it('falls back to session.firstSeen for sessionDate when no messages', () => {
      const result = computeSessionMeta([], {
        firstSeen: '2024-01-15T09:00:00Z',
      });

      expect(result.sessionDate?.toISOString()).toBe('2024-01-15T09:00:00.000Z');
    });

    it('returns undefined sessionDate when firstSeen is unparseable', () => {
      const result = computeSessionMeta([], { firstSeen: 'not-a-date' });

      expect(result.sessionDate).toBeUndefined();
    });

    it('returns undefined sessionDate when no data available', () => {
      const result = computeSessionMeta([], {});

      expect(result.sessionDate).toBeUndefined();
    });
  });

  describe('resumed session scenario', () => {
    it('computes correct duration for resumed sessions with full transcript history', () => {
      // Scenario: User started session yesterday, resumed today
      // Session metadata might only reflect the resume time,
      // but transcript has the full history
      const messages: TranscriptLine[] = [
        // Original session - yesterday
        createUserMessage('2024-01-14T10:00:00Z'),
        createAssistantMessage('2024-01-14T10:05:00Z'),
        createUserMessage('2024-01-14T18:00:00Z'),
        createAssistantMessage('2024-01-14T18:30:00Z'),
        // Resumed today
        createUserMessage('2024-01-15T09:00:00Z'),
        createAssistantMessage('2024-01-15T09:05:00Z'),
      ];

      const result = computeSessionMeta(messages, {
        // Session metadata reflects resume time (wrong for duration)
        firstSeen: '2024-01-15T09:00:00Z',
        lastSyncAt: '2024-01-15T09:05:00Z',
      });

      // Duration should span from yesterday 10:00 to today 09:05
      // = 23 hours and 5 minutes = 83,100,000 ms
      const expectedMs = (23 * 60 + 5) * 60 * 1000;
      expect(result.durationMs).toBe(expectedMs);

      // Session date should be the original start
      expect(result.sessionDate?.toISOString()).toBe('2024-01-14T10:00:00.000Z');
    });
  });
});

// y1rn: the one epoch → meta rule every adapter shares (Claude, Codex, Cursor).
describe('sessionMetaFromEpochs', () => {
  const T0 = Date.parse('2026-05-13T01:00:00Z');
  const MIN = 60 * 1000;
  const bounds = { firstSeen: '2026-05-13T00:00:00Z', lastSyncAt: '2026-05-13T02:00:00Z' };

  it('spans the earliest to latest epoch, in any order', () => {
    const meta = sessionMetaFromEpochs([T0 + 10 * MIN, T0, T0 + 5 * MIN], bounds);
    expect(meta.durationMs).toBe(10 * MIN);
    expect(meta.sessionDate?.getTime()).toBe(T0);
  });

  it('accepts any iterable of epochs', () => {
    function* gen() {
      yield T0;
      yield T0 + MIN;
    }
    expect(sessionMetaFromEpochs(gen(), {}).durationMs).toBe(MIN);
  });

  it('with no epochs, uses the session bounds for duration and date', () => {
    const meta = sessionMetaFromEpochs([], bounds);
    expect(meta.durationMs).toBe(2 * 60 * MIN);
    expect(meta.sessionDate?.toISOString()).toBe('2026-05-13T00:00:00.000Z');
  });

  it('with one epoch, takes the date from it and the duration from the session bounds (D2)', () => {
    const meta = sessionMetaFromEpochs([T0], bounds);
    expect(meta.durationMs).toBe(2 * 60 * MIN);
    expect(meta.sessionDate?.getTime()).toBe(T0);
  });

  it('treats repeated copies of one epoch as a single epoch', () => {
    const meta = sessionMetaFromEpochs([T0, T0, T0], bounds);
    expect(meta.durationMs).toBe(2 * 60 * MIN);
  });

  it('ignores NaN epochs', () => {
    const meta = sessionMetaFromEpochs([NaN, T0, NaN, T0 + MIN], {});
    expect(meta.durationMs).toBe(MIN);
    expect(meta.sessionDate?.getTime()).toBe(T0);
  });

  it('with only NaN epochs, falls back to the session bounds', () => {
    expect(sessionMetaFromEpochs([NaN], bounds).durationMs).toBe(2 * 60 * MIN);
  });

  it('leaves duration undefined for one epoch and no bounds', () => {
    const meta = sessionMetaFromEpochs([T0], {});
    expect(meta.durationMs).toBeUndefined();
    expect(meta.sessionDate?.getTime()).toBe(T0);
  });

  it('leaves duration undefined when a bound is missing or null', () => {
    expect(sessionMetaFromEpochs([], { firstSeen: bounds.firstSeen }).durationMs).toBeUndefined();
    expect(
      sessionMetaFromEpochs([], { firstSeen: bounds.firstSeen, lastSyncAt: null }).durationMs,
    ).toBeUndefined();
  });

  it('leaves duration undefined when a bound is unparseable', () => {
    const meta = sessionMetaFromEpochs([], { firstSeen: 'garbage', lastSyncAt: bounds.lastSyncAt });
    expect(meta.durationMs).toBeUndefined();
    expect(meta.sessionDate).toBeUndefined();
  });

  it('leaves duration undefined when the bounds are inverted or equal', () => {
    const inverted = { firstSeen: bounds.lastSyncAt, lastSyncAt: bounds.firstSeen };
    expect(sessionMetaFromEpochs([], inverted).durationMs).toBeUndefined();
    const equal = { firstSeen: bounds.firstSeen, lastSyncAt: bounds.firstSeen };
    expect(sessionMetaFromEpochs([], equal).durationMs).toBeUndefined();
  });

  it('returns nothing with no epochs and no bounds', () => {
    expect(sessionMetaFromEpochs([], {})).toEqual({ durationMs: undefined, sessionDate: undefined });
  });
});
