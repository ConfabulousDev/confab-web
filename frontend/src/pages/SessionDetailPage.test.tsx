import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, act, screen, fireEvent, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createTestQueryClient } from '@/test/queryClient';
import type { SessionDetail } from '@/types';
import SessionDetailPage from './SessionDetailPage';
import { useDocumentTitle } from '@/hooks';
import { makeSessionDetailFixture } from '@/test-fixtures/session';
import { sessionsAPI, APIError } from '@/services/api';

// CF-367: parameterized over both providers via `describe.each` to prove the
// shell forwards `?msg=` opaquely. `vi.hoisted` shares a mutable ref with the
// `useSessionDetail` mock factory so each iteration can swap the session in
// before render.
const sessionRef: { current: SessionDetail | null } = vi.hoisted(() => ({
  current: null,
}));
const setSessionMock = vi.hoisted(() => vi.fn());

// Mock hooks
vi.mock('@/hooks', () => ({
  useAppConfig: () => ({ sharesEnabled: false }),
  useAuth: () => ({ isAuthenticated: true }),
  useDocumentTitle: vi.fn(),
  useSuccessMessage: () => ({ message: null, fading: false }),
  useSessionDetail: () => ({
    session: sessionRef.current,
    setSession: setSessionMock,
    loading: false,
    error: null,
    errorType: null,
  }),
}));

// Track SessionViewer render calls for prop inspection
// eslint-disable-next-line @typescript-eslint/no-explicit-any
const sessionViewerCalls: any[][] = [];
vi.mock('@/components/session', () => ({
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  SessionViewer: (props: any) => {
    sessionViewerCalls.push([props]);
    return <div data-testid="session-viewer" />;
  },
}));

// Mock ShareDialog
vi.mock('@/components/ShareDialog', () => ({
  default: () => null,
}));

function renderWithRouter(initialEntry: string, queryClient: QueryClient = createTestQueryClient()) {
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <Routes>
          <Route path="/sessions/:id" element={<SessionDetailPage />} />
          <Route path="/sessions" element={<div data-testid="sessions-list" />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>
  );
}

// CF-367: per-provider target shape. Claude uses a UUID-shaped string;
// Codex uses a non-UUID numeric string mirroring the CF-360 `lineId` format
// (raw JSONL line index as a string). The shell must forward both opaquely.
const PROVIDER_CASES = [
  { provider: 'claude-code' as const, target: 'target-uuid-123' },
  { provider: 'codex' as const, target: '12' },
];

describe.each(PROVIDER_CASES)(
  'SessionDetailPage deep-link / $provider',
  ({ provider, target }) => {
    beforeEach(() => {
      sessionViewerCalls.length = 0;
      sessionRef.current = makeSessionDetailFixture(provider, {
        id: 'test-session-uuid',
      });
    });

    function lastProps() {
      const call = sessionViewerCalls[sessionViewerCalls.length - 1];
      if (!call) throw new Error('SessionViewer was never rendered');
      return call[0];
    }

    it('passes targetId from msg search param to SessionViewer', () => {
      renderWithRouter(`/sessions/test-session-uuid?msg=${target}`);
      expect(lastProps().targetId).toBe(target);
    });

    it('forces transcript tab when msg param is present', () => {
      renderWithRouter(`/sessions/test-session-uuid?msg=${target}`);
      expect(lastProps().activeTab).toBe('transcript');
    });

    it('forces transcript tab even when tab=summary is set alongside msg', () => {
      renderWithRouter(`/sessions/test-session-uuid?tab=summary&msg=${target}`);
      expect(lastProps().activeTab).toBe('transcript');
    });

    it('passes undefined targetId when msg param is absent', () => {
      renderWithRouter('/sessions/test-session-uuid');
      expect(lastProps().targetId).toBeUndefined();
    });

    it('defaults to summary tab when no msg param', () => {
      renderWithRouter('/sessions/test-session-uuid');
      expect(lastProps().activeTab).toBe('summary');
    });

    it('clears msg param when onTabChange is called with summary', () => {
      renderWithRouter(`/sessions/test-session-uuid?tab=transcript&msg=${target}`);

      // Simulate switching to summary tab via the callback
      act(() => {
        lastProps().onTabChange('summary');
      });

      // After tab change, SessionViewer re-renders without msg
      expect(lastProps().targetId).toBeUndefined();
      expect(lastProps().activeTab).toBe('summary');
    });

    it('preserves msg param when switching to transcript tab', () => {
      renderWithRouter(`/sessions/test-session-uuid?tab=transcript&msg=${target}`);

      // Switching to transcript should NOT clear msg
      act(() => {
        lastProps().onTabChange('transcript');
      });

      expect(lastProps().targetId).toBe(target);
    });
  }
);

// et0r: `?agent=<agentId>` selects a subagent subtab under Transcript.
describe('SessionDetailPage subagent thread param', () => {
  beforeEach(() => {
    sessionViewerCalls.length = 0;
    sessionRef.current = makeSessionDetailFixture('claude-code', { id: 'test-session-uuid' });
  });

  function lastProps() {
    const call = sessionViewerCalls[sessionViewerCalls.length - 1];
    if (!call) throw new Error('SessionViewer was never rendered');
    return call[0];
  }

  it('passes the agent param as activeThreadId', () => {
    renderWithRouter('/sessions/test-session-uuid?tab=transcript&agent=a1');
    expect(lastProps().activeThreadId).toBe('a1');
  });

  it('passes null activeThreadId when the agent param is absent', () => {
    renderWithRouter('/sessions/test-session-uuid?tab=transcript');
    expect(lastProps().activeThreadId).toBeNull();
  });

  it('forces the transcript tab when the agent param is present', () => {
    renderWithRouter('/sessions/test-session-uuid?agent=a1');
    expect(lastProps().activeTab).toBe('transcript');
  });

  it('clears agent and msg when switching to the summary tab', () => {
    renderWithRouter('/sessions/test-session-uuid?tab=transcript&agent=a1&msg=m1');
    act(() => {
      lastProps().onTabChange('summary');
    });
    expect(lastProps().activeTab).toBe('summary');
    expect(lastProps().activeThreadId).toBeNull();
    expect(lastProps().targetId).toBeUndefined();
  });

  it('sets agent and clears msg on a thread change without a target', () => {
    renderWithRouter('/sessions/test-session-uuid?tab=transcript&msg=m1');
    act(() => {
      lastProps().onThreadChange('a2');
    });
    expect(lastProps().activeThreadId).toBe('a2');
    expect(lastProps().targetId).toBeUndefined();
    expect(lastProps().activeTab).toBe('transcript');
  });

  it('clears agent and sets msg when returning to Main at the launching row', () => {
    renderWithRouter('/sessions/test-session-uuid?tab=transcript&agent=a1');
    act(() => {
      lastProps().onThreadChange(null, 'launch-row');
    });
    expect(lastProps().activeThreadId).toBeNull();
    expect(lastProps().targetId).toBe('launch-row');
  });
});

// fs3n: the browser tab title skips an empty custom title the same way the
// session list and header do.
describe('SessionDetailPage document title', () => {
  function lastTitle() {
    const calls = vi.mocked(useDocumentTitle).mock.calls;
    return calls[calls.length - 1]?.[0];
  }

  beforeEach(() => {
    vi.mocked(useDocumentTitle).mockClear();
  });

  it('uses the suggested title when custom_title is an empty string', () => {
    sessionRef.current = makeSessionDetailFixture('claude-code', {
      id: 'test-session-uuid',
      custom_title: '',
      suggested_session_title: 'Suggested',
    });
    renderWithRouter('/sessions/test-session-uuid');
    expect(lastTitle()).toBe('Suggested');
  });

  it('falls back to "Session <id8>" when every title source is empty', () => {
    sessionRef.current = makeSessionDetailFixture('claude-code', {
      id: 'test-session-uuid',
      external_id: 'abcdef1234567890',
      custom_title: '',
      suggested_session_title: '',
      summary: '',
      first_user_message: '',
    });
    renderWithRouter('/sessions/test-session-uuid');
    expect(lastTitle()).toBe('Session abcdef12');
  });
});

// t9d8: delete goes through sessionsAPI.delete (typed errors, read-only toast,
// central 401 handling) instead of a hand-rolled fetch.
describe('SessionDetailPage delete', () => {
  beforeEach(() => {
    sessionViewerCalls.length = 0;
    sessionRef.current = makeSessionDetailFixture('claude-code', { id: 'test-session-uuid', is_owner: true });
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  function openDialogAndConfirm(queryClient?: QueryClient) {
    renderWithRouter('/sessions/test-session-uuid', queryClient);
    const call = sessionViewerCalls[sessionViewerCalls.length - 1];
    act(() => {
      call?.[0].onDelete();
    });
    fireEvent.click(screen.getByRole('button', { name: 'Delete Session' }));
  }

  // vs7j: the hand-rolled overlay became the shared ConfirmDialog.
  it('asks in the shared dialog, and Escape closes it without deleting', () => {
    const del = vi.spyOn(sessionsAPI, 'delete');
    renderWithRouter('/sessions/test-session-uuid');
    const call = sessionViewerCalls[sessionViewerCalls.length - 1];
    act(() => {
      call?.[0].onDelete();
    });

    const dialog = screen.getByRole('dialog', { name: 'Delete Session' });
    expect(within(dialog).getByText(/cannot be undone/)).toBeInTheDocument();

    fireEvent.keyDown(document, { key: 'Escape' });

    expect(screen.queryByRole('dialog', { name: 'Delete Session' })).not.toBeInTheDocument();
    expect(del).not.toHaveBeenCalled();
  });

  it('calls sessionsAPI.delete with the session id and navigates to the list', async () => {
    const del = vi.spyOn(sessionsAPI, 'delete').mockResolvedValue(undefined);
    const fetchSpy = vi.spyOn(globalThis, 'fetch');

    openDialogAndConfirm();

    await waitFor(() => {
      expect(screen.getByTestId('sessions-list')).toBeInTheDocument();
    });
    expect(del).toHaveBeenCalledWith('test-session-uuid');
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('shows the API error message inline and stays on the page', async () => {
    vi.spyOn(sessionsAPI, 'delete').mockRejectedValue(
      new APIError('Request failed', 500, 'Internal Server Error', { error: 'delete exploded' }),
    );

    openDialogAndConfirm();

    expect(await screen.findByText('delete exploded')).toBeInTheDocument();
    expect(screen.queryByTestId('sessions-list')).not.toBeInTheDocument();
  });

  it('shows the generic fallback for a non-API error', async () => {
    vi.spyOn(sessionsAPI, 'delete').mockRejectedValue(new TypeError('boom'));

    openDialogAndConfirm();

    expect(await screen.findByText('Failed to delete')).toBeInTheDocument();
  });

  // 897f D3: the list cache is dropped (not just invalidated) so the deleted
  // row can never flash on /sessions?success=…; the detail entry goes too.
  it('removes the cached session list and detail before navigating', async () => {
    vi.spyOn(sessionsAPI, 'delete').mockResolvedValue(undefined);
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(['sessions', 'list', '{}', ''], { sessions: [] });
    queryClient.setQueryData(['session', 'test-session-uuid'], sessionRef.current);
    queryClient.setQueryData(['session', 'other'], { id: 'other' });

    openDialogAndConfirm(queryClient);

    await waitFor(() => {
      expect(screen.getByTestId('sessions-list')).toBeInTheDocument();
    });
    expect(queryClient.getQueryCache().findAll({ queryKey: ['sessions'] })).toHaveLength(0);
    expect(queryClient.getQueryData(['session', 'test-session-uuid'])).toBeUndefined();
    expect(queryClient.getQueryData(['session', 'other'])).toEqual({ id: 'other' });
  });

  it('keeps the cached list when the delete fails', async () => {
    vi.spyOn(sessionsAPI, 'delete').mockRejectedValue(new TypeError('boom'));
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(['sessions', 'list', '{}', ''], { sessions: [] });

    openDialogAndConfirm(queryClient);

    expect(await screen.findByText('Failed to delete')).toBeInTheDocument();
    expect(queryClient.getQueryData(['sessions', 'list', '{}', ''])).toEqual({ sessions: [] });
  });
});

// 897f D3/D5: a title edit (manual or smart-recap suggested) patches the
// detail cache via setSession and marks the session list stale.
describe('SessionDetailPage title update', () => {
  beforeEach(() => {
    sessionViewerCalls.length = 0;
    setSessionMock.mockClear();
    sessionRef.current = makeSessionDetailFixture('claude-code', { id: 'test-session-uuid', is_owner: true });
  });

  it('patches the session and invalidates the cached list', () => {
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(['sessions', 'list', '{}', ''], { sessions: [] });
    queryClient.setQueryData(['session', 'test-session-uuid'], sessionRef.current);
    renderWithRouter('/sessions/test-session-uuid', queryClient);

    const renamed = { ...sessionRef.current!, custom_title: 'Renamed' };
    act(() => {
      sessionViewerCalls[sessionViewerCalls.length - 1]?.[0].onSessionUpdate(renamed);
    });

    expect(setSessionMock).toHaveBeenCalledWith(renamed);
    expect(queryClient.getQueryState(['sessions', 'list', '{}', ''])?.isInvalidated).toBe(true);
    // The open detail is deliberately outside ['sessions']: not invalidated.
    expect(queryClient.getQueryState(['session', 'test-session-uuid'])?.isInvalidated).toBe(false);
  });

  it('offers no title update to a non-owner', () => {
    sessionRef.current = makeSessionDetailFixture('claude-code', { id: 'test-session-uuid', is_owner: false });
    renderWithRouter('/sessions/test-session-uuid');

    expect(sessionViewerCalls[sessionViewerCalls.length - 1]?.[0].onSessionUpdate).toBeUndefined();
  });
});
