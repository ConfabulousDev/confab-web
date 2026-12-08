# Confab Frontend

React + TypeScript single-page application for the Confab dashboard. For an architectural overview, see [`src/README.md`](src/README.md).

## Tech Stack

- **React 19** with hooks
- **TypeScript** with strict mode
- **Vite** — dev server and build
- **React Router** — client-side routing with `lazy()` code splitting
- **TanStack Virtual** — virtual scrolling for large transcripts
- **TanStack Query** — server state management
- **Zod** — runtime validation of API responses (single source of truth for response types via `z.infer<>`)
- **CSS Modules** — scoped component styling, theme-aware variables in `src/styles/variables.css`
- **Storybook** — component stories alongside components
- **Vitest** — unit tests
- **@fontsource/lobster** — self-hosted Lobster wordmark font (no Google Fonts request)

## Project Layout

See [`src/README.md`](src/README.md) for the module-by-module index and data-flow diagram. Highlights:

- `src/pages/` — route components, lazy-imported in `router.tsx`.
- `src/hooks/` — data fetching (React Query; the analytics and transcript polls are hand-rolled), polling, auth, UI state.
- `src/services/` — API client wrapper (Zod-validated).
- `src/schemas/` — Zod schemas for API responses.
- `src/components/` — shared UI; session/cards live under `components/session/cards/`.
- `src/providers/` — per-provider transcript adapters (Claude Code, Codex, Cursor, OpenCode) behind a shared `ProviderAdapter` interface.
- `src/utils/` — pure helpers (formatting, date ranges, pricing, providers).
- Generated brand assets in `public/` (all-Lobster "Confabulous Code" wordmark; regenerate by hand and commit the output, the command is in each source's header):
  - `og-image.png` — the 1200×630 link-preview image, from `scripts/og-image.html` (Playwright screenshot).
  - `email-wordmark.png` — the share-invitation email header image (364×56, shown at 182×28), from `scripts/email-wordmark.html` (Playwright screenshot).
  - `favicon.svg` — the Lobster "C" as an SVG path (no font loading), from `scripts/make-favicon.mjs` (`npx -y -p opentype.js node scripts/make-favicon.mjs`). The docs site uses a copy at `docs/public/favicon.svg`.

## Development

For the full stack, run `make dev` from the repo root — see [Local Development](../README.md#local-development). Frontend-only commands:

```bash
npm install
npm run dev          # Vite dev server at http://localhost:5173 (proxies /api → :8080)
npm run build        # type-check + Vite production build
npm run lint         # ESLint (must have 0 errors)
npm test             # Vitest unit tests (one pass)
npm run test:watch   # Vitest in watch mode
npm run storybook    # local Storybook
npm run build-storybook
npm run check:mobile # build Storybook, then fail on any story overflowing a 375px screen
npm run knip         # dead-code detection
```

`check:mobile` (CI runs it after `build-storybook`) renders every story at 375×812 with `scripts/check-mobile-overflow.mjs` and fails on any element that passes the right edge, since iOS Safari pans the whole page sideways. Horizontal scrollers (`overflow-x: auto|scroll`) and `pre`/`code` are skipped; anything else intended goes in `scripts/mobile-overflow-allowlist.json` with a reason. It needs the Playwright headless shell once: `npx playwright-core install --only-shell chromium`.

### Dependency overrides

`package.json` has one npm `overrides` entry: `glob` `^14.0.6` under `@joshwooding/vite-plugin-react-docgen-typescript`. That plugin, which `@storybook/react-vite` pins at `^0.7.0`, asks for `glob ^13`, and glob 13 and its `minimatch` 10 carry advisories (Dependabot #167, #162). The override is dev-only and leaves Storybook's docgen output unchanged. Remove it once Storybook moves to a docgen plugin release that no longer needs glob 13 (0.9.x drops glob entirely).

Always run `npm run build && npm run lint && npm test` before declaring work done; see `./CLAUDE.md` for the frontend-specific commands, Storybook expectations, and theming rules, and `../CLAUDE.md` for project-wide conventions.

## Theming

The app supports light and dark themes via the `[data-theme]` attribute on `<html>`. Always use CSS custom properties from `src/styles/variables.css` (`--color-bg-primary`, `--color-text-secondary`, `--color-accent`, etc.) — never hardcode colors.

## API Integration

The dev server proxies `/api/*` to the Go backend at `http://localhost:8080` (configured in `vite.config.ts`). All API calls go through `src/services/api.ts`, which validates every response with Zod schemas from `src/schemas/` (the one raw `fetch` is the fire-and-forget client-error telemetry POST; see `src/services/README.md`). Type definitions are inferred from those schemas via `z.infer<>`.

CSRF protection is server-side via Fetch metadata headers — there is no client-side token to manage.

## License

MIT — see the repository root.
