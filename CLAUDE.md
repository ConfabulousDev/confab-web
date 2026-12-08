# Confab Development Notes

Main web repo. CLI lives in https://github.com/ConfabulousDev/confab (separate repo).

## What belongs in this file

Cross-cutting rules Claude would get wrong by default. Add to this file only when the rule is (a) cross-package, (b) non-obvious from reading the code, and (c) Claude would get it wrong without the instruction. If it's tied to one package, put it in that package's README. If it's tied to one subtree, put it in `backend/CLAUDE.md` or `frontend/CLAUDE.md`.

## What belongs in a README

A package README is a map, not a changelog. Each file row gives the file, a one-line purpose, and the invariants a contributor must not break: ordering, concurrency, wire/DB contracts, and "must change together" pairs.

- No ticket ids (kata refs or `CF-nnn`), no "was X, now Y" history and no line numbers. History lives in git and kata; detail belongs in code comments next to the code.
- Don't restate godoc/TSDoc or values that live in code (prices, constants, field lists). Name the symbol instead.
- An invariant that only a README states belongs in a code comment at the symbol; the README may point to it.
- When you touch a README (or a `CLAUDE.md`), trim the rows you edit to this shape.

## API documentation

Backend API is documented in `backend/API.md`. Keep it up to date when modifying API endpoints, request/response schemas, or authentication.

## Documentation maintenance

Two audiences, two doc trees:

- **Internal docs** (READMEs, `CLAUDE.md` files, `backend/API.md`) — for contributors. When changing code, update the corresponding package/module README. Keep current: file lists, exported API descriptions, invariants, dependency lists, extension checklists. If a change spans multiple packages, also check the index READMEs (`backend/internal/README.md`, `frontend/src/README.md`) and this file.
- **User-facing docs site** (`docs/` — Starlight, published at `code-docs.confabulous.dev`) — for end users and self-hosters. When changing user-visible behavior (new config var, new feature, changed CLI flow), update the corresponding page under `docs/src/content/docs/`. The sidebar tree is in `docs/astro.config.mjs`. The env-var reference and deployment walkthrough live only there (`self-hosting/configuration.md`, `self-hosting/deploy.md`); root `CONFIGURATION.md` / `SELF-HOSTING.md` are link stubs, so never add content to them.

Documentation that contradicts the code is worse than no documentation.

## Shared-code locations (DRY)

Before adding new logic, check the package README for an existing helper. Grep the package first; duplicating a regex, a SQL fragment, or a utility across packages is the most common source of drift.

- `backend/internal/analytics/` — analytics compute, per-provider dispatch (incl. sync-chunk intake hooks via `SessionProvider.Intake()`), smart recap, trends, org analytics, search index.
- `backend/internal/auth/` — auth middleware, OAuth providers, demo identity, read-only enforcement.
- `backend/internal/db/` — shared DB types/helpers, session visibility CTE, repo-filter SQL fragments (incl. read-time fork→upstream resolution from per-session `git_info`), codex sidecar.
- `backend/internal/models/` — domain types, provider identity (`NormalizeProvider`, `AllowedProviders`, legacy alias map) and `ParseGitHubURL`.
- `frontend/src/providers/` — per-provider transcript adapters behind a shared `ProviderAdapter` interface; `frontend/src/utils/providers.ts` — cosmetic registry (icon/label/color).
- `frontend/src/utils/tokenStats.ts` — canonical `TokenUsage` shape and the pricing lookup over the backend-served table (the frontend bundles no per-model prices; the two flat constants it does hardcode are parity-tested against Go via `testdata/pricing_constants.json`, and the provider id list via `testdata/providers.json`).
- For shared DB structs (`SessionDetail`, `SessionListItem`, …): use the shared column-list/Scan-target helpers and add a wire-level integration test. Full procedure in `backend/CLAUDE.md`.

## Per-area conventions

- Backend commands, sharded tests, dead-code tools → `backend/CLAUDE.md`.
- Frontend build/lint/test, Storybook, theme, knip → `frontend/CLAUDE.md`.
- Docs site (Starlight) — sentence case, IA, source-of-truth pages → `docs/CLAUDE.md`.

## Skills

- `/add-session-card` — full playbook for new analytics cards (DB migration, types, per-provider analyzers, one `regularCards` registry entry, golden wire fixtures, frontend Zod schema + component + registry, Storybook).
- `/bugfix` — TDD bug fix: write the failing test first, then the fix.
- `/cut-release` — tag, write release notes (with rigorous migration + API verification), publish via gh.
<!-- BEGIN KATA (managed by `kata init --with-agents`) -->

## kata issue tracker

This project uses [kata](https://github.com/kenn-io/kata) as its shared issue
ledger. Run `kata quickstart` at the start of each session for the full agent
contract. The short version:

- Search before creating: `kata search "<keywords>" --agent`.
- Prefer updating existing issues over duplicates (`kata comment`, `kata label add`, `kata edit`).
- Default to `--agent` for ordinary reads and mutations; use `--json` only when a script needs structured data.
- Close only verified work: `kata close <ref> --done --message "<scope + verification>" --commit <sha>`.
- If work is incomplete, label `needs-review` and comment what remains rather than closing.
- Never `kata delete` or `kata purge` without explicit user authorization.
<!-- END KATA -->
