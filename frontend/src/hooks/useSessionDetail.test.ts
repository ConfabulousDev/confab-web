import { describe, it, expect, vi, beforeEach } from 'vitest';
import { renderHook, waitFor, act } from '@testing-library/react';
import { useLayoutEffect } from 'react';
import { QueryClient } from '@tanstack/react-query';
import { useSessionDetail } from './useSessionDetail';
import type { SessionDetail } from '@/types';
import { makeSessionDetailFixture } from '@/test-fixtures/session';
import { createTestQueryClient, withQueryClient } from '@/test/queryClient';
import { shouldRetry } from '@/queryClient';
import { APIError, AuthenticationError, sessionsAPI } from '@/services/api';

const mockSession: SessionDetail = makeSessionDetailFixture('claude-code', {
  id: '1',
  external_id: 'ext-1',
  summary: 'Test session',
});

function renderDetail(sessionId: string | undefined = '1', client: QueryClient = createTestQueryClient()) {
  return renderHook(({ id }: { id: string | undefined }) => useSessionDetail(id), {
    initialProps: { id: sessionId },
    wrapper: withQueryClient(client),
  });
}

describe('useSessionDetail', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it('is loading with no session or error before the response', () => {
    vi.spyOn(sessionsAPI, 'get').mockReturnValue(new Promise(() => {}));

    const { result } = renderDetail();

    expect(result.current.loading).toBe(true);
    expect(result.current.session).toBeNull();
    expect(result.current.error).toBe('');
    expect(result.current.errorType).toBeNull();
  });

  it('returns the session fetched by id', async () => {
    const get = vi.spyOn(sessionsAPI, 'get').mockResolvedValue(mockSession);

    const { result } = renderDetail();

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(get).toHaveBeenCalledWith('1');
    expect(result.current.session).toEqual(mockSession);
    expect(result.current.error).toBe('');
    expect(result.current.errorType).toBeNull();
  });

  it.each([
    [404, 'not_found', 'Session not found'],
    [410, 'expired', 'This share has expired'],
    [403, 'forbidden', 'You are not authorized to view this session'],
    [500, 'general', 'Failed to load session'],
  ] as const)('maps a %i to the %s error', async (status, errorType, message) => {
    vi.spyOn(sessionsAPI, 'get').mockRejectedValue(new APIError('Request failed', status, 'x'));

    const { result } = renderDetail();

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.session).toBeNull();
    expect(result.current.error).toBe(message);
    expect(result.current.errorType).toBe(errorType);
  });

  it('maps a 401 to auth_required (the detail endpoint skips the login redirect)', async () => {
    vi.spyOn(sessionsAPI, 'get').mockRejectedValue(new AuthenticationError());

    const { result } = renderDetail();

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.error).toBe('Sign in to view this session');
    expect(result.current.errorType).toBe('auth_required');
  });

  it('shows the message of an error without a status as a general error', async () => {
    vi.spyOn(sessionsAPI, 'get').mockRejectedValue(new Error('Network failure'));

    const { result } = renderDetail();

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.error).toBe('Network failure');
    expect(result.current.errorType).toBe('general');
  });

  it('does not retry a 404 under the app retry rule', async () => {
    const get = vi.spyOn(sessionsAPI, 'get').mockRejectedValue(new APIError('Request failed', 404, 'x'));
    const client = createTestQueryClient();
    client.setDefaultOptions({ queries: { ...client.getDefaultOptions().queries, retry: shouldRetry, retryDelay: 0 } });

    const { result } = renderDetail('1', client);

    await waitFor(() => expect(result.current.errorType).toBe('not_found'));
    expect(get).toHaveBeenCalledTimes(1);
  });

  it('refetches when the id changes', async () => {
    const get = vi.spyOn(sessionsAPI, 'get').mockResolvedValue(mockSession);

    const { result, rerender } = renderDetail('1');
    await waitFor(() => expect(result.current.loading).toBe(false));

    rerender({ id: '2' });

    await waitFor(() => expect(get).toHaveBeenCalledWith('2'));
  });

  it('never shows the previous session or error in a render for the new id (no stale flash)', async () => {
    vi.spyOn(sessionsAPI, 'get')
      .mockRejectedValueOnce(new Error('first failed'))
      .mockReturnValue(new Promise(() => {}));

    const renders: { id: string; loading: boolean; error: string; session: SessionDetail | null }[] = [];
    const { result, rerender } = renderHook(
      ({ id }: { id: string }) => {
        const state = useSessionDetail(id);
        useLayoutEffect(() => {
          renders.push({ id, loading: state.loading, error: state.error, session: state.session });
        });
        return state;
      },
      { initialProps: { id: '1' }, wrapper: withQueryClient() },
    );
    await waitFor(() => expect(result.current.error).toBe('first failed'));

    rerender({ id: '2' });

    const forNewId = renders.filter((r) => r.id === '2');
    expect(forNewId.length).toBeGreaterThan(0);
    for (const r of forNewId) {
      expect(r.error).toBe('');
      expect(r.loading).toBe(true);
      expect(r.session).toBeNull();
    }
  });

  it('setSession patches the cached session without a request', async () => {
    const get = vi.spyOn(sessionsAPI, 'get').mockResolvedValue(mockSession);
    const client = createTestQueryClient();

    const { result } = renderDetail('1', client);
    await waitFor(() => expect(result.current.session).toEqual(mockSession));

    const renamed = { ...mockSession, custom_title: 'Renamed' };
    act(() => result.current.setSession(renamed));

    await waitFor(() => expect(result.current.session).toEqual(renamed));
    expect(client.getQueryData(['session', '1'])).toEqual(renamed);
    expect(get).toHaveBeenCalledTimes(1);
  });
});
