# Frontend Development Notes

## What belongs in this file

Frontend conventions Claude would get wrong by default — commands, theme rules, build/lint/test gates. For architecture see `README.md`; for the module index see `src/README.md`. Add to this file only when the rule is (a) frontend-wide, (b) non-obvious from reading the code, and (c) Claude would get it wrong without the instruction.

## Build, lint, test

Always run from the `frontend/` directory:

```bash
npm run build && npm run lint && npm test
```

- **build**: TypeScript compile + Vite build. Must succeed.
- **lint**: ESLint, must have 0 errors (warnings are fine).
- **test**: `vitest run` (one pass, never watch mode). All tests must pass. `npm run test:watch` is the interactive watcher.

Use `npm run` — never invoke `tsc`, `eslint`, or `vitest` directly. They live in `node_modules/.bin` which `npm run` adds to PATH automatically. If commands fail with "command not found", run `npm install` first.

## API calls

Never call `fetch` directly. Add a Zod schema to `src/schemas/api.ts` and a method on a namespace in `src/services/api.ts` (`getValidated`, `getValidatedIfModified` for 304s, …); pass `cache`/`signal` through its options. Show errors with `apiErrorMessage(err, fallback)`. The only raw `fetch` is the client-error telemetry POST (`services/transcriptErrorReporting.ts`); `src/services/README.md` says why.

## Storybook

All new or modified components get a story (`Component.stories.tsx` next to `Component.tsx`). Visual regression coverage rides on Storybook in addition to unit tests.

Page stories render the real page component, never a copy of its markup: seed its React Query data with `SeededQueryProvider` (`src/test/`) and put URL state (filters, `?error=`) in a `MemoryRouter`'s `initialEntries`. A query no seed matches never fetches and stays pending, so seed every key the page reads.

```bash
npm run build-storybook   # verify stories build
npm run storybook         # local preview
npm run check:mobile      # build Storybook + fail on horizontal overflow at 375px (CI gate)
```

### Mobile overflow gate

CI renders every story at 375px and fails when any element passes the screen's right edge (`scripts/check-mobile-overflow.mjs`). iOS Safari pans the page sideways even though the app shell sets `overflow: hidden`, so don't rely on clipping. Make rows wrap (`flex-wrap: wrap`, `min-width: 0` on flex children) or truncate text with an ellipsis; put intentionally wide content (tables, code) in an `overflow-x: auto` scroller. Don't hide content to pass it. Story decorators use `width: 'Npx', maxWidth: '100%'`, never a bare fixed width. Allowlist entries (`scripts/mobile-overflow-allowlist.json`) need a reason. The first run needs `npx playwright-core install --only-shell chromium`.

## Code intelligence (TS LSP)

If the TypeScript LSP is available, use it when it helps — go-to-definition, find-references, and hover types beat grep for cross-file symbol and type work. Skip it when a plain read or grep is quicker.

## Theming

Use CSS custom properties from `src/styles/variables.css`: `--color-bg-primary`, `--color-text-primary`, `--color-accent`, `--color-border`, etc. Never hardcode colors. Test changes under both `[data-theme="light"]` and `[data-theme="dark"]`.

## Updating model pricing

The frontend bundles **no** per-model price data. The table is fetched from this app's own backend at bootstrap (`GET /api/v1/pricing`) and installed via `setPricingTable` in `src/utils/tokenStats.ts`. The single source of truth is `backend/internal/pricingsource/pricing.json` — edit prices there. Tests and Storybook install a frozen fixture (`src/test/pricingFixture.ts`) so cost arithmetic is deterministic offline.

Two flat constants are the exception: the web-search per-request price (`WEB_SEARCH_COST_PER_REQUEST`) and the fast-mode multiplier (`FAST_MODE_MULTIPLIER`) are hardcoded in `src/utils/tokenStats.ts`, mirroring `backend/internal/analytics/pricing.go`. Both sides are parity-tested against the repo-root `testdata/pricing_constants.json`, so change all three together.

## Finding dead code

```bash
npm run knip
```

Categories:

- **Unused files**: dead code — delete.
- **Unused exports**: often intentional (barrel files, public API) — use judgment.
- **Unused dependencies**: verify before removing (`@types/*` may be implicit).
