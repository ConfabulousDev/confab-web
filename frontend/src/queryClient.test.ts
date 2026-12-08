import { describe, it, expect } from 'vitest';
import { ZodError } from 'zod';
import { createQueryClient, shouldRetry, STALE } from './queryClient';
import { APIError, APIValidationError, AuthenticationError, NetworkError } from '@/services/api';

function apiError(status: number): APIError {
  return new APIError('Request failed', status, 'status');
}

describe('shouldRetry (897f D6)', () => {
  it('retries a network failure once', () => {
    expect(shouldRetry(0, new NetworkError('offline'))).toBe(true);
  });

  it('retries a 5xx once', () => {
    expect(shouldRetry(0, apiError(500))).toBe(true);
    expect(shouldRetry(0, apiError(503))).toBe(true);
  });

  it('never retries a second time', () => {
    expect(shouldRetry(1, new NetworkError('offline'))).toBe(false);
    expect(shouldRetry(1, apiError(502))).toBe(false);
  });

  it.each([400, 401, 403, 404, 410, 422, 429])('never retries a %i', (status) => {
    expect(shouldRetry(0, apiError(status))).toBe(false);
  });

  it('never retries an AuthenticationError', () => {
    expect(shouldRetry(0, new AuthenticationError())).toBe(false);
  });

  it('never retries a response that failed schema validation', () => {
    expect(shouldRetry(0, new APIValidationError('/x', new ZodError([])))).toBe(false);
  });

  it('never retries an unknown error', () => {
    expect(shouldRetry(0, new Error('bug'))).toBe(false);
    expect(shouldRetry(0, 'string')).toBe(false);
  });
});

describe('createQueryClient (897f D4)', () => {
  it('defaults staleTime to 0, no window-focus refetch, and the shouldRetry rule', () => {
    const queries = createQueryClient().getDefaultOptions().queries;
    expect(STALE.ALWAYS).toBe(0);
    expect(queries?.staleTime).toBe(STALE.ALWAYS);
    expect(queries?.refetchOnWindowFocus).toBe(false);
    expect(queries?.retry).toBe(shouldRetry);
  });
});
