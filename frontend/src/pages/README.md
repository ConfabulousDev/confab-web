# pages/

Page-level components corresponding to routes. All pages are lazy-loaded for code splitting.

## Files

| File | Role |
|------|------|
| `HomePage.tsx` | Landing page with hero, quickstart CTA, and feature overview. Auto-redirects authenticated users to `/sessions?owner=<your email>` (or plain `/sessions` for the demo identity, which owns nothing). |
| `SessionsPage.tsx` | Paginated session list with server-side filtering (repos, branches, owners, search) |
| `SessionDetailPage.tsx` | Session detail view wrapping `SessionViewer` with the share dialog and a delete `ConfirmDialog` (busy while deleting). Delete calls `sessionsAPI.delete` and shows `apiErrorMessage` inline on failure |
| `TrendsPage.tsx` | Trends analytics dashboard with date range, repo, provider, and owner (CF-495) filters. Document title + heading "Trends" (was "Personal Trends"). Owner + repo dropdown options come from `data.filter_options` — no side-call to `/api/sessions`. Owner-narrowed empty state offers a one-click clear-filter CTA. The Costliest Sessions card's 10/25/50 top-N selector (h7xe) is URL-synced page state (`?topN=`, sent to the backend as `?top_n=`), kept separate from the filter-bar value but written to the URL the same way. The URL filters are the `useTrends` query key, so browser back/forward updates the data. |
| `OrgPage.tsx` | Organization-level analytics with per-user table. Analytics and the repo dropdown options are `useQuery`s keyed on the URL filters (back/forward updates them) |
| `APIKeysPage.tsx` | API key management (create, list, delete; delete asks in a `ConfirmDialog`) |
| `ShareLinksPage.tsx` | The user's share links (`/shares`): sortable list with copy-link and revoke (confirmed in a `ConfirmDialog`); each row is named by the server-computed `session_title`. `useQuery(['shares', 'mine'])`; redirects to `/sessions` only once the app config has loaded and shares are disabled |
| `admin/AdminPage.tsx` | Admin console shell (`/admin/*`, admins only via `AdminRoute`): sidebar plus nested routes, both built from `ADMIN_TABS`. The routes render only once the app config has `loaded`; `/admin`, unknown tabs and feature-gated tabs that are off redirect to `/admin/users` |
| `admin/adminTabs.tsx` | `ADMIN_TABS`: the one list of admin tabs (`path`, `label`, sidebar `icon`, lazy `Component`, optional `enabled(config)` gate). System Shares is gated on `sharesEnabled`, Smart Recap on `smartRecapEnabled`. Add a tab here and nowhere else |
| `admin/Admin*Page.tsx` | One page per admin tab: `AdminUsersPage` (`users`), `AdminSystemSharesPage` (`system-shares`), `AdminSmartRecapPage` (`smart-recap` prompt), `AdminCardInvalidationsPage` (`cards`), `AdminUnpricedModelsPage` (`unpriced-models`), `AdminPrecomputeFailuresPage` (`precompute-failures`), `AdminSessionInsightsPage` (`session-insights`). Each exports a presentational `Admin*PageContent` (for stories and tests) wrapped by a connected default export. Loading/error/empty go through `QueryStatus`, mutations report through `useFeedbackMutation` (Users, System Shares, Smart Recap, Precompute Failures; Card Invalidations uses `useFeedback` for its bespoke preview/partial-failure messages), and confirmations use `ConfirmDialog` (type-to-confirm on user delete/deactivate and card invalidation) |
| `admin/invalidateCardsRequest.ts`, `admin/sessionInsights.ts`, `admin/sessionInsightsFixtures.ts`, `admin/adminShared.module.css` | Helpers for the admin pages: the card-invalidation request builder, the Session Insights pure chart-data helpers and their shared test/story fixtures, and shared admin styles |
| `LoginPage.tsx` | OAuth login page with provider selection. Providers come from `useAppConfig().authProviders` (no fetch of its own); renders nothing until `loaded`, then auto-redirects when the only provider is OAuth. Carries understated "Docs" (`DOCS_URL`) and "Report an issue" (`GITHUB_ISSUES_URL`) links below the auth options (CF-571); these only render when the form is shown (not during single-provider auto-redirect). |
| `PoliciesPage.tsx` | Legal policies index (SaaS mode only). Cards rendered from the `legal/docs.ts` registry as internal links |
| `LegalDocPage.tsx` | One legal document by `slug` (SaaS mode only): title, "Last updated" from the registry, and the Markdown body via `renderLegalMarkdown` (heading ids for the in-doc table of contents). Scrolls to `location.hash` after mount (deep links), routes `/…` links in the body client-side, and hides the app header/footer when printing. The Markdown map (`legal/content.ts`) is imported only here, so the policy text stays in this lazy chunk |
| `NotFoundPage.tsx` | 404 page |
| `pageLayout.module.css` | Shared page layout styles (layout, page title, refresh button, toolbar actions, filter bar) |

## Routing

Routes are defined in `src/router.tsx` using `createBrowserRouter`. All page components are lazy-loaded with `React.lazy()`:

```typescript
const SessionsPage = lazy(() => import('@/pages/SessionsPage'));
```

### Route Table

| Path | Component | Auth Required | Notes |
|------|-----------|---------------|-------|
| `/` | `HomePage` | No | Landing page |
| `/sessions` | `SessionsPage` | Yes | Protected route |
| `/sessions/:id` | `SessionDetailPage` | No | Handles owner, shared, and public access |
| `/trends` | `TrendsPage` | Yes | Protected route |
| `/org` | `OrgPage` | Yes | Protected + org analytics feature flag |
| `/keys` | `APIKeysPage` | Yes | Protected route |
| `/shares` | `ShareLinksPage` | Yes | Protected route |
| `/admin/*` | `AdminPage` | Yes | Admins only (`AdminRoute` redirects others to `/`) |
| `/login` | `LoginPage` | No | |
| `/policies` | `PoliciesPage` | No | SaaS mode only |
| `/terms` | `LegalDocPage` | No | Legal doc page (in-repo Markdown), SaaS only. Path must stay stable (OAuth consent screens link here) |
| `/privacy` | `LegalDocPage` | No | Legal doc page (in-repo Markdown), SaaS only. Path must stay stable (OAuth consent screens link here) |
| `/cookies` | `LegalDocPage` | No | Legal doc page (in-repo Markdown), SaaS only |
| `/disclaimer` | `LegalDocPage` | No | Legal doc page (in-repo Markdown), SaaS only |
| `/acceptable-use` | `LegalDocPage` | No | Legal doc page (in-repo Markdown), SaaS only |
| `*` | `NotFoundPage` | No | Catch-all |

The legal routes are generated from `LEGAL_DOCS` (`legal/docs.ts`), so adding a policy is a registry change. `router.tsx` also exports the `routes` array, which `router.test.tsx` mounts in a memory router.

### Access Control

- **`ProtectedRoute`** wraps authenticated pages -- redirects to login if not authenticated
- **`SaasRoute`** gates SaaS-only pages -- returns `NotFoundPage` when SaaS footer is disabled
- **`OrgAnalyticsRoute`** gates org analytics -- shows disabled message when feature flag is off
- **`SessionDetailPage`** handles all access types (owner, private share, public share) without requiring authentication upfront. The backend determines access.

### Legacy URL Support

`/sessions/:sessionId/shared/:token` redirects to `/sessions/:sessionId` preserving query params. This supports old share URLs from before share access was unified.

## Key Components

### SessionDetailPage

The most complex page. It:
- Loads session data via `useSessionDetail`; after a delete it removes the cached `['sessions']` list and the detail, after a title edit it patches the detail and invalidates `['sessions']`
- Manages `ShareDialog` and delete confirmation
- Handles deep-linking to specific messages via `?msg=UUID` query param
- Switches to transcript tab automatically when a deep link is present
- Renders typed error states (not found, expired, forbidden, auth required)

### SessionsPage

- Uses `useSessionFilters` (URL-synced) + `useSessionsFetch` (API calls)
- Renders `FilterChipsBar` for active filter display
- Shows `SessionEmptyState` with `QuickstartCTA` for new users

### TrendsPage

- Date range picker with presets (This Week, Last 7 Days, Last 30 Days, etc.)
- Repo filter multi-select (source: `data.filter_options.repos`)
- AI provider filter (CF-424): canonical values `claude-code` / `codex`; URL-persisted via singular `?provider=` key; empty state = aggregate across all providers
- Owner filter (CF-495): multi-select narrowing within the visible-session set; URL-persisted via singular `?owner=` key; viewer's own email pinned to the top in the dropdown; owner-narrowed empty state shows a clear-filter CTA. Source: `data.filter_options.owners` (static across active filters)
- Renders trend cards from `@/components/trends/cards/`. `TrendsTokensCard` self-switches between single-series StatRows and indented per-provider sections based on `data.cards.tokens.per_provider` (CF-472, replaces the CF-435 table)

## How to Extend

### Adding a new page
1. Create `NewPage.tsx` with a default export
2. Add the lazy import and route in `src/router.tsx`
3. Wrap with `ProtectedRoute` if authentication is required
4. Create a `.stories.tsx` file that renders the page itself with seeded query data (`frontend/CLAUDE.md`, Storybook)
5. Add a `.module.css` file for page-specific styles

## Invariants / Conventions

- All pages are default exports (required for `React.lazy()`)
- Pages compose components from `@/components/` -- they should not contain complex rendering logic
- All top-level pages use `PageHeader` for the page heading (`<h1>` at 1.25rem/600 weight via shared `.pageTitle`)
- Page-specific styles use CSS Modules; shared layout styles are in `pageLayout.module.css`
- `useDocumentTitle()` is called in each page to set the browser tab title
- Protected pages use `useAuth()` to check authentication state

## Design Decisions

- **Lazy loading**: Every page is code-split via `React.lazy()` to keep the initial bundle small. The `Suspense` fallback is `null` (no loading spinner) for instant perceived navigation.
- **URL-synced filters**: `SessionsPage`, `TrendsPage`, and `OrgPage` store filter state in URL search params via `useURLFilters`/`useSessionFilters` so filters survive page refreshes and can be bookmarked/shared.
- **Unified session access**: `SessionDetailPage` doesn't distinguish between owner/shared/public access upfront. It fetches the session and lets the backend return the appropriate data or error (401/403/404/410).

## Testing

- `SessionDetailPage.test.tsx` -- Session loading, error states, deep linking
- `LoginPage.test.tsx` -- Login form rendering, OAuth provider display
- `LegalDocPage.test.tsx` -- Title + Last updated per slug, heading anchors, hash deep-link scroll, client-side cross-policy links
- `PoliciesPage.test.tsx` -- Five internal policy links (no `target=_blank`)
- `../router.test.tsx` -- Legal routes and `/policies` render when `saasFooterEnabled`, 404 otherwise

## Dependencies

- `react-router-dom` (routing, `useParams`, `useSearchParams`, `useNavigate`)
- `@/hooks/` (useAuth, useSessionsFetch, useSessionFilters, useSessionDetail, useTrends, useOrgAnalytics, useDocumentTitle, etc.)
- `@/services/api` (API client for direct calls in some pages)
- `@/legal/` (legal document registry and Markdown, for `PoliciesPage` / `LegalDocPage`)
- `@/components/` (UI components)
