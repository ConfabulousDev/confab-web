# github

GitHub link CRUD for associating pull requests and commits with sessions.

## Files

| File | Role |
|------|------|
| `store.go` | `Store` struct definition |
| `links.go` | `CreateGitHubLink`, `GetGitHubLinksForSession`, `GetGitHubLinkByID`, `DeleteGitHubLink` |
| `links_integration_test.go` | Integration tests for insert, upsert source/URL update, the three `overwriteTitle` branches, list ordering, empty-result, invalid-UUID → `ErrSessionNotFound`, FK violation, and the shared `ErrGitHubLinkNotFound` paths on Get/Delete |

## Key API

- **`CreateGitHubLink(ctx, link, overwriteTitle)`** -- Upserts a GitHub link (PR or commit) for a session. The unique key is `(session_id, link_type, owner, repo, ref)`. On conflict, updates `source` and `url`. Title handling depends on `overwriteTitle`: when true the new title always wins; when false the existing title is preserved if non-null (fill-only semantics for background enrichment).
- **`GetGitHubLinksForSession(ctx, sessionID)`** -- Returns all GitHub links for a session, ordered by `created_at DESC`.
- **`GetGitHubLinkByID(ctx, linkID)`** -- Returns a single link by primary key. Returns `ErrGitHubLinkNotFound` if missing.
- **`DeleteGitHubLink(ctx, linkID)`** -- Deletes a link by ID. Returns `ErrGitHubLinkNotFound` if missing.

## How to Extend

1. **New link type**: Add a new `models.GitHubLinkType` value (e.g., `"issue"`) and a migration widening the `link_type` CHECK constraint on `session_github_links` (currently `IN ('commit', 'pull_request')`, migration `000013`). Update the `sessionStatsJoins` LATERAL joins in `db/session/session.go` to aggregate the new type if it should appear in list views.
2. **Bulk upsert**: Add a batch version of `CreateGitHubLink` using multi-row INSERT with a values builder, following the pattern in `access/shares.go`.

## Invariants

- The unique constraint on `(session_id, link_type, owner, repo, ref)` ensures one link per PR number or commit SHA per session. Re-syncing the same link updates metadata without creating duplicates.
- `overwriteTitle = false` uses `COALESCE(session_github_links.title, EXCLUDED.title)` in the ON CONFLICT clause -- this preserves manually-set titles while allowing automatic enrichment to fill in missing titles.
- Invalid UUID session IDs are caught and returned as `ErrSessionNotFound` in `GetGitHubLinksForSession`.
- Read queries share `githubLinkColumns` and the `githubLinkScanTargets` helper; change both together (their order must match).

## Design Decisions

- **Upsert over insert-or-ignore**: Links can come from multiple sources (`cli_hook`, `manual`, `transcript`). Upsert ensures the latest source and URL are always recorded while preserving the creation timestamp.
- **Two-mode title handling**: The `overwriteTitle` flag supports two use cases: explicit user actions (always overwrite) and background enrichment (fill-only, don't clobber user edits).
- **Flat owner/repo/ref columns**: Stored denormalized rather than as a URL string, enabling efficient queries for PR aggregation in session list views (see the `sessionStatsJoins` LATERAL joins in `db/session/session.go`).
- **Fork→upstream resolution happens outside this package**: it's computed live at read time by `db.RepoRootExpr` from a session's own `git_info` (`remotes` + `tracking_remote`), not from PR links. `CreateGitHubLink` is intentionally pure — it has nothing to do with repo-filter collapsing. (Historical: CF-491's PR-link inference fallback was retired in CF-233; CF-510 then dropped the `session_repos` mapping table in favor of read-time resolution.)

## Testing

- Integration tests in `links_integration_test.go` cover the four store functions: insert, upsert (source/URL change preserves ID), the three `overwriteTitle` branches (overwrite, preserve, fill-null), list ordering by `created_at DESC`, empty list, invalid-UUID → `ErrSessionNotFound`, FK violation on Create, and the `ErrGitHubLinkNotFound` sentinel on both `GetGitHubLinkByID` and `DeleteGitHubLink`. Uses `testutil.SetupTestEnvironment`. End-to-end PR/commit aggregation continues to be exercised by the API-level session list tests.

## Dependencies

- `github.com/ConfabulousDev/confab-web/internal/db` -- Root DB package for types, errors, helpers (`IsInvalidUUIDError`)
- `github.com/ConfabulousDev/confab-web/internal/models` -- `GitHubLink` type with `LinkType` enum
