// Cursor provider adapter (6qwh + 18n2).
//
// Wraps cursorTranscriptService / cursorCategories / CursorFilterDropdown /
// CursorTranscriptPane to satisfy the ProviderAdapter contract, mirroring
// opencodeAdapter. The transcript pane is a virtualized list + Cmd-F search
// with a turn-based timeline minimap (zztp) but no cost rail.
//
// Wire format has no model, token, cost, or per-line timestamp fields (st5f).
// Session timing falls back to firstSeen/lastSyncAt; cost UI shows "Not available".

import {
  cursorTranscriptLoader,
  normalizeCursorLines,
  extractCursorModel,
} from '@/services/cursorTranscriptService';
import { useCursorTranscriptFilters } from '@/hooks/useCursorTranscriptFilters';
import {
  DEFAULT_CURSOR_FILTER_STATE,
  countCursorCategories,
  cursorItemMatchesFilter,
} from '@/components/session/cursorCategories';
import CursorFilterDropdown from '@/components/session/CursorFilterDropdown';
import CursorTranscriptPane from '@/components/session/CursorTranscriptPane';
import { DOCS_URL } from '@/utils/externalLinks';
import { sessionMetaFromEpochs } from '@/utils/sessionMeta';
import { makeDeepLinkFilterReset } from './deepLinkFilterReset';
import type { CursorAdapter } from './types';

export const cursorAdapter: CursorAdapter = {
  id: 'cursor',
  tokensMeasurable: false,

  fetchInitial: cursorTranscriptLoader.fetchInitial,
  fetchIncremental: cursorTranscriptLoader.fetchIncremental,

  normalize: normalizeCursorLines,

  extractModel() {
    return extractCursorModel();
  },

  // Cursor lines carry no timestamp, so timing always comes from the
  // session-level firstSeen/lastSyncAt fallback.
  computeMeta(_items, _raw, fallback) {
    return sessionMetaFromEpochs([], fallback);
  },

  useFilters() {
    const { filterState, setFilterState, toggleCategory } = useCursorTranscriptFilters();
    return {
      state: filterState,
      setState: setFilterState,
      toggles: { toggleCategory },
    };
  },

  countCategories: countCursorCategories,
  itemMatchesFilter: cursorItemMatchesFilter,

  tokensCostTooltip:
    'Cursor transcripts do not include token or cost data, so per-session cost is not available.',

  tokenSpeedUnavailableTooltip:
    'Cursor transcripts do not include token counts or per-turn timing, so output token speed cannot be computed.',

  conversationTimingUnavailableNote:
    "Turn timing and utilization aren't available for Cursor sessions. Cursor's agent transcript records conversation and tool calls but not per-message timestamps, so assistant/user durations and utilization can't be computed from synced files.",

  unmeasuredSummaryNote: (
    <>
      Token and cost data are not recorded in Cursor&apos;s local agent transcript, so
      Confabulous Code cannot compute per-session usage from synced files. Turn timing and token
      speed are unavailable for the same reason.{' '}
      <a href={`${DOCS_URL}/providers/cursor/#tokens-and-cost`} target="_blank" rel="noopener noreferrer">
        Learn more
      </a>
      . Real Cursor usage from Cursor&apos;s Dashboard API is planned for a future release.
    </>
  ),

  calculateMessageCost: () => 0,

  useDeepLinkFilterReset: makeDeepLinkFilterReset({
    findTarget: (items, targetId) => items.find((it) => it.id === targetId),
    matches: cursorItemMatchesFilter,
    // Target is filtered out — reveal everything so the deep link lands.
    revealStateFor: () => ({ ...DEFAULT_CURSOR_FILTER_STATE }),
  }),

  FilterDropdown({ counts, filters }) {
    return (
      <CursorFilterDropdown
        counts={counts}
        filterState={filters.state}
        onToggleCategory={filters.toggles.toggleCategory}
      />
    );
  },

  // The pane has no cost rail, so it ignores the contract's isCostMode. It
  // forwards visibleIndices to grey the timeline minimap (zztp), and reads
  // firstSeen/lastSyncAt to estimate per-row timestamps (ce79), which also size
  // the minimap.
  TranscriptPane({
    sessionId,
    items,
    filteredItems,
    visibleIndices,
    loading,
    error,
    targetId,
    firstSeen,
    lastSyncAt,
  }) {
    return (
      <CursorTranscriptPane
        sessionId={sessionId}
        items={items}
        filteredItems={filteredItems}
        visibleIndices={visibleIndices}
        loading={loading}
        error={error}
        targetId={targetId}
        firstSeen={firstSeen}
        lastSyncAt={lastSyncAt}
      />
    );
  },
};
