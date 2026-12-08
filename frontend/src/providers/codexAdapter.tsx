// Codex provider adapter (CF-417).
//
// Wraps the existing codexTranscriptService / useCodexTranscriptFilters /
// CodexFilterDropdown / CodexTranscriptPane modules to satisfy the
// `ProviderAdapter` contract. No data-layer reimplementation.

import {
  fetchParsedCodexTranscript,
  fetchNewCodexLines,
  normalizeCodexLines,
  extractCodexModel,
} from '@/services/codexTranscriptService';
import { useCodexTranscriptFilters } from '@/hooks/useCodexTranscriptFilters';
import {
  DEFAULT_CODEX_FILTER_STATE,
  countCodexCategories,
  codexItemMatchesFilter,
} from '@/components/session/codexCategories';
import { calculateCost } from '@/utils/tokenStats';
import CodexFilterDropdown from '@/components/session/CodexFilterDropdown';
import CodexTranscriptPane from '@/components/session/CodexTranscriptPane';
import { resolveCodexDeepLinkTarget } from '@/components/transcript/codex/resolveCodexDeepLinkTarget';
import type { RawCodexLine } from '@/schemas/codexTranscript';
import { makeDeepLinkFilterReset } from './deepLinkFilterReset';
import type {
  CodexAdapter,
  SessionMetaFallback,
  SessionMetaResult,
} from './types';

// Walk rawLines for min/max timestamp. Falls back to firstSeen/lastSyncAt when
// rawLines is empty (e.g., Storybook seed). RawCodexLine is a discriminated
// union; most kinds carry a `timestamp` string — skip lines missing one.
function codexSessionMeta(
  raw: RawCodexLine[],
  fallback: SessionMetaFallback,
): SessionMetaResult {
  let minTs: number | undefined;
  let maxTs: number | undefined;

  for (const line of raw) {
    if (!('timestamp' in line) || typeof line.timestamp !== 'string') continue;
    const ts = Date.parse(line.timestamp);
    if (Number.isNaN(ts)) continue;
    if (minTs === undefined || ts < minTs) minTs = ts;
    if (maxTs === undefined || ts > maxTs) maxTs = ts;
  }

  if (minTs !== undefined && maxTs !== undefined) {
    return {
      durationMs: maxTs > minTs ? maxTs - minTs : undefined,
      sessionDate: new Date(minTs),
    };
  }

  const start = fallback.firstSeen ? Date.parse(fallback.firstSeen) : NaN;
  const end = fallback.lastSyncAt ? Date.parse(fallback.lastSyncAt) : NaN;
  return {
    durationMs:
      !Number.isNaN(start) && !Number.isNaN(end) && end > start ? end - start : undefined,
    sessionDate: !Number.isNaN(start) ? new Date(start) : undefined,
  };
}

export const codexAdapter: CodexAdapter = {
  id: 'codex',
  async fetchInitial(sessionId, fileName, skipCache) {
    const parsed = await fetchParsedCodexTranscript(sessionId, fileName, skipCache);
    return { items: parsed.items, totalLines: parsed.totalLines, raw: parsed.rawLines };
  },

  async fetchIncremental(sessionId, fileName, currentLineCount) {
    const { newRawLines, newTotalLineCount } = await fetchNewCodexLines(
      sessionId,
      fileName,
      currentLineCount,
    );
    return {
      newItems: normalizeCodexLines(newRawLines),
      newRaw: newRawLines,
      newTotalLineCount,
    };
  },

  normalize: normalizeCodexLines,

  extractModel(raw) {
    return extractCodexModel(raw);
  },

  computeMeta(_items, raw, fallback) {
    return codexSessionMeta(raw, fallback);
  },

  useFilters() {
    const hook = useCodexTranscriptFilters();
    return {
      state: hook.filterState,
      setState: hook.setFilterState,
      toggles: {
        toggleCategory: hook.toggleCategory,
        toggleAssistantSubcategory: hook.toggleAssistantSubcategory,
        toggleToolCallSubcategory: hook.toggleToolCallSubcategory,
      },
    };
  },

  countCategories: countCodexCategories,
  itemMatchesFilter: codexItemMatchesFilter,

  tokensCostTooltip: 'Estimated API cost based on token usage and OpenAI model pricing.',

  // CF-437: Codex calls its hidden thinking "reasoning", counts only human
  // prompts as user messages, and logs exactly one output per tool call.
  reasoningLabel: { short: 'Reasoning', full: 'Reasoning steps' },
  userMessagesTooltip: 'User-role messages (human prompts only; tool outputs counted separately)',
  collapsesEqualToolResults: true,

  // Both figures come from Codex's own per-command classification
  // (`parsed_cmd`), which it only started recording in 0.149.1. Older sessions
  // logged the command line with no indication of its purpose, so they read 0
  // rather than a guess. Web searches are excluded from Searches either way —
  // that's web, not file search (CF-439, m2ky).
  codeActivityTooltips: {
    searches:
      'File searches, from Codex 0.149.1 onward; earlier sessions show 0. Web searches are counted as tools, not file searches.',
    filesRead:
      'From Codex 0.149.1 onward; earlier sessions did not record what a command was doing, so they show 0.',
  },
  // m2ky: only the pre-0.149.1 era is missing from a Trends files-read total,
  // and a window can span both eras.
  trendsFilesReadCaveat: 'Excludes Codex sessions from before CLI 0.149.1, which did not report file reads',

  calculateMessageCost(model, usage) {
    // Codex has no fast multiplier and no server-tool dollars. Parse layer
    // already split input into uncached + cacheRead; `usage.output` is the
    // wire `output_tokens` (reasoning is a subset, not additive — CF-471).
    return calculateCost('codex', model, usage);
  },

  extendCostTooltip(base, usage, message) {
    // CF-418 + CF-471 + md0z: reconstruct the wire shape for display. Gross
    // input = uncached + cacheRead + cacheWrite (the parse layer split them);
    // `usage.output` is the wire `output_tokens` (reasoning is a subset,
    // surfaced as a sub-line).
    const reasoning = message.kind === 'assistant' ? message.reasoningTokens ?? 0 : 0;
    const grossInput = usage.input + usage.cacheRead + usage.cacheWrite;
    // base[0] is `formatCost(cost)`; base[1] is the blank separator line.
    const lines: string[] = [base[0] ?? '', ''];
    lines.push(`Input tokens (in): ${grossInput.toLocaleString()}`);
    if (usage.cacheRead) {
      lines.push(`  Cached (hit): ${usage.cacheRead.toLocaleString()}`);
    }
    if (usage.cacheWrite) {
      lines.push(`  Cache write: ${usage.cacheWrite.toLocaleString()}`);
    }
    lines.push(`Output tokens (out): ${usage.output.toLocaleString()}`);
    if (reasoning) {
      lines.push(`  Reasoning: ${reasoning.toLocaleString()}`);
    }
    return lines;
  },

  useDeepLinkFilterReset: makeDeepLinkFilterReset({
    // `?msg=` carries an ISO timestamp (CF-475). Resolve it against the full
    // item list the same way the pane resolves it against the visible ones, so
    // after a reset both land on the same row.
    findTarget: (items, targetId) => {
      const idx = resolveCodexDeepLinkTarget(items, targetId);
      return idx === null ? undefined : items[idx];
    },
    matches: codexItemMatchesFilter,
    revealStateFor: (target) => ({
      ...DEFAULT_CODEX_FILTER_STATE,
      reasoning_hidden: target.kind === 'reasoning_hidden',
    }),
  }),

  FilterDropdown({ counts, filters }) {
    return (
      <CodexFilterDropdown
        counts={counts}
        filterState={filters.state}
        onToggleCategory={filters.toggles.toggleCategory}
        onToggleAssistantSubcategory={filters.toggles.toggleAssistantSubcategory}
        onToggleToolCallSubcategory={filters.toggles.toggleToolCallSubcategory}
      />
    );
  },

  TranscriptPane({
    sessionId,
    items,
    filteredItems,
    visibleIndices,
    loading,
    error,
    targetId,
    isCostMode,
  }) {
    return (
      <CodexTranscriptPane
        sessionId={sessionId}
        items={items}
        filteredItems={filteredItems}
        visibleIndices={visibleIndices}
        loading={loading}
        error={error}
        targetTimestamp={targetId}
        isCostMode={isCostMode}
      />
    );
  },
};
