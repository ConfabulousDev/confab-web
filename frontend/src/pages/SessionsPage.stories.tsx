import type { Meta, StoryObj } from '@storybook/react-vite';
import { MemoryRouter } from 'react-router-dom';
import type { Session, SessionListResponse, User } from '@/schemas/api';
import { makeSessionFixture } from '@/test-fixtures/session';
import { SeededQueryProvider } from '@/test/SeededQueryProvider';
import SessionsPage from './SessionsPage';

const ME = 'alice@example.com';

const user: User = {
  name: 'Alice Developer',
  email: ME,
  has_own_sessions: true,
  has_api_keys: true,
};

const filterOptions: SessionListResponse['filter_options'] = {
  repos: ['ConfabulousDev/confab-web', 'ConfabulousDev/confab', 'internal/confab'],
  branches: ['main', 'develop', 'feature/quickstart', 'feature/codex-attachments'],
  owners: [ME, 'bob@example.com', 'carol@example.com'],
  providers: ['claude-code', 'codex'],
};

function ago(ms: number): string {
  return new Date(Date.now() - ms).toISOString();
}

const MIN = 60 * 1000;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

const CONFAB_WEB = { git_repo: 'ConfabulousDev/confab-web', git_repo_url: 'https://github.com/ConfabulousDev/confab-web' };

function claude(overrides: Partial<Session>): Session {
  return makeSessionFixture('claude-code', { owner_email: ME, ...overrides });
}

function codex(overrides: Partial<Session>): Session {
  return makeSessionFixture('codex', { owner_email: ME, ...overrides });
}

const mySessions: Session[] = [
  claude({
    id: '1',
    external_id: '3b9cbb80-1234-5678-9abc-def012345678',
    summary: 'Recently we started ingesting hostname and username in sync/init API. I want to start displaying this in the session list.',
    first_seen: ago(5 * MIN),
    last_sync_time: ago(18 * 1000),
    estimated_cost_usd: '4.2300',
    ...CONFAB_WEB,
    git_branch: 'main',
    github_prs: ['https://github.com/ConfabulousDev/confab-web/pull/142'],
    github_commits: ['9f2c4e1a7b3d5f6e8c0a1b2c3d4e5f6a7b8c9d0e'],
  }),
  claude({
    id: '2',
    external_id: 'b79fc2f8-2345-6789-abcd-ef0123456789',
    summary: 'check the latest pending changes in the api md files. See if you understand what changed.',
    first_seen: ago(25 * HOUR),
    last_sync_time: ago(23 * HOUR),
    estimated_cost_usd: '0.1200',
    ...CONFAB_WEB,
    git_branch: 'main',
  }),
  claude({
    id: '3',
    external_id: '82211e78-3456-789a-bcde-f01234567890',
    summary: 'Backend API metadata nesting & client telemetry',
    first_seen: ago(DAY),
    last_sync_time: ago(23 * HOUR),
    estimated_cost_usd: null,
    git_repo: 'internal/confab',
    git_repo_url: 'https://gitlab.company.com/internal/confab',
    git_branch: 'main',
  }),
  claude({
    id: '4',
    external_id: 'cd41c859-4567-89ab-cdef-012345678901',
    summary: 'Sync API Metadata Nesting Implementation',
    first_seen: ago(26 * HOUR),
    last_sync_time: ago(23 * HOUR),
    estimated_cost_usd: '12.8700',
    ...CONFAB_WEB,
    git_branch: 'main',
  }),
  claude({
    id: '5',
    external_id: '5a7e3441-5678-9abc-def0-123456789012',
    summary: 'Refactor onboarding UI into reusable Quickstart',
    first_seen: ago(2 * DAY),
    last_sync_time: ago(DAY),
    estimated_cost_usd: '0.0500',
    ...CONFAB_WEB,
    git_branch: 'feature/quickstart',
    github_prs: ['https://github.com/ConfabulousDev/confab-web/pull/118', 'https://github.com/ConfabulousDev/confab-web/pull/119'],
  }),
  claude({
    id: '6',
    external_id: '6b8f4552-6789-abcd-ef01-234567890123',
    summary: 'Add authentication middleware',
    first_seen: ago(2 * DAY + 45 * MIN),
    last_sync_time: ago(2 * DAY),
    estimated_cost_usd: '1.5600',
    git_repo: 'ConfabulousDev/confab',
    git_repo_url: 'https://github.com/ConfabulousDev/confab',
    git_branch: 'develop',
  }),
  codex({
    id: '7',
    external_id: '019e23cc-7890-bcde-f012-345678901234',
    summary: 'Investigate Codex rollout schema for transcript parser',
    first_seen: ago(90 * MIN),
    last_sync_time: ago(10 * MIN),
    estimated_cost_usd: '0.4200',
    ...CONFAB_WEB,
    git_branch: 'main',
  }),
];

// Sessions other people shared with the current user.
function sharedBy(email: string, overrides: Partial<Session>): Session {
  return claude({ is_owner: false, access_type: 'private_share', owner_email: email, shared_by_email: email, ...overrides });
}

const sharedSessions: Session[] = [
  sharedBy('bob@example.com', {
    id: 'shared-1',
    external_id: 'shared-abc12345',
    summary: 'API endpoint refactoring for v2',
    first_seen: ago(2 * HOUR),
    last_sync_time: ago(30 * MIN),
    estimated_cost_usd: '7.4500',
    ...CONFAB_WEB,
    git_branch: 'feature/api-v2',
  }),
  sharedBy('bob@company.com', {
    id: 'shared-2',
    external_id: 'shared-def67890',
    custom_title: 'Database migration planning',
    first_seen: ago(DAY),
    last_sync_time: ago(12 * HOUR),
    estimated_cost_usd: null,
    git_repo: 'company/backend',
    git_repo_url: 'https://github.com/company/backend',
    git_branch: 'main',
  }),
  sharedBy('carol@example.org', {
    id: 'shared-3',
    external_id: 'shared-ghi11223',
    summary: 'Frontend performance optimization',
    first_seen: ago(3 * DAY),
    last_sync_time: ago(2 * DAY),
    estimated_cost_usd: '0.8900',
    ...CONFAB_WEB,
    git_branch: 'perf/lazy-loading',
    github_prs: ['https://github.com/ConfabulousDev/confab-web/pull/156'],
  }),
];

// Codex-only sessions: every row's chip shows the teal OpenAI blossom
// (CodexIcon) instead of the orange Claude logo (CF-353). The third row's
// `suggested_session_title` wins over `summary` and `first_user_message` in
// the title chain (CF-350 + CF-447).
const codexSessions: Session[] = [
  codex({
    id: 'codex-1',
    external_id: '019e23cc-1111-2222-3333-444455556666',
    summary: 'Investigate Codex rollout schema for transcript parser',
    first_seen: ago(90 * MIN),
    last_sync_time: ago(10 * MIN),
    estimated_cost_usd: '0.4200',
    ...CONFAB_WEB,
    git_branch: 'main',
  }),
  codex({
    id: 'codex-2',
    external_id: '019e23cc-aaaa-bbbb-cccc-ddddeeeeffff',
    summary: 'Refactor Codex transcript pane to handle away_summary attachments',
    first_seen: ago(4 * HOUR),
    last_sync_time: ago(35 * MIN),
    estimated_cost_usd: '1.2300',
    ...CONFAB_WEB,
    git_branch: 'feature/codex-attachments',
  }),
  codex({
    id: 'codex-3',
    external_id: '019e23cc-7777-8888-9999-aaaabbbbcccc',
    suggested_session_title: 'Wire Codex token-usage parser to analytics',
    summary: 'so basically i was looking at this stack trace and wondered',
    first_user_message: 'so basically i was looking at this stack trace and wondered',
    first_seen: ago(2 * HOUR),
    last_sync_time: ago(5 * MIN),
    estimated_cost_usd: '2.8700',
    ...CONFAB_WEB,
    git_branch: 'feature/codex-tokens',
  }),
];

interface PageOptions {
  sessions: Session[];
  /** URL search string: filters (`?repo=…&q=…`) and the admin `scope`. */
  search?: string;
  hasMore?: boolean;
  viewer?: User;
}

/** The real page with the session list and the signed-in user seeded. */
function sessionsPage({ sessions, search = '', hasMore = false, viewer = user }: PageOptions): Story {
  const list: SessionListResponse = {
    sessions,
    has_more: hasMore,
    next_cursor: hasMore ? 'next' : '',
    page_size: 50,
    filter_options: filterOptions,
  };
  return {
    render: () => (
      <SeededQueryProvider
        seeds={[
          { key: ['auth', 'me'], data: viewer },
          { key: ['sessions', 'list'], data: list },
        ]}
      >
        <MemoryRouter initialEntries={[`/sessions${search}`]}>
          <SessionsPage />
        </MemoryRouter>
      </SeededQueryProvider>
    ),
  };
}

const meta: Meta<typeof SessionsPage> = {
  title: 'Pages/SessionsPage',
  component: SessionsPage,
  parameters: {
    layout: 'fullscreen',
  },
};

export default meta;
type Story = StoryObj<typeof SessionsPage>;

export const Default: Story = sessionsPage({ sessions: mySessions });

export const WithMixedData: Story = sessionsPage({
  sessions: [
    ...mySessions,
    claude({
      id: '8',
      external_id: '7c9a5663-789a-bcde-f012-345678901234',
      custom_title: 'Custom titled session',
      summary: 'This has a custom title set by the user',
      first_seen: ago(35 * MIN),
      last_sync_time: ago(5 * MIN),
      estimated_cost_usd: '0.0030',
      git_repo: 'company/another-repo',
      git_repo_url: 'https://github.com/company/another-repo',
      git_branch: 'main',
    }),
    claude({ id: '9', external_id: '9d0b6774-89ab-cdef-0123-456789012345', last_sync_time: null }),
  ],
});

export const NoGitInfo: Story = sessionsPage({
  sessions: mySessions.map((s) => ({ ...s, git_repo: null, git_repo_url: null, git_branch: null, github_prs: null, github_commits: null })),
});

// No sessions and no filters: the page shows the Quickstart.
export const Empty: Story = sessionsPage({ sessions: [] });

export const WithSharedSessions: Story = sessionsPage({ sessions: [...mySessions.slice(0, 2), ...sharedSessions] });

export const CodexOnly: Story = sessionsPage({ sessions: codexSessions });

// More pages to come: the pagination's Next button is enabled.
export const FullPage: Story = sessionsPage({ sessions: mySessions, hasMore: true });

export const FullPageWithActiveFilters: Story = sessionsPage({
  sessions: mySessions.slice(0, 2),
  search: `?${new URLSearchParams([
    ['repo', 'ConfabulousDev/confab-web'],
    ['branch', 'main'],
    ['owner', 'bob@example.com'],
    ['provider', 'claude-code'],
    ['q', 'auth'],
  ])}`,
});

// xtrf: an admin sees the "Mine & shared" / "All sessions" toggle in the
// toolbar; "All sessions" lists other users' sessions with their owner chip.
export const FullPageAdminAllSessions: Story = sessionsPage({
  viewer: { ...user, is_admin: true },
  search: '?scope=all',
  sessions: [
    ...mySessions.slice(0, 3),
    claude({ ...sharedSessions[0], is_owner: false, access_type: 'system_share', shared_by_email: null, owner_email: 'dave@example.com', id: 'other-1' }),
    claude({ ...sharedSessions[2], is_owner: false, access_type: 'system_share', shared_by_email: null, owner_email: 'erin@example.com', id: 'other-2' }),
  ],
});
