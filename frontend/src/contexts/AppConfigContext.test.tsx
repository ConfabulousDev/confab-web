import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { AppConfigProvider } from './AppConfigContext';
import { fetchConfigWithRetry } from './fetchAppConfig';
import { useAppConfig } from '@/hooks/useAppConfig';
import type { ReactNode } from 'react';

function createWrapper() {
  return ({ children }: { children: ReactNode }) => (
    <AppConfigProvider>{children}</AppConfigProvider>
  );
}

function makeFakeResponse(ok: boolean, data?: Record<string, unknown>): Response {
  return new Response(JSON.stringify(data ?? {}), {
    status: ok ? 200 : 500,
    headers: { 'content-type': 'application/json' },
  });
}

// A fresh Response per call: the provider also fetches /pricing, and a
// Response body can only be read once.
function mockFetchResponse(ok: boolean, data?: Record<string, unknown>) {
  return vi.spyOn(global, 'fetch').mockImplementation(() => Promise.resolve(makeFakeResponse(ok, data)));
}

const githubProvider = { name: 'github', display_name: 'GitHub', login_url: '/auth/github/login' };

describe('AppConfigContext', () => {
  beforeEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('defaults sharesEnabled to false before fetch resolves', () => {
    vi.spyOn(global, 'fetch').mockImplementation(() => new Promise(() => {}));

    const { result } = renderHook(() => useAppConfig(), {
      wrapper: createWrapper(),
    });

    expect(result.current.sharesEnabled).toBe(false);
  });

  it('sets sharesEnabled to true from server response', async () => {
    mockFetchResponse(true, {
      providers: [],
      features: { shares_enabled: true },
    });

    const { result } = renderHook(() => useAppConfig(), {
      wrapper: createWrapper(),
    });

    await waitFor(() => {
      expect(result.current.sharesEnabled).toBe(true);
    });
  });

  it('sets sharesEnabled to false when server reports disabled', async () => {
    mockFetchResponse(true, {
      providers: [],
      features: { shares_enabled: false },
    });

    const { result } = renderHook(() => useAppConfig(), {
      wrapper: createWrapper(),
    });

    await waitFor(() => {
      expect(result.current.sharesEnabled).toBe(false);
    });
  });

  it('defaults saasFooterEnabled to false before fetch resolves', () => {
    vi.spyOn(global, 'fetch').mockImplementation(() => new Promise(() => {}));

    const { result } = renderHook(() => useAppConfig(), {
      wrapper: createWrapper(),
    });

    expect(result.current.saasFooterEnabled).toBe(false);
  });

  it('sets saasFooterEnabled to true when server reports enabled', async () => {
    mockFetchResponse(true, {
      providers: [],
      features: { shares_enabled: true, saas_footer_enabled: true },
    });

    const { result } = renderHook(() => useAppConfig(), {
      wrapper: createWrapper(),
    });

    await waitFor(() => {
      expect(result.current.saasFooterEnabled).toBe(true);
    });
  });

  it('defaults saasFooterEnabled to false when features field is missing', async () => {
    mockFetchResponse(true, { providers: [] });

    const { result } = renderHook(() => useAppConfig(), {
      wrapper: createWrapper(),
    });

    await waitFor(() => {
      expect(global.fetch).toHaveBeenCalled();
    });

    expect(result.current.saasFooterEnabled).toBe(false);
  });

  it('reads supportEmail from server response', async () => {
    mockFetchResponse(true, {
      providers: [],
      features: { shares_enabled: true, saas_footer_enabled: true, support_email: 'help@example.com' },
    });

    const { result } = renderHook(() => useAppConfig(), {
      wrapper: createWrapper(),
    });

    await waitFor(() => {
      expect(result.current.supportEmail).toBe('help@example.com');
    });
  });

  it('defaults supportEmail to empty string before fetch resolves', () => {
    vi.spyOn(global, 'fetch').mockImplementation(() => new Promise(() => {}));

    const { result } = renderHook(() => useAppConfig(), {
      wrapper: createWrapper(),
    });

    expect(result.current.supportEmail).toBe('');
  });

  it('defaults supportEmail to empty string when features field is missing', async () => {
    mockFetchResponse(true, { providers: [] });

    const { result } = renderHook(() => useAppConfig(), {
      wrapper: createWrapper(),
    });

    await waitFor(() => {
      expect(global.fetch).toHaveBeenCalled();
    });

    expect(result.current.supportEmail).toBe('');
  });
});

describe('AppConfigContext authProviders + loaded (t9d8)', () => {
  beforeEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('is not loaded and has no providers before the config resolves', () => {
    vi.spyOn(global, 'fetch').mockImplementation(() => new Promise(() => {}));

    const { result } = renderHook(() => useAppConfig(), { wrapper: createWrapper() });

    expect(result.current.loaded).toBe(false);
    expect(result.current.authProviders).toEqual([]);
  });

  it('becomes loaded with the server providers after one /auth/config request', async () => {
    const fetchSpy = mockFetchResponse(true, { providers: [githubProvider], features: {} });

    const { result } = renderHook(() => useAppConfig(), { wrapper: createWrapper() });

    await waitFor(() => {
      expect(result.current.loaded).toBe(true);
    });
    expect(result.current.authProviders).toEqual([githubProvider]);
    const configCalls = fetchSpy.mock.calls.filter(([url]) => String(url).endsWith('/auth/config'));
    expect(configCalls).toHaveLength(1);
  });
});

// Test retry logic directly on the exported function (avoids fake timer + waitFor conflicts)
describe('fetchConfigWithRetry', () => {
  beforeEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('retries on fetch failure and defaults to false', async () => {
    vi.useFakeTimers();
    const fetchSpy = vi.spyOn(global, 'fetch').mockRejectedValue(new Error('Network error'));

    const promise = fetchConfigWithRetry();

    // Advance through retry delays: 1s, 2s (third attempt has no delay after it)
    await vi.advanceTimersByTimeAsync(1000);
    await vi.advanceTimersByTimeAsync(2000);

    const result = await promise;

    expect(fetchSpy).toHaveBeenCalledTimes(3);
    expect(result.saasFooterEnabled).toBe(false);
    expect(result.sharesEnabled).toBe(false);
    // Exhausted retries still count as loaded (with no providers) so the
    // login page renders its empty form instead of staying blank.
    expect(result.loaded).toBe(true);
    expect(result.authProviders).toEqual([]);
  });

  it('retries on non-ok response and defaults to false', async () => {
    vi.useFakeTimers();
    const fetchSpy = vi.spyOn(global, 'fetch').mockImplementation(() => Promise.resolve(makeFakeResponse(false)));

    const promise = fetchConfigWithRetry();

    await vi.advanceTimersByTimeAsync(1000);
    await vi.advanceTimersByTimeAsync(2000);

    const result = await promise;

    expect(fetchSpy).toHaveBeenCalledTimes(3);
    expect(result.saasFooterEnabled).toBe(false);
  });

  it('retries when the response fails schema validation', async () => {
    vi.useFakeTimers();
    const fetchSpy = vi
      .spyOn(global, 'fetch')
      .mockResolvedValueOnce(makeFakeResponse(true, { providers: [{ name: 'github' }] }))
      .mockResolvedValueOnce(makeFakeResponse(true, { providers: [githubProvider] }));

    const promise = fetchConfigWithRetry();
    await vi.advanceTimersByTimeAsync(1000);
    const result = await promise;

    expect(fetchSpy).toHaveBeenCalledTimes(2);
    expect(result.authProviders).toEqual([githubProvider]);
  });

  it('maps the version block to camelCase VersionInfo', async () => {
    vi.spyOn(global, 'fetch').mockResolvedValue(
      makeFakeResponse(true, {
        providers: [],
        version: {
          current: 'v1.0.0',
          latest: 'v1.1.0',
          latest_url: 'https://example.com/r',
          update_available: true,
          update_severity: 'recommended',
          update_check_disabled: false,
          update_check_failed: false,
        },
      }),
    );

    const result = await fetchConfigWithRetry();

    expect(result.version).toEqual({
      current: 'v1.0.0',
      latest: 'v1.1.0',
      latestUrl: 'https://example.com/r',
      updateAvailable: true,
      updateSeverity: 'recommended',
      updateCheckDisabled: false,
      updateCheckFailed: false,
    });
  });

  it('maps the server response to exactly the AppConfig fields', async () => {
    vi.spyOn(global, 'fetch').mockResolvedValue(
      makeFakeResponse(true, { providers: [], features: { saas_footer_enabled: true } }),
    );

    const result = await fetchConfigWithRetry();

    expect(Object.keys(result).sort()).toEqual([
      'authProviders',
      'loaded',
      'orgAnalyticsEnabled',
      'passwordAuthEnabled',
      'saasFooterEnabled',
      'sharesEnabled',
      'smartRecapEnabled',
      'supportEmail',
      'version',
    ]);
  });

  it('succeeds on retry after initial failure', async () => {
    vi.useFakeTimers();
    const fetchSpy = vi
      .spyOn(global, 'fetch')
      .mockRejectedValueOnce(new Error('Network error'))
      .mockResolvedValueOnce(
        makeFakeResponse(true, {
          providers: [],
          features: { shares_enabled: true, saas_footer_enabled: true },
        }),
      );

    const promise = fetchConfigWithRetry();

    // Advance past first retry delay (1s)
    await vi.advanceTimersByTimeAsync(1000);

    const result = await promise;

    expect(fetchSpy).toHaveBeenCalledTimes(2);
    expect(result.saasFooterEnabled).toBe(true);
  });
});
