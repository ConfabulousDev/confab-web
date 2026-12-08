import { useCallback, useState } from 'react';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { sessionsAPI } from '@/services/api';
import { STALE } from '@/queryClient';
import type { Session } from '@/types';
import type { SessionFilterOptions } from '@/schemas/api';
import type { SessionFilters } from './useSessionFilters';
import { useDebouncedValue } from './useDebouncedValue';

const SEARCH_DEBOUNCE_MS = 300;
const DEFAULT_PAGE_SIZE = 50;
const NO_SESSIONS: Session[] = [];

interface UseSessionsFetchReturn {
  sessions: Session[];
  hasMore: boolean;
  pageSize: number;
  filterOptions: SessionFilterOptions | null;
  loading: boolean;
  error: Error | null;
  refetch: () => Promise<void>;
  goNext: () => void;
  goPrev: () => void;
  canGoPrev: boolean;
}

/** Cursor stack for one filter key: `stack` holds the cursors to go back to. */
interface Paging {
  filterKey: string;
  stack: string[];
  cursor: string;
}

function firstPage(filterKey: string): Paging {
  return { filterKey, stack: [], cursor: '' };
}

/**
 * The paginated session list with server-side filtering (React Query, key
 * `['sessions', 'list', filterKey, cursor]`). The search query is debounced by
 * 300ms; the previous page stays on screen while the next one loads.
 */
export function useSessionsFetch(filters: SessionFilters): UseSessionsFetchReturn {
  const query = useDebouncedValue(filters.query, SEARCH_DEBOUNCE_MS);
  const requestFilters: SessionFilters = { ...filters, query };
  const filterKey = JSON.stringify({
    repos: filters.repos,
    branches: filters.branches,
    owners: filters.owners,
    providers: filters.providers,
    scope: filters.scope ?? '',
    query,
  });

  // The cursor resets whenever the filter key changes. It is adjusted during
  // render (not in an effect), so the first request for a new key never carries
  // the old key's cursor, and returning to an earlier key starts at page 1.
  // The key uses the DEBOUNCED search, so typing doesn't reset (and refetch
  // page 1 with the old search) before the debounce settles.
  const [storedPaging, setPaging] = useState<Paging>(() => firstPage(filterKey));
  const paging = storedPaging.filterKey === filterKey ? storedPaging : firstPage(filterKey);
  if (paging !== storedPaging) setPaging(paging);

  const result = useQuery({
    queryKey: ['sessions', 'list', filterKey, paging.cursor],
    queryFn: ({ signal }) => sessionsAPI.list(requestFilters, paging.cursor, { signal }),
    placeholderData: keepPreviousData,
    staleTime: STALE.ALWAYS,
  });

  const { data, isPlaceholderData, refetch: refetchQuery } = result;
  const nextCursor = data?.next_cursor ?? '';
  const hasMore = data?.has_more ?? false;

  // Paging is ignored while the previous page is a placeholder: its
  // next_cursor belongs to the page before, so a double-click would skip ahead.
  const goNext = useCallback(() => {
    if (isPlaceholderData || !hasMore || !nextCursor) return;
    setPaging({ filterKey, stack: [...paging.stack, paging.cursor], cursor: nextCursor });
  }, [isPlaceholderData, hasMore, nextCursor, filterKey, paging]);

  const goPrev = useCallback(() => {
    const previous = paging.stack.at(-1);
    if (isPlaceholderData || previous === undefined) return;
    setPaging({ filterKey, stack: paging.stack.slice(0, -1), cursor: previous });
  }, [isPlaceholderData, filterKey, paging]);

  const refetch = useCallback(async () => {
    await refetchQuery();
  }, [refetchQuery]);

  return {
    sessions: data?.sessions ?? NO_SESSIONS,
    hasMore,
    pageSize: data?.page_size ?? DEFAULT_PAGE_SIZE,
    filterOptions: data?.filter_options ?? null,
    loading: result.isFetching,
    error: result.error,
    refetch,
    goNext,
    goPrev,
    canGoPrev: paging.stack.length > 0,
  };
}
