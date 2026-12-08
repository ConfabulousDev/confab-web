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
| `CodeBlock.tsx` | (shared) Syntax-highlighted code with Prism.js, copy button, line truncation, and search highlighting |
| `BashOutput.tsx` | (shared) Terminal-style bash command output with error styling. The output body (`.bashContent`) caps at `maxHeight` (default 400px) and scrolls (`overflow-y: auto`) so long output stays inside the frame and the exit-code / persisted-output footers (rendered as siblings) remain visible. Surfaces Bash `toolUseResult` metadata (CC ≥ 2.1.143) when threaded in: an `interrupted` badge, a persisted-output footer (`Output truncated — N KB persisted to <path>`, path as plain text, no link/fetch), `returnCodeInterpretation` alongside the exit code, a `noOutputExpected` empty-stdout hint, and an `isImage` gate that labels (does not yet decode) image output |
| `ReportUnknownButton.tsx` | (shared, CF-574) Small inline icon + text "Report bug" link shown on every UNKNOWN render surface (Claude message / content block, Codex line, OpenCode line). Takes an `UnknownDescriptor` (see `@/utils/reportUnknown`), reads the Confab app version from `useAppConfig`, and renders an `<a target="_blank" rel="noopener noreferrer">` to a prefilled GitHub issue with structural metadata only — never message content. Works on self-hosted (canonical hardcoded URL) |
| `UnknownRawDetails.tsx` | (shared, CF-574) Provider-agnostic collapsible `<details>` shell for an unknown row: dashed warning box, click-to-expand raw JSON `<pre>` (caller pre-stringifies; HTML-escaped + search-highlighted; auto-opens on the rising edge of a query match via `@/hooks/useOpenOnRisingEdge`), summary slots for a right-aligned `summaryAside` (timestamp) and `actions` (Report button / row actions — clicks there don't toggle the details), and the selection / deep-link-pulse / search-match rings. Consumed by `codex/CodexUnknownItem` and `session/OpenCodeUnknownItem` so the behavior + rings live in one place |
| `CostBar.tsx` | (shared) Provider-agnostic vertical cost heatmap bar. Driven by `{ layout, costByIndex, segmentUniqueCounts, totalCost, onSeek }` — caller computes the layout (via `useSegmentLayout` / `useCodexSegmentLayout`) and the per-segment unique-call counts (`message.id` dedup for Claude; assistant-kind count for Codex). Intensity = cost per API call (CF-362) |
| `TimelineBar.tsx` | (shared) Generic vertical turn-based navigation rail `TimelineBar<S extends SpeakerSegment>`. Each turn emits up to two clickable segments — a user thinking-gap stripe and an assistant body stripe (tools fold into the assistant stripe — 2-color). Click-to-seek, hover tooltips (`User: 30s, 1 item` / `<assistantLabel>: 5m, 12 items`), position indicator, and CF-361 greyed/`(N filtered)` rendering when `visibleIndices` is supplied. Required props: `layout`, `onSeek`, `assistantLabel`. Optional `tooltipNote` (zztp) appends a muted second line to every tooltip — Cursor passes `"Estimated times"` because its per-row times are interpolated, not real (ce79); other providers omit it. Consumed by Claude (`assistantLabel="Claude"`, 41a9), Codex (`assistantLabel="Codex"`), OpenCode (`assistantLabel="Assistant"`), and Cursor (`assistantLabel="Assistant"`, with `tooltipNote`). Emits a provider-neutral `data-timeline-segment` attribute |
| `timelineFormat.ts` | (shared) `formatRowTime(iso)` — the `06:04:05 PM` row-header time used by every Claude, Codex and Cursor row (y1rn). Tooltip durations (`1h 15m` / `5m 30s` / `500ms`) use `formatDuration(ms, { precision: 'ms' })` from `@/utils/formatting` (kqta) |
| `timelineSegments.ts` | (shared) Claude segment compute (`useSegmentLayout`; `turnIndex` counts human prompts from 1, shared by a turn's user + assistant segments, a timestamp-less prompt still advances it — 41a9) + generic `useBlendedSegmentLayout` hook (size + position math). Defines the `BlendedSegment` base and the `SpeakerSegment` base (`speaker` + `turnIndex`) that the Claude / Codex / Cursor / OpenCode segment types alias so they fit the shared `TimelineBar` |
| `timelineUtils.ts` | (shared) Provider-neutral helpers shared by all 4 timelines: `shouldShowDivider` (6h7m — pure epoch-ms day-boundary/idle-gap divider decision: `{ show, dayChanged }`, unifying the day-change and pre-existing >5min idle-gap dividers into one divider type) + `formatDividerLabel` (full "Weekday, Month Day" text when `dayChanged`, else the existing today/not-today idle-gap time text), `TIME_GAP_THRESHOLD_MS`, y1rn's `buildTimeDividedRows(items, timeMsOf)` (the one divider loop behind the Claude, Codex and Cursor virtual rows: `TimeDividedRow<T>` = `{ type: 'item', item, index }` with `index` always the position in the passed (filtered) list, or `{ type: 'separator', label }`; each timed item is compared with the last item that had a time, and `undefined`/NaN times get no divider) and `buildSameKeyNav(items, keyOf)` (`{ next, prev }` same-key skip-nav maps by position; a null key skips the row — Claude keys by role label, Codex by `skipNavKey`, Cursor by kind), `retryOnAnimationFrame` (virtualizer scroll positioning), `addCmdFListener` (Cmd/Ctrl+F intercept that opens the search bar — CF-359), and `SCROLL_NAV_COST_MODE_RIGHT` (CF-369 — 56px rightOffset both timelines pass to `ScrollNavButtons` in cost mode so the floating buttons clear the CostBar / TimelineBar rail). cca0 virtualized-scroll helpers used by the 4 panes: `scrollToSearchMatch(virtualizer, getScrollEl, virtualIndex)` (centers the match row, waits 6 frames for `scrollToIndex` retries to settle, then retries up to 10 frames to `scrollIntoView` the row's first `<mark>`; returns the cancel fn the search effect returns), `scrollVirtualizerToStart` / `scrollVirtualizerToEnd(virtualizer, lastIndex)` (retry until index 0 / `lastIndex` is visible — Claude and Codex `ScrollNavButtons`), and pure `firstIndexAtOrAfter(items, start, lookup)` (first defined `lookup(items[i])` for `i >= start` — Codex/Cursor/OpenCode bar seek). Each pane keeps its own index translation + selection state around the scroll helpers; OpenCode (frozen) still runs its own divider loop and skip-nav |
| `useFirstVisibleIndex.ts` | (shared, cca0) `useFirstVisibleIndex(scrollRef, virtualizer, virtualItems, rowType)` — the `index` of the topmost visible virtual row whose `type === rowType` (skipping divider rows), re-scanned on a passive scroll listener and once on attach; starts at 0 and holds its last value while no matching row is visible. Feeds every pane's TimelineBar position indicator when nothing is hovered. Every pane passes `'item'` and gets a filtered index; Claude translates it to an `allMessages` index for its bar (y1rn). A string discriminator (not a predicate) so an inline callback can't re-subscribe the listener each render |
| `TimeSeparator.tsx` | (shared, 6h7m) Presentational divider row (line — label — line), replacing 4 copies of the same markup. Takes `label: string` and an optional `estimated?: boolean` (renders the muted `~` prefix + "estimated" tooltip Cursor uses elsewhere, via the exported `ESTIMATED_TIME_TOOLTIP`). Consumed by all 4 providers' virtualized timelines/panes for both the idle-gap and day-boundary dividers |
| `claude/ClaudeMessageTimeline.tsx` | (Claude) Virtualized timeline (TanStack Virtual) that renders the Claude transcript. Owns selection/scroll state, search, cost bar. CF-362/41a9: computes `useSegmentLayout(allMessages, …)` ONCE and feeds it to both the shared `TimelineBar` (`assistantLabel="Claude"`) and the `CostBar`; bar clicks seek to the first visible message at or after the segment start (`firstIndexAtOrAfter`, as Codex/Cursor). Virtual rows (incl. divider injection) come from `claude/claudeVirtualItems.ts`; selection, hover, cost badges, deep links and bar seek key on `row.allIndex`, search / skip-nav / previous message on the filtered `row.index` (y1rn D1). Bar greying uses the optional forwarded `visibleIndices` prop (SessionViewer's Set; `undefined` = no greying). Mirror of `codex/CodexMessageTimeline`. et0r: builds `buildClaudeAgentIndex(allMessages)` and provides it with `activeThreadId` / `onOpenThread` through `ClaudeThreadContext` so rows and attachment renderers can render subagent cards |
| `claude/claudeAgentIndex.ts` | (Claude, et0r) Pure subagent index over any Claude stream (main or a subagent's file). `buildClaudeAgentIndex(messages)` → `{ agents (by agentId, launch order), byToolUseId }` of `ClaudeAgentInfo` (`agentId`, launching `toolUseId`, `resultMessageUuid`, description (`toolUseResult.description` ?? tool_use input), `subagentType`, model (`resolvedModel` ?? input), status — `running` for `async_launched`, `completed`, `error` for `is_error`, or the latest notification `<status>` — foreground stats, `fileName`, `lastNotificationUuid`). Pairs `Agent`/legacy `Task` tool_use blocks with the user tool_result whose sibling `toolUseResult` (narrow Zod schema) carries `agentId`; results without a paired Agent/Task tool_use are ignored. `parseTaskNotification` / `getTaskNotificationText` (user string content or `queued_command` attachment in `task-notification` mode) / `findNotifiedAgent` (by task id, then tool-use id — background-command notifications match nothing). `agentFileName(id)` is the single frontend owner of the CLI's flat `agent-<id>.jsonl` naming; workflow-run subagents are not indexed. jgk8: `countAgentFiles(files)` counts flat `agent` files at every spawn depth, excluding `subagents/workflows/…` paths (the Claude adapter's `threads.countThreadFiles`). we3k: `normalizeAgentStatus(status)` maps raw statuses to the shared `TranscriptThreadStatus` (`running`, `completed`, `error`/`failed` → `failed`, `killed` → `stopped`, anything else → `unknown`), used by the Claude adapter's thread refs and `SubagentCard` |
| `claude/claudeThreadContext.ts` | (Claude, et0r) `ClaudeThreadContext` (`agentIndex`, optional `onOpenThread`, `activeThreadId`) + `useClaudeThread()`. Default value has an empty index, so rows rendered outside a timeline never show cards |
| `claude/SubagentCard.tsx` | (Claude, et0r) Card for a subagent: `launch` variant (in place of an Agent tool_result) and `finished` variant (task notification, with its own status + summary). Shows title (description → subagent_type → agentId), type chip, model, status pill (we3k: the `normalizeAgentStatus` word — running / completed / failed / stopped / unknown — with info / success / error / neutral styling), foreground stats (duration, tokens, tool uses), an "Open transcript →" button (only when `onOpenThread` is given), and the raw content in a collapsed `<details>` that auto-opens when the row becomes the active search match |
| `claude/claudeVirtualItems.ts` | (Claude, 6h7m) Pure `buildClaudeRows(messages, messageToAllIndex)` → `ClaudeRow[]`: the shared `buildTimeDividedRows` over the filtered messages (a timestamp-less `summary` line doesn't hide a real day/gap boundary), with each item row tagged `allIndex`, its position in `allMessages` (y1rn D1) |
| `claude/ClaudeTimelineMessage.tsx` | (Claude) Single Claude message row — header (role, model, timestamp, cost), content blocks, attachments. Extracts the message's sibling `toolUseResult` as a typed `BashToolResult` via `getBashToolUseResult` (user messages only; skips subagent `agentId` results) and threads it into each tool_result `ContentBlock`, and as a typed `ArtifactToolResult` via `getArtifactToolUseResult` (any user-message object; only consulted for `Artifact` results). CF-574: on a genuinely-unrecognized message (`isUnknownClaudeMessage` from `claudeCategories` — excludes known-but-unlabeled types like `pr-link`) the otherwise-empty body shows a `ReportUnknownButton` (`surface:'message'`). btxt: that body also renders the local `UnknownRawJson` sub-component — a collapsed-by-default `<details>` wrapping a `CodeBlock` of `stringifyUnknownClaudeMessage(message)`, auto-opened on the rising edge of `isCurrentSearchMatch` (`useOpenOnRisingEdge`). Not the shared `UnknownRawDetails` shell, whose own `<summary>` would duplicate this row's header chrome. et0r (via `useClaudeThread`): a tool_result block whose `tool_use_id` is an indexed Agent/Task launch renders as a `SubagentCard` `launch` (block collapsed under "Raw result"); a user `<task-notification>` for an indexed agent renders a `SubagentCard` `finished` (XML under "Raw notification"); other notifications stay plain text. The `agentId` badge is hidden inside that agent's own thread, and copy-link appends `&agent=<activeThreadId>` in a subagent thread. Filter category, role label, and search text are unchanged |
| `claude/ArtifactTool.tsx` + `claude/artifactToolHelpers.ts` | (Claude) Renderers for Claude Code's claude.ai artifact tools. `ArtifactToolUse`: one summary card for `Artifact`, `ArtifactComments` and `ArtifactData` tool_use inputs (`isArtifactToolName` gates; `describeArtifactToolInput` builds the card model). Header: tool label (Artifact / Artifact comments / Artifact data) + action label — for `Artifact`, Publish (no `action`), Upload asset, Create from type, Quickstart, else the capitalized `action`; for the siblings the capitalized `action`, omitted when missing. `Artifact` gets hand-labeled fields first (target file path(s) / URL; title, description, path, intent, scope, type, prompt, label, icon rows; From type / Copy from link rows; chips for edit / file / asset counts, capabilities, force, pin). Every remaining top-level field, on all three tools, renders generically: non-empty strings, numbers and booleans as rows keyed by the field name, non-empty objects / arrays as count chips (`query: 1 key`, `batch: 4 items`). `ArtifactResult`: leads a successful `Artifact` result with a link to the artifact (title + `Version N`, from `getArtifactResultLink` over top-level / `read` / `file_read` fields); sibling results keep the plain rendering. Both collapse the raw payload in a `<details>` that auto-opens on the rising edge of `isCurrentSearchMatch`. Any `https:` URL becomes a link (`isSafeHttpsUrl`, `target="_blank" rel="noopener noreferrer"`); every other scheme renders as plain monospace text. Errors and link-less results keep the plain rendering |
| `claude/ContentBlock.tsx` | (Claude) Dispatcher that renders content blocks by type (text, thinking, tool_use, tool_result, image, unknown). Uses the shared `renderMarkdownToHtml` helper from `@/utils/markdown`. Accepts an optional `toolUseResult` prop (typed `BashToolResult`) threaded from the message's sibling field; for Bash tool_result blocks it maps the metadata into `BashOutput`. Also accepts `artifactToolUseResult` (typed `ArtifactToolResult`); `Artifact`, `ArtifactComments` and `ArtifactData` tool_use blocks render as an `ArtifactToolUse` card, and successful `Artifact` tool_results with a link wrap in `ArtifactResult` (`claude/ArtifactTool`). CF-574: the unknown-block fallback pairs its label with a `ReportUnknownButton` (`surface:'content block'`) |
| `claude/attachments/` | (Claude) Renderers for `attachment.*` subtypes (hook output, edited files, queued commands, tool deltas) and `system.away_summary`. See `claude/attachments/README.md` |
| `RowActions.tsx` | (shared, a9gr / CF-360) Provider-agnostic per-row action cluster (sibling of `TimelineBar` / `CostBar`). Renders, into a row's header-right slot, `[prev-skip?] [next-skip?] [copy-text?] [copy-link]`. Copy-link is always rendered; copy-text is hidden when `copyText` is empty/whitespace; skip buttons are hidden when their callbacks are absent. Copy-link URL format: `${origin}/sessions/${sessionId}?tab=transcript&msg=${encodeURIComponent(deepLinkMsg)}`. The deep-link value is a **prop** (`deepLinkMsg`) — whatever the provider's resolver matches: Codex passes the row's ISO 8601 `timestamp` (resolved via `resolveCodexDeepLinkTarget`), Cursor passes the synthetic stable `item.id` (matched directly by `cursorAdapter.useDeepLinkFilterReset`). Consumed by all 8 Codex renderers (`deepLinkMsg={item.timestamp}`) and the Cursor pane (`deepLinkMsg={item.id}`); OpenCode adoption is a follow-up |
| `RowActions.module.css` | (shared, a9gr / CF-360) Button-strip chrome (icon button states, copy-success colour). Moved from `codex/CodexRowActions.module.css` |
| `codex/` | Codex transcript renderers (user, assistant, tool call, turn separator, reasoning placeholder, compaction divider, unknown fallback, virtualized timeline). The turn-based timeline bar is the shared `TimelineBar`; the per-row action cluster is the shared `RowActions`. See "Codex transcript renderers" below |

## Key Components

### ContentBlock

The central dispatcher for rendering transcript content. Routes each block type to the appropriate renderer:

- **text** -- Renders markdown via `marked` + `DOMPurify`, or pretty-prints JSON if content is valid JSON
- **thinking** -- Collapsible thinking block with icon header
- **tool_use** -- Tool name header + JSON input rendered via `CodeBlock` (`Artifact` / `ArtifactComments` / `ArtifactData` calls render as an `ArtifactToolUse` summary card, raw JSON collapsed)
- **tool_result** -- Success/error indicator + content (dispatches to `BashOutput` for Bash tool results, `CodeBlock` for others, or recurses for nested content blocks). For Bash results, the message's sibling `toolUseResult` metadata (interrupted / persisted-output / returnCodeInterpretation / noOutputExpected / isImage) is threaded through to `BashOutput`
- **image** -- Renders base64 or URL images
- **unknown** -- Forward-compatibility fallback with best-effort text extraction

All block types support optional `searchQuery` and `isCurrentSearchMatch` props for transcript search highlighting.

### CodeBlock

Syntax-highlighted code rendering with:
- **Prism.js** for syntax highlighting (bash, typescript, javascript, json, python, go, markdown, yaml, sql, css, html/xml)
- **Language alias mapping** (e.g., `ts` -> `typescript`, `sh` -> `bash`)
- **Line truncation** with "Show all" toggle (auto-expands when search query matches hidden content)
- **Copy to clipboard** button
- **Search highlighting** layered on top of syntax highlighting

### Codex transcript renderers (`codex/`)

The Codex JSONL has its own shape (`{ timestamp, type, payload }` envelopes
with nested `payload.type` discriminators) and gets a parallel set of
components. They consume the normalized `CodexRenderItem` union from
`@/types/codexRenderItem`, produced by `normalizeCodexLines()` in the service
layer.

| File | Role |
|------|------|
| `CodexMessageTimeline.tsx` | Virtualized timeline (TanStack Virtual). Owns selection state (`selectedIndex`, falling back to `firstVisibleIndex` from the shared `useFirstVisibleIndex`), scroll buttons, the timeline bar, and time-separator injection. Dispatches each item to its renderer by `kind`, threading `isSelected` / `isNewSpeaker` / `isDeepLinkTarget` (CF-360) plus per-row `sessionId` and `onSkipToNext` / `onSkipToPrevious` callbacks (CF-360). Accepts a `targetTimestamp` prop for deep linking (CF-475: `?msg=` carries an ISO 8601 timestamp, resolved to the latest row with `timestamp <= target`). CF-362: also computes `segmentLayout` once via `useCodexSegmentLayout` and feeds it to BOTH the shared `TimelineBar` (`assistantLabel="Codex"`) and `CostBar` so the two rails line up row-for-row; when `isCostMode` is true, builds `costByIndex` from `assistant.usage` via `codexAdapter.calculateMessageCost` (CF-418), renders the slide-in `CostBar` to the left of the timeline bar, and forwards `messageCost` to `CodexAssistantMessage` |
| `codexTimelineSegments.ts` | `CodexSpeaker`, `CodexTimelineSegment` (extends the shared `SpeakerSegment`), `computeCodexSegments`, `useCodexSegmentLayout`. Per turn, emits a user segment sized by the wall-clock gap from the prior separator (synthetic 1s for turn 1 / zero-or-negative gaps) and an assistant body segment for the rest of the slice. Slices with no user item (compaction-only) collapse to one assistant segment. Layout math shared via `useBlendedSegmentLayout`; the bar is the shared `transcript/TimelineBar` |
| `codexVirtualItems.ts` | Pure `buildVirtualItems(items)`: the shared `buildTimeDividedRows` rows (6h7m day-boundary OR `>5min` idle-gap dividers) with each item tagged `isNewSpeaker`. The speaker rule is Codex-specific: `tool_call` / `agent_message` / `reasoning_hidden` / `turn_separator` / `compacted` / `unknown` items do NOT break user/assistant continuity, so `user → tool_call → user` is the same speaker. Also exports `skipNavKey` / `skipNavLabel` (CF-360) — the chain-key + aria-label mapping used for skip-to-next-of-same-kind navigation |
| `extractCodexItemText.ts` | CF-359 per-kind text projection (`(item: CodexRenderItem) => string`) consumed by the generic `useTranscriptSearch` hook. Returns user/assistant/agent_message `text`, exec `cmd` + output, apply_patch diff + file paths, web_search queries, generic rawInput + rawOutput, the visible `compacted` label, and stringified `unknown` raw JSON. `turn_separator` and `reasoning_hidden` return `""` so they never match |
| `CodexUserMessage.tsx` | User prompt in a chat row, with timestamp. Body renders through `CodexMessageBody`. Accepts `isSelected` + `isNewSpeaker` for selection ring and speaker-change spacing, plus `isDeepLinkTarget`, `sessionId`, `onSkipToNext`, `onSkipToPrevious`, and `kindLabel` for the CF-360 row chrome (rendered via the shared `transcript/RowActions`, `deepLinkMsg={item.timestamp}`) |
| `CodexAgentMessage.tsx` | kpqz: inter-agent message (`CodexAgentMessageItem`, from `response_item.agent_message`) — a subagent's reply to its parent, or the parent's task prompt in a child session. Header is `author → recipient` (monospace, wraps on narrow screens); blue `.agentMessage` accent (theme info tokens) so it never reads as the green user prompt. Body renders through `CodexMessageBody`; same row chrome as `CodexUserMessage` with skip-nav chain `agent_message` / label `agent message`. Never a speaker for `isNewSpeaker` and never a user turn on the timeline bar |
| `CodexAssistantMessage.tsx` | Assistant text. Lighter styling + "(commentary)" label when `phase === 'commentary'`; model badge per message. Body renders through `CodexMessageBody`. Accepts the same chrome props as `CodexUserMessage`. CF-362: when `isCostMode && messageCost > 0 && item.usage`, renders `$cost` / `N in · N out` / `N hit` (when cached) badges in the header right-slot, all sharing a verbose `buildCostTooltip(codexAdapter, ...)` title attribute (CF-418: tooltip body is built by the Codex adapter's `extendCostTooltip` hook so cached/reasoning sub-lines interleave correctly under their parent lines) |
| `CodexMessageBody.tsx` | Shared rendering path for user + assistant text. JSON-shaped text pretty-prints via `CodeBlock` (`language="json"`); everything else flows through `renderMarkdownToHtml`. Mirrors `ContentBlock.tsx`'s text-block contract |
| `CodexMessageImages.tsx` | CF-388 shared image gallery for user + assistant messages, and (zt7k) tool-call outputs in `CodexToolCallBlock`'s generic body. Renders one `<img loading="lazy">` per entry in `images`, parameterized by `altPrefix` (`User-attached image` vs `Assistant-generated image`). Same dimension caps as `ContentBlock`'s image render for cross-provider visual parity |
| `CodexToolCallBlock.tsx` | Paired tool call + output. Dispatches by `toolName` to `ExecCommandBody` (body-level `$ cmd` + `BashOutput` with terminal styling), `ApplyPatchBody` (file-list summary + `CodeBlock` `language="diff"`), `WebSearchBody` (query chips), `UpdatePlanBody` (CF-368 — `Now: <activeStep>  ·  N/M complete` summary; never the raw plan JSON), or a generic body that renders rawInput/rawOutput as expanded `CodeBlock`s plus any output `images` (zt7k code-mode screenshots) via `CodexMessageImages`. `toolNameLabel` checks `item.mcpInvocation` first (CF-368: labels MCP-fronted calls as `<server> / <tool>` via the paired `event_msg.mcp_tool_call_end`); otherwise looks up `TOOL_NAME_LABELS` (extended in CF-368 with `update_plan`, `write_stdin`, `spawn_agent`, `wait_agent`, `close_agent`, `request_user_input`); else falls back to `Tool: <name>`. Accepts the chrome props (`sessionId`, `isDeepLinkTarget`, `onSkipToNext` / `onSkipToPrevious`, `kindLabel`); `isNewSpeaker` is no-op per the Codex speaker rule |
| `codexToolCallHelpers.ts` | Pure helpers extracted from `CodexToolCallBlock.tsx` for testability: `buildToolCallCopyText` (per-tool copy-text composition for the shared `RowActions`; CF-368 routes `update_plan` through the same summary text the body renders), shape readers `readStringField`, `readPatchChanges`, `readWebSearchQueries`, `stringifyGenericInput`, and CF-368's `readPlanSummary` + `buildPlanSummaryText` (classify an `update_plan` payload into the `empty` / `complete` / `in_progress` / `paused` / `pending` bucket and render the one-line summary; shared with the search-index projection so renderer and Cmd-F stay in sync) |
| `CodexTurnSeparator.tsx` | `Turn N — duration · TTFT` divider between `task_complete` boundaries. Accepts `isSelected` + `isDeepLinkTarget` + `sessionId`; the CF-360 row chrome renders a copy-link-only button strip |
| `CodexReasoningHidden.tsx` | "(reasoning hidden)" marker for encrypted `reasoning` lines. Accepts `isSelected` + `isDeepLinkTarget` + `sessionId`; copy-link-only chrome |
| `CodexCompactedDivider.tsx` | Divider for `compacted` rows, with the count of replaced messages. Accepts `isSelected` + `isDeepLinkTarget` + `sessionId`; copy-link-only chrome |
| `CodexTurnAbortedDivider.tsx` | CF-368: divider for `event_msg.turn_aborted` (user interrupted / replaced / review-ended / budget-limited turn). Visible label is `Turn aborted · <reason> · <duration>` with each segment dropped when the underlying field is empty/zero. Mirrors `CodexCompactedDivider`'s shape; copy-link-only chrome. Exports `turnAbortedLabel(reason, durationMs)` so the search projection uses the exact rendered string |
| `CodexUnknownItem.tsx` | Forward-compat fallback. Thin wrapper over the shared `UnknownRawDetails` shell showing raw JSON for any line whose top-level `type` or nested `payload.type` doesn't match a known schema. Accepts `isSelected` + `isDeepLinkTarget` + `sessionId`; copy-text uses `stringifyForDisplay(rawLine)`. CF-574: renders a `ReportUnknownButton` fed `{provider:'codex', type: item.unrecognizedType, reason}` — `unrecognizedType` + `reason` (`CodexUnknownReason`) are set at each classification site in `codexTranscriptService` (see `CODEX_UNKNOWN_REASON_LABELS` in `types/codexRenderItem`) |
| `codexFormat.ts` | Shared formatters: `formatDurationMs`, `leafFileName`, `stringifyForDisplay` (row times use the shared `formatRowTime`) |
| `CodexMessage.module.css` | Shared chat-row chrome for user / assistant messages. Defines `.selected` (inset ring + tint), `.newSpeaker` (extra top margin), `.deepLinkTarget` (composes `deepLinkPulse` from `@/styles/animations.module.css`; accent ring overrides the grey selection ring on hover), `.searchMatch` (amber ring — CF-359; source-ordered after `.selected` / `.deepLinkTarget` so it wins via the cascade), and `.costBadge` / `.tokenPill` / `.cachePill` composed from `@/styles/badges.module.css` (CF-362; shared with Claude `ClaudeTimelineMessage.module.css`) |
| `CodexToolCallBlock.module.css` | Tool-call card chrome (header, status badge, command/output blocks, file list, query chips, `.planSummary` for CF-368's `update_plan` body). Defines `.selected`, `.deepLinkTarget`, and `.searchMatch` (CF-359) |
| `CodexDividers.module.css` | Shared styles for turn separator, reasoning placeholder, compaction divider, turn-aborted divider (CF-368). Defines `.selected`, `.deepLinkTarget`, and `.searchMatch` (CF-359). CF-574: the unknown-row chrome moved to the shared `UnknownRawDetails.module.css`; only `.unknownTimestamp` (passed into the shared shell's `summaryAside`) remains here |
| `CodexMessageTimeline.module.css` | Container (flex with bar on the right), virtualizer slot positioning, scroll chrome, and CF-362 `.costBarWrapper` / `.costBarWrapperVisible` slide-in for the cost bar. The divider row's own styling now lives in the shared `TimeSeparator.module.css` (6h7m) |

CF-349 shipped v1 as read-only display. CF-358 brought rendering parity
(markdown, Prism, terminal output, diff highlighting) in line with Claude.
CF-357 added the navigation chrome — turn-based timeline bar, scroll-to-top/
bottom buttons, row hover → selection state, and `>5min` idle-gap time
separators. CF-360 added stable per-row `lineId`, `?msg=<lineId>` deep
linking (polling-aware; CF-475 later switched the deep-link key to the row's
ISO 8601 timestamp), and per-row chrome — copy text, copy link, and
skip-to-next/prev same-kind — for user / assistant / tool_call rows; the
four divider variants get copy-link only. CF-388 added inline rendering of
`input_image` / `output_image` content blocks: image_url values surface on
`CodexUserItem.images` / `CodexAssistantItem.images` and render below the
message body, with Codex's own `<image name=[Image #N]>` / `</image>`
sentinel wrappers stripped from sibling `input_text` blocks. CF-359
landed Cmd-F transcript search: the generic `useTranscriptSearch` hook
is parameterized over a `(item) => string` extractor
(`extractCodexItemText` for Codex, `extractMessageText` for Claude), every
Codex renderer accepts `searchQuery` / `isCurrentSearchMatch` props,
matches highlight inline via `highlightTextInHtml` (markdown / raw JSON)
or `renderTextWithHighlight` (command line, file paths, query chips,
divider labels), `CodexUnknownItem` auto-opens its `<details>` when a
match lands inside, and `CodeBlock`'s search-driven auto-expand fires
on truncated `apply_patch` / generic tool blocks (now opt-in via
`truncateLines={100}`). CF-362 added Codex cost mode: `event_msg.token_count`
now writes `last_token_usage` onto the preceding assistant render-item's
new `usage` field (`normalizeCodexLines` walks backwards to find the
most-recent unannotated assistant of any phase, so multi-call turns get
per-call attribution), `CodexAssistantMessage` renders `$cost` / `N in · N
out` / `N hit` badges with a verbose tooltip, and a slide-in `CostBar`
appears next to the shared `TimelineBar` driven by the same `BlendedSegmentLayout`
instance so the two rails line up. CF-368 closed several real-session
audit findings: three previously-unrecognized `event_msg` variants are now
schema-known (`web_search_end` and `context_compacted` drop as noise —
they're redundant with the paired `response_item.web_search_call` / the
top-level `compacted` line; `turn_aborted` emits a new `CodexTurnAbortedItem`
divider rendered as `Turn aborted · <reason> · <duration>`). The previously-
dropped `event_msg.mcp_tool_call_end` now enriches the paired tool_call
with `mcpInvocation = { server, tool }` so MCP-fronted rows label
programmatically as `<server> / <tool>` without a hardcoded per-server list.
`TOOL_NAME_LABELS` gained the six codex-internal tools observed in real
sessions (`update_plan`, `write_stdin`, `spawn_agent`, `wait_agent`,
`close_agent`, `request_user_input`). The `update_plan` body switched
from raw plan JSON to a one-line `Now: <activeStep>  ·  N/M complete`
summary (via `readPlanSummary` + `buildPlanSummaryText`, shared with the
search projection); the bucket logic handles five states (empty / complete
/ in_progress / paused / pending) and tolerates unknown statuses for
forward-compat. a9gr promoted `CodexRowActions` to a provider-agnostic
`transcript/RowActions` (the hardcoded `msg=<timestamp>` became a
`deepLinkMsg` prop): all Codex renderers pass `deepLinkMsg={item.timestamp}`,
and the Cursor pane reuses the same component with `deepLinkMsg={item.id}`.
6h7m unified the previously Claude/Codex-only `>5min` idle-gap divider with a
new day-boundary divider (full "Weekday, Month Day" label, shown even for a
sub-5min gap that crosses midnight) into one divider type, driven by the
shared `shouldShowDivider`/`formatDividerLabel` (`timelineUtils.ts`) and
rendered by the shared `TimeSeparator` component, across all 4 providers.
Claude's inline virtual-item builder was extracted to
`claude/claudeVirtualItems.ts` to match Codex's pattern. Cursor and OpenCode
previously had no separator/divider rows at all — both panes gained a
`filteredIndexToVirtualIndex` map (mirroring Claude's
`allIndexToVirtualIndex`) so deep-link scroll, search-match scroll, and
first-visible-index tracking still land correctly once a divider can precede
any row. Cursor's dividers are always `estimated` (its timestamps are
interpolated, per ce79); OpenCode's and Codex's never are. y1rn folded the
Claude, Codex and Cursor divider loops into the shared `buildTimeDividedRows`
(one row shape; `index` always the filtered position, Claude adding
`allIndex`), their skip-nav maps into `buildSameKeyNav`, and their row-time
formatters into `formatRowTime`. kpqz added the
`agent_message` render kind (`CodexAgentMessage`) for Codex parent ↔ subagent
messages, with its own skip-nav chain and filter chip, and taught the
normalizer to drop the CLI 0.172.0 bookkeeping records silently instead of
rendering them as "Unrecognized line".

**Known gaps (deferred — see TODOs at the referenced sites):**
- Plaintext `reasoning` is not rendered — every reasoning line emits a
  `reasoning_hidden` item today. When plaintext arrives, extend
  `CodexReasoningHiddenItem` with a `{ decoded: true; text }` discriminator
  and render a 💭 collapsible block mirroring `ContentBlock`'s thinking
  treatment.
- Tool-call image outputs (`function_call_output.output` JSON carrying
  embedded `image_url`) are not surfaced. CF-388 covered message-content
  images only; a screenshot tool that returns a base64 image inside its
  unstructured `output` string needs its own decoder pass and is filed as a
  follow-up.

### TimelineBar / CostBar

Vertical navigation bars displayed alongside the transcript:
- **`transcript/TimelineBar`** (shared, every provider — Claude + Codex + OpenCode + Cursor) is the generic `TimelineBar<S extends SpeakerSegment>`. User (blue) + assistant (warm orange) palette per turn; tools fold into the assistant stripe (2-color). Tooltip wording is `User: <dur>, 1 item` / `<assistantLabel>: <dur>, N items` (`assistantLabel` is a required prop — `"Claude"` / `"Codex"` / `"Assistant"`) — no TTFT, no turn index; an optional `tooltipNote` adds a muted disclaimer line (Cursor: `"Estimated times"`). Fully filtered segments are greyed and non-clickable; clicks pass the segment's `startIndex` to `onSeek`. Each consumer supplies its own segment derivation: Claude's segments come from human-prompt boundaries (user thinking gap + assistant body, nominal 1s first prompt); Codex's user segment is sized by the wall-clock gap from the prior separator (synthetic 1s for turn 1 / zero-gap turns), assistant by the separator's `durationMs`; OpenCode synthesizes turns from user-item transitions (no separator) and sizes both stripes from epoch-ms `timeCreated` deltas; Cursor mirrors OpenCode but parses ISO-string `timestamp`s (estimated, ce79) and yields zero segments — hiding the bar — when any row's time is unknown. Same sizing math and position indicator for every provider.
- **CostBar** (CF-362: both providers) shows cost density as green intensity (per-API-call cost, not total segment cost). Only visible in cost mode. Provider-agnostic by design — caller supplies the `BlendedSegmentLayout`, the per-index cost map, and the per-segment unique-API-call count (Claude dedupes by `message.id`; Codex counts `assistant`-kind items).
- All bars share layout computation via `useBlendedSegmentLayout` (in `timelineSegments.ts`) to guarantee identical sizing and position-indicator placement. Each provider supplies its own segment-derivation function (`useSegmentLayout` / `useCodexSegmentLayout` / `useOpenCodeSegmentLayout` in `session/opencodeTimelineSegments.ts` / `useCursorSegmentLayout` in `session/cursorTimelineSegments.ts`). `ClaudeMessageTimeline` and `CodexMessageTimeline` each call their hook ONCE and pass the result to both the shared `TimelineBar` and `CostBar` so the rails line up row-for-row.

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

## Design Decisions

- **Prism.js over alternatives**: Synchronous highlighting via `useMemo` (no layout shift). Languages loaded statically rather than dynamically to keep bundle predictable.
- **Shared segment layout**: `useSegmentLayout` is a custom hook rather than a utility function because it uses `useMemo` and `useCallback` internally. `ClaudeMessageTimeline` calls it once and passes the same layout to `TimelineBar` and `CostBar` to guarantee identical segment boundaries.
- **Truncation with search auto-expand**: `CodeBlock` auto-expands truncated content when a search query matches only in the hidden portion, using React's "adjust state during render" pattern.

## Testing

- `ContentBlock.test.tsx` -- Block-type dispatch (text/JSON/thinking/tool_use/tool_result/image/tool_reference/unknown), plus `toolUseResult` threading into `BashOutput` for Bash results (and its no-op for non-Bash). `CodeBlock` and `BashOutput` are stubbed via `vi.mock` so the dispatch logic is asserted without paying the Prism cost.
- `BashOutput.test.tsx` -- Bash metadata rendering per state: interrupted badge, persisted-output footer (humanized size + plain-text path), `returnCodeInterpretation` near the exit code, `noOutputExpected` hint, `isImage` gate/label, and exit-code footer. Stories in `BashOutput.stories.tsx` (one per state).
- `codex/CodexUnknownItem.test.tsx` -- Raw-line render, search auto-open + stay-open contract, click-to-toggle, row-actions gating.
- `codex/CodexReasoningHidden.test.tsx` -- Marker render, row-actions gating, selection class table.
- `codex/CodexTurnSeparator.test.tsx` -- Turn label, duration + TTFT segments, row-actions gating.
- `claude/claudeAgentIndex.test.ts` -- et0r index: async / sync / error results, legacy `Task`, unpaired or id-less results ignored, launch order, string + queued-command notifications, repeated notifications, unknown notification ids, nested streams; notification parsing; `normalizeAgentStatus` mapping (we3k).
- `claude/SubagentCard.test.tsx` -- Launch/finished content, stats, title fallback, open action, collapsed raw details + search auto-open, normalized status wording + styling (failed, stopped, running, completed).
- `timelineSegments.test.ts` -- Claude `turnIndex` (41a9): human prompts numbered from 1, shared by a turn's user + assistant segments, timestamp-less prompts still advance the counter.
- `claude/ClaudeMessageTimeline.test.tsx` -- CF-369 cost-mode scroll-nav offset; 41a9 shared-bar wiring: `data-turn-index` segments, fully filtered segments greyed + inert, click seeks to the first visible message at/after the segment start, `Claude: …, N items` tooltip, cost rail and bar render the same segments.
- Additional integration via `claude/ClaudeTimelineMessage.test.tsx` (incl. et0r subagent cards, badge hiding, `agent` copy-link) and Storybook stories (`claude/SubagentCard.stories.tsx`, `claude/ContentBlock.stories.tsx`, `CostBar.stories.tsx` (Claude rails share one layout), `TimelineBar.stories.tsx` (incl. `ClaudeTurns`)).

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
