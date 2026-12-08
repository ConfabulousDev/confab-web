// Provider-keyed adapter dispatch (CF-417).
//
// Two views of the same adapter:
//   - `ProviderAdapter<TRaw, TItem, TFilterState, TToggles, TCounts>` is the
//     fully-typed implementer view. Each adapter file writes its literal
//     against its concrete-typed alias (`ClaudeAdapter`, `CodexAdapter`,
//     `OpenCodeAdapter`, `CursorAdapter`) so its closures stay self-checked.
//   - `OpaqueAdapter` is the consumer view (SessionViewer, useTranscriptData,
//     registry). Every method signature is widened to `unknown[]` / `unknown`
//     so call sites never need `as` casts. `fetchInitial` / `fetchIncremental`
//     return raw lines only; `useTranscriptData` derives items with the same
//     adapter's `normalize(raw)` and only hands them back to that adapter's
//     methods (`itemMatchesFilter`, `countCategories`, `computeMeta`,
//     `TranscriptPane`, ...), never inspecting them.
//
// The cast from a concrete adapter to `OpaqueAdapter` happens exactly once
// per adapter, in the `REGISTRY` map in `registry.ts`.

import type { FC, ReactNode } from 'react';
import type { ProviderId } from '@/utils/providers';
import type { TokenUsage } from '@/utils/tokenStats';
import type { TranscriptLine } from '@/types';
import type { RawCodexLine } from '@/schemas/codexTranscript';
import type { CodexRenderItem } from '@/types/codexRenderItem';
import type {
  ClaudeFilterState,
  ClaudeHierarchicalCounts,
  ClaudeCategory,
  ClaudeUserSubcategory,
  ClaudeAssistantSubcategory,
  ClaudeAttachmentSubcategory,
} from '@/components/session/claudeCategories';
import type {
  CodexFilterState,
  CodexHierarchicalCounts,
  CodexCategory,
  CodexAssistantSubcategory,
  CodexToolCallSubcategory,
} from '@/components/session/codexCategories';
import type {
  OpenCodeFilterState,
  OpenCodeHierarchicalCounts,
  OpenCodeCategory,
  OpenCodeRenderItem,
} from '@/components/session/opencodeCategories';
import type { OpenCodeRawEntry } from '@/services/opencodeTranscriptService';
import type {
  CursorFilterState,
  CursorHierarchicalCounts,
  CursorCategory,
  CursorRenderItem,
} from '@/components/session/cursorCategories';
import type { CursorRawEntry } from '@/services/cursorTranscriptService';

interface FilterAPI<TFilterState, TToggles> {
  state: TFilterState;
  setState: (state: TFilterState, opts?: { replace?: boolean }) => void;
  toggles: TToggles;
}

interface TranscriptPaneProps<TItem> {
  sessionId: string;
  items: TItem[];
  filteredItems: TItem[];
  /** Indices into `items` that pass the active filter. Always provided by
   *  SessionViewer; the Claude, Codex and Cursor panes forward it to the
   *  timeline bar to grey fully filtered segments (OpenCode ignores it). */
  visibleIndices: Set<number>;
  loading: boolean;
  error: string | null;
  /** Provider-specific opaque id. Claude: message UUID. Codex: ISO 8601
   *  timestamp (CF-475). Cursor/OpenCode: render-item id. */
  targetId?: string;
  isCostMode: boolean;
  /** Session time bounds (ce79). Always provided by SessionViewer. Only the
   *  Cursor pane reads them — its JSONL has no per-message time, so it estimates
   *  per-row timestamps by interpolating over `[firstSeen, lastSyncAt]`. Other
   *  panes ignore them (they carry real per-message times). */
  firstSeen?: string | null;
  lastSyncAt?: string | null;
  /** et0r: the open subagent thread; null/undefined = Main. Only threads-capable panes read it. */
  activeThreadId?: string | null;
  /** et0r: switch to a thread. Present only when the adapter has `threads`. */
  onOpenThread?: (threadId: string) => void;
  /** et0r D7: the active thread's file isn't uploaded yet (404); the hook is retrying. */
  notSynced?: boolean;
}

/** we3k: normalized thread status shown on thread-strip chips and dropdown rows. */
export type TranscriptThreadStatus = 'running' | 'completed' | 'failed' | 'stopped' | 'unknown';

/**
 * et0r: one transcript thread (a subagent) rendered as a subtab under
 * Transcript. Produced by an adapter's optional `threads` capability.
 */
export interface TranscriptThreadRef {
  /** Provider thread id (Claude: agentId). */
  id: string;
  /** Session file holding the thread's transcript. */
  fileName: string;
  /** Tab label; duplicates are suffixed " (2)", " (3)". */
  label: string;
  /** null = launched from Main; undefined = unknown (e.g. a deep link). */
  parentThreadId: string | null | undefined;
  /** Id of the launching row in the parent thread ("Go to parent" lands here). */
  launchTargetId?: string;
  /** we3k display fields, all optional. Missing status renders as `unknown`. */
  status?: TranscriptThreadStatus;
  /** Secondary label (Claude: subagent type). */
  subtitle?: string;
  model?: string;
  durationMs?: number;
}

interface TranscriptThreadsCapability<TItem> {
  /** Threads launched from `items` (one thread's full item stream), in launch order. */
  discover(items: TItem[], parentThreadId: string | null): TranscriptThreadRef[];
  /** File name for a thread id not (yet) discovered — deep links. */
  fileNameFor(threadId: string): string;
  /**
   * jgk8: how many threads the session's uploaded files hold, at any depth
   * (the All-subagents total). Optional; without it the total is the count
   * of threads Main launched.
   */
  countThreadFiles?(files: readonly SessionFileRef[]): number;
}

/** The parts of a session file (`SessionDetail.files[number]`) thread counting reads. */
interface SessionFileRef {
  file_name: string;
  file_type: string;
}

export interface SessionMetaFallback {
  firstSeen?: string | null;
  lastSyncAt?: string | null;
}

export interface SessionMetaResult {
  durationMs?: number;
  sessionDate?: Date;
}

export interface ProviderAdapter<TRaw, TItem, TFilterState, TToggles, TCounts> {
  readonly id: ProviderId;
  fetchInitial(
    sessionId: string,
    fileName: string,
    skipCache?: boolean,
  ): Promise<{ raw: TRaw[]; totalLines: number }>;

  fetchIncremental(
    sessionId: string,
    fileName: string,
    currentLineCount: number,
  ): Promise<{ newRaw: TRaw[]; newTotalLineCount: number }>;

  normalize(raw: TRaw[]): TItem[];

  extractModel(raw: TRaw[], items: TItem[]): string | undefined;

  computeMeta(
    items: TItem[],
    raw: TRaw[],
    fallback: SessionMetaFallback,
  ): SessionMetaResult;

  useFilters(): FilterAPI<TFilterState, TToggles>;

  countCategories(items: TItem[]): TCounts;

  itemMatchesFilter(item: TItem, state: TFilterState): boolean;

  useDeepLinkFilterReset(
    items: TItem[],
    targetId: string | undefined,
    filters: FilterAPI<TFilterState, TToggles>,
  ): void;

  /**
   * Per-message cost in USD. The base implementation is just
   * `calculateCost(id, model, usage)`. Claude overrides to apply the fast
   * multiplier (6x) and add per-request web-search dollars on top.
   */
  calculateMessageCost(model: string, usage: TokenUsage, message: TItem): number;

  /**
   * Optional. Append provider-specific lines to a cost-tooltip's base lines
   * (`$cost`, blank, input, output). Claude appends Cache/Speed/Tier/Web search
   * lines; Codex appends Cached (hit) and Reasoning sub-lines.
   *
   * Receives the `message` so subclasses can reach Claude wire-shape extras
   * (speed, service_tier, server_tool_use) or Codex per-item reasoning count
   * that don't live on the canonical `TokenUsage`.
   */
  extendCostTooltip?(base: string[], usage: TokenUsage, message: TItem): string[];

  /**
   * When false, synced transcripts lack token/cost fields (st5f), and
   * SessionViewer hides the transcript cost-mode toggle (fk34). Omitted = true.
   */
  readonly tokensMeasurable?: boolean;

  /** Tokens card "Estimated cost" row tooltip (CF-436). Also used for unmeasured UX. */
  readonly tokensCostTooltip: string;

  /** Conversation card "Token speed" tooltip when timing or output tokens are missing. */
  readonly tokenSpeedUnavailableTooltip?: string;

  /**
   * Conversation card footer note (zsk4). Set when a provider's synced
   * transcript has no per-message timestamps, so per-turn timing and
   * utilization can't be computed. The card renders this as a single muted
   * footer instead of five "Not available" rows. Omitted for providers that
   * carry real per-turn timing (Claude, Codex, OpenCode).
   */
  readonly conversationTimingUnavailableNote?: string;

  // ── Session-summary / Trends card copy (wtg6) ──────────────────────────
  // Provider-specific card wording lives here, not as provider-id literals in
  // the cards. Every field is optional; omitted means the card's default
  // (Claude) wording.

  /**
   * Muted note rendered by SessionSummaryPanel in its one generic slot, a
   * full-width row right after Smart Recap (2qwe). Set by providers whose
   * transcripts carry no token/cost/timing data (Cursor).
   */
  readonly unmeasuredSummaryNote?: ReactNode;

  /** Session card reasoning-bar label (CF-437). Default: Thinking / Thinking blocks. */
  readonly reasoningLabel?: { short: string; full: string };

  /** Session card "Messages" tooltip's user-messages clause (CF-437). */
  readonly userMessagesTooltip?: string;

  /**
   * Session card: hide the Tool results bar when it equals Tool calls, because
   * every call has exactly one output so the two bars are redundant (Codex,
   * CF-437). Still shown when they diverge (failed or pending tools).
   */
  readonly collapsesEqualToolResults?: boolean;

  /** Code Activity card row tooltips (Codex: CF-439, m2ky). */
  readonly codeActivityTooltips?: { searches?: string; filesRead?: string };

  /**
   * Trends Code Activity "Files Read" caveat, shown when this provider is in
   * the window because some of its sessions contribute no file reads (m2ky).
   */
  readonly trendsFilesReadCaveat?: string;

  /**
   * et0r: optional multi-thread transcripts (subagents as subtabs). Only
   * Claude implements it today; SessionViewer renders no strip without it.
   */
  readonly threads?: TranscriptThreadsCapability<TItem>;

  FilterDropdown: FC<{
    counts: TCounts;
    filters: FilterAPI<TFilterState, TToggles>;
  }>;

  TranscriptPane: FC<TranscriptPaneProps<TItem>>;
}

export interface ClaudeToggles {
  toggleCategory: (category: ClaudeCategory) => void;
  toggleUserSubcategory: (sub: ClaudeUserSubcategory) => void;
  toggleAssistantSubcategory: (sub: ClaudeAssistantSubcategory) => void;
  toggleAttachmentSubcategory: (sub: ClaudeAttachmentSubcategory) => void;
}

export interface CodexToggles {
  toggleCategory: (category: CodexCategory) => void;
  toggleAssistantSubcategory: (sub: CodexAssistantSubcategory) => void;
  toggleToolCallSubcategory: (sub: CodexToolCallSubcategory) => void;
}

export type ClaudeAdapter = ProviderAdapter<
  TranscriptLine,
  TranscriptLine,
  ClaudeFilterState,
  ClaudeToggles,
  ClaudeHierarchicalCounts
>;

export type CodexAdapter = ProviderAdapter<
  RawCodexLine,
  CodexRenderItem,
  CodexFilterState,
  CodexToggles,
  CodexHierarchicalCounts
>;

export interface OpenCodeToggles {
  toggleCategory: (category: OpenCodeCategory) => void;
}

export type OpenCodeAdapter = ProviderAdapter<
  OpenCodeRawEntry,
  OpenCodeRenderItem,
  OpenCodeFilterState,
  OpenCodeToggles,
  OpenCodeHierarchicalCounts
>;

export interface CursorToggles {
  toggleCategory: (category: CursorCategory) => void;
}

export type CursorAdapter = ProviderAdapter<
  CursorRawEntry,
  CursorRenderItem,
  CursorFilterState,
  CursorToggles,
  CursorHierarchicalCounts
>;

/**
 * Consumer-facing adapter shape. All payload types are widened to `unknown`
 * so SessionViewer treats items, raw lines, filter state, and counts
 * opaquely — no per-provider narrowing at the call site, no `as` casts.
 *
 * Each concrete adapter is structurally a `ProviderAdapter<...>` instance;
 * the widening happens once at the adapter's `export const` boundary.
 */
export type OpaqueAdapter = ProviderAdapter<unknown, unknown, unknown, Record<string, unknown>, unknown>;
