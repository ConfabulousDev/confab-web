import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { parseClaudeJSONL, claudeTranscriptLoader, reportClaudeTranscriptErrors } from './claudeTranscriptService';
import { isUnknownMessage, type TranscriptValidationError } from '@/schemas/claudeTranscript';
import { isUserMessage, isSystemMessage } from '@/types';
import * as api from './api';

// Mock the api module
vi.mock('./api', () => ({
  syncFilesAPI: {
    getContent: vi.fn(),
  },
}));

// Valid system message that matches the schema
const createSystemMessage = (id: number) => JSON.stringify({
  uuid: `uuid-${id}`,
  timestamp: '2024-01-01T00:00:00Z',
  parentUuid: null,
  isSidechain: false,
  userType: 'external',
  cwd: '/test',
  sessionId: 'session-123',
  version: '1.0.0',
  type: 'system',
  subtype: 'info',
  content: `Message ${id}`,
  isMeta: false,
  level: 'info',
});

describe('parseClaudeJSONL', () => {
  it('parses valid JSONL content', () => {
    const content = `${createSystemMessage(1)}
${createSystemMessage(2)}`;

    const result = parseClaudeJSONL(content);

    expect(result.successCount).toBe(2);
    expect(result.errorCount).toBe(0);
    expect(result.messages).toHaveLength(2);
    expect(result.totalLines).toBe(2);
  });

  it('handles empty lines', () => {
    const content = `${createSystemMessage(1)}

${createSystemMessage(2)}
`;

    const result = parseClaudeJSONL(content);

    expect(result.successCount).toBe(2);
    expect(result.errorCount).toBe(0);
    expect(result.totalLines).toBe(2); // Empty lines filtered
  });

  it('handles empty content', () => {
    const result = parseClaudeJSONL('');

    expect(result.successCount).toBe(0);
    expect(result.errorCount).toBe(0);
    expect(result.messages).toHaveLength(0);
    expect(result.totalLines).toBe(0);
  });

  it('reports parse errors for invalid JSON', () => {
    const content = `${createSystemMessage(1)}
invalid json line
${createSystemMessage(2)}`;

    const result = parseClaudeJSONL(content);

    expect(result.successCount).toBe(2);
    expect(result.errorCount).toBe(1);
    expect(result.totalLines).toBe(3);
    expect(result.errors).toHaveLength(1);
    expect(result.errors[0]?.rawJson).toBe('invalid json line');
  });

  it('accepts unknown message types via catch-all schema (forward compatibility)', () => {
    const content = `${createSystemMessage(1)}
{"type":"unknown","invalid":"data"}
${createSystemMessage(2)}`;

    const result = parseClaudeJSONL(content);

    // All 3 lines pass — the unknown type matches the catch-all schema
    expect(result.successCount).toBe(3);
    expect(result.errorCount).toBe(0);
    expect(result.totalLines).toBe(3);
  });

  it.each([
    {
      typeName: 'progress',
      payload: { type: 'progress', content: { type: 'bash_output', output: 'some streaming output' } },
    },
    {
      typeName: 'permission-mode',
      payload: { type: 'permission-mode', permissionMode: 'default', sessionId: 'abc-123' },
    },
    // `attachment` was previously in the skip list but is now parsed via
    // AttachmentMessageSchema (CF-346). Coverage for that path lives in
    // schemas/transcript.test.ts.
    {
      typeName: 'ai-title',
      payload: { type: 'ai-title', aiTitle: 'Explore pending changes in folder', sessionId: 'abc-123' },
    },
    {
      typeName: 'last-prompt',
      payload: { type: 'last-prompt', lastPrompt: 'audit the docs', leafUuid: 'leaf-uuid-1', sessionId: 'abc-123' },
    },
    // Per-turn metadata lines newer Claude Code versions emit (kf2j). Shapes
    // cross-checked against the open-source claude-code-log parser's skip set.
    {
      typeName: 'agent-name',
      payload: { type: 'agent-name', agentName: 'general-purpose', sessionId: 'abc-123' },
    },
    {
      typeName: 'mode',
      payload: { type: 'mode', mode: 'normal', sessionId: 'abc-123' },
    },
    {
      typeName: 'agent-color',
      payload: { type: 'agent-color', agentColor: 'blue', sessionId: 'abc-123' },
    },
    {
      typeName: 'custom-title',
      payload: { type: 'custom-title', customTitle: 'My session', sessionId: 'abc-123' },
    },
    // Bookkeeping rows Claude Code 2.1.228+ emits (k6c3). Shapes taken from real
    // session JSONL; values here are fake.
    {
      typeName: 'atis-latch',
      payload: { type: 'atis-latch', atis: 'v1.fake-atis-token', sessionId: 'abc-123' },
    },
    {
      typeName: 'file-history-delta',
      payload: {
        type: 'file-history-delta',
        messageId: 'msg-uuid-1',
        snapshotMessageId: 'snapshot-uuid-1',
        trackingPath: 'src/example.ts',
        backup: {
          backupFileName: '0123456789abcdef@v1',
          version: 1,
          backupTime: '2026-01-01T00:00:00.000Z',
          realParentDir: '/tmp/project/src',
        },
        timestamp: '2026-01-01T00:00:00.000Z',
      },
    },
    {
      typeName: 'cost-state',
      payload: {
        type: 'cost-state',
        sessionId: 'abc-123',
        totalCostUSD: 1.25,
        totalAPIDuration: 1000,
        totalAPIDurationWithoutRetries: 900,
        totalToolDuration: 500,
        totalLinesAdded: 2,
        totalLinesRemoved: 3,
        totalDuration: 5000,
        startTime: 1767225600000,
        modelUsage: {
          'claude-opus-5': {
            inputTokens: 10,
            outputTokens: 20,
            thinkingTokens: 5,
            cacheReadInputTokens: 100,
            cacheCreationInputTokens: 50,
            webSearchRequests: 0,
            costUSD: 1.25,
          },
        },
        hasUnknownModelCost: false,
      },
    },
    {
      typeName: 'bridge-session',
      payload: {
        type: 'bridge-session',
        sessionId: 'abc-123',
        bridgeSessionId: 'cse_fake',
        lastSequenceNum: 0,
        ownerAccountUuid: 'account-uuid-1',
        ownerOrganizationUuid: 'org-uuid-1',
      },
    },
    // API-request ledger and other bookkeeping rows Claude Code 2.1.300+ emits
    // (q8ah). Shapes taken from real session JSONL; values here are fake.
    {
      typeName: 'api-request',
      payload: {
        type: 'api-request',
        sessionId: 'abc-123',
        id: 'req-2',
        timestamp: '2026-01-01T00:00:00.000Z',
        version: '2.1.300',
        querySource: 'repl_main_thread',
        shapeHash: 'shape-hash-1',
        params: {
          model: 'claude-opus-5',
          betas: ['fake-beta'],
          max_tokens: 1024,
          thinking: { type: 'adaptive' },
          context_management: { edits: [] },
          safeguards: [],
          output_config: {},
        },
        base: 'req-1',
        keep: 3,
        tail: ['blob-hash-1'],
        cacheControl: [],
        requestDigest: 'digest-1',
      },
    },
    {
      typeName: 'api-request-blob',
      payload: {
        type: 'api-request-blob',
        sessionId: 'abc-123',
        hash: 'blob-hash-1',
        message: { role: 'user', content: [{ type: 'text', text: 'hello' }] },
      },
    },
    {
      typeName: 'api-request-shape',
      payload: {
        type: 'api-request-shape',
        sessionId: 'abc-123',
        shapeHash: 'shape-hash-1',
        timestamp: '2026-01-01T00:00:00.000Z',
        version: '2.1.300',
        shape: { system: [{ type: 'text', text: 'fake system prompt' }], tools: [] },
      },
    },
    {
      typeName: 'artifact-autoreact-ledger',
      payload: {
        type: 'artifact-autoreact-ledger',
        v: 1,
        sessionId: 'abc-123',
        accountUuid: 'account-uuid-1',
        artifacts: {
          'artifact-1': {
            savedAt: 1767225600000,
            stampHighWater: 0,
            everBaselined: true,
            everHadThreads: false,
            turnTimestamps: [],
            threads: [],
          },
        },
      },
    },
    {
      typeName: 'artifact-comment-monitor',
      payload: {
        type: 'artifact-comment-monitor',
        v: 1,
        sessionId: 'abc-123',
        artifacts: { 'artifact-1': { state: 'watching', writtenAtMs: 1767225600000, title: 'Fake page' } },
      },
    },
    {
      typeName: 'agent-setting',
      payload: { type: 'agent-setting', agentSetting: 'general-purpose', sessionId: 'abc-123' },
    },
    {
      typeName: 'frame-link',
      payload: {
        type: 'frame-link',
        sessionId: 'abc-123',
        path: '/tmp/fake/page.html',
        frameUrl: 'https://example.com/frame/fake',
        title: 'Fake page',
        artifactCount: 1,
        timestamp: '2026-01-01T00:00:00.000Z',
      },
    },
    {
      typeName: 'continued-in',
      payload: {
        type: 'continued-in',
        sessionId: 'abc-123',
        continuedInSessionId: 'def-456',
        timestamp: '2026-01-01T00:00:00.000Z',
      },
    },
    // Bookkeeping rows Claude Code 2.1.317 emits (7ybs). Shapes taken from real
    // session JSONL; values here are fake.
    {
      typeName: 'session-owner',
      payload: {
        type: 'session-owner',
        accountUuid: '00000000-0000-0000-0000-000000000001',
        organizationUuid: '00000000-0000-0000-0000-000000000002',
        sessionId: 'abc-123',
      },
    },
    {
      typeName: 'tools-used',
      payload: { type: 'tools-used', tools: ['Bash', 'Agent'], sessionId: 'abc-123' },
    },
    {
      typeName: 'fork-context-ref',
      payload: {
        type: 'fork-context-ref',
        agentId: 'a0000000000000000',
        parentSessionId: 'abc-123',
        parentLastUuid: '00000000-0000-0000-0000-000000000003',
        contextLength: 3,
      },
    },
    // Per-model-response tool/plugin data-flow ledger (k5k1). Both record shapes
    // seen in real session JSONL, plus the optional snapshot flag; values are fake.
    {
      typeName: 'data-flow-records (listed/response_id)',
      payload: {
        type: 'data-flow-records',
        v: 1,
        sessionId: 'abc-123',
        records: [{ listed: ['msg_000000000000000000000001'], response_id: 'msg_000000000000000000000002' }],
      },
    },
    {
      typeName: 'data-flow-records (tool_name/event_id)',
      payload: {
        type: 'data-flow-records',
        v: 1,
        sessionId: 'abc-123',
        records: [{ tool_name: 'Bash', event_id: 'evt_000000000000000000000001' }],
      },
    },
    {
      typeName: 'data-flow-records (snapshot)',
      payload: {
        type: 'data-flow-records',
        v: 1,
        sessionId: 'abc-123',
        snapshot: true,
        records: [
          { listed: ['msg_000000000000000000000001'], response_id: 'msg_000000000000000000000002' },
          { tool_name: 'Read', event_id: 'evt_000000000000000000000002' },
        ],
      },
    },
    // Session-bookkeeping rows with no message or uuid; shapes match real
    // session JSONL, values are fake (the CLI redacts the credential itself).
    {
      typeName: 'api-request-route',
      payload: {
        type: 'api-request-route',
        provider: 'anthropic',
        credential: '[REDACTED]',
        sessionId: 'abc-123',
      },
    },
    {
      typeName: 'api-request-route (unrecorded)',
      payload: {
        type: 'api-request-route',
        provider: 'unrecorded',
        credential: '[REDACTED]',
        sessionId: 'abc-123',
      },
    },
    {
      typeName: 'worktree-state',
      payload: {
        type: 'worktree-state',
        sessionId: 'abc-123',
        worktreeSession: {
          sessionId: 'abc-123',
          originalCwd: '/home/user/repo',
          preEnterOriginalCwd: '/home/user/repo',
          originalBranch: 'main',
          originalHeadCommit: '0000000000000000000000000000000000000000',
          worktreeName: 'feature-x',
          worktreeBranch: 'feature-x',
          worktreePath: '/home/user/repo/.claude/worktrees/feature-x',
          extensionRoot: '/home/user/repo',
        },
      },
    },
    {
      typeName: 'relocated',
      payload: {
        type: 'relocated',
        sessionId: 'abc-123',
        relocatedCwd: '/home/user/repo/.claude/worktrees/feature-x',
      },
    },
    {
      typeName: 'derived-from',
      payload: {
        type: 'derived-from',
        v: 1,
        sessionId: 'abc-123',
        sessions: [
          { id: 'parent-session-1', type: 'claude_code_session', via: 'compact' },
          { id: 'parent-session-2', type: 'claude_code_session', via: 'fork' },
          { id: 'parent-session-3', type: 'claude_code_session', via: 'resume' },
        ],
      },
    },
    {
      typeName: 'data-flow-incomplete',
      payload: { type: 'data-flow-incomplete', v: 1, sessionId: 'abc-123', codes: [1, 2] },
    },
    {
      typeName: 'data-flow-incomplete (subagent)',
      payload: {
        type: 'data-flow-incomplete',
        v: 1,
        sessionId: 'abc-123',
        agentId: 'a0000000000000000',
        codes: [3],
      },
    },
    {
      typeName: 'ended-by-model',
      payload: { type: 'ended-by-model', timestamp: '2026-12-08T12:00:00.000Z', sessionId: 'abc-123' },
    },
  ])('skips $typeName messages silently', ({ payload }) => {
    const skippedLine = JSON.stringify(payload);

    const content = `${createSystemMessage(1)}
${skippedLine}
${createSystemMessage(2)}`;

    const result = parseClaudeJSONL(content);

    // Skipped message should not appear in messages or errors
    expect(result.successCount).toBe(2);
    expect(result.errorCount).toBe(0);
    expect(result.messages).toHaveLength(2);
    expect(result.totalLines).toBe(3); // All 3 lines counted in totalLines
  });

  it('skips data-flow-records rows between user and assistant turns without leaving an Unknown entry (k5k1)', () => {
    const base = {
      parentUuid: null,
      isSidechain: false,
      userType: 'external',
      cwd: '/test',
      sessionId: 'abc-123',
      version: '2.1.400',
      timestamp: '2026-11-20T00:00:00.000Z',
    };
    const userLine = JSON.stringify({
      ...base,
      type: 'user',
      uuid: 'u-1',
      message: { role: 'user', content: 'hello' },
    });
    const dataFlowLine = JSON.stringify({
      type: 'data-flow-records',
      v: 1,
      sessionId: 'abc-123',
      records: [
        { listed: ['msg_000000000000000000000001'], response_id: 'msg_000000000000000000000002' },
        { tool_name: 'Bash', event_id: 'evt_000000000000000000000001' },
      ],
    });
    const snapshotLine = JSON.stringify({
      type: 'data-flow-records',
      v: 1,
      sessionId: 'abc-123',
      snapshot: true,
      records: [{ tool_name: 'Read', event_id: 'evt_000000000000000000000002' }],
    });
    const assistantLine = JSON.stringify({
      ...base,
      type: 'assistant',
      uuid: 'a-1',
      parentUuid: 'u-1',
      requestId: 'req_1',
      message: {
        model: 'claude-opus-5-5',
        id: 'msg_000000000000000000000002',
        type: 'message',
        role: 'assistant',
        content: [{ type: 'text', text: 'hi' }],
        stop_reason: 'end_turn',
        stop_sequence: null,
        usage: { input_tokens: 1, output_tokens: 1 },
      },
    });

    const result = parseClaudeJSONL([userLine, dataFlowLine, assistantLine, snapshotLine].join('\n'));

    expect(result.errorCount).toBe(0);
    expect(result.messages.map((m) => m.type)).toEqual(['user', 'assistant']);
    expect(result.messages.filter(isUnknownMessage)).toHaveLength(0);
    expect(result.totalLines).toBe(4);
  });

  it('parses user message with tool_result content block', () => {
    // Real message that was failing to parse
    const userMessageWithToolResult = JSON.stringify({
      "parentUuid": "65cfc905-c9f8-4eb2-b37a-3da75eeeab8d",
      "isSidechain": false,
      "userType": "external",
      "cwd": "/Users/jackie/dev/Nooks.in",
      "sessionId": "75dfb958-2558-46ff-8840-1a4588c13905",
      "version": "2.0.76",
      "gitBranch": "dev",
      "type": "user",
      "message": {
        "role": "user",
        "content": [
          {
            "tool_use_id": "toolu_016wg3ieC28itGiopnDjTN6H",
            "type": "tool_result",
            "content": [
              {
                "type": "text",
                "text": "{\"id\":\"test-id\",\"title\":\"test title\"}"
              }
            ]
          }
        ]
      },
      "uuid": "cd731ee8-edba-4689-a3cd-66e02a1cd0e6",
      "timestamp": "2026-01-05T21:56:57.242Z",
      "toolUseResult": [
        {
          "type": "text",
          "text": "{\"id\":\"test-id\",\"title\":\"test title\"}"
        }
      ]
    });

    const result = parseClaudeJSONL(userMessageWithToolResult);

    expect(result.successCount).toBe(1);
    expect(result.errorCount).toBe(0);
    expect(result.messages).toHaveLength(1);
    expect(result.messages[0]?.type).toBe('user');
  });

  it('parses a Bash tool_result with the typed toolUseResult variant (CC >= 2.1.143)', () => {
    // Shape grounded in real CC session JSONL: the sibling `toolUseResult`
    // carries the six new Bash fields. The typed BashToolResult variant must
    // parse and preserve them (not collapse into the open z.record branch).
    const bashResult = JSON.stringify({
      parentUuid: '53f0d714-310e-4524-aa06-95f46421b30d',
      isSidechain: false,
      userType: 'external',
      cwd: '/Users/jackie/dev/spreadsheet',
      sessionId: '52ec9a7c-98aa-430f-aed1-53e81c1a4f40',
      version: '2.1.150',
      gitBranch: 'HEAD',
      type: 'user',
      message: {
        role: 'user',
        content: [
          {
            tool_use_id: 'toolu_01APxkoBPMGimAqbgwNnYZ2g',
            type: 'tool_result',
            content: 'matches\nquery\ntotal',
            is_error: false,
          },
        ],
      },
      uuid: '2f2dcd6f-8d7d-4032-9842-6c65fe23e402',
      timestamp: '2026-05-26T18:16:02.913Z',
      toolUseResult: {
        stdout: 'matches\nquery\ntotal',
        stderr: '',
        interrupted: true,
        isImage: false,
        noOutputExpected: false,
        returnCodeInterpretation: 'No matches found',
        persistedOutputPath: '/Users/x/.claude/projects/p/tool-results/abc.txt',
        persistedOutputSize: 44276,
      },
    });

    const result = parseClaudeJSONL(bashResult);

    expect(result.successCount).toBe(1);
    expect(result.errorCount).toBe(0);
    const msg = result.messages[0];
    expect(msg).toBeDefined();
    if (!msg || !isUserMessage(msg)) throw new Error('expected a user message');
    // The toolUseResult must be parsed as the typed object variant.
    const tur = msg.toolUseResult;
    expect(tur).toBeDefined();
    if (typeof tur !== 'object' || tur === null || Array.isArray(tur)) throw new Error('expected object toolUseResult');
    expect(tur.interrupted).toBe(true);
    expect(tur.isImage).toBe(false);
    expect(tur.noOutputExpected).toBe(false);
    expect(tur.returnCodeInterpretation).toBe('No matches found');
    expect(tur.persistedOutputPath).toBe('/Users/x/.claude/projects/p/tool-results/abc.txt');
    expect(tur.persistedOutputSize).toBe(44276);
  });

  it('parses a legacy Bash tool_result without the new fields', () => {
    // Pre-2.1.143 (and many current) results carry only stdout/stderr/interrupted/
    // isImage/noOutputExpected; the typed variant keeps every field optional.
    const legacy = JSON.stringify({
      parentUuid: null,
      isSidechain: false,
      userType: 'external',
      cwd: '/test',
      sessionId: 'session-123',
      version: '2.1.141',
      type: 'user',
      message: {
        role: 'user',
        content: [{ tool_use_id: 'toolu_x', type: 'tool_result', content: 'ok', is_error: false }],
      },
      uuid: 'uuid-legacy',
      timestamp: '2026-05-26T18:16:02.913Z',
      toolUseResult: {
        stdout: 'ok',
        stderr: '',
        interrupted: false,
        isImage: false,
        noOutputExpected: false,
      },
    });

    const result = parseClaudeJSONL(legacy);

    expect(result.successCount).toBe(1);
    expect(result.errorCount).toBe(0);
    const msg = result.messages[0];
    if (!msg || !isUserMessage(msg)) throw new Error('expected a user message');
    const tur = msg.toolUseResult;
    if (typeof tur !== 'object' || tur === null || Array.isArray(tur)) throw new Error('expected object toolUseResult');
    expect(tur.stdout).toBe('ok');
    expect(tur.interrupted).toBe(false);
    expect(tur.persistedOutputPath).toBeUndefined();
  });

  it('parses an auto permission-mode transcript (CC 2.1.143 banner + inline mode)', () => {
    // Real shapes captured from a 2.1.143 session: a `permission-mode` envelope
    // (dropped via SKIPPED_MESSAGE_TYPES), the once-per-entry informational
    // onboarding banner, and a user row stamped with inline permissionMode:"auto".
    const envelope = JSON.stringify({
      type: 'permission-mode',
      permissionMode: 'auto',
      sessionId: 'session-auto',
    });
    const banner = JSON.stringify({
      parentUuid: null,
      isSidechain: false,
      userType: 'external',
      cwd: '/Users/jackie/dev/confab-web',
      sessionId: 'session-auto',
      version: '2.1.143',
      type: 'system',
      subtype: 'informational',
      content:
        'Auto mode lets Claude handle permission prompts automatically — Claude evaluates each tool call for risk before running it.',
      level: 'warning',
      isMeta: false,
      uuid: 'banner-1',
      timestamp: '2026-06-15T00:00:00.000Z',
    });
    const userRow = JSON.stringify({
      parentUuid: 'banner-1',
      isSidechain: false,
      userType: 'external',
      cwd: '/Users/jackie/dev/confab-web',
      sessionId: 'session-auto',
      version: '2.1.143',
      type: 'user',
      message: { role: 'user', content: 'ship it' },
      permissionMode: 'auto',
      uuid: 'user-1',
      timestamp: '2026-06-15T00:00:01.000Z',
    });

    const result = parseClaudeJSONL(`${envelope}\n${banner}\n${userRow}`);

    // The envelope is skipped; the banner and user row parse cleanly.
    expect(result.errorCount).toBe(0);
    expect(result.successCount).toBe(2);

    const bannerMsg = result.messages.find((m) => m.type === 'system');
    expect(bannerMsg).toBeDefined();
    if (!bannerMsg || !isSystemMessage(bannerMsg)) throw new Error('expected the informational banner');
    expect(bannerMsg.subtype).toBe('informational');
    expect(bannerMsg.level).toBe('warning');

    const user = result.messages.find((m) => m.type === 'user');
    if (!user || !isUserMessage(user)) throw new Error('expected the auto-mode user row');
    expect(user.permissionMode).toBe('auto');
  });
});

describe('claudeTranscriptLoader', () => {
  beforeEach(() => {
    claudeTranscriptLoader._resetForTest();
    vi.clearAllMocks();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('fetchInitial returns the validated messages as raw, with the total line count', async () => {
    vi.mocked(api.syncFilesAPI.getContent).mockResolvedValue(`${createSystemMessage(1)}
${createSystemMessage(2)}`);

    const result = await claudeTranscriptLoader.fetchInitial('session-123', 'transcript.jsonl');

    expect(api.syncFilesAPI.getContent).toHaveBeenCalledWith('session-123', 'transcript.jsonl');
    expect(result.raw).toHaveLength(2);
    expect(result.raw[0]?.type).toBe('system');
    expect(result.totalLines).toBe(2);
    expect(Object.keys(result).sort()).toEqual(['raw', 'totalLines']);
  });

  it('fetchIncremental fetches new messages with line offset', async () => {
    vi.mocked(api.syncFilesAPI.getContent).mockResolvedValue(`${createSystemMessage(1)}
${createSystemMessage(2)}`);

    const result = await claudeTranscriptLoader.fetchIncremental('session-123', 'transcript.jsonl', 5);

    expect(api.syncFilesAPI.getContent).toHaveBeenCalledWith('session-123', 'transcript.jsonl', 5);
    expect(result.newRaw).toHaveLength(2);
    expect(result.newTotalLineCount).toBe(7); // 5 existing + 2 new
  });

  it('fetchIncremental counts lines that fail to parse in the offset', async () => {
    vi.mocked(api.syncFilesAPI.getContent).mockResolvedValue(`${createSystemMessage(1)}
invalid line
${createSystemMessage(2)}`);

    const result = await claudeTranscriptLoader.fetchIncremental('session-123', 'transcript.jsonl', 0);

    // Only valid lines are returned, but every line advances line_offset so
    // lines that failed to parse are not re-fetched.
    expect(result.newRaw).toHaveLength(2);
    expect(result.newTotalLineCount).toBe(3);
  });

  it('prevents duplicate fetching after parse errors (CF-222 fix)', async () => {
    // Initial load has 10 lines, 1 fails to parse. Tracking messages.length (9)
    // would re-fetch the bad line on every poll; totalLines (10) does not.
    const initialContent = Array.from({ length: 9 }, (_, i) => createSystemMessage(i + 1)).join('\n') +
      '\ninvalid line that fails to parse';
    vi.mocked(api.syncFilesAPI.getContent).mockResolvedValueOnce(initialContent).mockResolvedValueOnce('');

    const first = await claudeTranscriptLoader.fetchInitial('session-123', 'transcript.jsonl');
    expect(first.raw).toHaveLength(9);
    expect(first.totalLines).toBe(10);

    const second = await claudeTranscriptLoader.fetchIncremental('session-123', 'transcript.jsonl', first.totalLines);

    expect(second.newRaw).toHaveLength(0);
    expect(second.newTotalLineCount).toBe(10);
    expect(api.syncFilesAPI.getContent).toHaveBeenLastCalledWith('session-123', 'transcript.jsonl', 10);
  });
});

describe('reportClaudeTranscriptErrors', () => {
  let fetchSpy: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('{"status":"ok"}'));
  });

  afterEach(() => {
    fetchSpy.mockRestore();
  });

  /** Extract the parsed JSON body from a fetch spy call */
  const parseFetchBody = (spy: ReturnType<typeof vi.spyOn>, callIndex = 0) =>
    JSON.parse(String(spy.mock.calls[callIndex]![1]?.body ?? ''));

  const makeError = (line: number, messageType?: string): TranscriptValidationError => ({
    line,
    rawJson: `{"type":"${messageType ?? 'unknown'}","bad":"data"}`,
    messageType,
    errors: [
      { path: 'content.0.type', message: 'Invalid type', expected: 'text', received: 'new_type' },
    ],
  });

  it('sends errors to the backend with correct payload structure', () => {
    const errors = [makeError(42, 'assistant')];
    reportClaudeTranscriptErrors('session-abc', errors);

    expect(fetchSpy).toHaveBeenCalledOnce();
    const [url, options] = fetchSpy.mock.calls[0]!;
    expect(url).toBe('/api/v1/client-errors');
    expect(options?.method).toBe('POST');
    expect(options?.credentials).toBe('include');

    const body = parseFetchBody(fetchSpy);
    expect(body.category).toBe('transcript_validation');
    expect(body.session_id).toBe('session-abc');
    expect(body.errors).toHaveLength(1);
    expect(body.errors[0].line).toBe(42);
    expect(body.errors[0].message_type).toBe('assistant');
    expect(body.errors[0].details).toHaveLength(1);
    expect(body.errors[0].details[0].path).toBe('content.0.type');
    expect(body.errors[0].details[0].expected).toBe('text');
    expect(body.errors[0].details[0].received).toBe('new_type');
  });

  it('truncates raw_json_preview to 500 chars', () => {
    const longJson = 'x'.repeat(1000);
    const errors: TranscriptValidationError[] = [{
      line: 1,
      rawJson: longJson,
      errors: [{ path: 'root', message: 'bad' }],
    }];

    reportClaudeTranscriptErrors('session-long', errors);

    const body = parseFetchBody(fetchSpy);
    expect(body.errors[0].raw_json_preview).toHaveLength(500);
  });

  it('limits to 50 errors per report', () => {
    const errors = Array.from({ length: 100 }, (_, i) => makeError(i + 1));
    reportClaudeTranscriptErrors('session-many', errors);

    const body = parseFetchBody(fetchSpy);
    expect(body.errors).toHaveLength(50);
  });

  it('silently ignores fetch failures', () => {
    fetchSpy.mockRejectedValue(new Error('Network error'));

    // Should not throw
    expect(() => reportClaudeTranscriptErrors('session-fail', [makeError(1)])).not.toThrow();
  });
});

describe('claudeTranscriptLoader error reporting', () => {
  let fetchSpy: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    claudeTranscriptLoader._resetForTest();
    vi.clearAllMocks();
    fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('{"status":"ok"}'));
  });

  afterEach(() => {
    fetchSpy.mockRestore();
    vi.restoreAllMocks();
  });

  const contentWithError = `${createSystemMessage(1)}
not-valid-json
${createSystemMessage(2)}`;

  it('reports errors once per session under the transcript_validation category', async () => {
    vi.mocked(api.syncFilesAPI.getContent).mockResolvedValue(contentWithError);

    await claudeTranscriptLoader.fetchInitial('session-dedup', 'transcript.jsonl', true);
    expect(fetchSpy).toHaveBeenCalledOnce();
    const body = JSON.parse(String(fetchSpy.mock.calls[0]![1]?.body ?? ''));
    expect(body.category).toBe('transcript_validation');
    expect(body.session_id).toBe('session-dedup');

    // Same session, skipCache: not reported again.
    await claudeTranscriptLoader.fetchInitial('session-dedup', 'transcript.jsonl', true);
    expect(fetchSpy).toHaveBeenCalledOnce();

    // Different session: reported.
    await claudeTranscriptLoader.fetchInitial('session-dedup-2', 'transcript.jsonl', true);
    expect(fetchSpy).toHaveBeenCalledTimes(2);
  });

  it('reports errors that first appear during polling', async () => {
    vi.mocked(api.syncFilesAPI.getContent).mockResolvedValue(contentWithError);

    await claudeTranscriptLoader.fetchIncremental('session-poll', 'transcript.jsonl', 4);

    expect(fetchSpy).toHaveBeenCalledOnce();
  });

  it('does not report when there are no errors', async () => {
    vi.mocked(api.syncFilesAPI.getContent).mockResolvedValue(`${createSystemMessage(1)}
${createSystemMessage(2)}`);

    await claudeTranscriptLoader.fetchInitial('session-no-errors', 'transcript.jsonl', true);
    expect(fetchSpy).not.toHaveBeenCalled();
  });
});
