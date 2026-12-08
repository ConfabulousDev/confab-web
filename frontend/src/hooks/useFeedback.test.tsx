import { describe, it, expect, vi } from 'vitest';
import { renderHook, act, waitFor } from '@testing-library/react';
import { APIError } from '@/services/api';
import { createTestQueryClient, withQueryClient } from '@/test/queryClient';
import { useFeedback, useFeedbackMutation } from './useFeedback';

describe('useFeedback', () => {
  it('starts empty, shows a message, and clears it', () => {
    const { result } = renderHook(() => useFeedback());
    expect(result.current.feedback).toBeNull();

    act(() => result.current.show('info', 'Heads up'));
    expect(result.current.feedback).toEqual({ type: 'info', message: 'Heads up' });

    act(() => result.current.clear());
    expect(result.current.feedback).toBeNull();
  });
});

function renderMutation<TData, TVars>(
  opts: Parameters<typeof useFeedbackMutation<TData, TVars>>[1],
  client = createTestQueryClient(),
) {
  return renderHook(
    () => {
      const fb = useFeedback();
      const mutation = useFeedbackMutation(fb, opts);
      return { fb, mutation };
    },
    { wrapper: withQueryClient(client) },
  );
}

describe('useFeedbackMutation', () => {
  it('shows a fixed success message', async () => {
    const { result } = renderMutation({
      mutationFn: () => Promise.resolve('ok'),
      success: 'Saved.',
      failure: 'Failed to save.',
    });

    act(() => result.current.mutation.mutate());

    await waitFor(() => expect(result.current.fb.feedback).toEqual({ type: 'success', message: 'Saved.' }));
  });

  it('builds the success message from the result and variables', async () => {
    const { result } = renderMutation({
      mutationFn: (email: string) => Promise.resolve({ email }),
      success: (r) => `User ${r.email} created.`,
      failure: 'Failed to create user.',
    });

    act(() => result.current.mutation.mutate('a@example.com'));

    await waitFor(() =>
      expect(result.current.fb.feedback).toEqual({ type: 'success', message: 'User a@example.com created.' }),
    );
  });

  it('shows the APIError message on failure', async () => {
    const { result } = renderMutation({
      mutationFn: () => Promise.reject(new APIError('Request failed', 409, 'Conflict', { error: 'already exists' })),
      success: 'Saved.',
      failure: 'Failed to save.',
    });

    act(() => result.current.mutation.mutate());

    await waitFor(() => expect(result.current.fb.feedback).toEqual({ type: 'error', message: 'already exists' }));
  });

  it('falls back to the failure message for a non-API error', async () => {
    const { result } = renderMutation({
      mutationFn: () => Promise.reject(new TypeError('network down')),
      success: 'Saved.',
      failure: 'Failed to save.',
    });

    act(() => result.current.mutation.mutate());

    await waitFor(() => expect(result.current.fb.feedback).toEqual({ type: 'error', message: 'Failed to save.' }));
  });

  it('invalidates every given query key after success and after failure', async () => {
    const client = createTestQueryClient();
    client.setQueryData(['a'], 1);
    client.setQueryData(['b', 'c'], 2);
    client.setQueryData(['untouched'], 3);
    let fail = false;
    const { result } = renderMutation(
      {
        mutationFn: () => (fail ? Promise.reject(new Error('x')) : Promise.resolve(null)),
        success: 'ok',
        failure: 'no',
        invalidate: [['a'], ['b']],
      },
      client,
    );

    act(() => result.current.mutation.mutate());
    await waitFor(() => expect(client.getQueryState(['a'])?.isInvalidated).toBe(true));
    expect(client.getQueryState(['b', 'c'])?.isInvalidated).toBe(true);
    expect(client.getQueryState(['untouched'])?.isInvalidated).toBe(false);

    client.setQueryData(['a'], 1);
    fail = true;
    act(() => result.current.mutation.mutate());
    await waitFor(() => expect(result.current.fb.feedback?.type).toBe('error'));
    expect(client.getQueryState(['a'])?.isInvalidated).toBe(true);
  });

  it('runs onSuccess only on success and onSettled on both outcomes', async () => {
    const onSuccess = vi.fn();
    const onSettled = vi.fn();
    let fail = false;
    const { result } = renderMutation({
      mutationFn: (n: number) => (fail ? Promise.reject(new Error('x')) : Promise.resolve(n * 2)),
      success: 'ok',
      failure: 'no',
      onSuccess,
      onSettled,
    });

    act(() => result.current.mutation.mutate(2));
    await waitFor(() => expect(onSettled).toHaveBeenCalledTimes(1));
    expect(onSuccess).toHaveBeenCalledWith(4, 2);

    fail = true;
    act(() => result.current.mutation.mutate(3));
    await waitFor(() => expect(onSettled).toHaveBeenCalledTimes(2));
    expect(onSuccess).toHaveBeenCalledTimes(1);
  });
});
