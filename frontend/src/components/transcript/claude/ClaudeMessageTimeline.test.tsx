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
//
// y1rn: bar greying comes from the forwarded `visibleIndices` (SessionViewer's
// Set); rows carry a filtered `index` plus an `allIndex`, so deep links, cost
// badges and skip-nav are pinned under a filter with a divider in play.

import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, fireEvent, screen } from '@testing-library/react';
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

/** SessionViewer's forwarded Set: every allMessages index except `hidden`. */
function visibleExcept(...hidden: number[]): Set<number> {
  return new Set(all.map((_, i) => i).filter((i) => !hidden.includes(i)));
}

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
    const { container } = render(
      <ClaudeMessageTimeline messages={messages} allMessages={all} visibleIndices={visibleExcept(1)} />,
    );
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

describe('ClaudeMessageTimeline forwarded visibleIndices (y1rn)', () => {
  it('greys segments from the forwarded Set, not from the messages prop', () => {
    const { container } = render(
      <ClaudeMessageTimeline messages={all} allMessages={all} visibleIndices={visibleExcept(1)} />,
    );
    const segments = barSegments(container);
    expect(segments[1]!.className).toMatch(/filtered/);
    expect(segments[0]!.className).not.toMatch(/filtered/);
  });

  it('greys nothing when no Set is forwarded', () => {
    const messages = all.filter((_, i) => i !== 1);
    const { container } = render(<ClaudeMessageTimeline messages={messages} allMessages={all} />);
    expect(barSegments(container).some((s) => /filtered/.test(s.className))).toBe(false);
  });
});

// A >5 min gap before u2 injects a divider row, so virtual, filtered and
// allMessages indices all differ once a1 is filtered out:
//   allMessages: [0] u0  [1] a1  [2] u2  [3] a3
//   rows:        v0 u0 (f0, all0)  v1 divider  v2 u2 (f1, all2)  v3 a3 (f2, all3)
const gapped: TranscriptLine[] = [
  claudeUserPrompt('g-u0', '2026-12-01T10:00:00Z', 'first prompt'),
  claudeAssistantText('g-a1', '2026-12-01T10:00:05Z', 'hidden answer'),
  claudeUserPrompt('g-u2', '2026-12-01T10:20:00Z', 'second prompt'),
  claudeAssistantText('g-a3', '2026-12-01T10:20:05Z', 'second answer'),
];
const gappedFiltered = gapped.filter((_, i) => i !== 1);

function rowOf(text: string): HTMLElement {
  return screen.getByText(text).closest<HTMLElement>('[data-index]')!;
}

describe('ClaudeMessageTimeline row index axes under a filter (y1rn D1)', () => {
  it('scrolls a deep-link target after filtered rows to its virtual row', () => {
    render(
      <ClaudeMessageTimeline messages={gappedFiltered} allMessages={gapped} targetMessageUuid="g-a3" />,
    );
    expect(scrollToIndex).toHaveBeenCalledWith(3, { align: 'center' });
  });

  it('skip-nav jumps to the next same-role row past the divider', () => {
    render(<ClaudeMessageTimeline messages={gappedFiltered} allMessages={gapped} />);
    fireEvent.click(screen.getByLabelText('Next User message'));
    expect(scrollToIndex).toHaveBeenCalledWith(2, { align: 'center' });
  });

  it('puts cost badges on the assistant rows that are shown, not on shifted rows', () => {
    const { container } = render(
      <ClaudeMessageTimeline messages={gappedFiltered} allMessages={gapped} isCostMode />,
    );
    const badgeRows = Array.from(container.querySelectorAll('[class*="costBadge"]')).map(
      (b) => b.closest<HTMLElement>('[data-index]')!.dataset.index,
    );
    expect(badgeRows).toEqual([rowOf('second answer').dataset.index]);
    expect(rowOf('second answer').dataset.index).toBe('3');
  });

  it('starts the bar position marker at the first visible message', () => {
    const messages = all.slice(1); // u0 filtered out; first visible is a1
    const { container } = render(
      <ClaudeMessageTimeline messages={messages} allMessages={all} visibleIndices={visibleExcept(0)} />,
    );
    const firstSegmentHeight = parseFloat(barSegments(container)[0]!.style.height);
    const indicator = container.querySelector<HTMLElement>('[class*="positionIndicator"]')!;
    expect(parseFloat(indicator.style.top)).toBeGreaterThan(firstSegmentHeight);
  });
});
