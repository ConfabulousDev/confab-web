# transcript/

Rendering components for transcript content. Shared primitives (code blocks,
bash output, the cost bar, and the timeline layout utilities) live at the top
level and are shared by every provider's transcript pane. Claude-only components live
under `claude/` (the content-block dispatcher, the virtualized Claude timeline, and the
`attachments/` renderers for side-channel `attachment.*` rows +
`system.away_summary` blurbs); Codex-only components live under `codex/` and
consume a separate render-item model produced by `services/codexTranscriptService`.
The OpenCode and Cursor panes live in `components/session/` and use the shared
primitives directly.

## Files

| File | Role |
|------|------|
| `CodeBlock.tsx` | (shared) Prism.js syntax highlighting, copy button, line truncation and search highlighting. Auto-expands truncated content when a search match is only in the hidden part. |
| `BashOutput.tsx` | (shared) Terminal-style Bash output. The body scrolls within `maxHeight` so the exit-code and persisted-output footers stay visible. Renders Bash `toolUseResult` metadata when given (interrupted badge, persisted-output footer with the path as plain text, `returnCodeInterpretation`, `noOutputExpected` hint, `isImage` label). |
| `ReportUnknownButton.tsx` | (shared) "Report bug" link on every unknown-row surface: a prefilled GitHub issue (canonical URL, so it works self-hosted) carrying structural metadata from an `UnknownDescriptor` (`@/utils/reportUnknown`), **never message content**. |
| `UnknownRawDetails.tsx` | (shared) Collapsible raw-JSON shell for an unknown row: dashed warning box, search highlighting with auto-open on a new match, `summaryAside` and `actions` slots (clicks in `actions` don't toggle), and the selection / deep-link / search rings. Used by `codex/CodexUnknownItem` and `session/OpenCodeUnknownItem`. |
| `CostBar.tsx` | (shared) Provider-agnostic vertical cost heatmap. The caller supplies the segment layout, per-index costs and per-segment unique API-call counts; intensity is cost per API call, not total segment cost. |
| `TimelineBar.tsx` | (shared) Generic turn-based navigation rail `TimelineBar<S extends SpeakerSegment>`, used by every provider. Two stripes per turn (user gap, assistant body; tools fold into the assistant stripe), click-to-seek, tooltips labelled by the required `assistantLabel`, a position indicator, and greyed non-clickable segments when `visibleIndices` filters them out. Optional `tooltipNote` adds a muted line (Cursor: "Estimated times"). |
| `timelineFormat.ts` | (shared) `formatRowTime(iso)`, the row-header time used by Claude, Codex and Cursor rows. Durations use `formatDuration` from `@/utils/formatting`. |
| `timelineSegments.ts` | (shared) Claude segments (`useSegmentLayout`; `turnIndex` counts human prompts from 1, and a timestamp-less prompt still advances it) and the generic `useBlendedSegmentLayout` size/position hook. Defines the `BlendedSegment` and `SpeakerSegment` bases every provider's segment type aliases. |
| `timelineUtils.ts` | (shared) Provider-neutral timeline helpers: the divider rule (`shouldShowDivider`, `formatDividerLabel`, `TIME_GAP_THRESHOLD_MS`), `buildTimeDividedRows` (`index` is always the position in the passed, filtered list), `buildSameKeyNav` (skip-nav maps), the virtualized-scroll helpers (`scrollToSearchMatch`, `scrollVirtualizerToStart` / `ToEnd`, `firstIndexAtOrAfter`, `retryOnAnimationFrame`), `addCmdFListener`, and `SCROLL_NAV_COST_MODE_RIGHT`. OpenCode (frozen) still runs its own divider loop and skip-nav. |
| `useFirstVisibleIndex.ts` | (shared) Index of the topmost visible virtual row of a given `rowType`, feeding each pane's TimelineBar position indicator. `rowType` is a string, not a predicate, so an inline callback can't re-subscribe the scroll listener every render. |
| `TimeSeparator.tsx` | (shared) The divider row for idle-gap and day-boundary dividers, used by all four providers. `estimated` adds the `~` prefix and tooltip (Cursor, whose times are interpolated). |
| `RowActions.tsx` / `RowActions.module.css` | (shared) Per-row action cluster: `[prev-skip?] [next-skip?] [copy-text?] [copy-link]`. Copy-link is always rendered; copy-text hides when empty. The deep-link value is the `deepLinkMsg` prop, whatever the provider's resolver matches (Codex: the row's ISO timestamp; Cursor: the item id). Used by every Codex renderer and the Cursor pane. |
| `claude/ClaudeMessageTimeline.tsx` | (Claude) Virtualized Claude timeline: selection, scroll, search, cost bar. Computes the segment layout once and feeds both `TimelineBar` and `CostBar` so the rails line up. Selection, hover, cost badges, deep links and bar seek key on `row.allIndex`; search, skip-nav and previous message on the filtered `row.index`. Provides the subagent index through `ClaudeThreadContext`. |
| `claude/claudeVirtualItems.ts` | (Claude) `buildClaudeRows`: `buildTimeDividedRows` over the filtered messages, each row tagged with its `allIndex`. |
| `claude/claudeAgentIndex.ts` | (Claude) Pure subagent index over any Claude stream: `buildClaudeAgentIndex` pairs Agent/legacy Task launches with their results and task notifications. `agentFileName(id)` is the single frontend owner of the CLI's `agent-<id>.jsonl` naming; workflow-run subagents are not indexed, and `countAgentFiles` excludes `subagents/workflows/…`. `normalizeAgentStatus` maps raw statuses to `TranscriptThreadStatus`. |
| `claude/claudeThreadContext.ts` | (Claude) `ClaudeThreadContext` + `useClaudeThread()`. The default has an empty index, so rows rendered outside a timeline never show subagent cards. |
| `claude/SubagentCard.tsx` | (Claude) Subagent card, `launch` (replaces an Agent tool_result) or `finished` (task notification): title, type, model, status pill, stats, "Open transcript →" (only with `onOpenThread`), and the raw content collapsed. |
| `claude/ClaudeTimelineMessage.tsx` | (Claude) One Claude message row: header, content blocks, attachments, and the typed `toolUseResult` threaded into Bash and Artifact blocks. Unknown messages get a `ReportUnknownButton` and a local raw-JSON `<details>` (not `UnknownRawDetails`, whose `<summary>` would duplicate the row header). Indexed Agent launches and task notifications render as `SubagentCard`s; in a subagent thread the `agentId` badge hides and copy-link appends `&agent=`. |
| `claude/ArtifactTool.tsx` + `claude/artifactToolHelpers.ts` | (Claude) Summary cards for the `Artifact`, `ArtifactComments` and `ArtifactData` tool calls (`ArtifactToolUse`), and a link header on successful `Artifact` results (`ArtifactResult`); the raw payload stays collapsed. Only `https:` URLs become links (`isSafeHttpsUrl`); other schemes render as plain text. |
| `claude/ContentBlock.tsx` | (Claude) Content-block dispatcher (see below). |
| `claude/attachments/` | (Claude) Renderers for `attachment.*` subtypes and `system.away_summary`. See `claude/attachments/README.md`. |
| `codex/` | Codex transcript renderers. See "Codex transcript renderers" below. |

## Key Components

### ContentBlock

The central dispatcher for rendering transcript content. Routes each block type to the appropriate renderer:

- **text** -- Renders markdown via `renderMarkdownToHtml`, or pretty-prints JSON if content is valid JSON
- **thinking** -- Collapsible thinking block with icon header
- **tool_use** -- Tool name header + JSON input via `CodeBlock` (artifact tools render an `ArtifactToolUse` card)
- **tool_result** -- Success/error indicator + content (`BashOutput` for Bash results, with the message's `toolUseResult` metadata; `CodeBlock` for others; or recursion for nested blocks)
- **image** -- Renders base64 or URL images
- **unknown** -- Forward-compatibility fallback with best-effort text extraction and a `ReportUnknownButton`

All block types support optional `searchQuery` and `isCurrentSearchMatch` props for transcript search highlighting.

### CodeBlock

Syntax-highlighted code rendering with:
- **Prism.js** for syntax highlighting (bash, typescript, javascript, json, python, go, markdown, yaml, sql, css, html/xml, diff)
- **Language alias mapping** (e.g., `ts` -> `typescript`, `sh` -> `bash`)
- **Line truncation** with "Show all" toggle (auto-expands when search query matches hidden content)
- **Copy to clipboard** button
- **Search highlighting** layered on top of syntax highlighting

### Codex transcript renderers (`codex/`)

The Codex JSONL has its own shape (`{ timestamp, type, payload }` envelopes
with nested `payload.type` discriminators) and gets a parallel set of
components. They consume the normalized `CodexRenderItem` union from
`@/types/codexRenderItem`, produced by `normalizeCodexLines()` in the service
layer. Every row renderer takes the shared row chrome (`isSelected`,
`isDeepLinkTarget`, `sessionId`, search props; message rows also skip-nav
callbacks) and renders `RowActions` with `deepLinkMsg={item.timestamp}`.
Divider rows get copy-link only.

| File | Role |
|------|------|
| `CodexMessageTimeline.tsx` | Virtualized Codex timeline: selection, scroll buttons, dividers, and dispatch by `kind` (exhaustive over `CodexRenderItem`). `?msg=` is an ISO 8601 timestamp, resolved to the latest row at or before it. Computes the segment layout once for both `TimelineBar` and `CostBar`; in cost mode it prices each assistant item via `codexAdapter.calculateMessageCost`. |
| `codexTimelineSegments.ts` | `CodexTimelineSegment` and `useCodexSegmentLayout`: per turn, a user segment sized by the wall-clock gap from the prior separator (synthetic 1s for turn 1 and non-positive gaps) and an assistant segment; compaction-only slices collapse to one assistant segment. |
| `codexVirtualItems.ts` | `buildVirtualItems`: divided rows tagged `isNewSpeaker`. Only user and assistant items change the speaker; tool calls, agent messages, reasoning, separators, compactions and unknowns never break continuity. Also `skipNavKey` / `skipNavLabel`. |
| `extractCodexItemText.ts` | Per-kind search text for `useTranscriptSearch`. `turn_separator` and `reasoning_hidden` return `""` so they never match. |
| `CodexUserMessage.tsx` | User prompt row; body via `CodexMessageBody`. |
| `CodexAgentMessage.tsx` | Inter-agent message (`author → recipient`) with a blue accent so it never reads as a user prompt. Never a speaker for `isNewSpeaker` and never a user turn on the timeline bar. |
| `CodexAssistantMessage.tsx` | Assistant text ("(commentary)" styling for that phase), model badge, and cost-mode badges whose tooltip comes from the Codex adapter's `extendCostTooltip`. |
| `CodexMessageBody.tsx` | Shared user/assistant text path: JSON pretty-prints via `CodeBlock`, everything else via `renderMarkdownToHtml` (same contract as `ContentBlock`'s text block). |
| `CodexMessageImages.tsx` | Image gallery for message images and tool-call output images, with the same size caps as `ContentBlock`'s images. |
| `CodexToolCallBlock.tsx` | Paired tool call + output, dispatched by tool name to exec, apply_patch, web search, `update_plan` (one-line summary, never raw plan JSON) or a generic body. `toolNameLabel`: MCP calls as `<server> / <tool>` first, then `TOOL_NAME_LABELS`, else `Tool: <name>`. |
| `codexToolCallHelpers.ts` | Pure helpers for `CodexToolCallBlock`: copy text, shape readers, and the `update_plan` summary (`readPlanSummary`, `buildPlanSummaryText`), shared with search so the renderer and Cmd-F stay in sync. |
| `CodexTurnSeparator.tsx` | `Turn N — duration · TTFT` divider. |
| `CodexReasoningHidden.tsx` | "(reasoning hidden)" marker for encrypted `reasoning` lines. |
| `CodexCompactedDivider.tsx` | Divider for `compacted` rows, with the count of replaced messages. |
| `CodexTurnAbortedDivider.tsx` | `Turn aborted · <reason> · <duration>` divider. `turnAbortedLabel` is exported so search matches the exact rendered string. |
| `CodexUnknownItem.tsx` | Forward-compat fallback over `UnknownRawDetails`, with a `ReportUnknownButton` fed the classification (`unrecognizedType`, `CodexUnknownReason`) set in `codexTranscriptService`. |
| `codexFormat.ts` | Shared formatters: `formatDurationMs`, `leafFileName`, `stringifyForDisplay`. |
| `CodexMessage.module.css` | Message-row chrome: `.selected`, `.newSpeaker`, `.deepLinkTarget`, `.searchMatch` (declared after `.selected` / `.deepLinkTarget` so it wins the cascade), and cost badges composed from `@/styles/badges.module.css` (shared with Claude). |
| `CodexToolCallBlock.module.css` | Tool-call card chrome, with its own `.selected` / `.deepLinkTarget` / `.searchMatch`. |
| `CodexDividers.module.css` | Divider styles, with their own `.selected` / `.deepLinkTarget` / `.searchMatch`. |
| `CodexMessageTimeline.module.css` | Container, virtualizer slot, scroll chrome and the cost-bar slide-in. |

**Known gaps:**
- Plaintext `reasoning` is not rendered: every reasoning line emits a
  `reasoning_hidden` item. When plaintext arrives, extend
  `CodexReasoningHiddenItem` with a `{ decoded: true; text }` discriminator
  and render a collapsible block mirroring `ContentBlock`'s thinking treatment.
- A screenshot tool that returns a base64 image inside an unstructured
  `function_call_output.output` string is not decoded.

### TimelineBar / CostBar

Vertical navigation bars beside the transcript:
- **`TimelineBar`** (every provider): user (blue) and assistant (warm orange) stripes per turn. Each provider derives its own segments: Claude from human-prompt boundaries; Codex from turn separators; OpenCode from user-item transitions and `timeCreated` deltas; Cursor like OpenCode but from estimated timestamps, yielding zero segments (hiding the bar) when any row's time is unknown.
- **`CostBar`** (Claude and Codex, cost mode only): cost density as green intensity per API call (Claude dedupes calls by `message.id`; Codex counts assistant items).
- All bars size segments through `useBlendedSegmentLayout`. Each timeline calls its layout hook **once** and passes the result to both bars so the rails line up row-for-row.

## Key Types

```typescript
// From timelineSegments.ts — generic shape consumed by useBlendedSegmentLayout
interface BlendedSegment {
  durationMs: number;
  startIndex: number;
  endIndex: number;
  messageCount: number;
}

// Shared base for the turn-based TimelineBar — from timelineSegments.ts
interface SpeakerSegment extends BlendedSegment {
  speaker: 'user' | 'assistant';
  turnIndex: number;
}

// Every provider's segment type aliases SpeakerSegment: Claude
// (timelineSegments.ts), Codex (codex/codexTimelineSegments.ts), Cursor and
// OpenCode (session/*TimelineSegments.ts).
type ClaudeTimelineSegment = SpeakerSegment;
type CodexTimelineSegment = SpeakerSegment;
type OpenCodeTimelineSegment = SpeakerSegment;

interface BlendedSegmentLayout<S extends BlendedSegment> {
  segments: S[];
  heightPercents: number[];     // Visual height per segment
  totalSize: number;
  indicatorPosition: number;   // Current position as percentage
  findSegmentForIndex: (messageIndex: number) => { segment: S; segmentIndex: number } | null;
}
```

## How to Extend

### Adding a new content block type
1. Add the block schema to `@/schemas/claudeTranscript.ts`
2. Add a type guard (e.g., `isNewBlock`) in the same file
3. Add a rendering branch in `ContentBlock.tsx` before the unknown-block fallback
4. Update the `KNOWN_BLOCK_TYPES` list in `transcript.ts` to suppress schema drift warnings

### Adding a new Codex tool renderer

1. Identify the new tool name as it appears in `function_call.name` /
   `custom_tool_call.name` on the JSONL line.
2. Add a body component alongside `ExecCommandBody` / `ApplyPatchBody` /
   `WebSearchBody` in `codex/CodexToolCallBlock.tsx`.
3. Add a `case` in `renderBody()` and an entry in `TOOL_NAME_LABELS` so the
   header shows a friendly name instead of the generic `"Tool: <name>"`.
4. If the tool needs a per-status badge (e.g., `exit N` for exec), extend
   `renderStatusBadge()` similarly.
5. If the tool emits a paired `event_msg.*` enrichment (like
   `event_msg.patch_apply_end` does for `apply_patch`), add a case in
   `handleEventMsg()` in `services/codexTranscriptService.ts` that merges
   into the existing draft via `callIdToDraft`.

### Adding a new Codex top-level line type

1. Add the schema branch to `@/schemas/codexTranscript.ts` and include it in
   `KnownCodexLineSchema`, `KNOWN_LINE_TYPES`, and the type predicate
   `isKnownCodexLine`.
2. Add a `case` in `normalizeCodexLines()`'s top-level switch to produce a
   render item (or extend an existing item type).
3. Add a new `CodexRenderItem` variant in `@/types/codexRenderItem.ts` if
   the new line needs its own render shape. The exhaustiveness check in
   `CodexMessageTimeline.renderItem()` will force you to wire up the
   renderer.

### Adding a new syntax language to CodeBlock
1. Add the Prism.js language import at the top of `CodeBlock.tsx`
2. Add any aliases to the `languageMap` object

## Invariants / Conventions

- **Forward compatibility**: The unknown-block fallback renders any block type that doesn't match a known schema. `warnIfKnownTypeCaughtByCatchall()` logs a console warning when a known type falls through (indicates schema drift).
- **ANSI stripping**: All text content is passed through `stripAnsi()` before rendering, since Claude Code transcripts may contain terminal escape codes.
- **Search highlighting is HTML-aware**: `highlightTextInHtml()` only wraps matches in text nodes, never inside HTML tags or attributes.
- **Segment sizing blends time and message count**: Pure time-based sizing would make short assistant turns invisible; the blend (60% time, 40% message count) ensures every segment is clickable.
- **Dividers**: one divider type for idle gaps (over 5 minutes) and day boundaries (even a short gap across midnight). Cursor's dividers are always `estimated`; other providers' never are. Panes with dividers translate between item and virtual-row indices so deep-link, search and first-visible scrolling land on the right row.

## Design Decisions

- **Prism.js over alternatives**: Synchronous highlighting via `useMemo` (no layout shift). Languages loaded statically rather than dynamically to keep bundle predictable.
- **Shared segment layout**: `useSegmentLayout` is a custom hook rather than a utility function because it uses `useMemo` and `useCallback` internally.
- **Truncation with search auto-expand**: `CodeBlock` auto-expands truncated content when a search query matches only in the hidden portion, using React's "adjust state during render" pattern.

## Testing

- `ContentBlock.test.tsx` -- Block-type dispatch, plus `toolUseResult` threading into `BashOutput` for Bash results only. `CodeBlock` and `BashOutput` are stubbed via `vi.mock` to skip Prism.
- `BashOutput.test.tsx` -- Each Bash metadata state; `BashOutput.stories.tsx` has one story per state.
- `codex/CodexUnknownItem.test.tsx`, `codex/CodexReasoningHidden.test.tsx`, `codex/CodexTurnSeparator.test.tsx` -- Row rendering, search auto-open, row-actions gating, selection classes.
- `claude/claudeAgentIndex.test.ts` -- Index pairing, notifications, launch order, nested streams, status normalization.
- `claude/SubagentCard.test.tsx` -- Card content, title fallback, open action, raw details + search auto-open, status styling.
- `timelineSegments.test.ts` -- Claude `turnIndex` numbering.
- `claude/ClaudeMessageTimeline.test.tsx` -- Cost-mode scroll-nav offset and the shared-bar wiring (greying, seek, tooltip, cost rail and bar share segments).
- `claude/ClaudeTimelineMessage.test.tsx` and the Storybook stories (`claude/SubagentCard`, `claude/ContentBlock`, `CostBar`, `TimelineBar`) cover the rest.

## Dependencies

- `marked` + `dompurify` (markdown rendering and XSS sanitization, accessed via `@/utils/markdown.renderMarkdownToHtml`)
- `prismjs` (syntax highlighting in CodeBlock; includes the `diff` grammar for `apply_patch` raw views and the standard set of language grammars)
- `@tanstack/react-virtual` (CodexMessageTimeline virtualization, same as ClaudeMessageTimeline)
- `@/hooks/useCopyToClipboard` (copy button in CodeBlock and BashOutput)
- `@/utils/highlightSearch` (search match highlighting)
- `@/utils/utils` (`stripAnsi` for terminal escape code removal; `isRecord` for the Codex shape readers)
- `@/utils/markdown` (`renderMarkdownToHtml` — shared by ContentBlock, the Codex message renderers, AwaySummary, QueuedCommand; `tryParseAsJson` — shared JSON-fallback helper used before markdown rendering)
- `@/styles/markdown.module.css` (typography for rendered markdown — composed into `ContentBlock.module.css .textBlock` and `CodexMessage.module.css .markdown`)
- `@/utils/tokenStats` (`formatCost` in CostBar)
- `@/types/codexRenderItem` (Codex render-item discriminated union)
- `@/schemas/codexTranscript` (Codex Zod schemas)
