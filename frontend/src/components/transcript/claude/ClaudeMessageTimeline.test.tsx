// CF-369: cost-mode scroll-nav offset contract on the Claude timeline.
//
// Mirrors the equivalent test in CodexMessageTimeline.test.tsx so the
// shared SCROLL_NAV_COST_MODE_RIGHT constant (timelineUtils.ts) is locked
// from both ends — a future refactor that touches the constant or its
// import on either provider will fail loudly here.
//
// 41a9: Claude renders the shared `TimelineBar` (no fork) fed by the same
// layout instance as `CostBar`; bar clicks seek to the first visible message
// at or after the segment start, and fully filtered segments are inert.

import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, fireEvent } from '@testing-library/react';
import type { AssistantMessage, TranscriptLine } from '@/types';
import { claudeAssistantText, claudeUserPrompt } from '@/test-fixtures/claudeLines';
import ClaudeMessageTimeline from './ClaudeMessageTimeline';

// Render every virtual row and spy on scrollToIndex (OpenCodeTranscriptPane
// test pattern).
const scrollToIndex = vi.fn();

vi.mock('@tanstack/react-virtual', () => ({
  useVirtualizer: ({ count }: { count: number }) => ({
    getVirtualItems: () =>
      Array.from({ length: count }, (_, index) => ({
        index,
        key: String(index),
        start: index * 120,
        size: 120,
      })),
    getTotalSize: () => count * 120,
    scrollToIndex,
    measureElement: () => undefined,
  }),
}));

beforeEach(() => {
  scrollToIndex.mockClear();
});

function assistantWithUsage(overrides: Partial<AssistantMessage> = {}): AssistantMessage {
  return {
    type: 'assistant',
    uuid: 'assistant-uuid-1',
    timestamp: '2026-05-13T18:00:05Z',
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
        input_tokens: 1_000_000,
        output_tokens: 100_000,
        cache_creation_input_tokens: 0,
        cache_read_input_tokens: 0,
      },
    },
    ...overrides,
  };
}

describe('ClaudeMessageTimeline cost-mode scroll-nav offset (CF-369)', () => {
  it('sets inline right: 56px on ScrollNavButtons when isCostMode is on', () => {
    const msg = assistantWithUsage();
    const messages: TranscriptLine[] = [msg];
    render(
      <ClaudeMessageTimeline
        messages={messages}
        allMessages={messages}
        sessionId="test-session"
        isCostMode
      />,
    );
    const nav = document.querySelector<HTMLElement>('[class*="navButtons"]');
    expect(nav).not.toBeNull();
    expect(nav?.style.right).toBe('56px');
  });

  it('does not set inline right on ScrollNavButtons when isCostMode is off', () => {
    const msg = assistantWithUsage();
    const messages: TranscriptLine[] = [msg];
    render(
      <ClaudeMessageTimeline
        messages={messages}
        allMessages={messages}
        sessionId="test-session"
        isCostMode={false}
      />,
    );
    const nav = document.querySelector<HTMLElement>('[class*="navButtons"]');
    expect(nav).not.toBeNull();
    expect(nav?.style.right).toBe('');
  });
});

// Two turns, gaps < 5 min so no time separators: virtual index == position
// in the filtered `messages` array. Segments:
//   [0] user u0 (turn 1)  [1] assistant a1 (turn 1)
//   [2] user u2 (turn 2)  [3] assistant a3..a4 (turn 2)
const all: TranscriptLine[] = [
  claudeUserPrompt('u0', '2026-12-01T10:00:00Z'),
  claudeAssistantText('a1', '2026-12-01T10:00:05Z'),
  claudeUserPrompt('u2', '2026-12-01T10:01:00Z'),
  claudeAssistantText('a3', '2026-12-01T10:01:05Z'),
  claudeAssistantText('a4', '2026-12-01T10:01:10Z'),
];

function barSegments(container: HTMLElement): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>('[data-timeline-segment]'));
}

describe('ClaudeMessageTimeline shared timeline bar (41a9)', () => {
  it('renders the shared bar with one segment per turn half and data-turn-index', () => {
    const { container } = render(<ClaudeMessageTimeline messages={all} allMessages={all} />);
    const segments = barSegments(container);
    expect(segments).toHaveLength(4);
    expect(segments.map((s) => s.dataset.turnIndex)).toEqual(['1', '1', '2', '2']);
  });

  it('greys out a fully filtered segment and ignores clicks on it', () => {
    const messages = all.filter((_, i) => i !== 1); // a1 filtered out
    const { container } = render(<ClaudeMessageTimeline messages={messages} allMessages={all} />);
    const segments = barSegments(container);
    expect(segments[1]!.className).toMatch(/filtered/);
    expect(segments[3]!.className).not.toMatch(/filtered/);

    fireEvent.click(segments[1]!);
    expect(scrollToIndex).not.toHaveBeenCalled();
  });

  it('seeks to the first visible message at or after the clicked segment start', () => {
    const messages = all.filter((_, i) => i !== 3); // a3 filtered; a4 still visible
    const { container } = render(<ClaudeMessageTimeline messages={messages} allMessages={all} />);

    fireEvent.click(barSegments(container)[3]!); // assistant a3..a4
    // a4 is filtered position 3 in [u0, a1, u2, a4].
    expect(scrollToIndex).toHaveBeenCalledWith(3, { align: 'start' });
  });

  it('labels assistant segments "Claude" with the shared items wording', () => {
    const { container } = render(<ClaudeMessageTimeline messages={all} allMessages={all} />);
    const segment = barSegments(container)[3]!;
    fireEvent.mouseEnter(segment);
    const tooltip = segment.parentElement!.parentElement!.querySelector('[class*="tooltip"]');
    expect(tooltip?.textContent).toMatch(/^Claude: .*, 2 items$/);
  });

  it('in cost mode, the cost rail and timeline bar render the same segments', () => {
    const { container } = render(
      <ClaudeMessageTimeline messages={all} allMessages={all} isCostMode />,
    );
    const costSegments = container.querySelectorAll(
      '[class*="costBar"] > [class*="segmentsContainer"] > div',
    );
    expect(barSegments(container)).toHaveLength(4);
    expect(costSegments).toHaveLength(4);
  });
});
