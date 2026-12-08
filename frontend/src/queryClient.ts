import { QueryClient } from '@tanstack/react-query';
import { APIError, NetworkError } from '@/services/api';

/**
 * staleTime values. Every `useQuery` sets one explicitly (hooks/README.md).
 * ALWAYS: refetch on every mount/key change; the cache only gives an instant
 * first paint while the background refetch runs.
 */
export const STALE = {
  ALWAYS: 0,
} as const;

const MAX_RETRIES = 1;

/**
 * App-wide retry rule (897f D6): at most one retry, and only for failures a
 * retry can fix (network errors, 5xx). Never a 4xx (incl. 401) or a response
 * that failed schema validation. `failureCount` is 0 on the first failure.
 */
export function shouldRetry(failureCount: number, error: unknown): boolean {
  if (failureCount >= MAX_RETRIES) return false;
  if (error instanceof NetworkError) return true;
  return error instanceof APIError && error.status >= 500;
}

/** The app's QueryClient (App.tsx); tests use src/test/queryClient.tsx. */
export function createQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        refetchOnWindowFocus: false,
        retry: shouldRetry,
        staleTime: STALE.ALWAYS,
      },
    },
  });
}
