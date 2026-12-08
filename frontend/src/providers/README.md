# providers/

Per-provider transcript adapters (CF-417). `SessionViewer` and
`SessionHeader` dispatch through this layer instead of branching on
`session.provider`.

## Files

| File | Purpose |
| --- | --- |
| `types.ts` | `ProviderAdapter<TRaw, TItem, TFilterState, TToggles, TCounts>` interface, `FilterAPI`, `TranscriptPaneProps` (incl. `visibleIndices` — the item indices passing the active filter, forwarded by the Claude, Codex and Cursor panes to grey the timeline bar; optional `firstSeen`/`lastSyncAt` session bounds, read only by the Cursor pane for estimated row timestamps — ce79; and et0r's optional `activeThreadId` / `onOpenThread` / `notSynced`, read only by threads-capable panes), `TranscriptThreadRef` (et0r — one subagent thread: `id`, `fileName`, `label`, `parentThreadId` (`null` = Main, `undefined` = unknown/deep link), `launchTargetId` (the launch row "Go to parent" lands on); we3k optional display fields `status` (`TranscriptThreadStatus` = `running` \| `completed` \| `failed` \| `stopped` \| `unknown`; missing renders as unknown), `subtitle` (e.g. agent type), `model`, `durationMs`), `SessionMetaFallback` / `SessionMetaResult`. Two views of the same adapter: the per-provider concrete aliases `ClaudeAdapter` / `CodexAdapter` / `OpenCodeAdapter` / `CursorAdapter` (for implementers) and `OpaqueAdapter` (`unknown`-typed for consumers). |
| `claudeAdapter.tsx` | Wraps `claudeTranscriptService`, `useClaudeTranscriptFilters`, `ClaudeFilterDropdown`, `ClaudeTranscriptPane`. Claude has no separate "raw" stream — `TranscriptLine[]` doubles as both `TRaw` and `TItem`, with `normalize` as the identity function. Implements the optional `threads` capability (et0r): `discover` maps `buildClaudeAgentIndex` (`components/transcript/claude/claudeAgentIndex.ts`) to thread refs in launch order, labeled description → subagent_type → agentId with duplicate labels suffixed ` (2)`, ` (3)`, and fills the display fields from the same index (we3k: `status` via `normalizeAgentStatus`, `subtitle` = subagent type, `model`, `durationMs` = foreground `totalDurationMs`), so status follows task notifications as the stream polls; `fileNameFor` is `agentFileName` (`agent-<id>.jsonl`). Its `TranscriptPane` forwards `activeThreadId` / `onOpenThread` / `notSynced` to `ClaudeTranscriptPane`. |
| `codexAdapter.tsx` | Wraps `codexTranscriptService`, `useCodexTranscriptFilters`, `CodexFilterDropdown`, `CodexTranscriptPane`. `computeMeta` feeds every raw line's `timestamp` to `sessionMetaFromEpochs` (`utils/sessionMeta.ts`). Card copy (wtg6): `reasoningLabel` (Reasoning / Reasoning steps), `userMessagesTooltip` (human prompts only), `collapsesEqualToolResults`, `codeActivityTooltips` (the 0.149.1-era Searches/Files read notes, CF-439, m2ky) and `trendsFilesReadCaveat`. |
| `opencodeAdapter.tsx` | Wraps `opencodeTranscriptService`, `useOpenCodeTranscriptFilters`, `OpenCodeFilterDropdown`, `OpenCodeTranscriptPane`. `computeMeta` walks render-items' epoch-ms `timeCreated`; `calculateMessageCost` prefers the reported `info.cost`, else the pricing fallback. |
| `cursorAdapter.tsx` | Wraps `cursorTranscriptService`, `useCursorTranscriptFilters`, `CursorFilterDropdown`, `CursorTranscriptPane`. Cursor JSONL carries no model/token/cost/timestamp, so `extractModel` is always `undefined`, `computeMeta` always falls back to `firstSeen`/`lastSyncAt` (`sessionMetaFromEpochs([], fallback)`), `tokensMeasurable: false` (st5f — Summary/Trends show "Not available" instead of $0), and `calculateMessageCost` returns 0. With no per-message timestamps it also sets `conversationTimingUnavailableNote` (zsk4), which the Conversation card renders as a muted footer explaining the absent timing/utilization rows, and `unmeasuredSummaryNote` (2qwe, wtg6), the note with its docs link that `SessionSummaryPanel` renders right after Smart Recap. The pane has a turn-based `TimelineBar` minimap (zztp, sized from the estimated row times — self-hides when bounds are unknown) but no cost rail, so the adapter's `TranscriptPane` wrapper ignores the contract's `isCostMode`; it forwards `visibleIndices` (greys the minimap) and `firstSeen`/`lastSyncAt` so the pane can estimate per-row timestamps (ce79) that also size the minimap. |
| `deepLinkFilterReset.ts` | (1xn8, y1rn) `makeDeepLinkFilterReset({ findTarget, matches, revealStateFor })` builds each adapter's `useDeepLinkFilterReset` and owns the once-per-`?msg=` guard. See "Why `useDeepLinkFilterReset` is a hook-on-adapter". |
| `registry.ts` | `getAdapter(provider: string): OpaqueAdapter`, the tolerant `findAdapter(provider): OpaqueAdapter \| undefined` (unknown ids → `undefined`; used by Trends cards, which aggregate arbitrary backend provider values) and `isTokensMeasurable(providerId)` (st5f). Normalizes `provider` (lowercase, whitespace → `-`), then looks up in a record keyed by `PROVIDER_VALUES`. **Throws on unknown providers** — backend already normalizes on read, so this only fires on a backend-first rollout. `isTokensMeasurable` returns `false` only for adapters with `tokensMeasurable: false` (Cursor today); unknown ids default to `true`. `SessionViewer` uses it to hide the header's `$` cost-mode toggle for such providers (fk34). |
| `useTranscriptData.ts` | Shared hook: initial fetch + visibility-gated polling for one file, every provider. `SessionViewer` calls it for the main transcript and (et0r) once more for the active subagent thread (`fileName` undefined = no fetch). Skipped when a Storybook `seed` is supplied (the seed's lines are returned as-is, following seed changes). Changing `sessionId`/`fileName` drops the previous file's lines in the same render (jgk8: even the render pass that switches returns no lines, since `SessionViewer` derives a thread's children from it); in-flight initial loads and polls for the old file are discarded. Options: `preferCache` (reuse the adapter's in-memory cache for the initial load — revisited subagent tabs). Returns `notFound: true` when the initial load 404s (`APIError.status === 404`); while set, the poll retries the initial load (not incremental) and clears `notFound`/`error` on success. Non-404 errors keep the plain `error` state. |
| `useTranscriptData.test.ts` | et0r: skip-vs-prefer cache, no fetch without a file name, 404 → `notFound` → poll recovery, non-404 errors, same-render reset on file change (jgk8: no render pass sees the old file's lines), stale-poll discard, seed changes. |
| `registry.test.ts` | Drift guard: every `PROVIDER_VALUES` entry must resolve to a distinct adapter; unknown providers must throw from `getAdapter` and return `undefined` from `findAdapter`. Pins each adapter's card-copy fields (wtg6). |
| `claudeAdapter.test.ts` / `codexAdapter.test.ts` / `opencodeAdapter.test.ts` / `cursorAdapter.test.ts` | Per-adapter delegation + pure-method tests. Claude/Codex/Cursor assert their fetch methods are the service's loader methods (identity); OpenCode mocks its service's fetch functions with `vi.mock`. |
| `deepLinkFilterReset.test.tsx` | (wqxw, 1xn8) `renderHook` spec of every adapter's `useDeepLinkFilterReset`: hidden target resets once with `{ replace: true }`, visible/unknown/empty targets don't, no re-fire across renders; Claude (etfx) reveals each default-hidden kind (away-summary, every attachment sub-chip) by turning on only its own chip and keeps the user's other choices, and leaves noise/empty targets alone; per adapter, a `?msg=` value is handled once (re-hiding the target, or hiding a target found visible, doesn't reset; a new or cleared `?msg=` re-arms; a not-yet-loaded target isn't handled). Real-`MemoryRouter` cases drive the adapters' own `useFilters()` and prove a user's toggle survives. |

## `ProviderAdapter` interface

```ts
interface ProviderAdapter<TRaw, TItem, TFilterState, TToggles, TCounts> {
  readonly id: ProviderId;
  // ntb2: raw lines only — useTranscriptData derives items with normalize(raw).
  // Claude/Codex/Cursor assign a shared jsonlTranscriptLoader's methods here;
  // OpenCode v1 keeps its own loader (frozen, zk9n).
  fetchInitial(sessionId, fileName, skipCache?): Promise<{ raw, totalLines }>;
  fetchIncremental(sessionId, fileName, currentLineCount): Promise<{ newRaw, newTotalLineCount }>;
  normalize(raw): TItem[];
  extractModel(raw, items): string | undefined;
  computeMeta(items, raw, fallback): SessionMetaResult;
  useFilters(): FilterAPI<TFilterState, TToggles>;
  countCategories(items): TCounts;
  itemMatchesFilter(item, state): boolean;
  useDeepLinkFilterReset(items, targetId, filters): void;  // hook-on-adapter
  // CF-418: provider-specific cost adjustments. Base `calculateCost` is in
  // utils/tokenStats; the adapter applies fast multiplier / server-tool
  // dollars (Claude) or just returns base arithmetic (Codex).
  calculateMessageCost(model, usage: TokenUsage, message: TItem): number;
  extendCostTooltip?(base: string[], usage: TokenUsage, message: TItem): string[];
  // CF-436: static cost tooltip for the per-session Tokens summary card.
  readonly tokensCostTooltip: string;
  readonly tokenSpeedUnavailableTooltip?: string;          // st5f — Conversation "Token speed" tooltip when unmeasured
  readonly conversationTimingUnavailableNote?: string;     // zsk4 — Conversation card footer when no per-turn timing
  // wtg6: provider-specific summary/Trends card copy. All optional; omitted = the card's default (Claude) wording.
  readonly unmeasuredSummaryNote?: ReactNode;              // SessionSummaryPanel note after Smart Recap (Cursor)
  readonly reasoningLabel?: { short: string; full: string }; // Session card reasoning bar (default Thinking / Thinking blocks)
  readonly userMessagesTooltip?: string;                   // Session card Messages tooltip's user-messages clause
  readonly collapsesEqualToolResults?: boolean;            // Session card hides Tool results when == Tool calls (Codex)
  readonly codeActivityTooltips?: { searches?: string; filesRead?: string }; // Code Activity row tooltips
  readonly trendsFilesReadCaveat?: string;                 // Trends Files Read ⓘ when this provider is present
  // et0r: optional multi-thread transcripts (subagents as subtabs). Claude only today.
  readonly threads?: {
    discover(items: TItem[], parentThreadId: string | null): TranscriptThreadRef[];
    fileNameFor(threadId: string): string;
    countThreadFiles?(files): number;   // jgk8 — All-subagents total from session.files
  };
  FilterDropdown: FC<{ counts; filters }>;
  TranscriptPane: FC<TranscriptPaneProps>;
}
```

### Why `threads` is an optional capability

Subagent subtabs (et0r) are Claude-only today, but `SessionViewer` must stay
free of provider branching. An adapter that implements `threads` gets the
subtab strip for free: `SessionViewer` calls `discover(mainItems, null)` for
the strip, `discover(threadItems, threadId)` for the agents the open subagent
launched (remembered per parent for the visit and shown in the strip's
"Launched here" at depth 1 and the jgk8 path row deeper, never as chips), and `fileNameFor(id)` for deep links to a thread it hasn't
discovered. The optional `countThreadFiles(session.files)` gives the
All-subagents total at every depth. Either way the total is floored at the
distinct threads known this visit (a page-load snapshot can lag a live
session), so without it the total is just the known count. It then runs a second
`useTranscriptData` for the active thread's file and routes counts, filters,
deep-link reset, and the pane through it. Adapters without `threads` render no
strip and never receive `onOpenThread`.

### Why two views (concrete aliases vs `OpaqueAdapter`)

Each adapter file types its literal against its concrete-typed alias
(`ClaudeAdapter`, `CodexAdapter`, `OpenCodeAdapter`, `CursorAdapter`) so its
closures stay self-checked at compile time. The registry widens once to
`OpaqueAdapter` (all `unknown`s) so `SessionViewer` never narrows. Items come
from `fetchInitial` (via `useTranscriptData`) and are only ever handed back to
the same adapter's methods (`itemMatchesFilter`, `countCategories`,
`computeMeta`, `useDeepLinkFilterReset`, `TranscriptPane`, ...), never
inspected; the registry guarantees adapter and items came from the same
provider, so the runtime cast is safe. The widening cast in
`registry.ts` is the one approved boundary — see the file-level
`eslint-disable` block.

### Why `useDeepLinkFilterReset` is a hook-on-adapter

Providers identify deep-link targets (`?msg=`) differently and reset different
filters when the target is hidden. Each adapter builds its hook with
`makeDeepLinkFilterReset({ findTarget, matches, revealStateFor })`
(`deepLinkFilterReset.ts`). When the target row is filtered out, the hook calls
`filters.setState(revealStateFor(target, state), { replace: true })` once so
the row shows (`null` = no state can show it; no reset):

| Adapter | `targetId` | Target lookup | Reset to |
|---|---|---|---|
| Claude | message UUID | exact `uuid` match | current state + only the target's own chip (`revealClaudeFilterFor`, etfx), e.g. `attachment.hook` or `away-summary`; `null` for noise attachments and empty rows |
| Codex | ISO 8601 timestamp (CF-475) | `resolveCodexDeepLinkTarget(items, targetId)`: the latest row at or before it, as the pane resolves it | defaults + `reasoning_hidden: true` if the target is reasoning |
| Cursor, OpenCode | render-item `id` | exact `id` match | defaults (everything visible) |

Codex resolves against the full item list the same way the pane resolves
against the visible ones, so after a reset both land on the same row. Bare
digits (legacy CF-360 lineId links) resolve to nothing and land at the top.

**Once per `?msg=` value (1xn8).** `?msg=` stays in the URL after landing (it
drives the highlight, reload and copy-link), so the factory remembers the last
`targetId` it handled in a ref. A `targetId` counts as handled the first time
its row is found, hidden or not; after that, the user can hide the target's
category without the reset undoing it. A different `targetId`, or clearing
`?msg=`, re-arms the guard. A target that isn't loaded yet (live session,
thread switch) isn't marked handled.

**Stable deps.** The factory's hook destructures `{ state, setState }` from
`filters` and lists those in its effect deps, never the `filters` object:
`useFilters()` returns a fresh literal every render, so a `filters` dep
re-fires the effect on every render. `setState` is a `useCallback`; `state` is
memoized on the URL's search params (any param change, `?msg=` included, gives
it a new identity), so the effect re-runs on real URL changes and the guard
keeps those runs from resetting again.

**Known limitations.** A Claude link to a row no filter state shows (a noise
attachment subtype such as `task_reminder`, or a row with no displayable
content) changes no filters, and the Claude pane doesn't scroll to a hidden
target, so the page stays where it is. Such rows are never rendered, so no
copy-link button produces them. `file-history-snapshot`, `summary`,
`queue-operation` and `pr-link` rows have no `uuid` and can't be linked at all.
A Codex reasoning row that shares its millisecond with a later row resolves to
the later row (Codex lands on the nearest preceding visible row). Because the
guard is keyed on the `?msg=` value, a later Codex row that a future-dated
timestamp resolves to once polling appends it gets no second reset.

Putting the provider-specific find + reset logic on the adapter keeps
SessionViewer agnostic. The hook is called as
`adapter.useDeepLinkFilterReset(...)` — React's rules-of-hooks plugin accepts
property-access calls whose last segment starts with `use`. Behavior for all
four adapters is pinned in `deepLinkFilterReset.test.ts`.

## Adding a provider

1. Register the canonical id in `PROVIDER_VALUES` (`utils/providers.ts`), in the
   same position as in the backend's `models.CanonicalProviders` and the repo-root
   `testdata/providers.json`; a parity test on each side fails until all three agree.
2. Add a `'<id>'` provider block with its model families to the single price
   table, `backend/internal/pricingsource/pricing.json` (CF-515), and bump
   `updated_at`. The frontend reads the table from the backend at runtime — no
   frontend pricing edit needed. **Even when the provider has no pricing**
   (e.g. Cursor, whose transcripts carry no token/cost data), every frontend
   `Record<ProviderId, …>` literal still needs a `'<id>'` key to satisfy `tsc`:
   `activePricing` (`utils/tokenStats.ts`), `PRICING_FIXTURE`
   (`test/pricingFixture.ts`), `PROVIDER_METADATA` (`utils/providers.ts`),
   `REGISTRY` (`providers/registry.ts`), and the `DEFAULTS_BY_PROVIDER` maps in
   `test-fixtures/session.ts` and `test-fixtures/org.ts` — supply an empty `{}`
   for the pricing maps. Give the `DEFAULTS_BY_PROVIDER` entries sensible
   defaults so `makeSessionFixture('<id>')` / `makeSessionDetailFixture('<id>')`
   produce realistic test data.
3. Add the concrete alias to `providers/types.ts`
   (`export type <Name>Adapter = ProviderAdapter<TRaw, TItem, TFilterState, TToggles, TCounts>`,
   next to `ClaudeAdapter` / `CodexAdapter` / `OpenCodeAdapter` / `CursorAdapter`).
4. Write `frontend/src/providers/<id>Adapter.tsx`:
   - Type the exported literal as the step 3 alias.
   - Wrap an existing transcript service, filter hook, dropdown component, and pane component.
    - Decide `useDeepLinkFilterReset` semantics.
   - Implement `calculateMessageCost(model, usage, message)` (typically just
     `calculateCost('<id>', model, usage)` plus any provider-specific
     adjustments) and an `extendCostTooltip` if the tooltip needs extra lines.
   - Supply `tokensCostTooltip`. It renders as the title attribute on the
     per-session Tokens summary card's "Estimated cost" row.
   - Set any card-copy fields whose default (Claude) wording is wrong for the
     provider (`reasoningLabel`, `userMessagesTooltip`, `codeActivityTooltips`,
     `trendsFilesReadCaveat`, `unmeasuredSummaryNote`, …). Cards read copy from
     the adapter, never from provider-id literals.
5. Register the adapter in `registry.ts`'s `REGISTRY` map (one entry, one widening cast).
6. Run `registry.test.ts` to confirm the drift guard accepts the new id.

`SessionViewer.tsx` and `SessionHeader.tsx` should require **zero edits**.

## Invariants

- `session.provider` is constant across the lifetime of a `SessionViewer`
  mount. SessionViewer calls `adapter.useFilters()` and other adapter hooks
  unconditionally; switching providers mid-render would break the rules of
  hooks. The session-detail route already keys SessionViewer per session, so
  this holds in practice.
- `getAdapter()` is a synchronous, pure lookup. Calling it inside `useMemo`
  is unnecessary — the adapter reference is referentially stable per
  module-load.
- `OpaqueAdapter` and each concrete alias (`ClaudeAdapter`, `CodexAdapter`,
  `OpenCodeAdapter`, `CursorAdapter`) describe the same runtime object; the widening cast in `registry.ts` is the only place
  TypeScript needs to bridge the two views.

## Out of scope (handled elsewhere)

- Cosmetic per-provider strings (label, icon, brand color, copy-id menu) —
  see `frontend/src/utils/providers.ts` (CF-416).
- Canonical `TokenUsage` shape, pricing table, base `calculateCost` — see
  `frontend/src/utils/tokenStats.ts` (CF-418). The adapter's
  `calculateMessageCost` / `extendCostTooltip` build on those primitives.
- Backend provider identity — see `backend/internal/models/provider.go`
  (CF-401).
