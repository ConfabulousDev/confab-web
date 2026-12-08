---
name: add-session-card
description: Add a new analytics card to the session summary panel. Covers the database migration, card types, per-provider analyzers, the regular-card registry entry, golden wire fixtures, and the frontend Zod schema, component, registry entry and Storybook stories.
---

# Add Session Analytics Card

Add a new regular analytics card to the session summary panel.

## Overview

A regular card is deterministic and line-count-validated. Each one has:
- its own table, `session_card_<key>`: the four header columns plus one `data JSONB` column holding the card's wire shape;
- a version constant: bump it to recompute every stored card;
- an analyzer per provider that fills the card's `XCardData` in `ComputeResult`;
- **one entry in the regular-card registry** (`backend/internal/analytics/card_registry.go`). The registry drives the store (`GetCards`/`UpsertCards`), validity (`Cards.AllValid`, `Cards.ServableStale`), the API map (`Cards.ToResponse`) and the staleness SQL of the three precompute `Find*` queries. You never edit those by hand.
- a frontend Zod schema, component and `registry.ts` entry.

Smart recap is **not** a template: it is the only time-based (LLM) card, with its own table, staleness query, lock and quota, and it stays outside the registry. Don't copy its patterns.

## Instructions for Claude

Use **TodoWrite** to track the phases. Run the registry unit tests early (`cd backend && go test -short ./internal/analytics/`): they name every hand-written piece still missing.

### Phase 1: Plan the card

- [ ] What the card shows, and its JSON wire shape (snake_case keys).
- [ ] Which transcript data feeds it, per provider: Claude Code, Codex, Cursor. OpenCode gets no analyzer (Phase 4).
- [ ] **Always written, or hidden when empty?** Every regular card is written for every session (empty data when it doesn't apply), so it takes part in the staleness gate uniformly. Whether the API serves an empty card is the registry `serve` hook's choice (Phase 5); whether the panel shows it is the frontend `shouldRender`'s (Phase 7).

### Phase 2: Migration

Get the next number: `ls backend/internal/db/migrations/*.up.sql | sort | tail -1`.

`backend/internal/db/migrations/000XXX_session_card_<key>.up.sql`:
```sql
CREATE TABLE session_card_<key> (
    session_id UUID PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    version INT NOT NULL DEFAULT 1,
    computed_at TIMESTAMPTZ NOT NULL,
    up_to_line BIGINT NOT NULL,

    data JSONB NOT NULL DEFAULT '{}'
);

CREATE INDEX idx_session_card_<key>_version ON session_card_<key>(version);
```

`000XXX_session_card_<key>.down.sql`:
```sql
DROP TABLE IF EXISTS session_card_<key>;
```

Then add `"session_card_<key>"` to `db.AllCardTableNames` (`backend/internal/db/invalidation_targets.go`). The list stays in `db`, not analytics (import-graph rule 4); the admin invalidation UI serves it, and `TestRegularCards_TablesMatchAllCardTableNames` keeps it equal to the registry tables plus smart_recap.

### Phase 3: Types (`backend/internal/analytics/cards.go`)

```go
const <Name>CardVersion = 1 // v1: <what this version computes>

// <Name>CardData is the <name> card's wire shape.
type <Name>CardData struct {
    MyMetric int64          `json:"my_metric"`
    ByKind   map[string]int `json:"by_kind"`
}

// <Name>CardRecord is the DB record for the <name> card.
type <Name>CardRecord struct {
    CardHeader
    Data <Name>CardData `json:"data"`
}
```

Add `<Name> *<Name>CardRecord` to the `Cards` struct. Write no `IsValid`, `header()` or validator code: validity comes from the registry.

`<Name>CardData` is embedded in `ComputeResult` (Phase 5), so its Go field names are promoted there and must not collide with another card's. Rename the Go field and keep the json tag if they would (see `ToolsCardData.TotalToolCalls`, `json:"total_calls"`).

### Phase 4: Analyzers, one per provider

Each analyzer writes the card's data into the provider's `ComputeResult`. File names follow `analyzer_<card>_<provider>.go`.

- **Claude Code**, `analyzer_<card>_claude.go`: a streaming `FileProcessor` (`file_processor.go`). `computeStreaming` (`claude_compute.go`) calls `ProcessFile(file, isMain)` once for the main transcript, then once per agent file as it streams, then `Finalize(hasAgentFile)`. Never collect files and loop over them later: agent files are dropped after the processors see them.
  ```go
  // <Name>Analyzer extracts <name> metrics from Claude transcripts.
  type <Name>Analyzer struct {
      result <Name>CardData
  }

  func (a *<Name>Analyzer) ProcessFile(file *TranscriptFile, isMain bool) {
      if !isMain {
          return // main-only analyzers stop here
      }
      for _, line := range file.Lines {
          if line.IsAssistantMessage() {
              // ...
          }
      }
  }

  func (a *<Name>Analyzer) Finalize(hasAgentFile func(string) bool) {}

  // Result returns the card's data.
  func (a *<Name>Analyzer) Result() *<Name>CardData { return &a.result }
  ```
  Instantiate it in `computeStreaming`, add it to the `processors` slice, and set `<Name>CardData: *<name>Analyzer.Result()` in the returned `ComputeResult`.

  Useful helpers: `file.AssistantMessageGroups()` (assistant lines deduplicated by `message.id`: use it for token and response counts), `file.BuildToolUseIDToNameMap()`, and on `TranscriptLine` `IsUserMessage`, `IsAssistantMessage`, `IsHumanMessage`, `IsToolResultMessage`, `IsCompactBoundary`, `GetTimestamp`, `GetToolUses`, `GetContentBlocks`, `GetAgentResults`, `GetModel`, `HasTextContent`, `HasThinking`.
- **Codex**, `analyzer_<card>_codex.go`: a `computeCodex<Name>(result *ComputeResult, r *codex.ParsedRollout)` called from `computeFromCodexRollout` (`codex_compute.go`), per rollout (accumulate with `+=`) or main-only, like its neighbors.
- **Cursor**: inline in `computeFromCursorRollout` (`cursor_compute.go`). Leave the zero value if Cursor has no data for it.
- **OpenCode is frozen (zk9n)**: add no analyzer and don't touch `opencode_*.go`. OpenCode sessions keep the zero Data from `newComputeResult()`.

If the Data has a map, initialize it in `newComputeResult()` (`compute_result.go`), which the Codex, OpenCode and Cursor orchestrators start from; the Claude analyzer must return a non-nil map too. The frontend's record schemas aren't nullable, so a map should be stored as `{}`, never `null`.

### Phase 5: Wire it in (backend)

1. **`ComputeResult`** (`compute_result.go`): embed `<Name>CardData`. `TestComputeResult_NoPromotedNameCollisions` (`to_response_golden_test.go`) fails on a duplicate promoted name; add the type to the embedded list it checks.
2. **`ToCards`** (`store.go`): one line stamping the record:
   ```go
   <Name>: &<Name>CardRecord{header(<Name>CardVersion), r.<Name>CardData},
   ```
3. **Registry entry** (`card_registry.go`): one `newRegularCard` call in `regularCards`. Append it at the end unless there's a reason not to: the order is ToResponse's ComputedAt fallback order (`TestRegularCards_Order` pins it).
   ```go
   newRegularCard("<key>", <Name>CardVersion, []string{"data"},
       func(c *Cards) **<Name>CardRecord { return &c.<Name> },
       func(r *<Name>CardRecord) []any { return []any{jsonCol[<Name>CardData]{&r.Data}} },
       func(r *<Name>CardRecord) (any, bool) {
           d := r.Data // coerce a copy: the cached *Cards may be shared
           d.ByKind = nonNilMap(d.ByKind)
           return d, true // return false to hide the card (e.g. d.MyMetric > 0)
       }),
   ```
   - The key is the API `cards` map key; the table is `session_card_<key>`.
   - The `cols` func lists the data columns' targets in column order (`[]string{"data"}` → one `jsonCol`). The same pointers serve Scan and the upsert binds, so there is no separate bind list.
   - `serve` returns a value, not a pointer (`prepareStats` type-asserts values).

   That's all: `GetCards`/`UpsertCards`, `AllValid`/`ServableStale`, `ToResponse` and the `FindStaleSessions` / `FindStaleSmartRecapSessions` / `FindStaleSearchIndexSessions` SQL (joins, version checks as bound `$N` params, `LEAST` terms) now include the card.
4. The registry tests check the rest: `TestRegularCards_CoverEveryCardsField` (the `Cards` field), `TestToCards_StampsEveryRegistryCard` (the `ToCards` line), `TestRegularCards_TablesMatchAllCardTableNames` (`db.AllCardTableNames`), `TestRegularCards_ColumnTargetsMatchColumns` (the `cols` list).

### Phase 6: Backend tests

- Analyzer tests per provider (`analyzer_<card>_claude_test.go`, `analyzer_<card>_codex_test.go`), plus Cursor coverage in `cursor_compute_test.go`.
- **Golden wire fixture**: add the card to `goldenFullCards()` in `to_response_golden_test.go` (and to the hidden/coerced case if it hides or coerces), then regenerate:
  ```bash
  cd backend && go test ./internal/analytics -run TestToResponse_Golden -update
  ```
  Commit the changed `testdata/analytics_response/*.json`. `frontend/src/schemas/api.test.ts` parses these files with the real Zod schema and requires `full.json` to carry every key the schema declares, so the frontend tests fail until Phase 7 adds the schema, and fail if the golden lacks the card.
- Store round trip: `TestStore_UpsertGetCards_RoundTrip` builds every card in `buildAllCards` (`store_roundtrip_integration_test.go`); add yours with non-zero values.
- The staleness gate `TestStalenessQueries_EveryRegularCard` covers the new table automatically (it reads `db.AllCardTableNames`).

Run backend tests (Docker must be running; set `DOCKER_HOST` if your socket isn't the default, e.g. `unix://$HOME/.orbstack/run/docker.sock`):
```bash
cd backend && go test ./...
```

### Phase 7: Frontend

1. **Zod schema** (`frontend/src/schemas/api.ts`): a `<Name>CardDataSchema` matching the wire shape (maps as non-nullable `z.record`, since the backend stores `{}`), an entry `<key>: <Name>CardDataSchema.optional()` in `AnalyticsCardsSchema`, and `export type <Name>CardData = z.infer<typeof <Name>CardDataSchema>;`.
2. **Component** (`frontend/src/components/session/cards/<Name>Card.tsx`):
   ```tsx
   import { CardWrapper, StatRow, CardLoading } from './Card';
   import type { <Name>CardData } from '@/schemas/api';
   import type { CardProps } from './types';

   export function <Name>Card({ data, loading }: CardProps<<Name>CardData>) {
     if (loading && !data) {
       return (
         <CardWrapper title="<Display Name>">
           <CardLoading />
         </CardWrapper>
       );
     }
     if (!data) return null;
     return (
       <CardWrapper title="<Display Name>">
         <StatRow label="My Metric" value={data.my_metric} tooltip="What this metric means" />
       </CardWrapper>
     );
   }
   ```
3. **Registry entry** (`registry.ts`): import the component and add a `cardRegistry` entry (`key`, `title`, `component`, `order`, optional `span`/`size`/`shouldRender`/`getExtraProps`). Update `registry.test.ts`. Do **not** touch `index.ts`: it only re-exports `getOrderedCards` and `isCardVisible`.
4. **Storybook**: `<Name>Card.stories.tsx` (title `Session/Cards/<Name>Card`) with at least `Default` and `Loading` stories, plus an empty-data story if the card can be empty.

#### Conditional rendering and grid layout

The registry's `shouldRender(data, ctx)` is the **only** visibility gate (wtg6). Omitted, it defaults to `data != null`. Cards that shouldn't show when their data is empty declare it:

```typescript
{
  key: 'my_card',
  title: 'My Card',
  component: MyCard,
  order: 5,
  span: 2,
  shouldRender: (data: MyCardData | null) => !!data && data.total_count > 0,
}
```

The panel applies the gate even while a poll refetches (`loading` is true on every poll), so a hidden card never flashes a skeleton or leaves an empty grid cell. Don't add an in-component `if (data.total_count === 0) return null` — keep only `if (!data) return null` for type narrowing. There is no CSS `:empty` fallback.

Every card receives `provider` (`CardProps.provider`); read provider-specific copy from `getAdapter(provider)`, never a provider-id literal. A card that needs panel state or another card's data gets it from `getExtraProps(ctx)` on its registry entry — `SessionSummaryPanel` stays untouched.

### Phase 8: Gates

From the repo root, `make check` is the full pre-PR gate (backend and frontend). For quicker frontend loops: `cd frontend && npm test` (`vitest run`, one pass; `npm run test:watch` watches), `npm run lint`, `npm run build`, `npm run build-storybook`.

### Phase 9: Docs

- `backend/API.md`: the card's shape in the analytics response.
- `backend/internal/analytics/README.md`: the Files table rows for any new files.
- If the card is user-visible, the docs-site page under `docs/src/content/docs/` that describes the session summary.

## Changing an existing card

Bump the card's version constant whenever its compute changes, with a `// vN: <why>` note. Every stored card of that type then fails validity and the staleness SQL, and the worker recomputes it; no migration is needed unless the columns change.

## Checklist before commit

- [ ] Migration creates and drops the table; `db.AllCardTableNames` lists it
- [ ] Version const, `XCardData`, `XCardRecord`, `Cards` field
- [ ] Analyzers for Claude, Codex and Cursor (none for OpenCode); maps initialized in `newComputeResult`
- [ ] `ComputeResult` embeds the Data; `ToCards` line; one registry entry (with `serve` hiding/coercing as needed)
- [ ] `goldenFullCards` carries the card; goldens regenerated with `-update`
- [ ] Zod schema + `AnalyticsCardsSchema` entry; component; `registry.ts` entry (`shouldRender` if it hides when empty); `registry.test.ts`; stories
- [ ] `make check` passes (backend with Docker, frontend incl. `api.test.ts`)
- [ ] `backend/API.md` and the analytics README updated
