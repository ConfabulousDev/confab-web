# Adding a New Provider

This guide covers what it takes to add a new AI agent provider (the registry already carries Claude Code, Codex, OpenCode, and Cursor). The provider abstraction was introduced in CF-399 / CF-402 / CF-403; the registry lives in `internal/analytics/provider.go`.

## Contract

A provider implements `SessionProvider` in `internal/analytics/provider.go`:

```go
type SessionProvider interface {
    Parse(ctx context.Context, input ParseInput) (Rollout, error)
    ComputeCards(ctx context.Context, rollout Rollout) *ComputeResult
    SearchText(ctx context.Context, rollout Rollout) string
    PrepareTranscript(ctx context.Context, rollout Rollout) (xml string, idMap map[int]string, err error)
    ClearMessageIDs() bool
    Intake() IntakeSpec
}
```

- `Parse` downloads transcript bytes from `ParseInput.Store` (S3), parses them into a provider-specific `Rollout`, and returns `(nil, nil)` for an empty session (no transcript file yet). The `Rollout` is opaque — a marker interface — so each provider can use its own struct.
- `ComputeCards` maps the parsed rollout onto `ComputeResult` (the cross-provider canonical shape).
- `SearchText` returns the Weight-C content for the search index (typically: user messages + assistant final text + tool-call summaries, capped at 500 KB).
- `PrepareTranscript` builds the XML envelope (`<transcript><user>…</transcript>`) the smart-recap LLM consumes, plus an `idMap` from sequential ids to provider-specific message identifiers. The smart-recap system prompt is **provider-agnostic by design** (CF-447) — it describes the XML structure categorically, so a new provider does not need to touch the prompt; whatever element shapes you emit will be summarized correctly.
- `ClearMessageIDs` returns `true` when smart-recap annotated items should drop their MessageID (the provider has no stable frontend anchors). Codex returns `true`; Claude returns `false`.
- `Intake` declares how the sync chunk endpoint reads this provider's transcript lines (see `intake.go`).

The human-facing label ("Claude Code", "Codex") is not part of the interface: add it to `providerDisplayNames` in `internal/models/provider.go` (`models.ProviderDisplayName`, used for share-invitation wording).

## Single-goroutine contract on Rollout

Each provider's `Rollout` is **not safe for concurrent use**. The API handler and precompute worker both call methods sequentially on a given rollout instance. Providers can keep mutable cache state on the rollout without a mutex.

## Lazy-materialize for multi-file sessions

For providers whose session spans multiple files on disk (e.g. Codex's main + subagent rollouts), cache parsed files on the rollout during the first traversal so subsequent methods reuse them without a second S3 download. See `codexRollout.cachedAgents` / `cursorRollout.cachedAgents` (populated in `materialize`) for the reference implementations. The caching is invisible to callers; it just makes `ComputeCards` + `PrepareTranscript` on the same rollout cheap. Claude is the deliberate exception: `claudeRollout` caches nothing and re-streams agents on every traversal, because a session can carry hundreds of agent files (5m68).

## Registration

Register in an `init()` function in the provider's file:

```go
func init() {
    RegisterProvider(&newProvider{}, "new-canonical", "Optional Legacy Alias 1", "Optional Legacy Alias 2")
}
```

- Canonical names are stored in `sessions.session_type` by `api/sync.go::handleSyncInit`.
- Legacy aliases route to the same provider instance. Used by Confab to keep historical display-form values (e.g. `"Claude Code"`) working without backfill migrations — see CF-400 for the OSS self-hosted rationale.
- Duplicate registrations panic. Empty names panic. Both fail loudly at process start.

## Test guardrails

- `TestRegistryCoversAllowedProviders` (in `provider_dispatch_test.go`) walks every value in `models.AllowedProviders` and asserts `ProviderFor` returns a handler. **Add your provider value to `models.AllowedProviders` AND register the handler — if you miss one, this test fails immediately.**
- `TestPrecomputeGoHasNoProviderSwitchOrLiterals` (this package) source-scans `precompute.go`.
- `TestAnalyticsGoHasNoProviderLiterals` (in `internal/api/`) source-scans `api/analytics.go` for any `models.Provider*` constant.
- `TestSyncGoHasNoProviderLiterals` (in `internal/api/`) source-scans `api/sync.go` and `api/sync_read.go` the same way, with an empty allowlist. The sync-init default for old CLIs is `models.DefaultSyncProvider`.

If you reintroduce a `switch session.Provider` or hardcode a provider literal at any of these boundaries, these tests fail loudly.

## Required: sync intake hooks (`Intake()`)

`SessionProvider.Intake()` returns an `IntakeSpec` that tells the sync chunk endpoint how to read your transcript lines (mnmb). It is a **required** method: a new provider cannot compile without deciding each hook, so it can't silently inherit Claude's timestamp parser, or end up with no first message and drop out of the session list and Trends (`db.ListableSessionPredicate`).

| Field | Meaning | Today |
|---|---|---|
| `LineTimestamp func(line) *time.Time` | Time one transcript line carries; feeds `sessions.last_message_at`. nil = lines carry no time (send `metadata.latest_message_at` from the CLI instead). | Claude, Codex: `isoLineTimestamp` (top-level ISO-8601). OpenCode: `openCodeLineTimestamp` (`info.time.created`, epoch ms). Cursor: nil. |
| `FirstUserMessage func(line) string` | Server-side derivation of `first_user_message` from chunk 1 when the CLI sent none. nil = no derivation. | Codex: `codex.UserMessageFromLine`. |
| `NormalizeFirstUserMessage func(string) string` | Cleans the CLI-sent `first_user_message`; `""` drops it. nil = verbatim. | Cursor: `ExtractCursorUserPrompt` (`<user_query>` unwrap). |
| `PRLink func(line) *models.GitHubLink` | PR link from one line. nil = none. | Claude: `claudePRLinkFromLine` (`pr-link` events). |
| `AcceptsCodexRollout bool` | Allows `metadata.codex_rollout`; others get a 400. | Codex. |
| `PersistsModelSidecar bool` | Stores a transcript chunk's `metadata.model` in `cursor_session_meta`. | Cursor. |

The hooks are pure parsers. `api/sync.go::intakeFor` applies the protocol gates (transcript chunks only, chunk 1 only, a CLI-sent message wins), clamps far-future timestamps, and truncates a derived message. `TestProviderIntake` (this package) pins every provider's declaration and fails when a canonical provider has no row.

## Optional: per-provider HTTP intake metadata

CF-403 intentionally left the HTTP-intake **request schema** as typed per-provider fields: each provider declares its sub-block directly on `SyncChunkMetadata` in `internal/api/sync.go` (e.g. Codex's `CodexRollout *SyncCodexRolloutMetadata`). Per-line behaviour, and the flags that gate each sidecar, go through `Intake()` (above).

To add intake metadata for a new provider:
1. Add a typed sub-block field on `SyncChunkMetadata` (~5 lines).
2. Add a `ValidateXxxMetadata` function in `internal/validation/input.go`.
3. Call the validator in `validateSyncChunk`.
4. Gate the sidecar on an `IntakeSpec` flag, then upsert via a dedicated `internal/db/<provider>/` store in `persistChunkSidecars`, which runs after session ownership is verified and the S3 + sync_files writes succeed.

The Codex implementation (`SyncCodexRolloutMetadata` + `ValidateCodexRolloutMetadata` + `dbsession.UpsertCodexRollout`) is the reference pattern. Per-thread relationships in a sidecar table (e.g. `codex_rollouts`) keep the main `sessions` schema clean and leave room for a future thread-tree view without coupling analytics to the sidecar.

## DB-side considerations

- `sessions.session_type` has **no CHECK constraint** today. The registry is the only validation — `ProviderFor` returns an error for unknown values, which both the worker and HTTP handler treat as "skip + log".
- If a CHECK constraint is added later, it must be regenerated from `models.AllowedProviders` so legacy aliases survive.

## Per-card / per-provider file layout

Two layouts exist in this package and **both are valid** — pick the one that fits:

- **Split layout (Claude, Codex).** Each card has a dedicated analyzer file per provider, named `analyzer_<card>_<provider>.go`. `ls analyzer_*.go` shows the grid at a glance. Worth it when the per-card logic is large.
- **Consolidated layout (OpenCode, Cursor) — preferred for new providers.** A single `<provider>_compute.go` holds the orchestrator (`ComputeFromXxxRollout`) plus the cards as inline `computeXxx<Card>` functions; there are **no** `analyzer_<card>_<provider>.go` files. This is lighter when the provider's cards are small (e.g. a provider whose JSONL lacks tokens/timestamps and whose cards mostly degrade to empty). See `opencode_compute.go` / `cursor_compute.go` for the reference.

## Checklist for the new-provider author

- [ ] Add canonical name + permanent aliases to `internal/models/provider.go::CanonicalProviders` / `AllowedProviders` / `LegacyAliases`.
- [ ] Implement `SessionProvider` in `internal/analytics/<provider>_provider.go`. Include lazy-materialize if your sessions span multiple files.
- [ ] Register the provider in `init()`.
- [ ] Implement `Intake()`: line timestamp, first-message derivation and normalization, PR links, sidecar flags (see "Required: sync intake hooks"). Add the provider's row to `TestProviderIntake`.
- [ ] Implement the cards. **Either** add split per-card analyzers `analyzer_<card>_<provider>.go` (cards: tokens, session, tools, code_activity, conversation, agents_and_skills, redactions) **or** follow the consolidated layout with inline `compute<Provider><Card>` functions in `<provider>_compute.go` (preferred). Update the README provider notes either way.
- [ ] Implement transcript XML emission (`analyzer_smart_recap_<provider>.go`, `PrepareXxxTranscript`) and search-index extraction (`<provider>_search.go`). Keep the orchestrator (`ComputeFromXxxRollout`) thin.
- [ ] Optional: typed HTTP-intake metadata sub-block (above). Providers whose transcript lines lack a timestamp can carry one as chunk metadata (see Cursor's `latest_message_at` in `internal/api/sync.go` + `backend/API.md`).
- [ ] Frontend adapter — see `frontend/src/providers/README.md` for the matching frontend checklist.
- [ ] Per-provider test fixtures in `frontend/src/test-fixtures/session.ts::DEFAULTS_BY_PROVIDER`.
- [ ] Pricing: add the provider's families to the single source `backend/internal/pricingsource/pricing.json` (provider-nested) and bump `updated_at`. The frontend reads the table from the backend at runtime — no second table to update.
- [ ] Ensure `TestRegistryCoversAllowedProviders` passes (it will if step 1 + step 3 are in sync).
