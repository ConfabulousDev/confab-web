// wqxw: behavioral spec for every adapter's `useDeepLinkFilterReset`.
//
// A deep link (`?msg=`) to a row hidden by the current filters must reset the
// filters once, with `{ replace: true }`, so the row becomes visible; a link to
// a visible row, an unknown id, or no id must leave the filters alone.
//
// The fake `filters` object is rebuilt on every render, exactly like each
// adapter's `useFilters()` (a fresh `{ state, setState, toggles }` literal),
// while `state` and `setState` keep their identities, as the real URL-backed
// hooks guarantee. A reset hook keyed on the `filters` object itself re-fires
// on every render; these tests pin that it doesn't.

import { describe, expect, it, vi } from 'vitest';
import { renderHook } from '@testing-library/react';
import { validateParsedTranscriptLine } from '@/schemas/claudeTranscript';
import type { TranscriptLine } from '@/types';
import type { CodexRenderItem } from '@/types/codexRenderItem';
import {
  DEFAULT_CLAUDE_FILTER_STATE,
  type ClaudeFilterState,
} from '@/components/session/claudeCategories';
import {
  DEFAULT_CODEX_FILTER_STATE,
  type CodexFilterState,
} from '@/components/session/codexCategories';
import {
  DEFAULT_CURSOR_FILTER_STATE,
  type CursorFilterState,
  type CursorRenderItem,
} from '@/components/session/cursorCategories';
import {
  DEFAULT_OPENCODE_FILTER_STATE,
  type OpenCodeFilterState,
  type OpenCodeRenderItem,
} from '@/components/session/opencodeCategories';
import { claudeAdapter } from './claudeAdapter';
import { codexAdapter } from './codexAdapter';
import { cursorAdapter } from './cursorAdapter';
import { opencodeAdapter } from './opencodeAdapter';

type SetState<TState> = (state: TState, opts?: { replace?: boolean }) => void;

interface Filters<TState, TToggles> {
  state: TState;
  setState: SetState<TState>;
  toggles: TToggles;
}

type UseReset<TItem, TState, TToggles> = (
  items: TItem[],
  targetId: string | undefined,
  filters: Filters<TState, TToggles>,
) => void;

interface ResetProps<TItem, TState> {
  items: TItem[];
  targetId: string | undefined;
  state: TState;
}

function renderReset<TItem, TState, TToggles>(
  useReset: UseReset<TItem, TState, TToggles>,
  toggles: TToggles,
  initialProps: ResetProps<TItem, TState>,
) {
  const setState = vi.fn<SetState<TState>>();
  const view = renderHook(
    ({ items, targetId, state }: ResetProps<TItem, TState>) =>
      useReset(items, targetId, { state, setState, toggles }),
    { initialProps },
  );
  return { setState, rerender: view.rerender };
}

// --- Codex -----------------------------------------------------------------

const codexToggles = {
  toggleCategory: vi.fn(),
  toggleAssistantSubcategory: vi.fn(),
  toggleToolCallSubcategory: vi.fn(),
};

const useCodexReset: UseReset<CodexRenderItem, CodexFilterState, typeof codexToggles> = (
  items,
  targetId,
  filters,
) => codexAdapter.useDeepLinkFilterReset(items, targetId, filters);

const CODEX_USER: CodexRenderItem = {
  kind: 'user',
  lineId: '0',
  timestamp: '2026-05-13T01:00:00.000Z',
  text: 'hi',
};
const CODEX_REASONING: CodexRenderItem = {
  kind: 'reasoning_hidden',
  lineId: '1',
  timestamp: '2026-05-13T01:00:05.000Z',
};
const CODEX_TOOL: CodexRenderItem = {
  kind: 'tool_call',
  lineId: '2',
  timestamp: '2026-05-13T01:00:10.000Z',
  toolName: 'exec_command',
  callId: 'call-1',
  rawInput: {},
  status: 'completed',
};
const CODEX_ITEMS = [CODEX_USER, CODEX_REASONING, CODEX_TOOL];
const CODEX_REASONING_REVEALED: CodexFilterState = {
  ...DEFAULT_CODEX_FILTER_STATE,
  reasoning_hidden: true,
};

function renderCodex(targetId: string | undefined, items: CodexRenderItem[] = CODEX_ITEMS) {
  return renderReset(useCodexReset, codexToggles, {
    items,
    targetId,
    state: DEFAULT_CODEX_FILTER_STATE,
  });
}

describe('codexAdapter.useDeepLinkFilterReset', () => {
  it('reveals a hidden reasoning row linked by its exact ISO timestamp', () => {
    const { setState } = renderCodex(CODEX_REASONING.timestamp);
    expect(setState, 'a link to a hidden reasoning row must reset the filters once').toHaveBeenCalledTimes(1);
    expect(setState).toHaveBeenCalledWith(CODEX_REASONING_REVEALED, { replace: true });
  });

  it('reveals the hidden row a between-rows timestamp resolves to (latest row at or before it)', () => {
    const { setState } = renderCodex('2026-05-13T01:00:07.000Z');
    expect(setState).toHaveBeenCalledTimes(1);
    expect(setState).toHaveBeenCalledWith(CODEX_REASONING_REVEALED, { replace: true });
  });

  it('reveals the first row when the timestamp precedes every row and that row is hidden', () => {
    const { setState } = renderCodex('2026-05-13T00:00:00.000Z', [CODEX_REASONING, CODEX_TOOL]);
    expect(setState).toHaveBeenCalledTimes(1);
    expect(setState).toHaveBeenCalledWith(CODEX_REASONING_REVEALED, { replace: true });
  });

  it('resets a hidden tool-call subcategory to the defaults', () => {
    const hiddenExec: CodexFilterState = {
      ...DEFAULT_CODEX_FILTER_STATE,
      tool_call: { ...DEFAULT_CODEX_FILTER_STATE.tool_call, exec_command: false },
    };
    const { setState } = renderReset(useCodexReset, codexToggles, {
      items: CODEX_ITEMS,
      targetId: CODEX_TOOL.timestamp,
      state: hiddenExec,
    });
    expect(setState).toHaveBeenCalledTimes(1);
    expect(setState).toHaveBeenCalledWith(
      { ...DEFAULT_CODEX_FILTER_STATE, reasoning_hidden: false },
      { replace: true },
    );
  });

  it('leaves the filters alone for a visible row', () => {
    expect(renderCodex(CODEX_USER.timestamp).setState).not.toHaveBeenCalled();
    expect(renderCodex(CODEX_TOOL.timestamp).setState).not.toHaveBeenCalled();
  });

  it.each([
    ['bare digits (legacy CF-360 lineId link)', CODEX_REASONING.lineId],
    ['an unparseable value', 'not-a-timestamp'],
    ['an empty string', ''],
    ['no target', undefined],
  ])('leaves the filters alone for %s', (_label, targetId) => {
    expect(renderCodex(targetId).setState).not.toHaveBeenCalled();
  });

  it('leaves the filters alone while items are still loading', () => {
    expect(renderCodex(CODEX_REASONING.timestamp, []).setState).not.toHaveBeenCalled();
  });

  it('documents the same-millisecond limitation: a reasoning row tied with a later tool call resolves to the tool call, so no reset', () => {
    const tiedTool: CodexRenderItem = { ...CODEX_TOOL, timestamp: CODEX_REASONING.timestamp };
    const { setState } = renderCodex(CODEX_REASONING.timestamp, [CODEX_USER, CODEX_REASONING, tiedTool]);
    expect(setState).not.toHaveBeenCalled();
  });

  it('resets exactly once across rerenders with the same inputs', () => {
    const { setState, rerender } = renderCodex(CODEX_REASONING.timestamp);
    const props = { items: CODEX_ITEMS, targetId: CODEX_REASONING.timestamp, state: DEFAULT_CODEX_FILTER_STATE };
    rerender(props);
    rerender(props);
    expect(setState, 'a fresh filters object per render must not re-fire the reset').toHaveBeenCalledTimes(1);
  });

  it('makes the target visible under the state it resets to', () => {
    const { setState } = renderCodex(CODEX_REASONING.timestamp);
    const next = setState.mock.calls[0]?.[0];
    expect(next).toBeDefined();
    if (next) expect(codexAdapter.itemMatchesFilter(CODEX_REASONING, next)).toBe(true);
  });
});

// --- Claude ----------------------------------------------------------------

const claudeToggles = {
  toggleCategory: vi.fn(),
  toggleUserSubcategory: vi.fn(),
  toggleAssistantSubcategory: vi.fn(),
  toggleAttachmentSubcategory: vi.fn(),
};

const useClaudeReset: UseReset<TranscriptLine, ClaudeFilterState, typeof claudeToggles> = (
  items,
  targetId,
  filters,
) => claudeAdapter.useDeepLinkFilterReset(items, targetId, filters);

function claudeLine(obj: Record<string, unknown>): TranscriptLine {
  const full = {
    timestamp: '2026-04-20T22:31:25.657Z',
    parentUuid: null,
    isSidechain: false,
    userType: 'external',
    cwd: '/home/user/project',
    sessionId: 'session-1',
    version: '2.1.140',
    ...obj,
  };
  const result = validateParsedTranscriptLine(full, JSON.stringify(full), 0);
  if (!result.success) throw new Error(`claudeLine: validation failed: ${JSON.stringify(result.error)}`);
  return result.data;
}

const CLAUDE_USER = claudeLine({
  type: 'user',
  uuid: 'user-1',
  message: { role: 'user', content: 'Hello' },
});
const CLAUDE_SYSTEM = claudeLine({
  type: 'system',
  uuid: 'sys-1',
  subtype: 'info',
  content: 'System info message',
});
const CLAUDE_AWAY = claudeLine({
  type: 'system',
  uuid: 'away-1',
  subtype: 'away_summary',
  content: 'You stepped away.',
});
const CLAUDE_HOOK = claudeLine({
  type: 'attachment',
  uuid: 'hook-1',
  attachment: {
    type: 'hook_success',
    hookName: 'h',
    hookEvent: 'SessionStart',
    toolUseID: 't',
    stdout: 'x',
    stderr: '',
    exitCode: 0,
    durationMs: 1,
  },
});
const CLAUDE_ITEMS = [CLAUDE_USER, CLAUDE_SYSTEM, CLAUDE_AWAY, CLAUDE_HOOK];

function renderClaude(targetId: string | undefined) {
  return renderReset(useClaudeReset, claudeToggles, {
    items: CLAUDE_ITEMS,
    targetId,
    state: DEFAULT_CLAUDE_FILTER_STATE,
  });
}

describe('claudeAdapter.useDeepLinkFilterReset', () => {
  it('reveals a hidden system row linked by its uuid', () => {
    const { setState } = renderClaude('sys-1');
    expect(setState).toHaveBeenCalledTimes(1);
    expect(setState).toHaveBeenCalledWith(
      { ...DEFAULT_CLAUDE_FILTER_STATE, system: true },
      { replace: true },
    );
    const next = setState.mock.calls[0]?.[0];
    if (next) expect(claudeAdapter.itemMatchesFilter(CLAUDE_SYSTEM, next)).toBe(true);
  });

  it.each([
    ['a visible user row', 'user-1'],
    ['an unknown uuid', 'no-such-uuid'],
    ['no target', undefined],
  ])('leaves the filters alone for %s', (_label, targetId) => {
    expect(renderClaude(targetId).setState).not.toHaveBeenCalled();
  });

  it.each([
    ['an away-summary row', 'away-1'],
    ['a hook attachment row', 'hook-1'],
  ])('resets at most once for %s it cannot reveal, with no re-fire on rerender', (_label, targetId) => {
    const { setState, rerender } = renderClaude(targetId);
    const props = { items: CLAUDE_ITEMS, targetId, state: DEFAULT_CLAUDE_FILTER_STATE };
    rerender(props);
    rerender(props);
    expect(setState.mock.calls.length, 'an unrevealable target must not loop the reset').toBeLessThanOrEqual(1);
  });
});

// --- Cursor and OpenCode (flat categories, all visible by default) --------

const cursorToggles = { toggleCategory: vi.fn() };
const useCursorReset: UseReset<CursorRenderItem, CursorFilterState, typeof cursorToggles> = (
  items,
  targetId,
  filters,
) => cursorAdapter.useDeepLinkFilterReset(items, targetId, filters);

const CURSOR_ITEMS: CursorRenderItem[] = [
  { kind: 'user', id: 'c-user', text: 'hi' },
  { kind: 'tool', id: 'c-tool', toolName: 'Read' },
];

const opencodeToggles = { toggleCategory: vi.fn() };
const useOpenCodeReset: UseReset<OpenCodeRenderItem, OpenCodeFilterState, typeof opencodeToggles> = (
  items,
  targetId,
  filters,
) => opencodeAdapter.useDeepLinkFilterReset(items, targetId, filters);

const OPENCODE_ITEMS: OpenCodeRenderItem[] = [
  { kind: 'user', id: 'o-user', text: 'hi', timeCreated: 1 },
  { kind: 'tool', id: 'o-tool', toolName: 'read', status: 'completed', timeCreated: 2 },
];

describe('cursorAdapter.useDeepLinkFilterReset', () => {
  const toolHidden: CursorFilterState = { ...DEFAULT_CURSOR_FILTER_STATE, tool: false };

  it('resets to the all-visible defaults for a link to a hidden tool row', () => {
    const { setState, rerender } = renderReset(useCursorReset, cursorToggles, {
      items: CURSOR_ITEMS,
      targetId: 'c-tool',
      state: toolHidden,
    });
    rerender({ items: CURSOR_ITEMS, targetId: 'c-tool', state: toolHidden });
    expect(setState).toHaveBeenCalledTimes(1);
    expect(setState).toHaveBeenCalledWith(DEFAULT_CURSOR_FILTER_STATE, { replace: true });
    const next = setState.mock.calls[0]?.[0];
    const target = CURSOR_ITEMS[1];
    if (next && target) expect(cursorAdapter.itemMatchesFilter(target, next)).toBe(true);
  });

  it('leaves the filters alone for a visible row', () => {
    const { setState } = renderReset(useCursorReset, cursorToggles, {
      items: CURSOR_ITEMS,
      targetId: 'c-user',
      state: toolHidden,
    });
    expect(setState).not.toHaveBeenCalled();
  });
});

describe('opencodeAdapter.useDeepLinkFilterReset', () => {
  const toolHidden: OpenCodeFilterState = { ...DEFAULT_OPENCODE_FILTER_STATE, tool: false };

  it('resets to the all-visible defaults for a link to a hidden tool row', () => {
    const { setState, rerender } = renderReset(useOpenCodeReset, opencodeToggles, {
      items: OPENCODE_ITEMS,
      targetId: 'o-tool',
      state: toolHidden,
    });
    rerender({ items: OPENCODE_ITEMS, targetId: 'o-tool', state: toolHidden });
    expect(setState).toHaveBeenCalledTimes(1);
    expect(setState).toHaveBeenCalledWith(DEFAULT_OPENCODE_FILTER_STATE, { replace: true });
    const next = setState.mock.calls[0]?.[0];
    const target = OPENCODE_ITEMS[1];
    if (next && target) expect(opencodeAdapter.itemMatchesFilter(target, next)).toBe(true);
  });

  it('leaves the filters alone for a visible row', () => {
    const { setState } = renderReset(useOpenCodeReset, opencodeToggles, {
      items: OPENCODE_ITEMS,
      targetId: 'o-user',
      state: toolHidden,
    });
    expect(setState).not.toHaveBeenCalled();
  });
});
