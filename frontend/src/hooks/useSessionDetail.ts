import { useCallback } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { sessionsAPI } from '@/services/api';
import { STALE } from '@/queryClient';
import type { SessionDetail } from '@/types';
import { type SessionErrorType, toSessionError } from '@/utils/sessionErrors';

interface UseSessionDetailResult {
  session: SessionDetail | null;
  /** Replace the cached session (title edits); no request. */
  setSession: (session: SessionDetail) => void;
  loading: boolean;
  error: string;
  errorType: SessionErrorType;
}

/**
 * The detail key. Deliberately not under ['sessions'], so invalidating the
 * list never refetches the open session and clobbers a merged title.
 */
function sessionDetailKey(sessionId: string | undefined) {
  return ['session', sessionId] as const;
}

/**
 * One session (canonical endpoint: owner, recipient, system and public
 * shares), with its load error mapped to a typed category. A new id has no
 * placeholder, so the previous session or error never shows for it.
 */
export function useSessionDetail(sessionId: string | undefined): UseSessionDetailResult {
  const queryClient = useQueryClient();
  const query = useQuery({
    queryKey: sessionDetailKey(sessionId),
    queryFn: () => {
      if (!sessionId) throw new Error('No session ID');
      return sessionsAPI.get(sessionId);
    },
    staleTime: STALE.ALWAYS,
  });

  const setSession = useCallback(
    (session: SessionDetail) => {
      queryClient.setQueryData(sessionDetailKey(sessionId), session);
    },
    [queryClient, sessionId],
  );

  const { error, errorType } = query.error
    ? toSessionError(query.error)
    : { error: '', errorType: null };

  return {
    session: query.data ?? null,
    setSession,
    loading: query.isPending,
    error,
    errorType,
  };
}
