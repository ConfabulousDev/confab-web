import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { renderHook, waitFor, act } from '@testing-library/react';
import { useSessionsFetch } from './useSessionsFetch';
import type { SessionFilters } from './useSessionFilters';
import type { SessionListResponse } from '@/schemas/api';
import { makeSessionFixture } from '@/test-fixtures/session';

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
    const { result } = renderHook(() => useSessionsFetch(defaultFilters));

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

    const { result } = renderHook(() => useSessionsFetch(defaultFilters));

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

    const { result } = renderHook(() => useSessionsFetch(filters));

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    // Wire serialization lives in sessionsAPI.list (services/api.test.ts);
    // the hook hands over the filters and the current cursor.
    expect(sessionsAPI.list).toHaveBeenCalledWith(filters, '', { signal: expect.any(AbortSignal) });
  });

  // xtrf: admin "All sessions" toggle
  it('adds scope=all to the request when the scope is all', async () => {
    const { result } = renderHook(() => useSessionsFetch({ ...defaultFilters, scope: 'all' }));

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
    const { result, rerender } = renderHook(
      ({ filters }: { filters: SessionFilters }) => useSessionsFetch(filters),
      { initialProps: { filters: defaultFilters } },
    );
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

    const { result } = renderHook(() => useSessionsFetch(defaultFilters));

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    expect(result.current.error).toBe(error);
    expect(result.current.sessions).toEqual([]);
  });

  it('refetch fetches sessions again', async () => {
    const { result } = renderHook(() => useSessionsFetch(defaultFilters));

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

    const { result } = renderHook(() => useSessionsFetch(defaultFilters));

    await waitFor(() => {
      expect(result.current.error).not.toBeNull();
    });

    vi.mocked(sessionsAPI.list).mockResolvedValue(mockResponse);

    await act(async () => {
      await result.current.refetch();
    });

    expect(result.current.error).toBeNull();
    expect(result.current.sessions).toEqual(mockResponse.sessions);
  });

  it('exposes cursor navigation state', async () => {
    const { result } = renderHook(() => useSessionsFetch(defaultFilters));

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    // On first page with no more results
    expect(result.current.hasMore).toBe(false);
    expect(result.current.canGoPrev).toBe(false);
  });

  it('aborts the in-flight request when a newer fetch starts', async () => {
    const { result, rerender } = renderHook(
      ({ filters }: { filters: SessionFilters }) => useSessionsFetch(filters),
      { initialProps: { filters: defaultFilters } },
    );
    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });
    const firstSignal = vi.mocked(sessionsAPI.list).mock.calls[0]?.[2]?.signal;

    rerender({ filters: { ...defaultFilters, repos: ['a/b'] } });
    await waitFor(() => {
      expect(sessionsAPI.list).toHaveBeenCalledTimes(2);
    });

    expect(firstSignal?.aborted).toBe(true);
  });
});
