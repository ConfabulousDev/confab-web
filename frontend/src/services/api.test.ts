import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import {
  APIError,
  NetworkError,
  AuthenticationError,
  adminAPI,
  analyticsAPI,
  apiErrorMessage,
  orgAnalyticsAPI,
  orgReposAPI,
  rangeParams,
  sessionsAPI,
  setList,
  trendsAPI,
} from './api';
import { READ_ONLY_EVENT } from '@/utils/demoIdentity';

describe('APIError', () => {
  it('should create APIError with correct properties', () => {
    const error = new APIError('Test error', 500, 'Internal Server Error', { detail: 'test' });

    expect(error.message).toBe('Test error');
    expect(error.status).toBe(500);
    expect(error.statusText).toBe('Internal Server Error');
    expect(error.data).toEqual({ detail: 'test' });
    expect(error.name).toBe('APIError');
  });

  it('should extract backend error message from data.error', () => {
    const error = new APIError('Request failed: Bad Request', 400, 'Bad Request', {
      error: 'Custom title exceeds maximum length of 255 bytes',
    });

    expect(error.message).toBe('Custom title exceeds maximum length of 255 bytes');
    expect(error.status).toBe(400);
    expect(error.data).toEqual({ error: 'Custom title exceeds maximum length of 255 bytes' });
  });

  it('should fallback to generic message when data.error is not present', () => {
    const error = new APIError('Request failed: Internal Server Error', 500, 'Internal Server Error', {
      details: 'something went wrong',
    });

    expect(error.message).toBe('Request failed: Internal Server Error');
  });

  it('should fallback to generic message when data is not an object', () => {
    const error = new APIError('Request failed: Bad Request', 400, 'Bad Request', 'plain text error');

    expect(error.message).toBe('Request failed: Bad Request');
  });
});

describe('NetworkError', () => {
  it('should create NetworkError with correct properties', () => {
    const error = new NetworkError('Network failed');

    expect(error.message).toBe('Network failed');
    expect(error.name).toBe('NetworkError');
  });
});

describe('AuthenticationError', () => {
  it('should create AuthenticationError with default message', () => {
    const error = new AuthenticationError();

    expect(error.message).toBe('Authentication required');
    expect(error.status).toBe(401);
    expect(error.statusText).toBe('Unauthorized');
    expect(error.name).toBe('AuthenticationError');
  });

  it('should create AuthenticationError with custom message', () => {
    const error = new AuthenticationError('Custom auth error');

    expect(error.message).toBe('Custom auth error');
    expect(error.status).toBe(401);
  });
});

// Minimal valid SessionAnalytics response for Zod validation
const validAnalyticsResponse = {
  computed_at: '2024-01-01T00:00:00Z',
  computed_lines: 100,
  cards: null,
};

// Minimal valid TrendsResponse for Zod validation
const validTrendsResponse = {
  computed_at: '2024-01-01T00:00:00Z',
  date_range: { start_date: '2024-01-01', end_date: '2024-01-02' },
  session_count: 5,
  repos_included: [],
  include_no_repo: true,
  providers_present: [],
  filter_options: { owners: [], repos: [] },
  cards: {
    overview: null,
    tokens: null,
    activity: null,
    tools: null,
    utilization: null,
    agents_and_skills: null,
    top_sessions: null,
  },
};

/** A real JSON Response (headers included, so it goes through APIClient.handleResponse). */
function jsonResponse(body: unknown, status = 200, statusText = 'OK'): Response {
  return new Response(JSON.stringify(body), {
    status,
    statusText,
    headers: { 'content-type': 'application/json' },
  });
}

/** A real plain-text Response. */
function textResponse(body: string, status: number, statusText: string): Response {
  return new Response(body, { status, statusText, headers: { 'content-type': 'text/plain' } });
}

/** A body-less Response (204 / 304 / 401). */
function emptyResponse(status: number, statusText = ''): Response {
  return new Response(null, { status, statusText });
}

/** Set up fetch spy and return the spy. Also mocks window.location. */
function setupFetchSpy() {
  const spy = vi.spyOn(global, 'fetch');
  Object.defineProperty(window, 'location', {
    writable: true,
    value: { href: '/dashboard' },
  });
  return spy;
}

describe('trendsAPI.get through APIClient', () => {
  let fetchSpy: ReturnType<typeof setupFetchSpy>;
  const originalLocation = window.location;

  beforeEach(() => {
    fetchSpy = setupFetchSpy();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    Object.defineProperty(window, 'location', {
      writable: true,
      value: originalLocation,
    });
  });

  it('includes credentials: include in fetch call', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validTrendsResponse));

    await trendsAPI.get();

    expect(fetchSpy).toHaveBeenCalledOnce();
    const call = fetchSpy.mock.calls[0];
    expect(call?.[1]?.credentials).toBe('include');
  });

  it('401 response throws AuthenticationError and redirects', async () => {
    fetchSpy.mockResolvedValue(emptyResponse(401, 'Unauthorized'));

    await expect(trendsAPI.get()).rejects.toThrow(AuthenticationError);
    expect(window.location.href).toBe('/');
  });

  it('non-ok response with JSON body throws APIError with parsed data', async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ error: 'server broke' }, 500, 'Internal Server Error'));

    try {
      await trendsAPI.get();
      expect.fail('should have thrown');
    } catch (err) {
      expect(err).toBeInstanceOf(APIError);
      const apiErr = err instanceof APIError ? err : undefined;
      expect(apiErr?.status).toBe(500);
      expect(apiErr?.data).toEqual({ error: 'server broke' });
      expect(apiErr?.message).toBe('server broke');
    }
  });

  it('non-ok response with text body throws APIError with text data', async () => {
    fetchSpy.mockResolvedValue(textResponse('upstream timeout', 502, 'Bad Gateway'));

    try {
      await trendsAPI.get();
      expect.fail('should have thrown');
    } catch (err) {
      expect(err).toBeInstanceOf(APIError);
      const apiErr = err instanceof APIError ? err : undefined;
      expect(apiErr?.status).toBe(502);
      expect(apiErr?.data).toBe('upstream timeout');
    }
  });
});

describe('analyticsAPI.regenerateSmartRecap', () => {
  let fetchSpy: ReturnType<typeof setupFetchSpy>;

  beforeEach(() => {
    fetchSpy = setupFetchSpy();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('sends POST to correct endpoint', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validAnalyticsResponse));

    await analyticsAPI.regenerateSmartRecap('session-123');

    expect(fetchSpy).toHaveBeenCalledOnce();
    const call = fetchSpy.mock.calls[0];
    expect(call?.[0]).toBe('/api/v1/sessions/session-123/analytics/smart-recap/regenerate');
    expect(call?.[1]?.method).toBe('POST');
  });

  it('returns validated SessionAnalytics', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validAnalyticsResponse));

    const result = await analyticsAPI.regenerateSmartRecap('session-123');
    expect(result.computed_at).toBe('2024-01-01T00:00:00Z');
    expect(result.computed_lines).toBe(100);
  });
});

describe('adminAPI body-less mutations set Content-Type', () => {
  let fetchSpy: ReturnType<typeof setupFetchSpy>;

  beforeEach(() => {
    fetchSpy = setupFetchSpy();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  /** Read the Content-Type header off a fetch RequestInit, regardless of how it was set. */
  function contentTypeOf(init: RequestInit | undefined): string | null {
    return new Headers(init?.headers).get('Content-Type');
  }

  // Regression: the backend validateContentType middleware returns 415
  // "Content-Type header required" for any POST/PUT/PATCH without a Content-Type.
  // grant-admin (and the other admin action endpoints) carry no body, so the
  // header must still be defaulted or the request fails before reaching the handler.
  it('grantAdmin sends application/json even with no body', async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ id: 7, is_admin: true }));

    await adminAPI.grantAdmin(7);

    expect(fetchSpy).toHaveBeenCalledOnce();
    const call = fetchSpy.mock.calls[0];
    expect(call?.[0]).toBe('/api/v1/admin/users/7/grant-admin');
    expect(call?.[1]?.method).toBe('POST');
    expect(contentTypeOf(call?.[1])).toBe('application/json');
  });

  it('revokeAdmin sends application/json even with no body', async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ id: 7, is_admin: false }));

    await adminAPI.revokeAdmin(7);

    const call = fetchSpy.mock.calls[0];
    expect(contentTypeOf(call?.[1])).toBe('application/json');
  });
});

describe('trendsAPI.get', () => {
  let fetchSpy: ReturnType<typeof setupFetchSpy>;

  beforeEach(() => {
    fetchSpy = setupFetchSpy();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('no params: URL has only tz_offset', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validTrendsResponse));

    await trendsAPI.get();

    const url = String(fetchSpy.mock.calls[0]?.[0] ?? '');
    const parsed = new URL(url, 'http://localhost');
    expect(parsed.pathname).toBe('/api/v1/trends');
    expect(parsed.searchParams.has('tz_offset')).toBe(true);
    expect(parsed.searchParams.has('start_ts')).toBe(false);
    expect(parsed.searchParams.has('end_ts')).toBe(false);
  });

  it('with startDate/endDate: converts to epoch, endDate adds 86400', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validTrendsResponse));

    await trendsAPI.get({ startDate: '2024-01-15', endDate: '2024-01-20' });

    const url = String(fetchSpy.mock.calls[0]?.[0] ?? '');
    const parsed = new URL(url, 'http://localhost');

    const startTs = Number(parsed.searchParams.get('start_ts'));
    const endTs = Number(parsed.searchParams.get('end_ts'));

    // startDate: 2024-01-15 at local midnight
    const expectedStart = Math.floor(new Date(2024, 0, 15).getTime() / 1000);
    expect(startTs).toBe(expectedStart);

    // endDate: 2024-01-20 at local midnight + 86400 (exclusive end)
    const expectedEnd = Math.floor(new Date(2024, 0, 20).getTime() / 1000) + 86400;
    expect(endTs).toBe(expectedEnd);
  });

  it('with repos: joins with commas', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validTrendsResponse));

    await trendsAPI.get({ repos: ['repo-a', 'repo-b'] });

    const url = String(fetchSpy.mock.calls[0]?.[0] ?? '');
    const parsed = new URL(url, 'http://localhost');
    expect(parsed.searchParams.get('repos')).toBe('repo-a,repo-b');
  });

  it('with includeNoRepo: sets param', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validTrendsResponse));

    await trendsAPI.get({ includeNoRepo: true });

    const url = String(fetchSpy.mock.calls[0]?.[0] ?? '');
    const parsed = new URL(url, 'http://localhost');
    expect(parsed.searchParams.get('include_no_repo')).toBe('true');
  });

  it('empty repos array is not included', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validTrendsResponse));

    await trendsAPI.get({ repos: [] });

    const url = String(fetchSpy.mock.calls[0]?.[0] ?? '');
    const parsed = new URL(url, 'http://localhost');
    expect(parsed.searchParams.has('repos')).toBe(false);
  });

  // CF-424: providers serializes to the singular `?provider=` wire key.
  it('with providers: serializes to singular ?provider= key, comma-joined', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validTrendsResponse));

    await trendsAPI.get({ providers: ['claude-code', 'codex'] });

    const url = String(fetchSpy.mock.calls[0]?.[0] ?? '');
    const parsed = new URL(url, 'http://localhost');
    expect(parsed.searchParams.get('provider')).toBe('claude-code,codex');
    expect(parsed.searchParams.has('providers')).toBe(false);
  });

  it('empty providers array is not included', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validTrendsResponse));

    await trendsAPI.get({ providers: [] });

    const url = String(fetchSpy.mock.calls[0]?.[0] ?? '');
    const parsed = new URL(url, 'http://localhost');
    expect(parsed.searchParams.has('provider')).toBe(false);
  });
});

// CF-495: owner filter serialization for trendsAPI.get.
describe('trendsAPI.get owner serialization', () => {
  let fetchSpy: ReturnType<typeof setupFetchSpy>;

  beforeEach(() => {
    fetchSpy = setupFetchSpy();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  // Owners serializes to the singular `?owner=` wire key, comma-joined,
  // matching the Sessions list endpoint convention (CF-393).
  it('with owners: serializes to singular ?owner= key, comma-joined', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validTrendsResponse));

    await trendsAPI.get({ owners: ['alice@example.com', 'bob@example.com'] });

    const url = String(fetchSpy.mock.calls[0]?.[0] ?? '');
    const parsed = new URL(url, 'http://localhost');
    expect(parsed.searchParams.get('owner')).toBe('alice@example.com,bob@example.com');
    expect(parsed.searchParams.has('owners')).toBe(false);
  });

  it('empty owners array drops the parameter entirely', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validTrendsResponse));

    await trendsAPI.get({ owners: [] });

    const url = String(fetchSpy.mock.calls[0]?.[0] ?? '');
    const parsed = new URL(url, 'http://localhost');
    expect(parsed.searchParams.has('owner')).toBe(false);
  });
});

describe('APIClient error mapping on formerly hand-rolled paths', () => {
  let fetchSpy: ReturnType<typeof setupFetchSpy>;

  beforeEach(() => {
    fetchSpy = setupFetchSpy();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('trends: a dropped connection (TypeError) becomes a NetworkError', async () => {
    fetchSpy.mockRejectedValue(new TypeError('Failed to fetch'));
    await expect(trendsAPI.get()).rejects.toThrow(NetworkError);
  });

  it('org analytics: a dropped connection (TypeError) becomes a NetworkError', async () => {
    fetchSpy.mockRejectedValue(new TypeError('Failed to fetch'));
    await expect(orgAnalyticsAPI.get()).rejects.toThrow(NetworkError);
  });

  it('org repos: goes through APIClient with credentials and the date range', async () => {
    fetchSpy.mockResolvedValue(
      jsonResponse({ computed_at: 'x', date_range: { start_date: 'a', end_date: 'b' }, repos: ['o/r'] }),
    );
    const res = await orgReposAPI.get({ startDate: '2024-01-15' });
    expect(res.repos).toEqual(['o/r']);
    const [url, init] = fetchSpy.mock.calls[0] ?? [];
    const parsed = new URL(String(url), 'http://localhost');
    expect(parsed.pathname).toBe('/api/v1/org/repos');
    expect(parsed.searchParams.get('start_ts')).toBe(String(Math.floor(new Date(2024, 0, 15).getTime() / 1000)));
    expect(init?.credentials).toBe('include');
  });
});

describe('analyticsAPI.get', () => {
  let fetchSpy: ReturnType<typeof setupFetchSpy>;
  const originalLocation = window.location;

  beforeEach(() => {
    fetchSpy = setupFetchSpy();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    Object.defineProperty(window, 'location', { writable: true, value: originalLocation });
  });

  it('returns null on 304 Not Modified', async () => {
    fetchSpy.mockResolvedValue(emptyResponse(304, 'Not Modified'));
    await expect(analyticsAPI.get('s1', 42)).resolves.toBeNull();
  });

  it('returns the validated analytics on 200', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validAnalyticsResponse));
    const res = await analyticsAPI.get('s1', 42);
    expect(res?.computed_lines).toBe(100);
  });

  it('sends as_of_line and keeps the browser cache when a line count is given', async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validAnalyticsResponse));
    await analyticsAPI.get('s1', 42);
    const [url, init] = fetchSpy.mock.calls[0] ?? [];
    expect(url).toBe('/api/v1/sessions/s1/analytics?as_of_line=42');
    expect(init?.cache).toBeUndefined();
    expect(init?.credentials).toBe('include');
  });

  it("sends cache: 'no-store' when there is no as_of_line", async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validAnalyticsResponse));
    await analyticsAPI.get('s1');
    const [url, init] = fetchSpy.mock.calls[0] ?? [];
    expect(url).toBe('/api/v1/sessions/s1/analytics');
    expect(init?.cache).toBe('no-store');
  });

  it("treats as_of_line 0 as absent (no param, cache: 'no-store')", async () => {
    fetchSpy.mockResolvedValue(jsonResponse(validAnalyticsResponse));
    await analyticsAPI.get('s1', 0);
    const [url, init] = fetchSpy.mock.calls[0] ?? [];
    expect(url).toBe('/api/v1/sessions/s1/analytics');
    expect(init?.cache).toBe('no-store');
  });

  it('401 throws AuthenticationError and redirects', async () => {
    fetchSpy.mockResolvedValue(emptyResponse(401, 'Unauthorized'));
    await expect(analyticsAPI.get('s1')).rejects.toThrow(AuthenticationError);
    expect(window.location.href).toBe('/');
  });

  it('a non-304 error still throws APIError', async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ error: 'nope' }, 404, 'Not Found'));
    await expect(analyticsAPI.get('s1', 3)).rejects.toThrow(APIError);
  });
});

describe('sessionsAPI.delete', () => {
  let fetchSpy: ReturnType<typeof setupFetchSpy>;

  beforeEach(() => {
    fetchSpy = setupFetchSpy();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('sends DELETE with credentials and no body', async () => {
    fetchSpy.mockResolvedValue(emptyResponse(204, 'No Content'));
    await sessionsAPI.delete('abc');
    const [url, init] = fetchSpy.mock.calls[0] ?? [];
    expect(url).toBe('/api/v1/sessions/abc');
    expect(init?.method).toBe('DELETE');
    expect(init?.credentials).toBe('include');
    expect(init?.body).toBeUndefined();
  });

  it('a 403 read_only_user fires the read-only demo toast and throws APIError', async () => {
    const onReadOnly = vi.fn();
    window.addEventListener(READ_ONLY_EVENT, onReadOnly);
    fetchSpy.mockResolvedValue(jsonResponse({ error: 'read_only_user' }, 403, 'Forbidden'));
    try {
      await expect(sessionsAPI.delete('abc')).rejects.toThrow(APIError);
      expect(onReadOnly).toHaveBeenCalledOnce();
    } finally {
      window.removeEventListener(READ_ONLY_EVENT, onReadOnly);
    }
  });

  it('a 401 throws AuthenticationError without redirecting (D1: inline error)', async () => {
    fetchSpy.mockResolvedValue(emptyResponse(401, 'Unauthorized'));
    await expect(sessionsAPI.delete('abc')).rejects.toThrow(AuthenticationError);
    expect(window.location.href).toBe('/dashboard');
  });
});

describe('sessionsAPI.list', () => {
  let fetchSpy: ReturnType<typeof setupFetchSpy>;
  const emptyList = {
    sessions: [],
    has_more: false,
    next_cursor: '',
    page_size: 50,
    filter_options: { repos: [], branches: [], owners: [], providers: [] },
  };
  const noFilters = { repos: [], branches: [], owners: [], providers: [], query: '' };

  beforeEach(() => {
    fetchSpy = setupFetchSpy();
    fetchSpy.mockImplementation(() => Promise.resolve(jsonResponse(emptyList)));
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  function requestedURL(): URL {
    return new URL(String(fetchSpy.mock.calls[0]?.[0] ?? ''), 'http://localhost');
  }

  it('empty filters and no cursor: bare /sessions with no query string', async () => {
    await sessionsAPI.list(noFilters);
    expect(fetchSpy.mock.calls[0]?.[0]).toBe('/api/v1/sessions');
  });

  it('serializes every filter to its singular comma-joined wire key', async () => {
    await sessionsAPI.list(
      {
        repos: ['a/b', 'c/d'],
        branches: ['main'],
        owners: ['x@example.com'],
        providers: ['claude-code', 'codex'],
        query: 'hello world',
        scope: 'all',
      },
      'cur-1',
    );
    const p = requestedURL().searchParams;
    expect(p.get('repo')).toBe('a/b,c/d');
    expect(p.get('branch')).toBe('main');
    expect(p.get('owner')).toBe('x@example.com');
    expect(p.get('provider')).toBe('claude-code,codex');
    expect(p.get('q')).toBe('hello world');
    expect(p.get('scope')).toBe('all');
    expect(p.get('cursor')).toBe('cur-1');
  });

  it('omits empty lists, an empty query, the default scope and an empty cursor', async () => {
    await sessionsAPI.list({ ...noFilters, repos: ['a/b'], scope: '' }, '');
    const p = requestedURL().searchParams;
    expect([...p.keys()]).toEqual(['repo']);
  });

  it('forwards an abort signal to fetch', async () => {
    const controller = new AbortController();
    await sessionsAPI.list(noFilters, '', { signal: controller.signal });
    expect(fetchSpy.mock.calls[0]?.[1]?.signal).toBe(controller.signal);
  });
});

describe('rangeParams', () => {
  it('always sets tz_offset; no dates means no start_ts/end_ts', () => {
    const sp = new URLSearchParams();
    rangeParams(sp, {});
    expect(sp.get('tz_offset')).toBe(String(new Date().getTimezoneOffset()));
    expect(sp.has('start_ts')).toBe(false);
    expect(sp.has('end_ts')).toBe(false);
  });

  it('start_ts is local midnight of startDate; end_ts is exclusive (+1 day)', () => {
    const sp = new URLSearchParams();
    rangeParams(sp, { startDate: '2024-03-01', endDate: '2024-03-31' });
    expect(sp.get('start_ts')).toBe(String(Math.floor(new Date(2024, 2, 1).getTime() / 1000)));
    expect(sp.get('end_ts')).toBe(String(Math.floor(new Date(2024, 2, 31).getTime() / 1000) + 86400));
  });

  it('only an endDate sets end_ts without start_ts', () => {
    const sp = new URLSearchParams();
    rangeParams(sp, { endDate: '2024-03-31' });
    expect(sp.has('start_ts')).toBe(false);
    expect(sp.has('end_ts')).toBe(true);
  });
});

describe('setList', () => {
  it.each([
    { arr: ['a'], expected: 'a' },
    { arr: ['a', 'b', 'c'], expected: 'a,b,c' },
  ])('sets $arr comma-joined', ({ arr, expected }) => {
    const sp = new URLSearchParams();
    setList(sp, 'k', arr);
    expect(sp.get('k')).toBe(expected);
  });

  it.each([{ arr: [] }, { arr: undefined }])('leaves the key out for $arr', ({ arr }) => {
    const sp = new URLSearchParams();
    setList(sp, 'k', arr);
    expect(sp.has('k')).toBe(false);
  });
});

describe('apiErrorMessage', () => {
  it('returns the backend message of an APIError', () => {
    expect(apiErrorMessage(new APIError('x', 400, 'Bad Request', { error: 'bad input' }), 'fallback')).toBe('bad input');
  });

  it('returns the AuthenticationError message (an APIError subclass)', () => {
    expect(apiErrorMessage(new AuthenticationError(), 'fallback')).toBe('Authentication required');
  });

  it.each([new NetworkError('offline'), new Error('boom'), 'string', undefined, null])(
    'returns the fallback for a non-APIError (%s)',
    (err) => {
      expect(apiErrorMessage(err, 'fallback')).toBe('fallback');
    },
  );
});
