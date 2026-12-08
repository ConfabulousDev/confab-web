import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { orgAnalyticsAPI, type OrgAnalyticsParams } from '@/services/api';
import { STALE } from '@/queryClient';
import type { OrgAnalyticsResponse } from '@/schemas/api';

interface UseOrgAnalyticsReturn {
  /** Latest data for `params`, or the previous params' data while they load. */
  data: OrgAnalyticsResponse | null;
  loading: boolean;
  error: Error | null;
}

/**
 * Organization analytics for `params`. The params are the query key, so a
 * filter change (including browser back/forward) refetches on its own.
 */
export function useOrgAnalytics(params: OrgAnalyticsParams): UseOrgAnalyticsReturn {
  const query = useQuery({
    queryKey: ['org', 'analytics', params],
    queryFn: () => orgAnalyticsAPI.get(params),
    placeholderData: keepPreviousData,
    staleTime: STALE.ALWAYS,
  });
  return { data: query.data ?? null, loading: query.isFetching, error: query.error };
}
