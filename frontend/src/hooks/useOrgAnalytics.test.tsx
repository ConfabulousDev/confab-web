import { describe, it, expect, beforeEach, vi } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { useOrgAnalytics } from './useOrgAnalytics';
import { orgAnalyticsAPI, type OrgAnalyticsParams } from '@/services/api';
import type { OrgAnalyticsResponse } from '@/schemas/api';
import { withQueryClient } from '@/test/queryClient';

vi.mock('@/services/api', () => ({
  orgAnalyticsAPI: { get: vi.fn() },
}));

function makeResponse(providers: string[] = []): OrgAnalyticsResponse {
  return {
    computed_at: '2025-01-01T00:00:00Z',
    date_range: { start_date: '2025-01-01', end_date: '2025-01-31' },
    providers_present: providers,
    users: [],
  };
}

function renderOrg(params: OrgAnalyticsParams) {
  return renderHook(({ p }: { p: OrgAnalyticsParams }) => useOrgAnalytics(p), {
    initialProps: { p: params },
    wrapper: withQueryClient(),
  });
}

describe('useOrgAnalytics', () => {
  beforeEach(() => {
    vi.mocked(orgAnalyticsAPI.get).mockReset();
  });

  it('fetches on mount with the given params', async () => {
    vi.mocked(orgAnalyticsAPI.get).mockResolvedValue(makeResponse());

    const { result } = renderOrg({ startDate: '2025-01-01', endDate: '2025-01-31' });

    expect(result.current.loading).toBe(true);
    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(orgAnalyticsAPI.get).toHaveBeenCalledWith({
      startDate: '2025-01-01',
      endDate: '2025-01-31',
    });
    expect(result.current.data).not.toBeNull();
  });

  it('surfaces error on rejection', async () => {
    vi.mocked(orgAnalyticsAPI.get).mockRejectedValue(new Error('nope'));

    const { result } = renderOrg({});

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.error?.message).toBe('nope');
    expect(result.current.data).toBeNull();
  });

  it('round-trips a providers filter to the API call', async () => {
    vi.mocked(orgAnalyticsAPI.get).mockResolvedValue(makeResponse());
    const { result } = renderOrg({ providers: ['codex'] });
    await waitFor(() => expect(result.current.loading).toBe(false));

    expect(orgAnalyticsAPI.get).toHaveBeenCalledWith({ providers: ['codex'] });
  });

  // 897f: inverts the old "does not trigger a second fetch when initialParams
  // changes" — params are the query key now, so the URL drives the data.
  it('refetches once per params change', async () => {
    vi.mocked(orgAnalyticsAPI.get).mockResolvedValue(makeResponse());
    const { rerender, result } = renderOrg({ startDate: '2025-01-01' });
    await waitFor(() => expect(result.current.loading).toBe(false));

    rerender({ p: { startDate: '2025-02-01' } });

    await waitFor(() => expect(orgAnalyticsAPI.get).toHaveBeenCalledTimes(2));
    expect(orgAnalyticsAPI.get).toHaveBeenLastCalledWith({ startDate: '2025-02-01' });
  });

  it('keeps the previous data while new params load', async () => {
    const first = makeResponse(['codex']);
    vi.mocked(orgAnalyticsAPI.get).mockResolvedValueOnce(first).mockReturnValueOnce(new Promise(() => {}));
    const { rerender, result } = renderOrg({ startDate: '2025-01-01' });
    await waitFor(() => expect(result.current.data).toEqual(first));

    rerender({ p: { startDate: '2025-02-01' } });

    await waitFor(() => expect(result.current.loading).toBe(true));
    expect(result.current.data).toEqual(first);
  });
});
