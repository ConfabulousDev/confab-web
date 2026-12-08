import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { trendsAPI, type TrendsParams } from '@/services/api';
import { STALE } from '@/queryClient';
import type { TrendsResponse } from '@/schemas/api';

interface UseTrendsReturn {
  /** Latest data for `params`, or the previous params' data while they load. */
  data: TrendsResponse | null;
  loading: boolean;
  error: Error | null;
}

/**
 * Trends for `params`. The params are the query key, so a filter change
 * (including browser back/forward on the URL filters) refetches on its own.
 */
export function useTrends(params: TrendsParams = {}): UseTrendsReturn {
  const query = useQuery({
    queryKey: ['trends', params],
    queryFn: () => trendsAPI.get(params),
    placeholderData: keepPreviousData,
    staleTime: STALE.ALWAYS,
  });
  return { data: query.data ?? null, loading: query.isFetching, error: query.error };
}
