# components/

Reusable UI components and domain-specific component subdirectories for the Confab frontend.

## Organization

Root-level files are **shared, reusable components** used across multiple pages. Domain-specific components live in subdirectories:

- `charts/` -- Shared Recharts building blocks used by session and Trends cards (s4t0). Cards stay thin shells (title, subtitle, stat rows, legend) and hand the chart body to these:
  - `SuccessErrorBarChart` -- horizontal stacked success/error bars, one per row, with a hover tooltip (full name, optional type badge, counts with thousands separators). Rows come from `toSuccessErrorRows(stats, { type?, labelFor?, maxRows? })` in `successErrorRows.ts`, which drops the CF-438 orphan `<unknown>` key and sorts by total (largest first); `byTotalDesc` re-sorts merged lists. Props: `colorsFor` (defaults to the success/error tokens), `badgeFor`, `density` (`'regular'` 28px rows / 120px floor, `'compact'` 24px / 80px for the session Agents & Skills card) and a `minHeight` override. Integer ticks only, hidden for a max total under 3; the tooltip may escape the chart box. Used by the session Tools and Agents & Skills cards and their Trends counterparts.
  - `DailyProviderStackedChart` -- one bar per day stacked by provider (`providerChartColor`), rotated short-date axis (`formatChartDate`) and a tooltip with the day (`formatChartTooltipDate`), the caller-formatted total and, with 2+ stacks, a per-provider breakdown. `dailyStackRows.ts` builds the rows; with no provider ids the day's total goes under one `FALLBACK_STACK_KEY` stack in `fallbackColor`. The caller owns the provider order and the `height`. Used by Trends Tokens & Cost (Daily Cost) and Code Activity (Sessions per Day).
  - `chartTooltip.module.css` -- the one chart hover-tooltip look (container, title, row, dot, total, date, value). Chart tooltips anywhere compose from it instead of re-declaring.
  - `TruncatedYAxisTick` -- custom Recharts tick that caps long Y-axis labels and exposes the full value via `<title>` hover.
- `filters/` -- Page-level filter dropdowns shared by `org/OrgFilters` and `trends/TrendsFilters`: `DateRangeFilter` (date-preset picker; a custom URL range checks no preset), `MultiSelectFilter` (generic checkbox multi-select: `icon`, `label`, `pluralNoun`, `options`, `selected`, `onChange`, optional `labelFor` / `iconFor` / `truncate`; button reads "All <label>s" / one label / "N <pluralNoun>"; used for Trends Owner and Model), `ProviderFilter` (a thin `MultiSelectFilter` wrapper with provider icons and labels) and `RepoFilter` (repo multi-select + include-no-repo toggle + Clear; separate because those rules don't fit `MultiSelectFilter`). All style directly from `styles/filterDropdown.module.css` rather than a co-located module (CF-508); its panel is capped at 320px wide, so `.repoName` rows (repos, `truncate` owners and models) ellipsize rather than widen the panel off a phone screen. The Sessions page's searchable chip dropdown is `DimensionDropdown` in `FilterChipsBar`, a different control
- `session/` -- Session viewer, summary panel, analytics cards, message timeline
- `transcript/` -- Transcript rendering (code blocks, bash output, timeline bars)
- `trends/` -- Trends analytics dashboard cards
- `org/` -- Organization analytics (OrgTable, OrgFilters)

## Files

| File | Role |
|------|------|
| `Alert.tsx` | Dismissible alert banner (success/error/info) |
| `Button.tsx` | Styled button with variants |
| `CardGrid.module.css` | Grid layout for analytics cards |
| `CardGrid.tsx` | CSS grid container for rendering card layouts |
| `Chip.tsx` | Tag/chip component for filter selections |
| `ConfirmDialog.tsx` | The app's one confirmation dialog (vs7j), on `Modal`, portaled to `document.body` (so it stacks above another modal, e.g. inside `ShareDialog`); Escape cancels. Props: `title`, body `children`, `confirmLabel`, `confirmVariant` (`danger` default / `primary`), `onConfirm(typedText)`, `onCancel`, `busy` (+`busyLabel`; disables both buttons and blocks dismissal), `confirmDisabled`, inline `error`, and `requireText` (`{value, label, caseInsensitive?, inputMode?}`: confirm enables only when the trimmed input matches; Enter submits; the typed text resets on every open). Use it instead of `window.confirm` |
| `CopyIdDropdown.tsx` | Dropdown for copying Confab ID or the agent-native session ID with confirmation feedback; menu labels come from the provider's `PROVIDER_METADATA[id].resumeCommand` |
| `CostAmount.tsx` | The shared renderer for every displayed dollar amount (fdp3): `formatCost` text in the `--color-cost` green, with an exact `$0.00` (unpriced / unavailable) in the warning color. Takes `usd: number`; call sites parse wire strings |
| `CTALinks.tsx` | Pair of italic, color-coded text links (Docs → code-docs.confabulous.dev Introduction page, GitHub → confab-web repo). Each link gets its own semantic color (`--color-selected` / `--color-success`). Rendered above and below the `HeroCards` grid on the landing page. |
| `ErrorBoundary.tsx` | React error boundary with fallback UI. The fallback card includes a "Report an issue" link to `GITHUB_ISSUES_URL` (CF-571). |
| `ErrorDisplay.tsx` | Styled error message display |
| `QueryStatus.tsx` | Loading → error → empty → content switch for a query-backed section: `LoadingSkeleton` (wrapped in `role="status"` `aria-label="Loading"`), `ErrorDisplay` with optional `retry` (a string error shows as-is, anything else via `apiErrorMessage(err, errorFallback)`), then `empty` when `isEmpty`. Used by the admin pages |
| `SessionScopeToggle.tsx` | Admin-only "Mine & shared" / "All sessions" segmented control on the Sessions page (xtrf). `SessionsPage` renders it only when `/me` reports `is_admin`, and sends `scope=all` only then. |
| `FilterChipsBar.tsx` | Horizontal bar of dimension dropdowns + active filter chips with clear-all and optional history commit on blur. Dimensions: Provider (static enum, opt out via `showProviderFilter={false}`, which hides both its dropdown and its chips), Repo, Branch, Owner. One internal `dimensions` table drives both rows; each entry has separate `showDropdown` / `showChips` flags because a data-driven dropdown hides when it has no options (or `filterOptions` is null) while its chips still render from URL state. Every chip has `aria-label="<dimension>: <label>"`. `DimensionDropdown` (named export) accepts optional `iconFor` / `labelFor` for per-option icons and display labels (used by Provider), and `initialOpen` for stories/tests. Renders a subtle divider between selected and unselected items when both groups are present. |
| `Footer.tsx` | App footer (SaaS mode only). Links: Docs (`DOCS_URL`), GitHub, Discord, Report an issue (`GITHUB_ISSUES_URL`), Help (mailto), and Policies. Docs + Report links added in CF-571. |
| `FormField.tsx` | Form field wrapper with label and validation error display |
| `Header.tsx` | App header with navigation and auth state. The wordmark is "Confabulous Code" as one run of Lobster text (shrunk to 1.25rem at ≤480px so it fits at 360px). At ≤480px the spacing tightens and the nav shrinks into a sideways scroller (no visible scrollbar), so the demo badge or the Organization link never pushes the avatar off screen. Renders a "demo" badge next to the logo when the backend injected the `confab-demo-identity` meta tag (CF-483); no badge in normal deployments. Sessions and Trends nav links pre-fill `?owner=<your email>` for normal users (CF-495 added Trends to the pattern; nav label renamed "Personal Trends" → "Trends"); the demo identity skips the pre-filter so the page isn't collapsed to zero rows. The avatar dropdown carries "Documentation" (`DOCS_URL`) and "Report an issue" (`GITHUB_ISSUES_URL`) links, shown to every authenticated user regardless of SaaS config so self-hosted instances surface them too (CF-571). |
| `HeroCards.tsx` | Landing page hero grid (CF-503). Ten feature cards (Quickstart lives separately above CTALinks via `Quickstart variant="landing"`). Each card has a fixed icon + title + description and a right-aligned link footer of one or more docs links into `code-docs.confabulous.dev`. Multi-provider has four provider doc links (`Claude Code →   Codex →   OpenCode →   Cursor →`). Every link opens in a new tab with `rel="noopener noreferrer"` and an `aria-label` of `'{card title}: {link label}[ docs]'` to disambiguate the identically-named links for screen readers. Cards are not click targets. |
| `icons.tsx` | SVG icon components (ClaudeCodeIcon, CodexIcon, GitHubIcon, etc.), including the 16px admin sidebar icons (`Admin*Icon`) and the stroke `GitHubOutlineIcon` / `CommitOutlineIcon` used by the session header's git items. Import from here instead of keeping a local copy of a shared glyph; only glyphs unique to one component stay local |
| `providerIcon.ts` | `getProviderIcon(provider)` -- delegates to `getProviderMetadataOrFallback(provider, 'neutral')` and falls back to `RobotIcon` when no metadata matches (CF-366). Canonical and legacy values (`'claude-code'`, `'codex'`, `'Claude Code'`, `'CLAUDE-CODE'`) still resolve to their brand icon; truly unknown values render the neutral glyph rather than impersonating Claude. Lives in its own file to keep `icons.tsx` JSX-only for HMR fast-refresh |
| `LoadingSkeleton.tsx` | Animated loading placeholder |
| `Modal.tsx` | Base modal component with backdrop and close handling |
| `PageHeader.tsx` | Page-level header with title and optional actions |
| `PageSidebar.tsx` | Page-level sidebar for filters and navigation |
| `Pagination.tsx` | Cursor-based pagination controls (prev/next) |
| `ProtectedRoute.tsx` | Route wrapper that requires authentication |
| `Quickstart.tsx` | Quickstart guide with copyable install/setup commands. `variant="landing"` (HomePage, full-width card above CTALinks; compact heading row with 🚀 + `Quickstart` + macOS/Linux/WSL platform glyphs; step 3 links "here" to `/sessions`; no bottom docs link) or `variant="embedded"` (default — centered layout for Sessions empty state and `QuickstartModal`, with description, platform note, and GitHub install docs link). |
| `QuickstartCTA.tsx` | Call-to-action directing users to quickstart |
| `QuickstartModal.tsx` | Modal wrapping `Quickstart` (rendered by `QuickstartCTA` on the empty Sessions page) |
| `ReadOnlyToast.tsx` | CF-483 toast that listens for the `confab:read-only` CustomEvent (dispatched by `services/api.ts` when an API call returns the `read_only_user` structured 403) and shows a transient "This is a read-only demo." message. Single toast at a time; re-firing while visible resets the dismiss timer (debounced replace). |
| `RelativeTime.tsx` | Auto-updating relative timestamp display |
| `ScrollNavButtons.tsx` | Floating scroll-to-top/bottom buttons |
| `ServerError.tsx` | Full-page server error state with auto-retry |
| `SessionEmptyState.tsx` | Empty state when no sessions exist. Includes a subtle "New to Confabulous Code? Read the docs" link to `DOCS_URL` (CF-571). |
| `ShareDialog.tsx` | Dialog for sharing sessions (public/private, recipients); revoking a share asks in a `ConfirmDialog` |
| `SortableHeader.tsx` | Table header with sort direction indicator |
| `ThemeToggle.tsx` | Light/dark theme toggle button |
| `Tooltip.tsx` | we3k shared themed tooltip: `<Tooltip content={…} disabled?>{focusableTrigger}</Tooltip>`. Shows after a ~300ms hover or immediately on keyboard focus (not on a click's focus); hides on pointer leave/press, blur, Escape and any scroll. Sets `aria-describedby` on the trigger while shown (`role="tooltip"`). Rendered in a fixed-position portal on `document.body`, positioned below the trigger, clamped to the viewport and flipped above when needed, so scroll containers and masks never clip it. Events are handled on a `display: contents` wrapper, so the trigger's own props are untouched. Fade-in only without reduced motion. First consumer: the transcript thread strip chips; existing native `title` tooltips have not migrated |
| `UpdateBadge.tsx` | Container: reads `version` from `useAppConfig()` and decides whether to show. Mounted in `Header.tsx` for authenticated users only |
| `UpdateBadgeView.tsx` | Pure presentational pill linking to the latest GitHub release; tooltip shows `current → latest` (or `(dev) → latest` when running unversioned). `severity='recommended'` (backend a minor/major version behind) renders a red "Update recommended" variant; otherwise the regular "Update available". Stories drive this directly so visuals are stable without mocking hooks |

## Key Patterns

### CSS Modules

Every component uses co-located CSS Modules (`Component.module.css`). Import as:
```tsx
import styles from './Component.module.css';
```

Use theme-aware CSS variables from `styles/variables.css` (e.g., `--color-bg-primary`, `--color-text-secondary`). Never hardcode colors.

### Storybook Requirement

All new or modified components must have a corresponding `.stories.tsx` file. Stories live alongside their component. Verify with:
```bash
cd frontend && npm run build-storybook
```

### Component Conventions

- Function components (no class components)
- Default exports for page-level components, named exports for utilities
- Props interfaces defined in the same file
- Barrel exports (`index.ts`) used sparingly -- only in `session/`, `session/cards/`, and `trends/cards/`

## Dependencies

- React 19 with hooks
- `react-router-dom` for navigation (ProtectedRoute, Header)
- `@tanstack/react-query` for data fetching (used in hooks, consumed by components)
- CSS Modules for styling (no CSS-in-JS)
