import { describe, it, expect } from 'vitest';
import { validateParsedTranscriptLine } from '@/schemas/claudeTranscript';
import { countClaudeCategories, claudeItemMatchesFilter, DEFAULT_CLAUDE_FILTER_STATE, getClaudeRoleLabel, isUnknownClaudeMessage, revealClaudeFilterFor } from './claudeCategories';
import type { ClaudeFilterState } from './claudeCategories';
import { claudeAssistantText, claudeUserPrompt } from '@/test-fixtures/claudeLines';

function parseLine(obj: unknown) {
  const result = validateParsedTranscriptLine(obj, JSON.stringify(obj), 0);
  if (!result.success) throw new Error(`Validation failed: ${JSON.stringify(result.error)}`);
  return result.data;
}

const prLinkMessage = parseLine({
  type: 'pr-link',
  prNumber: 22,
  prRepository: 'ConfabulousDev/confab-web',
  prUrl: 'https://github.com/ConfabulousDev/confab-web/pull/22',
  sessionId: 'session-123',
  timestamp: '2026-02-22T08:00:41.865Z',
});

describe('messageCategories', () => {
  describe('countClaudeCategories', () => {
    it('counts pr-link messages', () => {
      const counts = countClaudeCategories([prLinkMessage]);
      expect(counts['pr-link']).toBe(1);
    });

    it('counts pr-link alongside other types', () => {
      const queueOp = parseLine({
        type: 'queue-operation',
        operation: 'enqueue',
        timestamp: '2026-02-22T08:00:00Z',
        sessionId: 'session-123',
      });

      const counts = countClaudeCategories([prLinkMessage, queueOp]);
      expect(counts['pr-link']).toBe(1);
      expect(counts['queue-operation']).toBe(1);
    });
    // kr3r leftover: a chip's count equals the rows it shows, so rows the
    // filter always hides (empty content, e.g. an interrupted "\n\n" reply)
    // are not counted.
    it('does not count empty-content assistant or user rows', () => {
      const messages = [
        claudeUserPrompt('u1', '2026-02-22T08:00:00Z', 'real prompt'),
        claudeUserPrompt('u2', '2026-02-22T08:00:01Z', '   '),
        claudeAssistantText('a1', '2026-02-22T08:00:02Z', 'real answer'),
        claudeAssistantText('a2', '2026-02-22T08:00:03Z', '\n\n'),
      ];
      const counts = countClaudeCategories(messages);
      expect(counts.user).toMatchObject({ total: 1, prompt: 1 });
      expect(counts.assistant).toMatchObject({ total: 1, text: 1 });
    });

    it('counts exactly the rows the default filter shows', () => {
      const messages = [
        claudeUserPrompt('u1', '2026-02-22T08:00:00Z', 'real prompt'),
        claudeAssistantText('a1', '2026-02-22T08:00:02Z', 'real answer'),
        claudeAssistantText('a2', '2026-02-22T08:00:03Z', ' '),
      ];
      const counts = countClaudeCategories(messages);
      const shown = messages.filter((m) => claudeItemMatchesFilter(m, DEFAULT_CLAUDE_FILTER_STATE));
      expect(counts.user.total + counts.assistant.total).toBe(shown.length);
    });
  });

  describe('claudeItemMatchesFilter', () => {
    it('hides pr-link by default', () => {
      expect(claudeItemMatchesFilter(prLinkMessage, DEFAULT_CLAUDE_FILTER_STATE)).toBe(false);
    });

    it('shows pr-link when filter is enabled', () => {
      const filterState: ClaudeFilterState = {
        ...DEFAULT_CLAUDE_FILTER_STATE,
        'pr-link': true,
      };
      expect(claudeItemMatchesFilter(prLinkMessage, filterState)).toBe(true);
    });

    it('hides system messages by default (deep-link filter reset scenario)', () => {
      const systemMessage = parseLine({
        type: 'system',
        uuid: 'sys-uuid-1',
        timestamp: '2026-02-22T08:00:00Z',
        parentUuid: null,
        isSidechain: false,
        userType: 'external',
        cwd: '/test',
        sessionId: 'session-123',
        version: '1.0.0',
        subtype: 'info',
        content: 'System info message',
      });
      expect(claudeItemMatchesFilter(systemMessage, DEFAULT_CLAUDE_FILTER_STATE)).toBe(false);
    });

    it('shows system messages after filter reset with system enabled', () => {
      const systemMessage = parseLine({
        type: 'system',
        uuid: 'sys-uuid-1',
        timestamp: '2026-02-22T08:00:00Z',
        parentUuid: null,
        isSidechain: false,
        userType: 'external',
        cwd: '/test',
        sessionId: 'session-123',
        version: '1.0.0',
        subtype: 'info',
        content: 'System info message',
      });
      const resetState: ClaudeFilterState = { ...DEFAULT_CLAUDE_FILTER_STATE, system: true };
      expect(claudeItemMatchesFilter(systemMessage, resetState)).toBe(true);
    });

    it('shows user messages with DEFAULT_CLAUDE_FILTER_STATE (deep-link targets visible after reset)', () => {
      const userMessage = parseLine({
        type: 'user',
        uuid: 'user-uuid-1',
        timestamp: '2026-02-22T08:00:00Z',
        parentUuid: null,
        isSidechain: false,
        userType: 'external',
        cwd: '/test',
        sessionId: 'session-123',
        version: '1.0.0',
        message: { role: 'user', content: 'Hello' },
      });
      expect(claudeItemMatchesFilter(userMessage, DEFAULT_CLAUDE_FILTER_STATE)).toBe(true);
    });

    it('hides assistant messages with only empty thinking blocks', () => {
      const emptyThinkingMessage = parseLine({
        type: 'assistant',
        uuid: 'asst-uuid-empty',
        timestamp: '2026-02-22T08:00:00Z',
        parentUuid: null,
        isSidechain: false,
        userType: 'external',
        cwd: '/test',
        sessionId: 'session-123',
        version: '1.0.0',
        requestId: 'req-1',
        message: {
          model: 'claude-sonnet-4-20250514',
          id: 'msg-empty',
          type: 'message',
          role: 'assistant',
          content: [{ type: 'thinking', thinking: '', signature: 'abc123' }],
          stop_reason: 'end_turn',
          stop_sequence: null,
          usage: { input_tokens: 100, output_tokens: 50 },
        },
      });
      expect(claudeItemMatchesFilter(emptyThinkingMessage, DEFAULT_CLAUDE_FILTER_STATE)).toBe(false);
    });

    it('shows assistant messages with non-empty thinking blocks', () => {
      const thinkingMessage = parseLine({
        type: 'assistant',
        uuid: 'asst-uuid-thinking',
        timestamp: '2026-02-22T08:00:00Z',
        parentUuid: null,
        isSidechain: false,
        userType: 'external',
        cwd: '/test',
        sessionId: 'session-123',
        version: '1.0.0',
        requestId: 'req-1',
        message: {
          model: 'claude-sonnet-4-20250514',
          id: 'msg-thinking',
          type: 'message',
          role: 'assistant',
          content: [{ type: 'thinking', thinking: 'Let me analyze this...', signature: 'abc123' }],
          stop_reason: 'end_turn',
          stop_sequence: null,
          usage: { input_tokens: 100, output_tokens: 50 },
        },
      });
      expect(claudeItemMatchesFilter(thinkingMessage, DEFAULT_CLAUDE_FILTER_STATE)).toBe(true);
    });

    it('routes away_summary system rows to away-summary, not system', () => {
      const awaySummary = parseLine({
        type: 'system',
        uuid: 'sys-uuid-aw',
        timestamp: '2026-04-20T22:35:57.594Z',
        parentUuid: null,
        isSidechain: false,
        userType: 'external',
        cwd: '/home/user/project',
        sessionId: 'session-1',
        version: '2.1.116',
        subtype: 'away_summary',
        content: 'You stepped away. Here is what changed.',
      });
      const counts = countClaudeCategories([awaySummary]);
      expect(counts['away-summary']).toBe(1);
      expect(counts.system).toBe(0);
    });

    it('routes attachment subtypes into their sub-buckets and parent total', () => {
      function attachmentLine(attachment: Record<string, unknown>, uuidSuffix: string) {
        return parseLine({
          type: 'attachment',
          uuid: `att-${uuidSuffix}`,
          timestamp: '2026-04-20T22:31:25.657Z',
          parentUuid: null,
          isSidechain: false,
          userType: 'external',
          cwd: '/home/user/project',
          sessionId: 'session-1',
          version: '2.1.140',
          attachment,
        });
      }

      const messages = [
        attachmentLine({ type: 'hook_success', hookName: 'h', hookEvent: 'SessionStart', toolUseID: 't', stdout: '', stderr: '', exitCode: 0, durationMs: 1 }, '1'),
        attachmentLine({ type: 'hook_blocking_error', hookName: 'h', hookEvent: 'PreToolUse', toolUseID: 't', blockingError: { blockingError: 'no', command: 'x' } }, '2'),
        attachmentLine({ type: 'edited_text_file', filename: '/a.md', snippet: '     1\tx' }, '3'),
        attachmentLine({ type: 'queued_command', prompt: 'hi', commandMode: 'prompt' }, '4'),
        attachmentLine({ type: 'deferred_tools_delta', addedNames: ['X'], removedNames: [] }, '5'),
        attachmentLine({ type: 'mcp_instructions_delta', addedNames: ['Y'], removedNames: [] }, '6'),
      ];
      const counts = countClaudeCategories(messages);
      expect(counts.attachment.hook).toBe(2);
      expect(counts.attachment['file-edit']).toBe(1);
      expect(counts.attachment['queued-command']).toBe(1);
      expect(counts.attachment['deferred-tools']).toBe(1);
      expect(counts.attachment['mcp-instructions']).toBe(1);
      expect(counts.attachment.total).toBe(6);
    });

    it('does not increment attachment.total for noisy/unknown subtypes', () => {
      function attachmentLine(attachment: Record<string, unknown>, uuidSuffix: string) {
        return parseLine({
          type: 'attachment',
          uuid: `att-${uuidSuffix}`,
          timestamp: '2026-04-20T22:31:25.657Z',
          parentUuid: null,
          isSidechain: false,
          userType: 'external',
          cwd: '/home/user/project',
          sessionId: 'session-1',
          version: '2.1.140',
          attachment,
        });
      }
      const messages = [
        attachmentLine({ type: 'task_reminder', content: 'r', itemCount: 1 }, '1'),
        attachmentLine({ type: 'skill_listing', content: 's', skillCount: 1, isInitial: true }, '2'),
        attachmentLine({ type: 'command_permissions', allowedTools: [] }, '3'),
        attachmentLine({ type: 'future_unknown', whatever: true }, '4'),
      ];
      const counts = countClaudeCategories(messages);
      expect(counts.attachment.total).toBe(0);
    });

    it('DEFAULT_CLAUDE_FILTER_STATE hides all attachment subs and away-summary', () => {
      expect(DEFAULT_CLAUDE_FILTER_STATE.attachment.hook).toBe(false);
      expect(DEFAULT_CLAUDE_FILTER_STATE.attachment['file-edit']).toBe(false);
      expect(DEFAULT_CLAUDE_FILTER_STATE.attachment['queued-command']).toBe(false);
      expect(DEFAULT_CLAUDE_FILTER_STATE.attachment['deferred-tools']).toBe(false);
      expect(DEFAULT_CLAUDE_FILTER_STATE.attachment['mcp-instructions']).toBe(false);
      expect(DEFAULT_CLAUDE_FILTER_STATE['away-summary']).toBe(false);
    });

    it('claudeItemMatchesFilter respects each attachment sub-chip independently', () => {
      const hookRow = parseLine({
        type: 'attachment',
        uuid: 'att-h',
        timestamp: '2026-04-20T22:31:25.657Z',
        parentUuid: null,
        isSidechain: false,
        userType: 'external',
        cwd: '/home/user/project',
        sessionId: 'session-1',
        version: '2.1.140',
        attachment: { type: 'hook_success', hookName: 'h', hookEvent: 'SessionStart', toolUseID: 't', stdout: 'x', stderr: '', exitCode: 0, durationMs: 1 },
      });
      expect(claudeItemMatchesFilter(hookRow, DEFAULT_CLAUDE_FILTER_STATE)).toBe(false);
      const hookOn: ClaudeFilterState = { ...DEFAULT_CLAUDE_FILTER_STATE, attachment: { ...DEFAULT_CLAUDE_FILTER_STATE.attachment, hook: true } };
      expect(claudeItemMatchesFilter(hookRow, hookOn)).toBe(true);
      // file-edit on should NOT show a hook row
      const fileOn: ClaudeFilterState = { ...DEFAULT_CLAUDE_FILTER_STATE, attachment: { ...DEFAULT_CLAUDE_FILTER_STATE.attachment, 'file-edit': true } };
      expect(claudeItemMatchesFilter(hookRow, fileOn)).toBe(false);
    });

    it('claudeItemMatchesFilter hides noisy attachment subtypes regardless of chip state', () => {
      const reminder = parseLine({
        type: 'attachment',
        uuid: 'att-r',
        timestamp: '2026-04-20T22:31:25.657Z',
        parentUuid: null,
        isSidechain: false,
        userType: 'external',
        cwd: '/home/user/project',
        sessionId: 'session-1',
        version: '2.1.140',
        attachment: { type: 'task_reminder', content: 'r', itemCount: 1 },
      });
      const allOn: ClaudeFilterState = {
        ...DEFAULT_CLAUDE_FILTER_STATE,
        attachment: { hook: true, 'file-edit': true, 'queued-command': true, 'deferred-tools': true, 'mcp-instructions': true },
        'away-summary': true,
      };
      expect(claudeItemMatchesFilter(reminder, allOn)).toBe(false);
    });

    it('claudeItemMatchesFilter respects the away-summary chip', () => {
      const awaySummary = parseLine({
        type: 'system',
        uuid: 'sys-uuid-aw',
        timestamp: '2026-04-20T22:35:57.594Z',
        parentUuid: null,
        isSidechain: false,
        userType: 'external',
        cwd: '/home/user/project',
        sessionId: 'session-1',
        version: '2.1.116',
        subtype: 'away_summary',
        content: 'Summary content',
      });
      expect(claudeItemMatchesFilter(awaySummary, DEFAULT_CLAUDE_FILTER_STATE)).toBe(false);
      // Enabling system alone should NOT show it (it's not a system match)
      const sysOn: ClaudeFilterState = { ...DEFAULT_CLAUDE_FILTER_STATE, system: true };
      expect(claudeItemMatchesFilter(awaySummary, sysOn)).toBe(false);
      const awayOn: ClaudeFilterState = { ...DEFAULT_CLAUDE_FILTER_STATE, 'away-summary': true };
      expect(claudeItemMatchesFilter(awaySummary, awayOn)).toBe(true);
    });

    it('getClaudeRoleLabel returns Attachment for attachment rows', () => {
      const attachmentRow = parseLine({
        type: 'attachment',
        uuid: 'att-h',
        timestamp: '2026-04-20T22:31:25.657Z',
        parentUuid: null,
        isSidechain: false,
        userType: 'external',
        cwd: '/home/user/project',
        sessionId: 'session-1',
        version: '2.1.140',
        attachment: { type: 'hook_success', hookName: 'h', hookEvent: 'SessionStart', toolUseID: 't', stdout: '', stderr: '', exitCode: 0, durationMs: 1 },
      });
      expect(getClaudeRoleLabel(attachmentRow)).toBe('Attachment');
    });

    it('getClaudeRoleLabel returns Resume Summary for away_summary system rows', () => {
      const awaySummary = parseLine({
        type: 'system',
        uuid: 'sys-uuid-aw',
        timestamp: '2026-04-20T22:35:57.594Z',
        parentUuid: null,
        isSidechain: false,
        userType: 'external',
        cwd: '/home/user/project',
        sessionId: 'session-1',
        version: '2.1.116',
        subtype: 'away_summary',
        content: 'Summary',
      });
      expect(getClaudeRoleLabel(awaySummary)).toBe('Resume Summary');
    });

    it('labels pr-link rows "PR Link" and does not treat them as unknown (D4)', () => {
      // pr-link is a recognized type: its header matches the chip label, and
      // the CF-574 report affordance must NOT appear on it.
      expect(getClaudeRoleLabel(prLinkMessage)).toBe('PR Link');
      expect(isUnknownClaudeMessage(prLinkMessage)).toBe(false);
    });

    it('isUnknownClaudeMessage is true for an unrecognized message type', () => {
      const mystery = parseLine({
        type: 'future_message_type',
        uuid: 'mystery-uuid',
        timestamp: '2026-04-20T22:35:57.594Z',
        sessionId: 'session-1',
      });
      expect(isUnknownClaudeMessage(mystery)).toBe(true);
    });

    it('shows assistant messages with DEFAULT_CLAUDE_FILTER_STATE (deep-link targets visible after reset)', () => {
      const assistantMessage = parseLine({
        type: 'assistant',
        uuid: 'asst-uuid-1',
        timestamp: '2026-02-22T08:00:00Z',
        parentUuid: null,
        isSidechain: false,
        userType: 'external',
        cwd: '/test',
        sessionId: 'session-123',
        version: '1.0.0',
        requestId: 'req-1',
        message: {
          model: 'claude-sonnet-4-20250514',
          id: 'msg-1',
          type: 'message',
          role: 'assistant',
          content: [{ type: 'text', text: 'Hello!' }],
          stop_reason: 'end_turn',
          stop_sequence: null,
          usage: { input_tokens: 100, output_tokens: 50 },
        },
      });
      expect(claudeItemMatchesFilter(assistantMessage, DEFAULT_CLAUDE_FILTER_STATE)).toBe(true);
    });
  });
});

// etfx: the deep-link reveal and the matcher share one classifier, so a reveal
// always shows its row, and it turns on exactly one leaf chip.
describe('revealClaudeFilterFor', () => {
  const base = {
    timestamp: '2026-04-20T22:31:25.657Z',
    parentUuid: null,
    isSidechain: false,
    userType: 'external',
    cwd: '/p',
    sessionId: 's',
    version: '2.1.140',
  };
  const line = (obj: Record<string, unknown>) => parseLine({ ...base, ...obj });
  const attachment = (a: Record<string, unknown>) => line({ type: 'attachment', uuid: 'a', attachment: a });
  const assistant = (content: unknown[]) =>
    line({
      type: 'assistant',
      uuid: 'as',
      requestId: 'r',
      message: {
        model: 'claude-opus-4-5', id: 'm', type: 'message', role: 'assistant', content,
        stop_reason: null, stop_sequence: null, usage: { input_tokens: 1, output_tokens: 1 },
      },
    });

  const revealable: [string, ReturnType<typeof parseLine>][] = [
    ['user prompt', line({ type: 'user', uuid: 'u', message: { role: 'user', content: 'hi' } })],
    ['user tool-result', line({ type: 'user', uuid: 'u', message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: 't', content: 'ok' }] } })],
    ['assistant text', assistant([{ type: 'text', text: 'hello' }])],
    ['assistant tool-use', assistant([{ type: 'tool_use', id: 't', name: 'Read', input: {} }])],
    ['assistant thinking', assistant([{ type: 'thinking', thinking: 'hmm', signature: 's' }, { type: 'tool_use', id: 't', name: 'Read', input: {} }])],
    ['hook attachment', attachment({ type: 'hook_success', hookName: 'h', hookEvent: 'SessionStart', toolUseID: 't', stdout: '', stderr: '', exitCode: 0, durationMs: 1 })],
    ['file-edit attachment', attachment({ type: 'edited_text_file', filename: '/a.md', snippet: 'x' })],
    ['queued-command attachment', attachment({ type: 'queued_command', prompt: 'hi', commandMode: 'prompt' })],
    ['deferred-tools attachment', attachment({ type: 'deferred_tools_delta', addedNames: ['X'], removedNames: [] })],
    ['mcp-instructions attachment', attachment({ type: 'mcp_instructions_delta', addedNames: ['Y'], removedNames: [] })],
    ['system', line({ type: 'system', uuid: 's', subtype: 'info', content: 'x' })],
    ['informational system', line({ type: 'system', uuid: 's', subtype: 'informational', content: 'x' })],
    ['away-summary', line({ type: 'system', uuid: 's', subtype: 'away_summary', content: 'x' })],
    ['pr-link', prLinkMessage],
    ['queue-operation', parseLine({ type: 'queue-operation', operation: 'enqueue', timestamp: '2026-02-22T08:00:00Z', sessionId: 's' })],
    ['unknown type', line({ type: 'brand-new-type', uuid: 'n' })],
  ];

  const allHidden: ClaudeFilterState = {
    user: { prompt: false, 'tool-result': false, skill: false },
    assistant: { text: false, 'tool-use': false, thinking: false },
    attachment: { hook: false, 'file-edit': false, 'queued-command': false, 'deferred-tools': false, 'mcp-instructions': false },
    system: false,
    'file-history-snapshot': false,
    summary: false,
    'queue-operation': false,
    'pr-link': false,
    'away-summary': false,
    unknown: false,
  };
  const chipsOn = (s: ClaudeFilterState): number =>
    Object.values(s)
      .flatMap((v: unknown) => (typeof v === 'object' && v !== null ? Object.values(v) : [v]))
      .filter((on: unknown) => on === true).length;

  it.each(revealable)('%s: the revealed state shows the row and turns on exactly one chip', (_label, message) => {
    expect(claudeItemMatchesFilter(message, allHidden)).toBe(false);
    const next = revealClaudeFilterFor(message, allHidden);
    expect(next).not.toBeNull();
    if (!next) return;
    expect(claudeItemMatchesFilter(message, next)).toBe(true);
    expect(chipsOn(next)).toBe(1);
  });

  it('keeps every other chip of the current state', () => {
    const hook = revealable[5]?.[1];
    if (!hook) throw new Error('fixture');
    const next = revealClaudeFilterFor(hook, DEFAULT_CLAUDE_FILTER_STATE);
    expect(next).toEqual({
      ...DEFAULT_CLAUDE_FILTER_STATE,
      attachment: { ...DEFAULT_CLAUDE_FILTER_STATE.attachment, hook: true },
    });
  });

  it('turns on away-summary, not system, for an away-summary row', () => {
    const away = line({ type: 'system', uuid: 's', subtype: 'away_summary', content: 'x' });
    const next = revealClaudeFilterFor(away, DEFAULT_CLAUDE_FILTER_STATE);
    expect(next?.['away-summary']).toBe(true);
    expect(next?.system).toBe(false);
  });

  it.each([
    ['a noise attachment (task_reminder)', attachment({ type: 'task_reminder', content: 'r', itemCount: 1 })],
    ['an empty assistant row', assistant([{ type: 'text', text: '  ' }])],
    ['an empty user row', line({ type: 'user', uuid: 'u', message: { role: 'user', content: '   ' } })],
  ])('returns null for %s, which no filter state shows', (_label, message) => {
    expect(revealClaudeFilterFor(message, allHidden)).toBeNull();
    expect(claudeItemMatchesFilter(message, { ...DEFAULT_CLAUDE_FILTER_STATE, attachment: { hook: true, 'file-edit': true, 'queued-command': true, 'deferred-tools': true, 'mcp-instructions': true } })).toBe(false);
  });
});
