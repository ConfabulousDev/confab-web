# hooks/

Custom React hooks for the Confab frontend. Organized by responsibility: data fetching, UI state management, auth, and browser APIs.

## Files

| File | Role |
|------|------|
| `useAuth.ts` | Authentication state via React Query (`/me` endpoint) |
| `useSessionsFetch.ts` | Paginated session list with server-side filtering and debounced search |
| `useURLFilters.ts` | Generic URL-synced filter state hook (string, string[], boolean, dateRange fields) |
| `useURLFilters.test.ts` | Tests for `useURLFilters` |
| `useSessionFilters.ts` | URL-synced session filter state (repos, branches, owners, providers, query, admin `scope`) via `useURLFilters` |
| `useProviderTranscriptFilters.ts` | Shared machinery for the per-provider transcript filters (x5w2): owns the `?hide=` URL sync, derives typed `filterState` via the provider's `stateFromPaths`, and provides generic category (tri-state for hierarchical) + subcategory toggles. Toggles operate on the canonical hidden-path set so the generic never indexes the opaque state |
| `useClaudeTranscriptFilters.ts` | URL-synced Claude transcript message category filters (thin `useProviderTranscriptFilters` wrapper); exports `pathsFromState`/`stateFromPaths`/`DEFAULT_HIDDEN` |
| `useCodexTranscriptFilters.ts` | URL-synced Codex transcript category filters (CF-361) via `useProviderTranscriptFilters`. Shares the `?hide=` slot with the Claude/OpenCode hooks; foreign tokens are no-ops on read |
| `useOpenCodeTranscriptFilters.ts` | URL-synced OpenCode transcript category filters (x5w2, flat: `user`/`assistant`/`tool`/`unknown`). All visible by default (empty `?hide=`); shares the `?hide=` slot with Claude/Codex. Consumed by `opencodeAdapter` |
| `useCursorTranscriptFilters.ts` | URL-synced Cursor transcript category filters (18n2, flat: `user`/`assistant`/`tool`). All visible by default (empty `?hide=`); shares the `?hide=` slot with the other providers; foreign tokens are no-ops on read. Consumed by `cursorAdapter` |
| `useCodexTranscriptFilters.test.ts` | Tests for the Codex transcript filter hook (default state, round-trip, toggles, foreign-token tolerance) |
| `useClaudeTranscriptFilters.test.ts` / `useOpenCodeTranscriptFilters.test.tsx` / `useCursorTranscriptFilters.test.tsx` | Round-trip, default-hidden, foreign-token, and URL-sync toggle tests |
| `useLoadSession.ts` | Single session loading with typed error categories |
| `useAnalyticsPolling.ts` | Session analytics polling with conditional 304 support |
| `useSmartPolling.ts` | Generic smart polling with visibility/activity awareness |
| `useApiData.ts` | Generic data-fetching state machine (loading/error/data + manual `refetch`, single fetch on mount). Backs `useTrends`/`useOrgAnalytics` (73q9) |
| `useTrends.ts` | Trends data fetching with filter parameters (thin `useApiData` wrapper) |
| `useOrgAnalytics.ts` | Organization analytics data fetching (thin `useApiData` wrapper) |
| `useTranscriptSearch.ts` | Generic transcript search with debounced query and match navigation (parameterized over item type via an injected text extractor). Consumed by the Claude, Codex, OpenCode, and Cursor transcript panes |
| `useShareDialog.ts` | Share dialog form state and API interactions |
| `useAppConfig.ts` | App configuration context accessor |
| `useTheme.ts` | Theme state (light/dark) with toggle |
| `useDocumentTitle.ts` | Sets document title as `<Page> \| Confabulous Code` (home page: bare "Confabulous Code") |
| `useCopyToClipboard.ts` | Clipboard copy with success feedback timer |
| `useOpenOnRisingEdge.ts` | Controlled `<details>` open state that auto-opens on the rising edge of a boolean trigger (e.g. active search match) and stays user-toggleable. Shared by `UnknownRawDetails`, Claude's `UnknownRawJson`, and `SubagentCard`. Imported by path (not in the barrel) |
| `useSuccessMessage.ts` | Auto-dismissing success messages (optional URL param support) |
| `useDropdown.ts` | Dropdown state with click-outside and Escape key handling |
| `useVisibility.ts` | Tracks document/tab visibility via `visibilitychange` |
| `useUserActivity.ts` | Tracks user idle state via DOM events |
| `useRelativeTime.ts` | Auto-updating relative time string with adaptive intervals |
| `useAutoRetry.ts` | Exponential backoff auto-retry with countdown |
| `useServerRecovery.ts` | Invalidates query caches on server error recovery |
| `index.ts` | Barrel exports for commonly-used hooks |

## Hook Categories

### Data Fetching

| Hook | Signature | Description |
|------|-----------|-------------|
| `useAuth` | `() => UseAuthReturn` | Auth state via React Query. Retries 5xx errors twice, never retries 401. |
| `useSessionsFetch` | `(filters: SessionFilters) => UseSessionsFetchReturn` | Cursor-based paginated list. Debounces search query by 300ms. Calls `sessionsAPI.list(filters, cursor, {signal})` (the wire serialization lives there) and aborts the in-flight request when a newer one starts. A scope change resets the cursor like any filter change. |
| `useLoadSession` | `({ fetchSession, deps }) => UseLoadSessionResult` | Loads a single session with typed error states (`not_found`, `expired`, `forbidden`, `auth_required`, `general`). |
| `useAnalyticsPolling` | `(sessionId, enabled?) => UseAnalyticsPollingReturn` | Polls session analytics. Sends `as_of_line` for 304 Not Modified support. |
| `useSmartPolling` | `(fetchFn, options?) => UseSmartPollingReturn<T>` | Generic polling: suspended (tab hidden), passive (idle, 60s), active (30s). |
| `useApiData` | `(fetchFn, initialParams, errorMessage) => UseApiDataReturn<T, P>` | Generic loading/error/data + `refetch`. Single fetch on mount with `initialParams`; no auto-refetch when `initialParams` changes (refresh is always explicit via `refetch`, which with no args re-uses the last params). `fetchFn` is read via a ref so a fresh closure each render doesn't destabilize `refetch`. |
| `useTrends` | `(initialParams?) => UseApiDataReturn<TrendsResponse, TrendsParams>` | `useApiData` wrapper for aggregated trends. `TrendsParams.providers` (CF-424) serializes to singular `?provider=`; `TrendsParams.owners` (CF-495) serializes to singular `?owner=`. |
| `useOrgAnalytics` | `(initialParams) => UseApiDataReturn<OrgAnalyticsResponse, OrgAnalyticsParams>` | `useApiData` wrapper for org-level analytics. |

### UI State

| Hook | Signature | Description |
|------|-----------|-------------|
| `useURLFilters` | `<T>(config) => URLFiltersResult<T>` | Generic URL filter persistence. Supports string, string[], boolean, and dateRange fields. A value equal to its default removes the param; an empty `string[]` whose default is non-empty is written as an empty param (`?hide=`), since an absent param reads back as the default. Provides `setFilter`, `setAll`, `toggleArrayValue`, and `commitHistory`. |
| `useSessionFilters` | `() => SessionFilters & Actions` | Reads/writes session filter state (repos, branches, owners, providers, query) to URL search params via `useURLFilters`. Also the admin list `scope` (`?scope=all`, `setScope`, xtrf); `clearAll` clears the filter chips but keeps `scope`, which is a separate toggle. |
| `useProviderTranscriptFilters` | `<TState>(config) => { filterState, setFilterState, toggleCategory, toggleSubcategory }` | x5w2 — shared `?hide=` URL sync + tri-state category / subcategory toggles for the per-provider transcript filters. `config` supplies `defaultState`, `pathsFromState`, `stateFromPaths`, and `hierarchicalKeys`. Backs the four hooks below. |
| `useClaudeTranscriptFilters` | `() => ClaudeTranscriptFiltersResult` | Claude transcript message category visibility (URL `hide`), built on `useProviderTranscriptFilters`. Typed toggles for categories and subcategories (user/assistant/attachment). |
| `useCodexTranscriptFilters` | `() => CodexTranscriptFiltersResult` | CF-361 — Codex parallel. Same `?hide=` URL slot with provider-specific token grammar (`user`, `assistant.commentary`, `tool_call.exec_command`, …). Default-hidden: `reasoning_hidden`. Toggles for `category`, `assistantSubcategory`, `toolCallSubcategory`. |
| `useOpenCodeTranscriptFilters` | `() => { filterState, setFilterState, toggleCategory }` | x5w2 — OpenCode parallel (flat categories: `user`/`assistant`/`tool`/`unknown`). All visible by default; shares the `?hide=` slot. Consumed by `opencodeAdapter.useFilters`. |
| `useCursorTranscriptFilters` | `() => { filterState, setFilterState, toggleCategory }` | 18n2 — Cursor parallel (flat categories: `user`/`assistant`/`tool`). All visible by default; shares the `?hide=` slot. Consumed by `cursorAdapter.useFilters`. |
| `useTranscriptSearch` | `<T>(items, extractText) => TranscriptSearchResult` | Generic over item type. Builds a lowercased search index via `extractText`, debounces query (150ms search, 300ms highlight), provides match navigation. Shared by the Claude (`extractClaudeMessageText` from `services/claudeMessageParser`), Codex (`extractCodexItemText` from `components/transcript/codex`), OpenCode (`extractOpenCodeItemText`), and Cursor (`extractCursorItemText`) timelines. |
| `useShareDialog` | `({ sessionId, userEmail?, onShareCreated? }) => UseShareDialogReturn` | Full share dialog state: form fields, email validation (Zod), create/revoke API calls. |
| `useDropdown` | `<T extends HTMLElement>(initialOpen?: boolean) => UseDropdownReturn<T>` | Open/close state with click-outside detection and Escape key. `initialOpen` defaults to `false`; pass `true` in stories/tests to render open. |
| `useSuccessMessage` | `(options?) => UseSuccessMessageReturn` | Auto-fading success message with optional URL param extraction. |
| `useCopyToClipboard` | `(options?) => UseCopyToClipboardReturn` | Clipboard write with configurable success duration. |
| `useAutoRetry` | `(retryFn, options) => UseAutoRetryReturn` | Exponential backoff with countdown display and exhaustion tracking. |
| `useOpenOnRisingEdge` | `(trigger: boolean) => [open, setOpen]` | Opens when `trigger` goes false → true (same render, "adjust state while rendering"); never force-closes, so the user can collapse it again. |

### Browser / Context

| Hook | Signature | Description |
|------|-----------|-------------|
| `useVisibility` | `() => boolean` | Returns `true` when the tab is in the foreground. |
| `useUserActivity` | `() => { isIdle, markActive }` | Tracks mouse/keyboard/scroll/touch events. Idle after configurable threshold. |
| `useRelativeTime` | `(dateStr) => string` | Returns auto-updating relative time string. Updates every 2s (<5min), 5s (<1h), or 60s (>1h). Pauses when tab hidden. |
| `useTheme` | `() => UseThemeReturn` | Light/dark theme state from `ThemeContext`. |
| `useAppConfig` | `() => AppConfig` | App configuration from `AppConfigContext`: feature flags, `version`, `authProviders` (login providers) and `loaded` (false until `/auth/config` resolves or its retries are exhausted; gate on it where the defaults would redirect or flash). |
| `useDocumentTitle` | `(title) => void` | Sets `document.title` with suffix, restores on unmount. |
| `useServerRecovery` | `(serverError) => void` | Watches for server error -> recovery transition and invalidates all non-auth query caches. |

## How to Extend

### Adding a new data fetching hook
1. Create `useNewThing.ts` following the patterns in `useTrends.ts` (simple) or `useSmartPolling.ts` (with polling)
2. Return `{ data, loading, error, refetch }` at minimum
3. Add to `index.ts` barrel export if it will be imported from multiple files
4. Add a `.test.ts` file

### Using smart polling for a new resource
Wrap `useSmartPolling` like `useAnalyticsPolling` does:
```typescript
const { data, state, refetch, loading, error } = useSmartPolling(fetchFn, {
  enabled: true,
  resetKey: resourceId,  // Triggers refetch on change
});
```

## Invariants / Conventions

- Hooks that interact with APIs use the service layer (`@/services/api`) rather than calling `fetch` directly
- All hooks clean up intervals/timeouts in effect cleanup functions
- Filter state is URL-synced via `useSearchParams` -- refreshing the page preserves filters
- Polling hooks respect tab visibility: no network requests when the tab is hidden
- `useSmartPolling` uses refs extensively to avoid stale closures in timeouts
- Refs are never read or written during render (enforced by `eslint-plugin-react-hooks` 7.1+): latest-value refs (`useApiData`'s `fetchFnRef`, `useURLFilters`' `configRef`, `useSmartPolling`'s `scheduleNextRef`) are assigned in `useLayoutEffect`, so callbacks and effects see the committed value. `useSmartPolling`'s `fetchFnRef` is the exception: it is assigned in a plain `useEffect`
- State that must reset when an input changes (`useLoadSession` deps, `useAutoRetry` `enabled`) uses React's "adjust state while rendering" pattern — the previous input is held in `useState` and compared during render — rather than a ref or a synchronous `setState` in an effect

## Design Decisions

- **React Query for auth only**: `useAuth` uses `@tanstack/react-query` for its caching and retry semantics. Other hooks use manual state management because they need custom polling behavior (visibility-aware, conditional 304) that doesn't fit React Query's model well.
- **URL-synced filters**: `useURLFilters` is the generic engine for URL filter persistence. `useSessionFilters` and `useClaudeTranscriptFilters` are thin wrappers that define field configs. Pages like `TrendsPage` and `OrgPage` use `useURLFilters` directly.
- **Adaptive relative time intervals**: `useRelativeTime` adjusts its update frequency based on timestamp age to avoid unnecessary renders for old timestamps while keeping recent ones fresh.

## Testing

Most hooks have co-located test files:
- `useAuth.test.tsx`, `useAutoRetry.test.ts`, `useDropdown.test.ts`
- `useLoadSession.test.ts`, `useSessionFilters.test.ts`, `useSessionsFetch.test.ts`
- `useOrgAnalytics.test.tsx`
- `useShareDialog.test.ts`, `useSmartPolling.test.ts`
- `useSuccessMessage.test.tsx`
- `useTrends.test.tsx`
- `useTranscriptSearch.test.ts`, `useRelativeTime.test.ts`
- `useVisibility.test.ts`, `useUserActivity.test.ts`
- `useServerRecovery.test.tsx`
- `useURLFilters.test.ts`

## Dependencies

- `react` (hooks API)
- `react-router-dom` (`useSearchParams` in `useURLFilters`, `useSuccessMessage`)
- `@tanstack/react-query` (`useAuth`, `useServerRecovery`)
- `@/services/api` (API client methods)
- `@/schemas/api` (response types)
- `@/schemas/validation` (Zod schemas for form validation in `useShareDialog`)
- `@/config/polling` (polling interval constants)
