import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { renderHook, waitFor, act } from '@testing-library/react';
import { useSessionsFetch } from './useSessionsFetch';
import type { SessionFilters } from './useSessionFilters';
import type { SessionListResponse } from '@/schemas/api';
import { makeSessionFixture } from '@/test-fixtures/session';
import { withQueryClient } from '@/test/queryClient';

// Mock the API
vi.mock('@/services/api', () => ({
  sessionsAPI: {
    list: vi.fn(),
  },
}));

import { sessionsAPI } from '@/services/api';

const defaultFilters: SessionFilters = {
  repos: [],
  branches: [],
  owners: [],
  providers: [],
  query: '',
};

const mockResponse: SessionListResponse = {
  sessions: [
    makeSessionFixture('claude-code', {
      id: '1',
      external_id: 'ext-1',
      first_seen: '2025-01-01T10:00:00Z',
      file_count: 2,
      last_sync_time: '2025-01-01T12:00:00Z',
      summary: 'Test session 1',
      first_user_message: 'Hello',
      total_lines: 100,
      git_repo: 'test/repo',
      git_branch: 'main',
      is_owner: true,
      access_type: 'owner',
      shared_by_email: null,
      owner_email: 'test@example.com',
    }),
  ],
  has_more: false,
  next_cursor: '',
  page_size: 50,
  filter_options: {
    repos: ['test/repo'],
    branches: ['main'],
    owners: ['user@test.com'],
    providers: ['claude-code', 'codex'],
  },
};

function renderSessionsFetch(initial: SessionFilters = defaultFilters) {
  return renderHook(
    ({ filters }: { filters: SessionFilters }) => useSessionsFetch(filters),
    { initialProps: { filters: initial }, wrapper: withQueryClient() },
  );
}

const emptyResponse: SessionListResponse = {
  sessions: [],
  has_more: false,
  next_cursor: '',
  page_size: 50,
  filter_options: { repos: [], branches: [], owners: [], providers: ['claude-code', 'codex'] },
};

describe('useSessionsFetch', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(sessionsAPI.list).mockResolvedValue(mockResponse);
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('fetches sessions on mount with default filters', async () => {
    const { result } = renderSessionsFetch();

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    expect(result.current.sessions).toEqual(mockResponse.sessions);
    expect(result.current.hasMore).toBe(false);
    expect(result.current.filterOptions).toEqual(mockResponse.filter_options);
    expect(sessionsAPI.list).toHaveBeenCalledTimes(1);
  });

  it('returns empty results', async () => {
    vi.mocked(sessionsAPI.list).mockResolvedValue(emptyResponse);

    const { result } = renderSessionsFetch();

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    expect(result.current.sessions).toEqual([]);
    expect(result.current.hasMore).toBe(false);
  });

  it('passes filter params to API', async () => {
    const filters: SessionFilters = {
      repos: ['confab-web'],
      branches: ['main'],
      owners: [],
      providers: [],
      query: '',
    };

    const { result } = renderSessionsFetch(filters);

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    // Wire serialization lives in sessionsAPI.list (services/api.test.ts);
    // the hook hands over the filters and the current cursor.
    expect(sessionsAPI.list).toHaveBeenCalledWith(filters, '', { signal: expect.any(AbortSignal) });
  });

  // xtrf: admin "All sessions" toggle
  it('adds scope=all to the request when the scope is all', async () => {
    const { result } = renderSessionsFetch({ ...defaultFilters, scope: 'all' });

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    expect(sessionsAPI.list).toHaveBeenCalledWith(
      { ...defaultFilters, scope: 'all' },
      '',
      { signal: expect.any(AbortSignal) },
    );
  });

  it('refetches with scope=all when the scope toggles on', async () => {
    const { result, rerender } = renderSessionsFetch();
    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });
    expect(sessionsAPI.list).toHaveBeenLastCalledWith(defaultFilters, '', { signal: expect.any(AbortSignal) });

    rerender({ filters: { ...defaultFilters, scope: 'all' } });
    await waitFor(() => {
      expect(sessionsAPI.list).toHaveBeenLastCalledWith(
        { ...defaultFilters, scope: 'all' },
        '',
        { signal: expect.any(AbortSignal) },
      );
    });
  });

  it('handles fetch errors', async () => {
    const error = new Error('Network error');
    vi.mocked(sessionsAPI.list).mockRejectedValue(error);

    const { result } = renderSessionsFetch();

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    expect(result.current.error).toBe(error);
    expect(result.current.sessions).toEqual([]);
  });

  it('refetch fetches sessions again', async () => {
    const { result } = renderSessionsFetch();

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    expect(sessionsAPI.list).toHaveBeenCalledTimes(1);

    await act(async () => {
      await result.current.refetch();
    });

    expect(sessionsAPI.list).toHaveBeenCalledTimes(2);
  });

  it('clears error on successful refetch', async () => {
    vi.mocked(sessionsAPI.list).mockRejectedValueOnce(new Error('fail'));

    const { result } = renderSessionsFetch();

    await waitFor(() => {
      expect(result.current.error).not.toBeNull();
    });

    vi.mocked(sessionsAPI.list).mockResolvedValue(mockResponse);

    await act(async () => {
      await result.current.refetch();
    });

    await waitFor(() => expect(result.current.error).toBeNull());
    expect(result.current.sessions).toEqual(mockResponse.sessions);
  });

  it('exposes cursor navigation state', async () => {
    const { result } = renderSessionsFetch();

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    // On first page with no more results
    expect(result.current.hasMore).toBe(false);
    expect(result.current.canGoPrev).toBe(false);
  });

  it('aborts the in-flight request when the filters change', async () => {
    vi.mocked(sessionsAPI.list).mockReturnValueOnce(new Promise(() => {}));
    const { rerender } = renderSessionsFetch();
    await waitFor(() => {
      expect(sessionsAPI.list).toHaveBeenCalledTimes(1);
    });
    const firstSignal = vi.mocked(sessionsAPI.list).mock.calls[0]?.[2]?.signal;
    expect(firstSignal?.aborted).toBe(false);

    rerender({ filters: { ...defaultFilters, repos: ['a/b'] } });
    await waitFor(() => {
      expect(sessionsAPI.list).toHaveBeenCalledTimes(2);
    });

    expect(firstSignal?.aborted).toBe(true);
  });
});

// 897f: React Query pagination — cursor stack in local state, reset derived
// from the (debounced) filter key, previous page kept while the next loads.
describe('useSessionsFetch pagination', () => {
  const page1: SessionListResponse = { ...mockResponse, has_more: true, next_cursor: 'c2' };
  const page2: SessionListResponse = {
    ...mockResponse,
    sessions: [makeSessionFixture('claude-code', { id: '2', external_id: 'ext-2' })],
    has_more: false,
    next_cursor: '',
  };

  function cursorsRequested(): string[] {
    return vi.mocked(sessionsAPI.list).mock.calls.map((c) => c[1] ?? '');
  }

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(sessionsAPI.list).mockImplementation((_filters, cursor) =>
      Promise.resolve(cursor === 'c2' ? page2 : page1),
    );
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  async function onPage2() {
    const hook = renderSessionsFetch();
    await waitFor(() => expect(hook.result.current.hasMore).toBe(true));
    act(() => hook.result.current.goNext());
    await waitFor(() => expect(hook.result.current.sessions).toEqual(page2.sessions));
    return hook;
  }

  it('goNext fetches the next cursor and goPrev returns to the first page', async () => {
    const { result } = await onPage2();
    expect(cursorsRequested()).toEqual(['', 'c2']);
    expect(result.current.canGoPrev).toBe(true);

    act(() => result.current.goPrev());
    await waitFor(() => expect(result.current.sessions).toEqual(page1.sessions));
    expect(result.current.canGoPrev).toBe(false);
  });

  it('never carries a cursor across a filter change', async () => {
    const { result, rerender } = await onPage2();

    rerender({ filters: { ...defaultFilters, repos: ['a/b'] } });
    await waitFor(() => expect(sessionsAPI.list).toHaveBeenCalledTimes(3));
    expect(vi.mocked(sessionsAPI.list).mock.calls[2]).toEqual([
      { ...defaultFilters, repos: ['a/b'] },
      '',
      { signal: expect.any(AbortSignal) },
    ]);
    expect(result.current.canGoPrev).toBe(false);
  });

  it('does not restore the old cursor when the filters change back', async () => {
    const { result, rerender } = await onPage2();

    rerender({ filters: { ...defaultFilters, repos: ['a/b'] } });
    await waitFor(() => expect(result.current.canGoPrev).toBe(false));
    rerender({ filters: defaultFilters });

    await waitFor(() => expect(result.current.sessions).toEqual(page1.sessions));
    expect(result.current.canGoPrev).toBe(false);
    expect(cursorsRequested().every((c, i) => i === 1 || c === '')).toBe(true);
  });

  it('keeps the previous page on screen while the next page loads', async () => {
    const { result } = renderSessionsFetch();
    await waitFor(() => expect(result.current.hasMore).toBe(true));
    vi.mocked(sessionsAPI.list).mockReturnValueOnce(new Promise(() => {}));

    act(() => result.current.goNext());

    await waitFor(() => expect(result.current.loading).toBe(true));
    expect(result.current.sessions).toEqual(page1.sessions);
  });

  it('ignores goNext while the previous page is a placeholder', async () => {
    const { result } = renderSessionsFetch();
    await waitFor(() => expect(result.current.hasMore).toBe(true));
    vi.mocked(sessionsAPI.list).mockReturnValueOnce(new Promise(() => {}));

    act(() => result.current.goNext());
    await waitFor(() => expect(result.current.loading).toBe(true));
    act(() => result.current.goNext());
    act(() => result.current.goNext());

    expect(cursorsRequested()).toEqual(['', 'c2']);
  });

  it('typing a search fires one request after 300ms, not one per keystroke', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { rerender } = renderSessionsFetch();
    await waitFor(() => expect(sessionsAPI.list).toHaveBeenCalledTimes(1));

    rerender({ filters: { ...defaultFilters, query: 'h' } });
    rerender({ filters: { ...defaultFilters, query: 'he' } });
    rerender({ filters: { ...defaultFilters, query: 'hel' } });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(250);
    });
    expect(sessionsAPI.list).toHaveBeenCalledTimes(1);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(100);
    });
    await waitFor(() => expect(sessionsAPI.list).toHaveBeenCalledTimes(2));
    expect(vi.mocked(sessionsAPI.list).mock.calls[1]?.[0]).toEqual({ ...defaultFilters, query: 'hel' });
  });

  it('resets the cursor on the debounced search change, without an extra page-1 fetch for the old search', async () => {
    const { result, rerender } = await onPage2();
    vi.useFakeTimers({ shouldAdvanceTime: true });

    rerender({ filters: { ...defaultFilters, query: 'x' } });
    // Still on page 2 until the debounce settles: no request with the old search.
    expect(result.current.canGoPrev).toBe(true);
    expect(sessionsAPI.list).toHaveBeenCalledTimes(2);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(300);
    });
    await waitFor(() => expect(sessionsAPI.list).toHaveBeenCalledTimes(3));
    expect(vi.mocked(sessionsAPI.list).mock.calls[2]?.slice(0, 2)).toEqual([
      { ...defaultFilters, query: 'x' },
      '',
    ]);
    expect(result.current.canGoPrev).toBe(false);
  });
});
