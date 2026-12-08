// Centralized API client with error handling, interceptors, and Zod validation.
// Every backend call goes through APIClient and every JSON response is validated
// with a Zod schema. The one documented exception is the client-error telemetry
// reporter (services/transcriptErrorReporting.ts); see services/README.md.
import { z } from 'zod';
import { shouldSkip401Redirect } from '@/utils/sessionErrors';
import { notifyReadOnlyDemo } from '@/utils/demoIdentity';
import {
  SessionDetailSchema,
  SessionListResponseSchema,
  SessionShareListSchema,
  APIKeyListSchema,
  CreateAPIKeyResponseSchema,
  CreateShareResponseSchema,
  UserSchema,
  GitHubLinkSchema,
  GitHubLinksResponseSchema,
  SessionAnalyticsSchema,
  AuthConfigSchema,
  PricingResponseSchema,
  TrendsResponseSchema,
  OrgAnalyticsResponseSchema,
  OrgReposResponseSchema,
  AdminUserListResponseSchema,
  AdminChangeResponseSchema,
  CreateAdminUserResponseSchema,
  StatusChangeResponseSchema,
  AdminSystemSharesResponseSchema,
  CreateSystemShareResponseSchema,
  SmartRecapPromptResponseSchema,
  SmartRecapPromptDefaultResponseSchema,
  SetSmartRecapPromptResponseSchema,
  DeleteSmartRecapPromptResponseSchema,
  RegenerateCountResponseSchema,
  RegenerateAllResponseSchema,
  InvalidateCardsResponseSchema,
  CardInvalidationsListResponseSchema,
  CardTypesResponseSchema,
  UnpricedModelsResponseSchema,
  ProviderShareResponseSchema,
  SessionPointsResponseSchema,
  PrecomputeFailuresResponseSchema,
  ReleasePrecomputeFailuresResponseSchema,
  validateResponse,
  APIValidationError,
  type SessionDetail,
  type SessionShare,
  type APIKey,
  type CreateAPIKeyResponse,
  type CreateShareResponse,
  type User,
  type GitHubLink,
  type GitHubLinksResponse,
  type SessionAnalytics,
  type SessionListResponse,
  type AuthConfig,
  type PricingResponse,
  type TrendsResponse,
  type OrgAnalyticsResponse,
  type OrgReposResponse,
  type AdminUserListResponse,
  type CreateAdminUserResponse,
  type StatusChangeResponse,
  type AdminChangeResponse,
  type AdminSystemSharesResponse,
  type CreateSystemShareResponse,
  type SmartRecapPromptResponse,
  type SmartRecapPromptDefaultResponse,
  type SetSmartRecapPromptResponse,
  type DeleteSmartRecapPromptResponse,
  type RegenerateCountResponse,
  type RegenerateAllResponse,
  type InvalidateCardsRequest,
  type CardTypesResponse,
  type InvalidateCardsResponse,
  type CardInvalidationsListResponse,
  type UnpricedModelsResponse,
  type ProviderShareResponse,
  type SessionPointsResponse,
  type PrecomputeFailuresResponse,
  type ReleasePrecomputeFailuresResponse,
} from '@/schemas/api';

// Re-export types for consumers
export type { GitHubLink, SessionAnalytics } from '@/schemas/api';
// Re-export the validation error class so error-surfacing UI can use instanceof
// to distinguish a client-side schema mismatch from an HTTP failure (cd3z).
export { APIValidationError };

/**
 * Handles authentication failures by redirecting to home.
 * Call this when a 401 response is received.
 */
function handleAuthFailure(): void {
  window.location.href = '/';
}

export class APIError extends Error {
  status: number;
  statusText: string;
  data?: unknown;

  constructor(message: string, status: number, statusText: string, data?: unknown) {
    // Extract backend error message if available (format: {"error": "message"})
    const backendMessage = extractErrorMessage(data);
    super(backendMessage || message);
    this.name = 'APIError';
    this.status = status;
    this.statusText = statusText;
    this.data = data;
  }
}

/**
 * Type guard for backend error response format.
 */
function isErrorResponse(data: unknown): data is { error: string } {
  return (
    data !== null &&
    typeof data === 'object' &&
    'error' in data &&
    typeof data.error === 'string'
  );
}

/**
 * Extract error message from backend response data.
 * Backend returns errors as {"error": "message"}.
 */
function extractErrorMessage(data: unknown): string | null {
  if (isErrorResponse(data)) {
    return data.error;
  }
  return null;
}

/**
 * Read an error response body, attempting to parse as JSON.
 * Reads body as text first to avoid the "body stream already read" bug
 * that occurs when response.json() fails and response.text() is attempted.
 */
async function parseErrorBody(response: Response): Promise<unknown> {
  const text = await response.text();
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
}

/**
 * Type guard for the CF-483 read-only structured error body.
 */
function isReadOnlyUserError(data: unknown): boolean {
  return isErrorResponse(data) && data.error === 'read_only_user';
}

/**
 * Read an error response and throw an APIError.
 * Shared by all fetch paths to ensure consistent error handling.
 *
 * CF-483: when the body matches the documented read_only_user shape,
 * dispatch the toast event before throwing so the user sees a "read-only
 * demo" toast in addition to whatever the call-site does with the error.
 */
async function throwResponseError(response: Response): Promise<never> {
  const errorData = await parseErrorBody(response);
  if (response.status === 403 && isReadOnlyUserError(errorData)) {
    notifyReadOnlyDemo();
  }
  throw new APIError(
    `Request failed: ${response.statusText}`,
    response.status,
    response.statusText,
    errorData,
  );
}

export class NetworkError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'NetworkError';
  }
}

export class AuthenticationError extends APIError {
  constructor(message = 'Authentication required') {
    super(message, 401, 'Unauthorized');
    this.name = 'AuthenticationError';
  }
}

/**
 * The message to show for a failed call: the backend's message for an
 * APIError (incl. AuthenticationError), else the caller's fallback.
 */
export function apiErrorMessage(err: unknown, fallback: string): string {
  return err instanceof APIError ? err.message : fallback;
}

/** requestRaw's result for a 304 when the caller opted into it. */
const NOT_MODIFIED: unique symbol = Symbol('not-modified');

interface RequestOptions extends Omit<RequestInit, 'body'> {
  skipAuth?: boolean;
  body?: unknown;
}

class APIClient {
  private baseURL: string;

  constructor(baseURL = '/api/v1') {
    this.baseURL = baseURL;
  }

  private async handleResponse(
    response: Response,
    endpoint: string,
    allowNotModified: boolean,
  ): Promise<unknown> {
    // 304 is not `ok`, so it must be caught before the error path.
    if (allowNotModified && response.status === 304) {
      return NOT_MODIFIED;
    }

    // Handle authentication errors
    if (response.status === 401) {
      // Some endpoints handle 401 gracefully (e.g., showing login prompt)
      if (!shouldSkip401Redirect(endpoint)) {
        handleAuthFailure();
      }
      throw new AuthenticationError();
    }

    // Handle other HTTP errors
    if (!response.ok) {
      await throwResponseError(response);
    }

    // Handle empty responses
    const contentType = response.headers.get('content-type');
    if (!contentType) {
      return undefined;
    }

    // Parse JSON responses
    if (contentType.includes('application/json')) {
      return response.json();
    }

    // Return text for other content types
    return response.text();
  }

  /**
   * Make an HTTP request and return the raw response.
   * Callers must validate/narrow the response type.
   */
  private async requestRaw(
    endpoint: string,
    options: RequestOptions = {},
    allowNotModified = false,
  ): Promise<unknown> {
    const { skipAuth, body: requestBody, ...fetchOptions } = options;

    const url = endpoint.startsWith('http') ? endpoint : `${this.baseURL}${endpoint}`;

    const headers = new Headers(fetchOptions.headers);

    // Add JSON content type and stringify if body is an object
    let body: BodyInit | undefined;
    if (requestBody !== undefined && requestBody !== null && typeof requestBody === 'object') {
      headers.set('Content-Type', 'application/json');
      body = JSON.stringify(requestBody);
    } else if (typeof requestBody === 'string') {
      body = requestBody;
    }

    // The backend's validateContentType middleware rejects every POST/PUT/PATCH
    // without a Content-Type (415). Body-less action endpoints (e.g. grant-admin,
    // activate, regenerate-all) would otherwise fail, so default the header for
    // all mutating methods.
    const method = (fetchOptions.method ?? 'GET').toUpperCase();
    const isMutating = method === 'POST' || method === 'PUT' || method === 'PATCH';
    if (isMutating && !headers.has('Content-Type')) {
      headers.set('Content-Type', 'application/json');
    }

    const config: RequestInit = {
      ...fetchOptions,
      headers,
      body,
      credentials: skipAuth ? 'omit' : 'include',
    };

    try {
      const response = await fetch(url, config);
      return this.handleResponse(response, endpoint, allowNotModified);
    } catch (error) {
      if (error instanceof APIError || error instanceof AuthenticationError) {
        throw error;
      }

      // Network or other errors
      if (error instanceof TypeError) {
        throw new NetworkError('Network request failed. Please check your connection.');
      }

      throw error;
    }
  }

  /**
   * DELETE request that returns void
   */
  async deleteVoid(endpoint: string, options?: RequestOptions): Promise<void> {
    await this.requestRaw(endpoint, { ...options, method: 'DELETE' });
  }

  /**
   * GET request that returns string (for file content, etc.)
   */
  async getString(endpoint: string, options?: RequestOptions): Promise<string> {
    const result = await this.requestRaw(endpoint, { ...options, method: 'GET' });
    if (typeof result !== 'string') {
      throw new Error(`Expected string response from ${endpoint}`);
    }
    return result;
  }

  /**
   * Make a validated GET request
   * @param endpoint - API endpoint
   * @param schema - Zod schema to validate response
   */
  async getValidated<T>(endpoint: string, schema: z.ZodType<T>, options?: RequestOptions): Promise<T> {
    const data = await this.requestRaw(endpoint, { ...options, method: 'GET' });
    return validateResponse(schema, data, endpoint);
  }

  /**
   * Validated GET for a conditional endpoint: resolves null on 304 Not Modified.
   * @param endpoint - API endpoint
   * @param schema - Zod schema to validate a 200 response
   */
  async getValidatedIfModified<T>(
    endpoint: string,
    schema: z.ZodType<T>,
    options?: RequestOptions,
  ): Promise<T | null> {
    const data = await this.requestRaw(endpoint, { ...options, method: 'GET' }, true);
    if (data === NOT_MODIFIED) return null;
    return validateResponse(schema, data, endpoint);
  }

  /**
   * Make a validated POST request
   * @param endpoint - API endpoint
   * @param schema - Zod schema to validate response
   * @param data - Request body
   */
  async postValidated<T>(
    endpoint: string,
    schema: z.ZodType<T>,
    data?: unknown,
    options?: RequestOptions
  ): Promise<T> {
    const response = await this.requestRaw(endpoint, {
      ...options,
      method: 'POST',
      body: data,
    });
    return validateResponse(schema, response, endpoint);
  }

  /**
   * Make a validated PATCH request
   * @param endpoint - API endpoint
   * @param schema - Zod schema to validate response
   * @param data - Request body
   */
  async patchValidated<T>(
    endpoint: string,
    schema: z.ZodType<T>,
    data?: unknown,
    options?: RequestOptions
  ): Promise<T> {
    const response = await this.requestRaw(endpoint, {
      ...options,
      method: 'PATCH',
      body: data,
    });
    return validateResponse(schema, response, endpoint);
  }

  /**
   * Make a validated PUT request
   * @param endpoint - API endpoint
   * @param schema - Zod schema to validate response
   * @param data - Request body
   */
  async putValidated<T>(
    endpoint: string,
    schema: z.ZodType<T>,
    data?: unknown,
    options?: RequestOptions
  ): Promise<T> {
    const response = await this.requestRaw(endpoint, {
      ...options,
      method: 'PUT',
      body: data,
    });
    return validateResponse(schema, response, endpoint);
  }

  /**
   * Make a validated DELETE request
   * @param endpoint - API endpoint
   * @param schema - Zod schema to validate response
   */
  async deleteValidated<T>(
    endpoint: string,
    schema: z.ZodType<T>,
    options?: RequestOptions
  ): Promise<T> {
    const response = await this.requestRaw(endpoint, {
      ...options,
      method: 'DELETE',
    });
    return validateResponse(schema, response, endpoint);
  }

}

// Singleton instance
const api = new APIClient();

// Export validated API methods for common endpoints
// All responses are validated with Zod schemas at runtime

/** Set `key` to the comma-joined list; leave it out when the list is empty. */
export function setList(sp: URLSearchParams, key: string, values: readonly string[] | undefined): void {
  if (values && values.length > 0) sp.set(key, values.join(','));
}

/** Append `?query` (or nothing) to an endpoint. */
function withQuery(endpoint: string, sp: URLSearchParams): string {
  const qs = sp.toString();
  return qs ? `${endpoint}?${qs}` : endpoint;
}

/**
 * Session-list filters as the API needs them. Structurally satisfied by the
 * hooks' SessionFilters, so services does not import from hooks.
 */
interface SessionListQuery {
  repos: readonly string[];
  branches: readonly string[];
  owners: readonly string[];
  providers: readonly string[];
  query: string;
  /** xtrf: 'all' = admin "All sessions" scope; '' / omitted = mine & shared. */
  scope?: string;
}

export const sessionsAPI = {
  /**
   * One page of the session list. Filters serialize to the singular,
   * comma-joined wire keys (`repo`, `branch`, `owner`, `provider`).
   */
  list: (
    filters: SessionListQuery,
    cursor = '',
    opts: { signal?: AbortSignal } = {},
  ): Promise<SessionListResponse> => {
    const sp = new URLSearchParams();
    setList(sp, 'repo', filters.repos);
    setList(sp, 'branch', filters.branches);
    setList(sp, 'owner', filters.owners);
    setList(sp, 'provider', filters.providers);
    if (filters.query) sp.set('q', filters.query);
    if (filters.scope) sp.set('scope', filters.scope);
    if (cursor) sp.set('cursor', cursor);
    return api.getValidated(withQuery('/sessions', sp), SessionListResponseSchema, { signal: opts.signal });
  },

  get: (sessionId: string): Promise<SessionDetail> =>
    api.getValidated(`/sessions/${sessionId}`, SessionDetailSchema),

  /**
   * Update the custom title for a session.
   * Pass null to clear the custom title and revert to auto-derived title.
   * @param sessionId - The session UUID
   * @param customTitle - The new title (max 255 chars) or null to clear
   */
  updateTitle: (sessionId: string, customTitle: string | null): Promise<SessionDetail> =>
    api.patchValidated(`/sessions/${sessionId}/title`, SessionDetailSchema, { custom_title: customTitle }),

  getShares: (sessionId: string): Promise<SessionShare[]> =>
    api.getValidated(`/sessions/${sessionId}/shares`, SessionShareListSchema),

  createShare: (
    sessionId: string,
    data: {
      is_public: boolean;
      recipients?: string[];
      expires_in_days?: number | null;
    }
  ): Promise<CreateShareResponse> =>
    api.postValidated(`/sessions/${sessionId}/share`, CreateShareResponseSchema, data),

  revokeShare: (shareId: number): Promise<void> => api.deleteVoid(`/shares/${shareId}`),

  /** Delete a session (owner only; read-only demo users get the CF-483 toast). */
  delete: (sessionId: string): Promise<void> => api.deleteVoid(`/sessions/${sessionId}`),
};

export const authAPI = {
  me: (): Promise<User> => api.getValidated('/me', UserSchema),

  /** Public: enabled login providers, feature flags and version info. */
  config: (): Promise<AuthConfig> => api.getValidated('/auth/config', AuthConfigSchema),
};

export const pricingAPI = {
  /** Public: the effective model price table (installed at bootstrap by fetchPricing). */
  get: (): Promise<PricingResponse> => api.getValidated('/pricing', PricingResponseSchema),
};

/**
 * Sync file API - access file content via sync API.
 * Uses canonical session endpoint which handles all access types
 * (owner, recipient share, system share, public share).
 */
export const syncFilesAPI = {
  /**
   * Get file content for a session.
   * Works for all access types - the backend determines access based on
   * session ownership, share status, and user authentication.
   * @param sessionId - The session UUID
   * @param fileName - Name of the file (e.g., "transcript.jsonl")
   * @param lineOffset - Optional: Return only lines after this line number (for incremental fetching)
   */
  getContent: (sessionId: string, fileName: string, lineOffset?: number): Promise<string> => {
    let url = `/sessions/${encodeURIComponent(sessionId)}/sync/file?file_name=${encodeURIComponent(fileName)}`;
    if (lineOffset !== undefined && lineOffset > 0) {
      url += `&line_offset=${lineOffset}`;
    }
    return api.getString(url);
  },
};

export const keysAPI = {
  list: (): Promise<APIKey[]> => api.getValidated('/keys', APIKeyListSchema),

  create: (name: string): Promise<CreateAPIKeyResponse> =>
    api.postValidated('/keys', CreateAPIKeyResponseSchema, { name }),

  delete: (keyId: number): Promise<void> => api.deleteVoid(`/keys/${keyId}`),
};

export const sharesAPI = {
  list: (): Promise<SessionShare[]> => api.getValidated('/shares', SessionShareListSchema),
};

export const githubLinksAPI = {
  /**
   * List GitHub links for a session.
   * Works for any user with session access (owner, shared, public).
   */
  list: (sessionId: string): Promise<GitHubLinksResponse> =>
    api.getValidated(`/sessions/${sessionId}/github-links`, GitHubLinksResponseSchema),

  /**
   * Create a new GitHub link for a session.
   * Requires session ownership.
   */
  create: (
    sessionId: string,
    data: {
      url: string;
      title?: string;
      source: 'cli_hook' | 'manual';
    }
  ): Promise<GitHubLink> =>
    api.postValidated(`/sessions/${sessionId}/github-links`, GitHubLinkSchema, data),

  /**
   * Delete a GitHub link.
   * Requires session ownership.
   */
  delete: (sessionId: string, linkId: number): Promise<void> =>
    api.deleteVoid(`/sessions/${sessionId}/github-links/${linkId}`),
};

export const analyticsAPI = {
  /**
   * Get analytics for a session with conditional request support.
   * Works for any user with session access (owner, shared, public).
   * Analytics are cached on the backend and recomputed when stale.
   *
   * @param sessionId - The session UUID
   * @param asOfLine - Optional line count client already has analytics for.
   *                   If provided and >= current line count, returns null (304 Not Modified).
   * @returns SessionAnalytics or null if no new data available
   */
  get: (sessionId: string, asOfLine?: number): Promise<SessionAnalytics | null> => {
    const hasAsOfLine = asOfLine !== undefined && asOfLine > 0;
    const url = `/sessions/${sessionId}/analytics${hasAsOfLine ? `?as_of_line=${asOfLine}` : ''}`;
    // Without as_of_line, bypass the browser cache (e.g. during Smart Recap
    // generation) so a cached "generating" response is never replayed.
    return api.getValidatedIfModified(url, SessionAnalyticsSchema, hasAsOfLine ? {} : { cache: 'no-store' });
  },

  /**
   * Force regeneration of the Smart Recap for a session.
   * Only available to session owners. Bypasses staleness check.
   *
   * @param sessionId - The session UUID
   * @returns SessionAnalytics with the smart_recap in "generating" state
   */
  regenerateSmartRecap: (sessionId: string): Promise<SessionAnalytics> =>
    api.postValidated(`/sessions/${sessionId}/analytics/smart-recap/regenerate`, SessionAnalyticsSchema),
};

export interface TrendsParams {
  startDate?: string; // YYYY-MM-DD (local date)
  endDate?: string;   // YYYY-MM-DD (local date, inclusive)
  repos?: string[];
  includeNoRepo?: boolean;
  // CF-424: canonical providers ('claude-code', 'codex'). Empty / omitted =
  // aggregate across all. Serialized as the singular `?provider=` query key
  // to match the session-listing wire format (CF-393).
  providers?: string[];
  // CF-495: owner emails to narrow within the visible set. Empty / omitted =
  // aggregate across all visible owners. Serialized as comma-separated
  // `?owner=a,b` to match the session-listing wire format.
  owners?: string[];
  // h7xe: Costliest Sessions limit, serialized as `?top_n=`. Omitted = backend
  // default (10). The backend normalizes anything off the {10,25,50} allowlist.
  topN?: number;
  // 2hh1: model-family keys to narrow within the visible set (session-level,
  // AND-combined with providers). Empty / omitted = all models. Serialized as
  // comma-separated `?model=a,b`.
  models?: string[];
}

// Convert a local YYYY-MM-DD date string to epoch seconds at local midnight
function localDateToEpoch(dateStr: string): number {
  const year = Number(dateStr.slice(0, 4));
  const month = Number(dateStr.slice(5, 7)) - 1; // JS months are 0-indexed
  const day = Number(dateStr.slice(8, 10));
  return Math.floor(new Date(year, month, day).getTime() / 1000);
}

/**
 * Set the shared date-range params: `start_ts` (local midnight of startDate),
 * `end_ts` (exclusive: local midnight of the day AFTER endDate) and, always,
 * `tz_offset` so the backend groups days in the viewer's timezone.
 */
export function rangeParams(sp: URLSearchParams, range: { startDate?: string; endDate?: string }): void {
  if (range.startDate) {
    sp.set('start_ts', String(localDateToEpoch(range.startDate)));
  }
  if (range.endDate) {
    sp.set('end_ts', String(localDateToEpoch(range.endDate) + 86400));
  }
  sp.set('tz_offset', String(new Date().getTimezoneOffset()));
}

export const trendsAPI = {
  /**
   * Get aggregated analytics trends across multiple sessions.
   * Converts local date strings to epoch seconds for timezone-correct querying.
   *
   * @param params - Optional filter parameters
   * @returns TrendsResponse with aggregated card data
   */
  get: (params: TrendsParams = {}): Promise<TrendsResponse> => {
    const sp = new URLSearchParams();
    rangeParams(sp, params);
    setList(sp, 'repos', params.repos);
    if (params.includeNoRepo !== undefined) {
      sp.set('include_no_repo', String(params.includeNoRepo));
    }
    // CF-424 / CF-495 / 2hh1: singular ?provider= / ?owner= / ?model= match the
    // session-list wire format. Empty / omitted = aggregate across all.
    setList(sp, 'provider', params.providers);
    setList(sp, 'owner', params.owners);
    // h7xe: Costliest Sessions limit. Omitted = backend default.
    if (params.topN !== undefined) {
      sp.set('top_n', String(params.topN));
    }
    setList(sp, 'model', params.models);
    return api.getValidated(withQuery('/trends', sp), TrendsResponseSchema);
  },
};

export interface OrgAnalyticsParams {
  startDate?: string; // YYYY-MM-DD (local date)
  endDate?: string;   // YYYY-MM-DD (local date, inclusive)
  // Canonical providers (`claude-code`, `codex`). Empty / omitted = include all.
  // Serialized as the singular `?provider=` wire key, matching trends and the
  // session-listing endpoint.
  providers?: string[];
  // Repo names (owner/name) to include. Empty / omitted = no repo filter.
  repos?: string[];
  // Whether to include sessions without a repo. Defaults to true server-side
  // when omitted; pass false to exclude no-repo sessions.
  includeNoRepo?: boolean;
}

export const orgAnalyticsAPI = {
  get: (params: OrgAnalyticsParams = {}): Promise<OrgAnalyticsResponse> => {
    const sp = new URLSearchParams();
    rangeParams(sp, params);
    setList(sp, 'provider', params.providers);
    setList(sp, 'repos', params.repos);
    if (params.includeNoRepo !== undefined) {
      sp.set('include_no_repo', String(params.includeNoRepo));
    }
    return api.getValidated(withQuery('/org/analytics', sp), OrgAnalyticsResponseSchema);
  },
};

interface OrgReposParams {
  startDate?: string;
  endDate?: string;
}

export const orgReposAPI = {
  get: (params: OrgReposParams = {}): Promise<OrgReposResponse> => {
    const sp = new URLSearchParams();
    rangeParams(sp, params);
    return api.getValidated(withQuery('/org/repos', sp), OrgReposResponseSchema);
  },
};

/** Filters shared by both Session Insights endpoints (c3ts). */
export interface SessionInsightsParams {
  /** RFC3339 range start; omitted together with `all` for the server's 30-day default. */
  from?: string;
  /** All time (no lower bound). Mutually exclusive with `from`. */
  all?: boolean;
  /** Canonical providers; empty means every provider. */
  providers: string[];
  userId?: number;
}

function sessionInsightsURL(endpoint: string, params: SessionInsightsParams): string {
  const sp = new URLSearchParams();
  if (params.all) sp.set('all', 'true');
  else if (params.from) sp.set('from', params.from);
  for (const p of params.providers) sp.append('provider', p);
  if (params.userId !== undefined) sp.set('user_id', String(params.userId));
  return withQuery(endpoint, sp);
}

export const adminAPI = {
  listUsers: (): Promise<AdminUserListResponse> =>
    api.getValidated('/admin/users', AdminUserListResponseSchema),

  createUser: (data: { email: string; password: string }): Promise<CreateAdminUserResponse> =>
    api.postValidated('/admin/users', CreateAdminUserResponseSchema, data),

  // kyrr: confirm echoes the target's email; the server verifies it before deactivating.
  deactivateUser: (id: number, confirm: string): Promise<StatusChangeResponse> =>
    api.postValidated(`/admin/users/${id}/deactivate`, StatusChangeResponseSchema, { confirm }),

  activateUser: (id: number): Promise<StatusChangeResponse> =>
    api.postValidated(`/admin/users/${id}/activate`, StatusChangeResponseSchema),

  grantAdmin: (id: number): Promise<AdminChangeResponse> =>
    api.postValidated(`/admin/users/${id}/grant-admin`, AdminChangeResponseSchema),

  revokeAdmin: (id: number): Promise<AdminChangeResponse> =>
    api.postValidated(`/admin/users/${id}/revoke-admin`, AdminChangeResponseSchema),

  // kyrr: confirm echoes the target's email via query param (DELETE has no body);
  // the server verifies it before the irreversible wipe.
  deleteUser: (id: number, confirm: string): Promise<void> =>
    api.deleteVoid(`/admin/users/${id}?confirm=${encodeURIComponent(confirm)}`),

  listSystemShares: (): Promise<AdminSystemSharesResponse> =>
    api.getValidated('/admin/system-shares', AdminSystemSharesResponseSchema),

  createSystemShare: (data: { session_id: string }): Promise<CreateSystemShareResponse> =>
    api.postValidated('/admin/system-shares', CreateSystemShareResponseSchema, data),

  getSmartRecapPrompt: (): Promise<SmartRecapPromptResponse> =>
    api.getValidated('/admin/settings/smart-recap-prompt', SmartRecapPromptResponseSchema),

  getSmartRecapPromptDefault: (): Promise<SmartRecapPromptDefaultResponse> =>
    api.getValidated('/admin/settings/smart-recap-prompt/default', SmartRecapPromptDefaultResponseSchema),

  setSmartRecapPrompt: (data: { instructions: string }): Promise<SetSmartRecapPromptResponse> =>
    api.putValidated('/admin/settings/smart-recap-prompt', SetSmartRecapPromptResponseSchema, data),

  deleteSmartRecapPrompt: (): Promise<DeleteSmartRecapPromptResponse> =>
    api.deleteValidated('/admin/settings/smart-recap-prompt', DeleteSmartRecapPromptResponseSchema),

  getSmartRecapRegenerateCount: (): Promise<RegenerateCountResponse> =>
    api.getValidated('/admin/settings/smart-recap-prompt/regenerate-count', RegenerateCountResponseSchema),

  regenerateAllSmartRecaps: (): Promise<RegenerateAllResponse> =>
    api.postValidated('/admin/settings/smart-recap-prompt/regenerate-all', RegenerateAllResponseSchema),

  // vd31: canonical card table names (source of truth for the invalidation UI).
  getCardTypes: (): Promise<CardTypesResponse> =>
    api.getValidated('/admin/cards/types', CardTypesResponseSchema),

  // CF-343: invalidate session_card_* rows so the worker recomputes them.
  invalidateCards: (data: InvalidateCardsRequest): Promise<InvalidateCardsResponse> =>
    api.postValidated('/admin/cards/invalidate', InvalidateCardsResponseSchema, data),

  listCardInvalidations: (params?: { correlationId?: string }): Promise<CardInvalidationsListResponse> => {
    const query = params?.correlationId ? `?correlation_id=${encodeURIComponent(params.correlationId)}` : '';
    return api.getValidated(`/admin/cards/invalidations${query}`, CardInvalidationsListResponseSchema);
  },

  // axk2: model families seen in session data but missing from the active pricing
  // table — surfaces a newly-released unpriced model without grepping WARN logs.
  getUnpricedModels: (): Promise<UnpricedModelsResponse> =>
    api.getValidated('/admin/unpriced-models', UnpricedModelsResponseSchema),

  // c3ts: instance-wide session metadata for the Session Insights tab.
  getSessionInsightsProviderShare: (params: SessionInsightsParams): Promise<ProviderShareResponse> =>
    api.getValidated(sessionInsightsURL('/admin/session-insights/provider-share', params), ProviderShareResponseSchema),

  getSessionInsightsPoints: (params: SessionInsightsParams): Promise<SessionPointsResponse> =>
    api.getValidated(sessionInsightsURL('/admin/session-insights/points', params), SessionPointsResponseSchema),

  // 6kbe: sessions the worker quarantined after repeated precompute failures.
  listPrecomputeFailures: (): Promise<PrecomputeFailuresResponse> =>
    api.getValidated('/admin/precompute-failures', PrecomputeFailuresResponseSchema),

  releasePrecomputeFailure: (data: { session_id: string; bucket: string }): Promise<ReleasePrecomputeFailuresResponse> =>
    api.postValidated('/admin/precompute-failures/release', ReleasePrecomputeFailuresResponseSchema, data),

  releaseAllPrecomputeFailures: (): Promise<ReleasePrecomputeFailuresResponse> =>
    api.postValidated('/admin/precompute-failures/release-all', ReleasePrecomputeFailuresResponseSchema),
};
