import { describe, it, expect, vi } from 'vitest';
import { renderHook } from '@testing-library/react';
import { useQuery, QueryClientProvider, type QueryKey } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { createSeededQueryClient, type QuerySeed } from './seededQueryClient';

function renderQuery(seeds: QuerySeed[], queryKey: QueryKey) {
  const client = createSeededQueryClient(seeds);
  const queryFn = vi.fn(() => Promise.resolve('fetched'));
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const { result } = renderHook(() => useQuery({ queryKey, queryFn, staleTime: 0 }), { wrapper });
  return { result, queryFn };
}

describe('createSeededQueryClient', () => {
  it('opens a query whose key starts with a data seed in the success state with that data', () => {
    const { result, queryFn } = renderQuery(
      [{ key: ['sessions', 'list'], data: { sessions: ['a'] } }],
      ['sessions', 'list', '{"repos":[]}', ''],
    );
    expect(result.current.status).toBe('success');
    expect(result.current.data).toEqual({ sessions: ['a'] });
    expect(result.current.isFetching).toBe(false);
    expect(queryFn).not.toHaveBeenCalled();
  });

  it('seeds an exact-key match, including null data', () => {
    const { result } = renderQuery([{ key: ['auth', 'me'], data: null }], ['auth', 'me']);
    expect(result.current.status).toBe('success');
    expect(result.current.data).toBeNull();
  });

  it('opens an error seed in the error state with that error', () => {
    const { result, queryFn } = renderQuery(
      [{ key: ['trends'], error: new Error('Failed to fetch trends') }],
      ['trends', { startDate: '2024-01-08' }],
    );
    expect(result.current.status).toBe('error');
    expect(result.current.error?.message).toBe('Failed to fetch trends');
    expect(result.current.isFetching).toBe(false);
    expect(queryFn).not.toHaveBeenCalled();
  });

  it('opens a loading seed as pending and fetching, with no data', () => {
    const { result, queryFn } = renderQuery([{ key: ['trends'], loading: true }], ['trends', {}]);
    expect(result.current.status).toBe('pending');
    expect(result.current.isFetching).toBe(true);
    expect(result.current.data).toBeUndefined();
    expect(queryFn).not.toHaveBeenCalled();
  });

  it('never fetches an unseeded query: it stays pending and idle', () => {
    const { result, queryFn } = renderQuery([{ key: ['auth', 'me'], data: null }], ['trends', {}]);
    expect(result.current.status).toBe('pending');
    expect(result.current.isFetching).toBe(false);
    expect(queryFn).not.toHaveBeenCalled();
  });

  it('does not match a key that only shares a shorter prefix with the seed', () => {
    const { result } = renderQuery([{ key: ['sessions', 'list'], data: [] }], ['sessions', 'detail']);
    expect(result.current.status).toBe('pending');
    expect(result.current.data).toBeUndefined();
  });
});
