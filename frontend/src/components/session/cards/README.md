# cards/

Analytics card components for the session summary panel. Each card visualizes one category of session analytics data. Cards are managed through a central registry pattern.

## Files

| File | Role |
|------|------|
| `registry.ts` | Central card registry -- ordered list of all cards with their `shouldRender(data, ctx)` gates and `getExtraProps(ctx)`. `isCardVisible(def, data, ctx)` applies a card's gate (default `data != null`) |
| `types.ts` | `CardProps<T>`, `CardRenderContext`, `CardDefinition` interfaces |
| `Card.tsx` | Shared building blocks: `CardWrapper`, `StatRow`, `CardLoading`, `CardError`, `SectionHeader`. `CardWrapper`'s `subtitle` is a `React.ReactNode` (pedp — SmartRecapCard renders a vendor glyph inside it; plain strings still work); it takes an optional `className` for the card root (kqta: GitHubLinksCard's reveal animation), and an optional `footer` slot (zsk4) — a muted one-liner below the stat rows, used to explain why a metric is absent by design (rather than padding the card with placeholder rows). |
| `Card.module.css` | Styles owned by the `Card.tsx` building blocks themselves — currently the `.cardFooter` rule (zsk4; hairline top border + muted small text, mirroring the SmartRecapCard footer tone). The rest of card chrome (`.card`, `.cardContent`, `.statRow`, …) still lives in `SessionSummaryPanel.module.css`. |
| `useCardState.tsx` | `useCardState(data, loading, error, { title, icon })` — collapses the repeated loading/error guard at the top of every card (x8j0). Returns `CardError`/wrapped `CardLoading` (before data arrives) or `null`; callers keep their own trailing `if (!data) return null`. SmartRecapCard keeps its bespoke states. |
| `TokensV2Card.tsx` | The session Tokens card (the only one; x7tv removed the flat `TokensCard`): per-model token + cost breakdown from the `tokens_v2` tree (all providers as of 7eje). The backend omits `tokens_v2` for token-less and Cursor sessions, so the card is hidden there. Reads unmeasured-provider copy from `getAdapter(provider)` (st5f); when unmeasured, grand-total rows show "Not available". Layout mirrors the Trends "Tokens & Cost" card so the two token cards read consistently (hp73): an elevated bordered grand-total headline ("Estimated cost" + large `<CostAmount>`, carrying the `$0`/unpriced amber warning), then a summary stack ("Total Tokens" + a combined "Input / Output" row), then the provider/model tree rendered as indentation depth. Multi-provider: grouped `<section>`s with an uppercase `.providerHeader` (distinct from the model headline) + a left-indented `.providerRows` stack (per-provider cost row + model sections). Single-provider sessions (Claude/Codex; OpenCode single-vendor) drop the provider wrapper and render model sections directly under the totals. Each model section is a collapsible disclosure (d3rp): the headline is a full-width button (`aria-expanded`/`aria-controls`, keyboard-operable, rotating `ChevronIcon`) showing the formatted model label + its `<CostAmount>`, deliberately subordinate to the provider header (lighter weight, not uppercase); expanding reveals the deeper-indented Input / Output / Cache read / Cache write / Reasoning detail rows (cache/reasoning gated on `>0`). Cost stays in the always-visible headline. A card with exactly one model section total auto-expands it; with several, all start collapsed (local `useState`, no persistence). Model keys are formatted via the shared `formatModelDisplayName` (mp4e); `"<family> · fast"` keeps its suffix, `""` renders as "Unknown". CSS classes (`.totalCostRow`/`.providerHeader`/`.providerRows`/`.modelDetail`) live in `SessionSummaryPanel.module.css`, copied from `TrendsTokensCard.module.css`. |
| `SessionCard.tsx` | Session metadata: message counts, duration, models (via shared `formatModelDisplayName`), compaction stats. Provider copy comes from the adapter (CF-437, wtg6): the Messages tooltip's `userMessagesTooltip` and, in `sessionCardBreakdown.ts`, the `reasoningLabel` bar name (default Thinking) and the `collapsesEqualToolResults` rule that hides an equal Tool results bar (Codex) |
| `ConversationCard.tsx` | Turn-based metrics: user/assistant turns, avg response time, token speed (output tokens/sec, CF-525), utilization. `tokenSpeed` is precomputed by the registry's `getExtraProps(ctx)` (it needs the Tokens card's `output` plus this card's `total_assistant_duration_ms`), so the card stays presentational. For unmeasured providers (`!isTokensMeasurable(provider)` — Cursor), per-turn timing fields are null on the wire; instead of five "Not available" rows the card renders the adapter's `conversationTimingUnavailableNote` as a `CardWrapper` footer (zsk4) and shows only its real rows (user prompts; token speed as "—"). |
| `CodeActivityCard.tsx` | Code activity: distinct files read/modified, lines added/removed, Languages chart (keys are language labels such as `typescript` or `other`, counted as distinct files; exported `LanguageTooltip` shows the label as-is — h207). Row tooltips from the adapter's `codeActivityTooltips` (Codex: CF-439, m2ky). Hidden by the registry gate when there is no file or search activity |
| `ToolsCard.tsx` | Tool usage stats: per-tool success/error counts, drawn by the shared `charts/SuccessErrorBarChart` with MCP tools labelled by `formatToolName`. Its row prep drops orphan `<unknown>` entries, so a literal `<unknown>` bar never paints, even for stale ComputeResults predating the CF-438 backend skip. |
| `AgentsAndSkillsCard.tsx` | Agent and skill invocation counts with per-type breakdown. Provider-agnostic copy: Claude buckets by `subagent_type`, Codex (CF-443) buckets by `agent_role` (`"default"`, `"explorer"`). Renders for both providers via the registry's `agent_invocations + skill_invocations > 0` gate. Agents and skills share one `charts/SuccessErrorBarChart` (compact density, colours and tooltip badge from `utils/agentSkillChart`), shown only when it has rows. |
| `RedactionsCard.tsx` | Redaction counts by type (shown only when redactions exist) |
| `WorkflowsCard.tsx` | Per-run workflow subagent aggregates (CF-534): one row per run labelled `Run 1…N` (opaque `run_id` in hover title), showing agent count, a token subtotal, cost, an activity-span duration, and a `succeeded/total completed` count when the run journal was uploaded (`has_journal`). Backend-sourced (`cards.workflows`); hidden when there are no runs. |
| `SmartRecapCard.tsx` | AI-generated session recap with actionable suggestions and deep links. `MessageLink` short-circuits when `item.message_id` is empty — this is the intentional state for Codex sessions (Codex rollout JSONL has no stable per-message id; the backend `prepareCodexTranscript` synthesizes ids only for the LLM's internal use, and `codexProvider.ClearMessageIDs()` zeroes them before the card is saved). Claude sessions render the icon link; Codex sessions render plain text. The subtitle shows `time · <LLM vendor glyph> model · quota`: a local `LLM_VENDORS` map keyed by `llm_provider` (`anthropic` → `ClaudeCodeIcon`, `openai` → `CodexIcon`) renders the glyph with `role="img"` + `aria-label`/`title` "Anthropic"/"OpenAI" (pedp). This map is keyed by **LLM vendor**, not coding agent — do not fold it into `utils/providers.ts`. |
| `index.ts` | Barrel export: `getOrderedCards()`, `isCardVisible()`, `CardRenderContext` |

## Key Types

```typescript
interface CardProps<T> {
  data: T | null;      // Card data from API, null if not loaded
  loading: boolean;    // Whether data is being fetched
  error?: string;      // Error message if computation failed
  provider: string;    // Session provider id; passed to every card
}

// Panel state, built once per render by SessionSummaryPanel.
interface CardRenderContext {
  provider: string;
  cards: AnalyticsCards;
  analytics: SessionAnalytics;
  sessionId: string;
  isOwner: boolean;
  isRegenerating: boolean;     // owner Smart Recap regeneration in flight
  onRefresh: () => void;       // owner Smart Recap regeneration
}

interface CardDefinition {
  key: keyof AnalyticsCards;  // Must match backend cards map key
  title: string;
  component: React.ComponentType<CardProps<any>>;
  order: number;              // Lower = rendered earlier
  span?: 1 | 2 | 3 | 'full'; // Grid columns to span
  size?: 'compact' | 'standard' | 'tall';
  shouldRender?: (data: any, ctx: CardRenderContext) => boolean;  // The only visibility gate; default data != null
  getExtraProps?: (ctx: CardRenderContext) => Record<string, unknown>;  // Props beyond CardProps
}
```

## Card Registry Pattern

All cards are registered in `registry.ts` as an ordered array of `CardDefinition` objects. `SessionSummaryPanel` calls `getOrderedCards()` to get the sorted list, then iterates over it to render each card.

**Current card order:**
1. Smart Recap (`span: 'full'`; shown with a recap, a `smart_recap_missing_reason` placeholder, or while regenerating)
2. Tokens (standard; per-model `tokens_v2` card, hidden when its data is absent)
3. Session (standard)
4. Conversation (compact)
5. Code Activity (standard, hidden when no files were read/modified and no searches ran)
6. Tools (`span: 2`, tall, hidden when `total_calls === 0`)
7. Agents and Skills (`span: 2`, tall, hidden when no invocations)
8. Workflows (`span: 2`, hidden when `runs.length === 0`)
9. Redactions (compact, hidden when `total_redactions === 0`)

`shouldRender(data, ctx)` is the only visibility gate (wtg6). When it returns false the card's grid wrapper is not rendered at all, so no empty grid cell remains; omitted, it defaults to `data != null`. The panel applies it even while a poll refetches (`useSmartPolling` sets `loading` on every poll), so absent or empty cards never flash a skeleton. A card with a `card_errors` entry always renders, to show its error state. Cards keep only `if (!data) return null` for type narrowing — no in-card empty checks and no CSS `:empty` fallback.

**Panel slot.** `SessionSummaryPanel` has exactly one card-independent slot: right after Smart Recap it renders the session provider adapter's `unmeasuredSummaryNote` (Cursor's missing token/cost/timing note, 2qwe), whether or not the recap itself is visible.

## How to Extend

To add a new analytics card:

1. Define the card data Zod schema in `@/schemas/api.ts` and add it to `AnalyticsCardsSchema`
2. Create `NewCard.tsx` in this directory, implementing `CardProps<NewCardData>`
3. Use `CardWrapper` and `StatRow` from `Card.tsx` for consistent styling
4. Add the card to `cardRegistry` in `registry.ts` with appropriate `order`, `span`, `size`, and a `shouldRender(data, ctx)` if it should hide when its data is empty
5. If the card needs panel state or another card's data, add `getExtraProps(ctx)` to its entry. For provider-specific copy, read `getAdapter(provider)` (every card gets `provider`); add an optional field to the adapter rather than a provider-id literal
6. Create a `.stories.tsx` file with representative data
7. `SessionSummaryPanel` renders it automatically -- no changes needed there

See the `/add-session-card` skill for a full step-by-step playbook including backend changes.

## Invariants / Conventions

- Card `key` values must match the keys in the backend `AnalyticsCards` response map exactly
- A card is only mounted when its registry gate passes (or it has an error), so in the panel it receives data; standalone callers (stories, tests) may still pass `null` while loading, handled via `useCardState`
- Cards may receive an `error` string if computation failed on the backend; use `CardError` for display
- The `SmartRecapCard` is special: its gate reads `ctx` (missing reason, regeneration), it renders the quota-exceeded and unavailable placeholders itself, and a known missing reason keeps its placeholder through a background poll instead of the Loading spinner
- All cards use `CardWrapper` and `StatRow` from `Card.tsx` for visual consistency

## Design Decisions

- **Registry pattern over manual rendering**: Adding a card requires only a component file and a registry entry. A card that needs `provider` gets it as a prop; one that needs cross-card data, panel state or ctx-gated visibility uses `getExtraProps(ctx)` / `shouldRender(data, ctx)`. `SessionSummaryPanel` stays untouched; its only card-specific code is the documented note slot after Smart Recap.
- **`shouldRender` gates**: Cards like Tools and Redactions are hidden entirely when data is empty, preventing distracting empty cards in the grid.
- **Graceful degradation**: The `card_errors` field in the analytics response lets a card fail without breaking the summary panel; the card shows its own error state. Only Smart Recap ever sets one today (a failed generation).

## Testing

- `Card.test.tsx` -- `CardWrapper`, `StatRow`, `CardLoading` rendering
- `SmartRecapCard.test.tsx` -- Recap display, LLM vendor glyph (Anthropic/OpenAI), quota exceeded state, deep link handling
- `registry.test.ts` -- Registry ordering, no `*ForRegistry` wrappers, `isCardVisible` gates (default and per-card, incl. Smart Recap's ctx cases), `getExtraProps` for Smart Recap and Conversation
- `SessionCard.test.tsx` -- Duration/model/messages formatting, compaction rows
- `ConversationCard.test.tsx` -- Per-field nullability and duration formatting
- `ToolsCard.test.tsx` -- Subtitle pluralization, loading/error states, the CF-438 `<unknown>` row filter
- `AgentsAndSkillsCard.test.tsx` -- Loading/error/empty paths, agent+skill legend
- `RedactionsCard.test.tsx` -- Sort-by-count ordering, singular/plural tooltip
- `WorkflowsCard.test.tsx` -- Per-run rows, agent-count pluralization, journal status / no-journal, empty + loading states
- `CodeActivityCard.test.tsx` -- Stat rows, conditional Languages section, and the `LanguageTooltip` (language label, no `.` prefix; h207)

Chart-based card tests run under a global `recharts` mock in `src/test/setup.ts`
that invokes inline `tickFormatter` and `Tooltip.content` callbacks with a
synthetic payload so per-card `CustomTooltip` logic is exercised. The mocked
`BarChart`/`AreaChart` also expose `data-row-count`, so a card's row prep
(filters, caps) is assertable without real bars.

## Dependencies

- `@/schemas/api` for card data types (`SessionCardData`, `ToolsCardData`, etc.)
- `@/utils/tokenStats` for cost formatting (`formatCost`) and token-speed formatting (`formatTokenSpeed`, CF-525)
- `@/utils/formatting` for duration/model formatting
- `@/components/icons` for stat row icons
