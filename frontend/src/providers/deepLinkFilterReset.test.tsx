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
//
// 1xn8: each `?msg=` value is handled once, the first time its target row is
// found. Re-hiding the target's category while `?msg=` stays in the URL must
// not reset the filters again; a new `?msg=` value (or clearing it) re-arms.
// The real-router cases at the bottom drive the adapters' own URL-backed
// `useFilters()` to prove a user's toggle survives.

import { describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { act, renderHook } from '@testing-library/react';
import { MemoryRouter, useSearchParams } from 'react-router-dom';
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

  // etfx: the reveal keeps the user's current filters and turns on only the
  // target's own leaf chip, so default-hidden attachment and away-summary rows land.
  const uuidOf = (m: TranscriptLine) => ('uuid' in m && typeof m.uuid === 'string' ? m.uuid : undefined);
  function claudeAttachment(uuid: string, attachment: Record<string, unknown>) {
    return claudeLine({ type: 'attachment', uuid, attachment });
  }
  const leaf = (patch: Partial<ClaudeFilterState['attachment']>): ClaudeFilterState => ({
    ...DEFAULT_CLAUDE_FILTER_STATE,
    attachment: { ...DEFAULT_CLAUDE_FILTER_STATE.attachment, ...patch },
  });
  it.each<[string, TranscriptLine, ClaudeFilterState]>([
    ['an away-summary row', CLAUDE_AWAY, { ...DEFAULT_CLAUDE_FILTER_STATE, 'away-summary': true }],
    ['a hook_success attachment', CLAUDE_HOOK, leaf({ hook: true })],
    [
      'a hook_blocking_error attachment',
      claudeAttachment('hook-err', {
        type: 'hook_blocking_error',
        hookName: 'h',
        hookEvent: 'PreToolUse',
        toolUseID: 't',
        blockingError: { blockingError: 'no', command: 'x' },
      }),
      leaf({ hook: true }),
    ],
    [
      'an edited_text_file attachment',
      claudeAttachment('edit-1', { type: 'edited_text_file', filename: '/a.md', snippet: '     1\tx' }),
      leaf({ 'file-edit': true }),
    ],
    [
      'a queued_command attachment',
      claudeAttachment('queued-1', { type: 'queued_command', prompt: 'hi', commandMode: 'prompt' }),
      leaf({ 'queued-command': true }),
    ],
    [
      'a deferred_tools_delta attachment',
      claudeAttachment('deferred-1', { type: 'deferred_tools_delta', addedNames: ['X'], removedNames: [] }),
      leaf({ 'deferred-tools': true }),
    ],
    [
      'an mcp_instructions_delta attachment',
      claudeAttachment('mcp-1', { type: 'mcp_instructions_delta', addedNames: ['Y'], removedNames: [] }),
      leaf({ 'mcp-instructions': true }),
    ],
  ])('reveals %s by turning on only its own chip, and it lands', (_label, target, expected) => {
    const uuid = uuidOf(target);
    const { setState } = renderReset(useClaudeReset, claudeToggles, {
      items: [CLAUDE_USER, target],
      targetId: uuid,
      state: DEFAULT_CLAUDE_FILTER_STATE,
    });
    expect(setState).toHaveBeenCalledTimes(1);
    expect(setState).toHaveBeenCalledWith(expected, { replace: true });
    const next = setState.mock.calls[0]?.[0];
    if (next) expect(claudeAdapter.itemMatchesFilter(target, next), 'the target must be visible after the reset').toBe(true);
  });

  it('does not turn on system for an away-summary target', () => {
    const { setState } = renderClaude('away-1');
    expect(setState.mock.calls[0]?.[0].system).toBe(false);
  });

  it('keeps the user\'s other filter choices when revealing a hidden user tool-result row', () => {
    const toolResult = claudeLine({
      type: 'user',
      uuid: 'tr-1',
      message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: 't1', content: 'ok' }] },
    });
    const custom: ClaudeFilterState = {
      ...DEFAULT_CLAUDE_FILTER_STATE,
      user: { ...DEFAULT_CLAUDE_FILTER_STATE.user, 'tool-result': false },
      assistant: { ...DEFAULT_CLAUDE_FILTER_STATE.assistant, thinking: false },
      system: true,
    };
    const { setState } = renderReset(useClaudeReset, claudeToggles, {
      items: [CLAUDE_USER, toolResult],
      targetId: 'tr-1',
      state: custom,
    });
    expect(setState).toHaveBeenCalledTimes(1);
    expect(setState).toHaveBeenCalledWith(
      { ...custom, user: { ...custom.user, 'tool-result': true } },
      { replace: true },
    );
  });

  it.each<[string, TranscriptLine]>([
    ['a never-rendered noise attachment (task_reminder)', claudeAttachment('noise-1', { type: 'task_reminder', content: 'r', itemCount: 1 })],
    [
      'an assistant row with no displayable content',
      claudeLine({
        type: 'assistant',
        uuid: 'empty-1',
        message: {
          model: 'claude-opus-4-5',
          id: 'msg_1',
          type: 'message',
          role: 'assistant',
          content: [{ type: 'text', text: '\n\n' }],
          stop_reason: null,
          stop_sequence: null,
          usage: { input_tokens: 1, output_tokens: 1 },
        },
        requestId: 'req_1',
      }),
    ],
  ])('leaves the filters alone for %s it cannot reveal', (_label, target) => {
    const uuid = uuidOf(target);
    const { setState, rerender } = renderReset(useClaudeReset, claudeToggles, {
      items: [CLAUDE_USER, target],
      targetId: uuid,
      state: DEFAULT_CLAUDE_FILTER_STATE,
    });
    rerender({ items: [CLAUDE_USER, target], targetId: uuid, state: { ...DEFAULT_CLAUDE_FILTER_STATE } });
    expect(setState).not.toHaveBeenCalled();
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

// --- 1xn8: once per `?msg=` value, for every adapter -------------------------

interface GuardFixture<TItem, TState, TToggles> {
  useReset: UseReset<TItem, TState, TToggles>;
  toggles: TToggles;
  items: TItem[];
  /** A state under which both targets below are hidden. */
  hiding: TState;
  /** A state under which `target` is visible. */
  showing: TState;
  target: string;
  otherTarget: string;
}

function describeOncePerMsg<TItem, TState, TToggles>(
  name: string,
  fx: GuardFixture<TItem, TState, TToggles>,
) {
  const render = (targetId: string | undefined, state: TState, items: TItem[] = fx.items) =>
    renderReset(fx.useReset, fx.toggles, { items, targetId, state });
  // A fresh object with the same contents: the URL-backed state gets a new
  // identity on every search-param change, so the effect re-runs.
  const again = (state: TState): TState => ({ ...state });

  describe(`${name}: handles each ?msg= value once (1xn8)`, () => {
    it('does not reset again when the user re-hides the revealed target', () => {
      const { setState, rerender } = render(fx.target, fx.hiding);
      expect(setState).toHaveBeenCalledTimes(1);
      const revealed = setState.mock.calls[0]?.[0];
      if (!revealed) throw new Error('expected a reset');
      rerender({ items: fx.items, targetId: fx.target, state: revealed });
      rerender({ items: fx.items, targetId: fx.target, state: again(fx.hiding) });
      expect(setState, 'a re-hide while ?msg= is set must not reset the filters').toHaveBeenCalledTimes(1);
    });

    it('does not reset when a target visible on landing is hidden later', () => {
      const { setState, rerender } = render(fx.target, fx.showing);
      rerender({ items: fx.items, targetId: fx.target, state: again(fx.hiding) });
      expect(setState, 'a target found visible is handled; hiding it later is the user\'s choice').not.toHaveBeenCalled();
    });

    it('resets again for a different ?msg= value', () => {
      const { setState, rerender } = render(fx.target, fx.hiding);
      rerender({ items: fx.items, targetId: fx.otherTarget, state: again(fx.hiding) });
      expect(setState).toHaveBeenCalledTimes(2);
    });

    it('re-arms when ?msg= is cleared and the same value comes back', () => {
      const { setState, rerender } = render(fx.target, fx.hiding);
      rerender({ items: fx.items, targetId: undefined, state: again(fx.hiding) });
      rerender({ items: fx.items, targetId: fx.target, state: again(fx.hiding) });
      expect(setState).toHaveBeenCalledTimes(2);
    });

    it('resets exactly once when the items load after the link (not handled while missing)', () => {
      const { setState, rerender } = render(fx.target, fx.hiding, []);
      expect(setState).not.toHaveBeenCalled();
      rerender({ items: fx.items, targetId: fx.target, state: fx.hiding });
      rerender({ items: [...fx.items], targetId: fx.target, state: again(fx.hiding) });
      expect(setState).toHaveBeenCalledTimes(1);
    });
  });
}

const CODEX_REASONING_2: CodexRenderItem = {
  kind: 'reasoning_hidden',
  lineId: '3',
  timestamp: '2026-05-13T01:00:15.000Z',
};
// Accepted edge (1xn8): the guard is keyed on the `?msg=` value, so if polling
// appends a row that a future-dated Codex timestamp now resolves to, that later
// row gets no second reset.
describeOncePerMsg('codex', {
  useReset: useCodexReset,
  toggles: codexToggles,
  items: [...CODEX_ITEMS, CODEX_REASONING_2],
  hiding: DEFAULT_CODEX_FILTER_STATE,
  showing: CODEX_REASONING_REVEALED,
  target: CODEX_REASONING.timestamp,
  otherTarget: CODEX_REASONING_2.timestamp,
});

const CLAUDE_SYSTEM_2 = claudeLine({
  type: 'system',
  uuid: 'sys-2',
  subtype: 'info',
  content: 'Another system message',
});
describeOncePerMsg('claude', {
  useReset: useClaudeReset,
  toggles: claudeToggles,
  items: [...CLAUDE_ITEMS, CLAUDE_SYSTEM_2],
  hiding: DEFAULT_CLAUDE_FILTER_STATE,
  showing: { ...DEFAULT_CLAUDE_FILTER_STATE, system: true },
  target: 'sys-1',
  otherTarget: 'sys-2',
});

describeOncePerMsg('cursor', {
  useReset: useCursorReset,
  toggles: cursorToggles,
  items: [...CURSOR_ITEMS, { kind: 'tool', id: 'c-tool-2', toolName: 'Grep' }],
  hiding: { ...DEFAULT_CURSOR_FILTER_STATE, tool: false },
  showing: DEFAULT_CURSOR_FILTER_STATE,
  target: 'c-tool',
  otherTarget: 'c-tool-2',
});

describeOncePerMsg('opencode', {
  useReset: useOpenCodeReset,
  toggles: opencodeToggles,
  items: [
    ...OPENCODE_ITEMS,
    { kind: 'tool', id: 'o-tool-2', toolName: 'grep', status: 'completed', timeCreated: 3 },
  ],
  hiding: { ...DEFAULT_OPENCODE_FILTER_STATE, tool: false },
  showing: DEFAULT_OPENCODE_FILTER_STATE,
  target: 'o-tool',
  otherTarget: 'o-tool-2',
});

// --- 1xn8: real router, real URL-backed filters ------------------------------
//
// The adapter's own `useFilters()` reads `?hide=` from a MemoryRouter, and the
// reset reads `?msg=` from it too, the way SessionViewer wires them. Toggling
// the target's chip pushes a new URL; the target must stay hidden.

function routerWrapper(search: string) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return <MemoryRouter initialEntries={[`/sessions/s1${search}`]}>{children}</MemoryRouter>;
  };
}

describe('deep-link reset with the real URL-backed filters (1xn8)', () => {
  it('codex: re-hiding a revealed reasoning row sticks', () => {
    const items = CODEX_ITEMS;
    const target = CODEX_REASONING;
    const { result } = renderHook(
      () => {
        const [params] = useSearchParams();
        const filters = codexAdapter.useFilters();
        codexAdapter.useDeepLinkFilterReset(items, params.get('msg') ?? undefined, filters);
        return filters;
      },
      { wrapper: routerWrapper(`?tab=transcript&msg=${encodeURIComponent(target.timestamp)}`) },
    );
    expect(codexAdapter.itemMatchesFilter(target, result.current.state), 'the link reveals the row').toBe(true);
    act(() => result.current.toggles.toggleCategory('reasoning_hidden'));
    expect(
      codexAdapter.itemMatchesFilter(target, result.current.state),
      'the user hid reasoning again; the reset must not undo it',
    ).toBe(false);
  });

  it('cursor: hiding the target\'s category after landing sticks', () => {
    const items = CURSOR_ITEMS;
    const target = CURSOR_ITEMS[1];
    if (!target) throw new Error('fixture');
    const { result } = renderHook(
      () => {
        const [params] = useSearchParams();
        const filters = cursorAdapter.useFilters();
        cursorAdapter.useDeepLinkFilterReset(items, params.get('msg') ?? undefined, filters);
        return filters;
      },
      { wrapper: routerWrapper(`?tab=transcript&msg=${target.id}`) },
    );
    expect(cursorAdapter.itemMatchesFilter(target, result.current.state)).toBe(true);
    act(() => result.current.toggles.toggleCategory('tool'));
    expect(
      cursorAdapter.itemMatchesFilter(target, result.current.state),
      'the user hid tools; the reset must not undo it',
    ).toBe(false);
  });

  it('claude: re-hiding a revealed system row sticks', () => {
    const items = CLAUDE_ITEMS;
    const { result } = renderHook(
      () => {
        const [params] = useSearchParams();
        const filters = claudeAdapter.useFilters();
        claudeAdapter.useDeepLinkFilterReset(items, params.get('msg') ?? undefined, filters);
        return filters;
      },
      { wrapper: routerWrapper('?tab=transcript&msg=sys-1') },
    );
    expect(claudeAdapter.itemMatchesFilter(CLAUDE_SYSTEM, result.current.state)).toBe(true);
    act(() => result.current.toggles.toggleCategory('system'));
    expect(claudeAdapter.itemMatchesFilter(CLAUDE_SYSTEM, result.current.state)).toBe(false);
  });
});
