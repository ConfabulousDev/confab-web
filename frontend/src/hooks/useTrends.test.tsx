import { describe, it, expect, beforeEach, vi } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { withQueryClient } from '@/test/queryClient';
import { useTrends } from './useTrends';
import { trendsAPI, type TrendsParams } from '@/services/api';
import type { TrendsResponse } from '@/schemas/api';

vi.mock('@/services/api', () => ({
  trendsAPI: { get: vi.fn() },
}));

function makeResponse(overrides: Partial<TrendsResponse> = {}): TrendsResponse {
  return {
    computed_at: '2025-01-01T00:00:00Z',
    date_range: { start_date: '2025-01-01', end_date: '2025-01-31' },
    session_count: 5,
    repos_included: [],
    include_no_repo: true,
    providers_present: [],
    filter_options: { owners: [], repos: [], models: [] },
    cards: {
      overview: null,
      tokens: null,
      activity: null,
      tools: null,
      utilization: null,
      agents_and_skills: null,
      top_sessions: null,
      cost_by_model: null,
      cost_distribution: null,
    },
    ...overrides,
  };
}

function renderTrends(params: TrendsParams = {}) {
  return renderHook(({ p }: { p: TrendsParams }) => useTrends(p), {
    initialProps: { p: params },
    wrapper: withQueryClient(),
  });
}

describe('useTrends', () => {
  beforeEach(() => {
    vi.mocked(trendsAPI.get).mockReset();
  });

  it('starts loading then transitions to data on mount', async () => {
    const response = makeResponse();
    vi.mocked(trendsAPI.get).mockResolvedValue(response);

    const { result } = renderTrends({ startDate: '2025-01-01' });

    expect(result.current.loading).toBe(true);
    expect(result.current.data).toBeNull();

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.data).toEqual(response);
    expect(result.current.error).toBeNull();
    expect(trendsAPI.get).toHaveBeenCalledWith({ startDate: '2025-01-01' });
  });

  it('captures error from rejected API', async () => {
    vi.mocked(trendsAPI.get).mockRejectedValue(new Error('boom'));

    const { result } = renderTrends();

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.error?.message).toBe('boom');
    expect(result.current.data).toBeNull();
  });

  // 897f: params are the query key, so a URL-driven filter change (including
  // browser back/forward) refetches without the page calling refetch.
  it('refetches when the params change', async () => {
    vi.mocked(trendsAPI.get).mockResolvedValue(makeResponse());
    const { result, rerender } = renderTrends({ startDate: '2025-01-01' });
    await waitFor(() => expect(result.current.loading).toBe(false));

    rerender({ p: { startDate: '2025-01-01', providers: ['claude-code'], owners: ['a@example.com'] } });

    await waitFor(() => expect(trendsAPI.get).toHaveBeenCalledTimes(2));
    expect(trendsAPI.get).toHaveBeenLastCalledWith({
      startDate: '2025-01-01',
      providers: ['claude-code'],
      owners: ['a@example.com'],
    });
  });

  it('does not refetch when re-rendered with equal params', async () => {
    vi.mocked(trendsAPI.get).mockResolvedValue(makeResponse());
    const { result, rerender } = renderTrends({ startDate: '2025-01-01', repos: ['a/b'] });
    await waitFor(() => expect(result.current.loading).toBe(false));

    rerender({ p: { startDate: '2025-01-01', repos: ['a/b'] } });

    expect(result.current.loading).toBe(false);
    expect(trendsAPI.get).toHaveBeenCalledTimes(1);
  });

  it('keeps the previous data on screen while new params load', async () => {
    const first = makeResponse({ session_count: 1 });
    vi.mocked(trendsAPI.get).mockResolvedValueOnce(first).mockReturnValueOnce(new Promise(() => {}));
    const { result, rerender } = renderTrends({ startDate: '2025-01-01' });
    await waitFor(() => expect(result.current.data).toEqual(first));

    rerender({ p: { startDate: '2025-02-01' } });

    await waitFor(() => expect(result.current.loading).toBe(true));
    expect(result.current.data).toEqual(first);
  });

  it('shows cached data at once when returning to earlier params (back/forward)', async () => {
    const jan = makeResponse({ session_count: 1 });
    const feb = makeResponse({ session_count: 2 });
    vi.mocked(trendsAPI.get).mockImplementation((p) =>
      p?.startDate === '2025-01-01' ? Promise.resolve(jan) : Promise.resolve(feb),
    );
    const { result, rerender } = renderTrends({ startDate: '2025-01-01' });
    await waitFor(() => expect(result.current.data).toEqual(jan));
    rerender({ p: { startDate: '2025-02-01' } });
    await waitFor(() => expect(result.current.data).toEqual(feb));
    vi.mocked(trendsAPI.get).mockReturnValue(new Promise(() => {}));

    rerender({ p: { startDate: '2025-01-01' } });

    expect(result.current.data).toEqual(jan);
  });
});
