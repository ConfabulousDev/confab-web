import {
  QueryClient,
  partialMatchKey,
  type Query,
  type QueryKey,
} from '@tanstack/react-query';

/**
 * The state a seeded query opens in. `key` is a prefix: it matches every query
 * key that starts with it, so a story needn't rebuild a hook's exact key (the
 * session list's filter key, the trends date range).
 */
export type QuerySeed =
  | { key: QueryKey; data: unknown }
  | { key: QueryKey; error: Error }
  | { key: QueryKey; loading: true };

function stateFor(seed: QuerySeed, query: Query): Query['state'] {
  const now = Date.now();
  if ('data' in seed) {
    return { ...query.state, data: seed.data, dataUpdatedAt: now, status: 'success', fetchStatus: 'idle', error: null };
  }
  if ('error' in seed) {
    return { ...query.state, error: seed.error, errorUpdatedAt: now, status: 'error', fetchStatus: 'idle' };
  }
  return { ...query.state, fetchStatus: 'fetching' };
}

/**
 * A client for page stories: no query ever fetches (`enabled: false` is the
 * default, and the page hooks don't set `enabled`), and each query whose key
 * starts with a seed's key opens in that seed's state. A query no seed matches
 * stays pending and idle, so seed every key the page reads.
 */
export function createSeededQueryClient(seeds: readonly QuerySeed[]): QueryClient {
  const client = new QueryClient({
    defaultOptions: {
      queries: { enabled: false, retry: false, gcTime: Infinity },
      mutations: { retry: false },
    },
  });
  client.getQueryCache().subscribe((event) => {
    if (event.type !== 'added') return;
    const seed = seeds.find((s) => partialMatchKey(event.query.queryKey, s.key));
    if (seed) event.query.setState(stateFor(seed, event.query));
  });
  return client;
}
