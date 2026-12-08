import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { MemoryRouter } from 'react-router-dom';
import type { SessionDetail, AssistantMessage, UserMessage, TranscriptLine } from '@/types';
import type { SessionAnalytics, GitHubLink } from '@/services/api';
import type { RawCodexLine } from '@/schemas/codexTranscript';
import { makeSessionDetailFixture, makeTokensV2Fixture } from '@/test-fixtures/session';
import {
  agentToolUse,
  asyncAgentResult,
  syncAgentResult,
  taskNotificationMessage,
  subagentAssistantText,
} from '@/test-fixtures/claudeSubagent';
import SessionViewer from './SessionViewer';
import { buildCodexAnalyticsFixture } from './codexAnalyticsFixture';

const mockSession: SessionDetail = makeSessionDetailFixture('claude-code', {
  id: 'test-session-uuid',
  external_id: 'abc123def456',
  custom_title: null,
  summary: 'Building a session analytics feature',
  first_user_message: 'Help me build analytics for my app',
  first_seen: '2025-01-15T10:00:00Z',
  last_sync_at: '2025-01-15T12:30:00Z',
  cwd: '/Users/dev/my-project',
  transcript_path: '/Users/dev/.claude/sessions/abc123/transcript.jsonl',
  git_info: {
    repo_url: 'https://github.com/user/repo',
    branch: 'feature/analytics',
    commit_sha: 'abc1234',
    commit_message: 'Add analytics endpoint',
    author: 'Developer',
    is_dirty: false,
  },
  files: [
    {
      file_name: 'transcript.jsonl',
      file_type: 'transcript',
      last_synced_line: 10,
      updated_at: '2025-01-15T12:30:00Z',
    },
  ],
  hostname: 'dev-machine',
  username: 'developer',
  is_owner: true,
  owner_email: 'developer@example.com',
});

/** A session whose `files` also lists an uploaded `agent-<id>.jsonl` per subagent id (jgk8: the All-subagents total). */
function withAgentFiles(session: SessionDetail, agentIds: string[]): SessionDetail {
  return {
    ...session,
    files: [
      ...session.files,
      ...agentIds.map((id) => ({
        file_name: `agent-${id}.jsonl`,
        file_type: 'agent',
        last_synced_line: 3,
        updated_at: '2025-01-15T12:30:00Z',
      })),
    ],
  };
}

// Mock transcript messages
const mockUserMessage: UserMessage = {
  type: 'user',
  uuid: 'msg-1',
  timestamp: '2025-01-15T10:00:00Z',
  parentUuid: null,
  isSidechain: false,
  userType: 'external',
  cwd: '/Users/dev/my-project',
  sessionId: 'abc123def456',
  version: '1.0.0',
  message: {
    role: 'user',
    content: 'Help me build an analytics feature for tracking session metrics',
  },
};

const mockAssistantMessage: AssistantMessage = {
  type: 'assistant',
  uuid: 'msg-2',
  timestamp: '2025-01-15T10:00:05Z',
  parentUuid: 'msg-1',
  isSidechain: false,
  userType: 'external',
  cwd: '/Users/dev/my-project',
  sessionId: 'abc123def456',
  version: '1.0.0',
  requestId: 'req-1',
  message: {
    model: 'claude-sonnet-4-20250514',
    id: 'msg-assistant-1',
    type: 'message',
    role: 'assistant',
    content: [
      {
        type: 'text',
        text: "I'll help you build an analytics feature. Let me start by exploring your codebase to understand the current structure.\n\nFirst, I'll look at your existing data models and API endpoints to see how we can integrate analytics tracking.",
      },
    ],
    stop_reason: 'end_turn',
    stop_sequence: null,
    usage: {
      input_tokens: 15000,
      output_tokens: 2500,
      cache_creation_input_tokens: 5000,
      cache_read_input_tokens: 0,
    },
  },
};

const mockUserMessage2: UserMessage = {
  type: 'user',
  uuid: 'msg-3',
  timestamp: '2025-01-15T10:01:00Z',
  parentUuid: 'msg-2',
  isSidechain: false,
  userType: 'external',
  cwd: '/Users/dev/my-project',
  sessionId: 'abc123def456',
  version: '1.0.0',
  message: {
    role: 'user',
    content: 'Great, please focus on token usage and cost tracking',
  },
};

const mockAssistantMessage2: AssistantMessage = {
  type: 'assistant',
  uuid: 'msg-4',
  timestamp: '2025-01-15T10:01:10Z',
  parentUuid: 'msg-3',
  isSidechain: false,
  userType: 'external',
  cwd: '/Users/dev/my-project',
  sessionId: 'abc123def456',
  version: '1.0.0',
  requestId: 'req-2',
  message: {
    model: 'claude-sonnet-4-20250514',
    id: 'msg-assistant-2',
    type: 'message',
    role: 'assistant',
    content: [
      {
        type: 'text',
        text: "Perfect, I'll create a comprehensive token tracking system. Here's my plan:\n\n1. Parse JSONL transcripts to extract usage data from assistant messages\n2. Calculate costs based on model-specific pricing\n3. Track cache efficiency (creation vs read tokens)\n4. Store computed analytics in a database cache\n\nLet me start implementing this...",
      },
    ],
    stop_reason: 'end_turn',
    stop_sequence: null,
    usage: {
      input_tokens: 18000,
      output_tokens: 3200,
      cache_creation_input_tokens: 0,
      cache_read_input_tokens: 5000,
    },
  },
};

const mockMessages: TranscriptLine[] = [
  mockUserMessage,
  mockAssistantMessage,
  mockUserMessage2,
  mockAssistantMessage2,
];

// Helper to create analytics cards from flat base totals. Serves a tokens_v2
// card (the sole tokens card) built from the base totals.
function createAnalytics(base: {
  computed_at: string;
  computed_lines: number;
  tokens: { input: number; output: number; cache_creation: number; cache_read: number };
  cost: { estimated_usd: string };
  compaction: { auto: number; manual: number; avg_time_ms: number | null };
  session?: {
    total_messages?: number;
    user_messages?: number;
    assistant_messages?: number;
    human_prompts?: number;
    tool_results?: number;
    text_responses?: number;
    tool_calls?: number;
    thinking_blocks?: number;
    duration_ms: number | null;
    models_used: string[];
  };
  conversation?: {
    user_turns: number;
    assistant_turns: number;
    avg_assistant_turn_ms?: number | null;
    avg_user_thinking_ms?: number | null;
  };
}): SessionAnalytics {
  const userTurns = base.conversation?.user_turns ?? 2;
  const assistantTurns = base.conversation?.assistant_turns ?? 2;
  // Default message breakdown assumes moderate tool usage
  const totalMessages = base.session?.total_messages ?? (userTurns + assistantTurns) * 2;
  const userMessages = base.session?.user_messages ?? userTurns;
  const assistantMessages = base.session?.assistant_messages ?? assistantTurns;

  return {
    computed_at: base.computed_at,
    computed_lines: base.computed_lines,
    cards: {
      tokens_v2: makeTokensV2Fixture('claude-code', 'sonnet-4', base.tokens, base.cost.estimated_usd),
      session: {
        // Message counts
        total_messages: totalMessages,
        user_messages: userMessages,
        assistant_messages: assistantMessages,
        // Message type breakdown
        human_prompts: base.session?.human_prompts ?? userTurns,
        tool_results: base.session?.tool_results ?? 0,
        text_responses: base.session?.text_responses ?? assistantTurns,
        tool_calls: base.session?.tool_calls ?? 0,
        thinking_blocks: base.session?.thinking_blocks ?? 0,
        // Metadata
        duration_ms: base.session?.duration_ms ?? 70000,
        models_used: base.session?.models_used ?? ['claude-sonnet-4-20250514'],
        compaction_auto: base.compaction.auto,
        compaction_manual: base.compaction.manual,
        compaction_avg_time_ms: base.compaction.avg_time_ms,
      },
      conversation: {
        user_turns: userTurns,
        assistant_turns: assistantTurns,
        avg_assistant_turn_ms: base.conversation?.avg_assistant_turn_ms ?? null,
        avg_user_thinking_ms: base.conversation?.avg_user_thinking_ms ?? null,
      },
    },
  };
}

// Mock analytics computed from the messages above
// computed_lines matches mockSession.files[0].last_synced_line (10)
const mockAnalytics = createAnalytics({
  computed_at: new Date(Date.now() - 60000).toISOString(), // 1 minute ago
  computed_lines: 10,
  tokens: {
    input: 33000,
    output: 5700,
    cache_creation: 5000,
    cache_read: 5000,
  },
  cost: {
    estimated_usd: '1.45',
  },
  compaction: {
    auto: 0,
    manual: 0,
    avg_time_ms: null,
  },
});

// Mock GitHub links
const mockGithubLinks: GitHubLink[] = [
  {
    id: 1,
    session_id: 'test-session-uuid',
    link_type: 'pull_request',
    url: 'https://github.com/user/repo/pull/42',
    owner: 'user',
    repo: 'repo',
    ref: '42',
    title: 'Add analytics feature',
    source: 'cli_hook',
    created_at: '2025-01-15T11:00:00Z',
  },
];

const meta = {
  title: 'Session/SessionViewer',
  component: SessionViewer,
  parameters: {
    layout: 'fullscreen',
  },
  decorators: [
    // SessionViewer calls useTranscriptFilters → useURLFilters → useSearchParams,
    // so Storybook needs a router context.
    (Story) => (
      <MemoryRouter>
        <div style={{ height: '100vh', display: 'flex', flexDirection: 'column' }}>
          <Story />
        </div>
      </MemoryRouter>
    ),
  ],
} satisfies Meta<typeof SessionViewer>;

export default meta;
type Story = StoryObj<typeof meta>;

/**
 * Default view with Summary tab active.
 * Click the "Transcript" tab to switch views.
 */
export const Default: Story = {
  args: {
    session: mockSession,
    isOwner: true,
    isShared: false,
    initialMessages: mockMessages,
    initialAnalytics: mockAnalytics,
    initialGithubLinks: mockGithubLinks,
  },
};

/**
 * Shared session view (non-owner).
 * Share and Delete buttons are hidden, shows "Shared by" email.
 */
export const SharedSession: Story = {
  args: {
    session: {
      ...mockSession,
      is_owner: false,
      hostname: null,
      username: null,
      shared_by_email: 'alice@example.com',
    },
    isOwner: false,
    isShared: true,
    initialMessages: mockMessages,
    initialAnalytics: mockAnalytics,
    initialGithubLinks: mockGithubLinks,
  },
};

/**
 * xtrf: an admin viewing another user's session without a share
 * (access_type 'admin'). Redacted like a share, with a "Viewing as admin" badge.
 */
export const AdminAccess: Story = {
  args: {
    ...SharedSession.args,
    session: {
      ...mockSession,
      is_owner: false,
      hostname: null,
      username: null,
      owner_email: 'carol@example.com',
      shared_by_email: 'carol@example.com',
      access_type: 'admin',
    },
  },
};

/**
 * Session with a custom title set by the user.
 */
export const WithCustomTitle: Story = {
  args: {
    session: {
      ...mockSession,
      custom_title: 'Analytics Implementation Session',
    },
    isOwner: true,
    isShared: false,
    initialMessages: mockMessages,
    initialAnalytics: mockAnalytics,
    initialGithubLinks: mockGithubLinks,
  },
};

/**
 * fs3n: an empty-string custom title (storable before the PATCH endpoint
 * normalized it) is skipped, so the header shows the suggested title rather
 * than "Session abc123de".
 */
export const EmptyCustomTitle: Story = {
  args: {
    ...WithCustomTitle.args,
    session: {
      ...mockSession,
      custom_title: '',
      suggested_session_title: 'Suggested: session analytics feature',
    },
  },
};

/**
 * et0r: Claude session that launched subagents. Opens on the Transcript tab;
 * the subtab strip lists Main + each subagent. Click a card's
 * "Open transcript →" or a tab to switch threads; the nested helper inside
 * "Explore the auth middleware" opens from its card or the strip's
 * "Launched here" (jgk8), and gets no chip of its own.
 */
const subagentMainMessages: TranscriptLine[] = [
  mockUserMessage,
  agentToolUse({ uuid: 'sa-u1', toolUseId: 'toolu_sa1', description: 'Explore the auth middleware', subagentType: 'Explore', timestamp: '2025-01-15T10:00:10Z' }),
  asyncAgentResult({ uuid: 'sa-r1', toolUseId: 'toolu_sa1', agentId: 'a1b2c3d4e5f60718', description: 'Explore the auth middleware', timestamp: '2025-01-15T10:00:11Z' }),
  agentToolUse({ uuid: 'sa-u2', toolUseId: 'toolu_sa2', description: 'Find every caller of resolveRepo', subagentType: 'general-purpose', timestamp: '2025-01-15T10:00:12Z' }),
  syncAgentResult({ uuid: 'sa-r2', toolUseId: 'toolu_sa2', agentId: 'b2c3d4e5f6071829', timestamp: '2025-01-15T10:01:30Z' }),
  agentToolUse({ uuid: 'sa-u3', toolUseId: 'toolu_sa3', description: 'Simplify the recap prompt', timestamp: '2025-01-15T10:01:40Z' }),
  syncAgentResult({ uuid: 'sa-r3', toolUseId: 'toolu_sa3', agentId: 'd4e5f60718293041', isError: true, text: 'Agent failed: tool budget exhausted.', timestamp: '2025-01-15T10:02:10Z' }),
  agentToolUse({ uuid: 'sa-u4', toolUseId: 'toolu_sa4', description: 'Run the flaky shard again', timestamp: '2025-01-15T10:02:20Z' }),
  asyncAgentResult({ uuid: 'sa-r4', toolUseId: 'toolu_sa4', agentId: 'e5f6071829304152', description: 'Run the flaky shard again', timestamp: '2025-01-15T10:02:21Z' }),
  taskNotificationMessage('sa-n1', { taskId: 'a1b2c3d4e5f60718', toolUseId: 'toolu_sa1', summary: 'Agent "Explore the auth middleware" finished' }, '2025-01-15T10:03:00Z'),
  taskNotificationMessage('sa-n2', { taskId: 'e5f6071829304152', toolUseId: 'toolu_sa4', status: 'killed', summary: 'Agent "Run the flaky shard again" was stopped' }, '2025-01-15T10:03:30Z'),
  agentToolUse({ uuid: 'sa-u5', toolUseId: 'toolu_sa5', description: 'Write integration tests for sharing', subagentType: 'general-purpose', timestamp: '2025-01-15T10:04:00Z' }),
  asyncAgentResult({ uuid: 'sa-r5', toolUseId: 'toolu_sa5', agentId: 'f607182930415263', description: 'Write integration tests for sharing', timestamp: '2025-01-15T10:04:01Z' }),
];

/**
 * we3k: 12 subagents with mixed statuses, so the strip overflows (edge fades +
 * step buttons) and All subagents is useful.
 */
const MANY_SUBAGENT_LABELS = [
  'Review the migration ordering',
  'Find every caller of resolveRepo',
  'Write integration tests for sharing',
  'Explore the auth middleware',
  'Simplify the recap prompt',
  'Audit dead exports with knip',
  'Check pricing table drift',
  'Draft the release notes',
  'Trace the polling backoff',
  'Reproduce the Codex title bug',
  'Port the docs sidebar',
  'Verify dark theme tokens',
];
const NOTIFIED_STATUSES = ['completed', undefined, 'failed', 'completed', 'killed', undefined];
const manySubagentMessages: TranscriptLine[] = MANY_SUBAGENT_LABELS.flatMap((description, i) => {
  const agentId = `9a${String(i).padStart(2, '0')}c3d4e5f60718`;
  const toolUseId = `toolu_many_${i}`;
  const status = NOTIFIED_STATUSES[i % NOTIFIED_STATUSES.length];
  const minute = String(10 + i).padStart(2, '0');
  return [
    agentToolUse({ uuid: `many-u${i}`, toolUseId, description, subagentType: 'claude', timestamp: `2025-01-15T10:${minute}:00Z` }),
    asyncAgentResult({ uuid: `many-r${i}`, toolUseId, agentId, description, timestamp: `2025-01-15T10:${minute}:01Z` }),
    ...(status
      ? [taskNotificationMessage(`many-n${i}`, { taskId: agentId, toolUseId, status, summary: `Agent "${description}" ${status}` }, `2025-01-15T10:${minute}:30Z`)]
      : []),
  ];
});

export const WithSubagents: Story = {
  args: {
    // Five agents launched from Main plus the nested "Read session store".
    session: withAgentFiles(mockSession, [
      'a1b2c3d4e5f60718',
      'b2c3d4e5f6071829',
      'd4e5f60718293041',
      'e5f6071829304152',
      'f607182930415263',
      'c3d4e5f607182930',
    ]),
    isOwner: true,
    isShared: false,
    activeTab: 'transcript',
    onTabChange: () => {},
    initialMessages: subagentMainMessages,
    initialThreadMessages: {
      a1b2c3d4e5f60718: [
        subagentAssistantText('sa-a1', 'a1b2c3d4e5f60718', 'Reading `internal/auth/middleware.go` first.', '2025-01-15T10:00:20Z'),
        agentToolUse({ uuid: 'sa-a2', toolUseId: 'toolu_nested', description: 'Read session store', agentId: 'a1b2c3d4e5f60718', timestamp: '2025-01-15T10:00:30Z' }),
        asyncAgentResult({ uuid: 'sa-a3', toolUseId: 'toolu_nested', agentId: 'c3d4e5f607182930', description: 'Read session store', timestamp: '2025-01-15T10:00:31Z' }),
      ],
      b2c3d4e5f6071829: [
        subagentAssistantText('sa-b1', 'b2c3d4e5f6071829', 'Found 4 call sites in backend/internal/db.', '2025-01-15T10:01:00Z'),
      ],
      c3d4e5f607182930: [
        subagentAssistantText('sa-c1', 'c3d4e5f607182930', 'The session store lives in internal/db/dbauth.', '2025-01-15T10:00:40Z'),
      ],
    },
    initialAnalytics: mockAnalytics,
    initialGithubLinks: mockGithubLinks,
  },
};

export const WithManySubagents: Story = {
  args: {
    session: mockSession,
    isOwner: true,
    isShared: false,
    activeTab: 'transcript',
    onTabChange: () => {},
    initialMessages: [mockUserMessage, ...manySubagentMessages],
    initialAnalytics: mockAnalytics,
    initialGithubLinks: mockGithubLinks,
  },
};

/**
 * jgk8: nested subagents (depth ≥ 2). Main launches an implementer in the
 * background; it launches six background judges (`async_launched`), and the
 * first judge launches a helper (depth 3). `session.files` lists every agent
 * file, so All subagents counts 9 and notes the 7 launched by subagents.
 * Open the implementer, then use the strip's "Launched here", the depth-2
 * row's sibling dropdowns and the judge's own "Launched here".
 */
const IMPL_ID = 'a05d3d18c4e2b7f1';
const JUDGE_IDS = ['a7437088c9e3342e', 'af22b3c603bbfa45', 'ac2e410dcee9aeca', 'a19b3e8c27d40f6a', 'ab70c2d9e5f81346', 'a704e85fe42a11cb'];
const JUDGE_LABELS = ['Judge arrays r1', 'Judge arrays r2', 'Judge async-event-loops r1', 'Judge b-trees r1', 'Judge b-trees r2', 'Simplify 0e6y Go changes'];
const HELPER_ID = 'a3e1f07b9c2d4856';

const nestedMainMessages: TranscriptLine[] = [
  mockUserMessage,
  agentToolUse({ uuid: 'nm-u1', toolUseId: 'toolu_impl', description: 'Implement 0e6y verification step', subagentType: 'general-purpose', timestamp: '2025-01-15T10:00:10Z' }),
  asyncAgentResult({ uuid: 'nm-r1', toolUseId: 'toolu_impl', agentId: IMPL_ID, description: 'Implement 0e6y verification step', timestamp: '2025-01-15T10:00:11Z' }),
  agentToolUse({ uuid: 'nm-u2', toolUseId: 'toolu_explore', description: 'Explore the eval harness', subagentType: 'Explore', timestamp: '2025-01-15T10:00:12Z' }),
  syncAgentResult({ uuid: 'nm-r2', toolUseId: 'toolu_explore', agentId: 'b17c9e20d4a3f586', timestamp: '2025-01-15T10:01:30Z' }),
];

const implMessages: TranscriptLine[] = [
  subagentAssistantText('im-0', IMPL_ID, 'Running the blind judges for each kata.', '2025-01-15T10:00:20Z'),
  ...JUDGE_LABELS.flatMap((description, i) => [
    agentToolUse({ uuid: `im-u${i}`, toolUseId: `toolu_judge_${i}`, description, subagentType: 'general-purpose', agentId: IMPL_ID, timestamp: `2025-01-15T10:0${1 + Math.floor(i / 3)}:${String(10 + i).padStart(2, '0')}Z` }),
    asyncAgentResult({ uuid: `im-r${i}`, toolUseId: `toolu_judge_${i}`, agentId: JUDGE_IDS[i]!, description, timestamp: `2025-01-15T10:0${1 + Math.floor(i / 3)}:${String(11 + i).padStart(2, '0')}Z` }),
  ]),
  taskNotificationMessage('im-n0', { taskId: JUDGE_IDS[0]!, toolUseId: 'toolu_judge_0', summary: 'Agent "Judge arrays r1" finished' }, '2025-01-15T10:05:00Z'),
  taskNotificationMessage('im-n2', { taskId: JUDGE_IDS[2]!, toolUseId: 'toolu_judge_2', status: 'failed', summary: 'Agent "Judge async-event-loops r1" failed' }, '2025-01-15T10:05:30Z'),
];

const judgeMessages: TranscriptLine[] = [
  subagentAssistantText('jm-0', JUDGE_IDS[0]!, 'Scoring the arrays kata blind.', '2025-01-15T10:01:30Z'),
  agentToolUse({ uuid: 'jm-u1', toolUseId: 'toolu_helper', description: 'Re-run the flaky arrays judge', agentId: JUDGE_IDS[0]!, timestamp: '2025-01-15T10:02:00Z' }),
  asyncAgentResult({ uuid: 'jm-r1', toolUseId: 'toolu_helper', agentId: HELPER_ID, description: 'Re-run the flaky arrays judge', timestamp: '2025-01-15T10:02:01Z' }),
];

const nestedThreadMessages: Record<string, TranscriptLine[]> = {
  [IMPL_ID]: implMessages,
  [JUDGE_IDS[0]!]: judgeMessages,
  [HELPER_ID]: [subagentAssistantText('hm-0', HELPER_ID, 'Re-running with a fresh worktree.', '2025-01-15T10:02:10Z')],
  ...Object.fromEntries(
    JUDGE_IDS.slice(1).map((id, i) => [id, [subagentAssistantText(`jx-${i}`, id, 'Scoring blind.', '2025-01-15T10:02:30Z')]]),
  ),
};

const nestedSession = withAgentFiles(mockSession, [IMPL_ID, 'b17c9e20d4a3f586', ...JUDGE_IDS, HELPER_ID]);

export const WithNestedSubagents: Story = {
  args: {
    session: nestedSession,
    isOwner: true,
    isShared: false,
    activeTab: 'transcript',
    onTabChange: () => {},
    initialMessages: nestedMainMessages,
    initialThreadMessages: nestedThreadMessages,
    initialAnalytics: mockAnalytics,
    initialGithubLinks: mockGithubLinks,
  },
};

function ControlledThreadViewer(props: React.ComponentProps<typeof SessionViewer> & { initialThreadId: string }) {
  const { initialThreadId, ...rest } = props;
  const [nav, setNav] = useState<{ threadId: string | null; targetId?: string }>({ threadId: initialThreadId });
  return (
    <SessionViewer
      {...rest}
      activeThreadId={nav.threadId}
      targetId={nav.targetId}
      onThreadChange={(threadId, targetId) => setNav({ threadId, targetId })}
    />
  );
}

/** The same session opened on the implementer: the strip shows "Launched here (6)"; pick a judge for the depth-2 row. */
export const NestedImplementerOpen: Story = {
  args: WithNestedSubagents.args,
  render: (args) => <ControlledThreadViewer {...args} initialThreadId={IMPL_ID} />,
};

/**
 * Empty session with no messages yet.
 */
// Empty analytics for new sessions
const emptyAnalytics = createAnalytics({
  computed_at: new Date().toISOString(),
  computed_lines: 0,
  tokens: {
    input: 0,
    output: 0,
    cache_creation: 0,
    cache_read: 0,
  },
  cost: {
    estimated_usd: '0.00',
  },
  compaction: {
    auto: 0,
    manual: 0,
    avg_time_ms: null,
  },
  session: {
    duration_ms: null,
    models_used: [],
  },
  conversation: {
    user_turns: 0,
    assistant_turns: 0,
  },
});

export const EmptySession: Story = {
  args: {
    session: {
      ...mockSession,
      files: [],
    },
    isOwner: true,
    isShared: false,
    initialMessages: [],
    initialAnalytics: emptyAnalytics,
    initialGithubLinks: [],
  },
};

/**
 * Deep-link targeting the second assistant message (msg-4).
 * Opens directly to the Transcript tab with the target message highlighted.
 * Hover over messages to see both selection and deep-link highlight coexist.
 */
export const DeepLinkTarget: Story = {
  args: {
    session: mockSession,
    isOwner: true,
    isShared: false,
    activeTab: 'transcript',
    targetId: 'msg-4',
    initialMessages: mockMessages,
    initialAnalytics: mockAnalytics,
    initialGithubLinks: mockGithubLinks,
  },
};

/**
 * Deep-link with an invalid UUID that doesn't match any message.
 * Should show the transcript normally without any highlight.
 */
export const DeepLinkInvalidUuid: Story = {
  args: {
    session: mockSession,
    isOwner: true,
    isShared: false,
    activeTab: 'transcript',
    targetId: 'nonexistent-uuid',
    initialMessages: mockMessages,
    initialAnalytics: mockAnalytics,
    initialGithubLinks: mockGithubLinks,
  },
};

/**
 * Shared session with deep-link — non-owners also get copy-link buttons.
 */
export const DeepLinkSharedSession: Story = {
  args: {
    session: {
      ...mockSession,
      is_owner: false,
      shared_by_email: 'alice@example.com',
    },
    isOwner: false,
    isShared: true,
    activeTab: 'transcript',
    targetId: 'msg-2',
    initialMessages: mockMessages,
    initialAnalytics: mockAnalytics,
    initialGithubLinks: mockGithubLinks,
  },
};

/**
 * Codex session (CF-364). The Summary tab renders the provider-agnostic
 * `SessionSummaryPanel` with Codex-shaped analytics (gpt-5 model strings,
 * `cache_creation=0`, `files_read=0`, etc. — see codexAnalyticsFixture.ts).
 * Switch to Transcript to see the Codex-specific renderer fed by
 * `initialCodexRawLines` (bypassing the live fetch). Filter chips and the
 * cost toggle remain hidden for Codex.
 */
const codexFixtureLines: RawCodexLine[] = [
  {
    timestamp: '2026-05-13T18:00:00Z',
    type: 'session_meta',
    payload: { id: 'fixture', model_provider: 'openai', model: 'gpt-5' },
  },
  {
    timestamp: '2026-05-13T18:00:00.5Z',
    type: 'response_item',
    payload: {
      type: 'message',
      role: 'user',
      content: [{ type: 'input_text', text: 'add the linear mcp to my codex config' }],
    },
  },
  {
    timestamp: '2026-05-13T18:00:02Z',
    type: 'response_item',
    payload: {
      type: 'message',
      role: 'assistant',
      content: [{ type: 'output_text', text: "I'll check how this repo manages MCP entries." }],
      phase: 'commentary',
    },
  },
  {
    timestamp: '2026-05-13T18:00:03Z',
    type: 'response_item',
    payload: {
      type: 'function_call',
      name: 'exec_command',
      arguments: JSON.stringify({ cmd: 'pwd', workdir: '/Users/dev/example-project' }),
      call_id: 'call_pwd',
    },
  },
  {
    timestamp: '2026-05-13T18:00:03.5Z',
    type: 'response_item',
    payload: {
      type: 'function_call_output',
      call_id: 'call_pwd',
      output:
        'Chunk ID: 155fed\nWall time: 0.7 seconds\nProcess exited with code 0\nOriginal token count: 7\nOutput:\n/Users/dev/example-project\n',
    },
  },
  {
    timestamp: '2026-05-13T18:00:11Z',
    type: 'response_item',
    payload: {
      type: 'message',
      role: 'assistant',
      content: [
        {
          type: 'output_text',
          text: 'Added the Linear MCP entry to your Codex config.\n\nReload the session for the change to take effect.',
        },
      ],
      phase: 'final',
    },
  },
  {
    timestamp: '2026-05-13T18:00:11.5Z',
    type: 'event_msg',
    payload: {
      type: 'task_complete',
      turn_id: 't1',
      last_agent_message: 'Added the Linear MCP entry.',
      completed_at: 0,
      duration_ms: 11000,
      time_to_first_token_ms: 1704,
    },
  },
];

export const CodexSession: Story = {
  args: {
    session: makeSessionDetailFixture('codex', {
      id: mockSession.id,
      external_id: '019e-codex-fixture',
      summary: 'Add the Linear MCP to my Codex config',
      first_user_message: 'add the linear mcp to my codex config',
      cwd: mockSession.cwd,
      git_info: mockSession.git_info,
      is_owner: true,
      owner_email: mockSession.owner_email,
    }),
    isOwner: true,
    isShared: false,
    activeTab: 'summary',
    initialMessages: [],
    // Codex analytics fixture lives in codexAnalyticsFixture.ts and is shared
    // with SessionSummaryPanel.stories so both stories stay in sync.
    initialAnalytics: buildCodexAnalyticsFixture(),
    initialCodexRawLines: codexFixtureLines,
  },
};
