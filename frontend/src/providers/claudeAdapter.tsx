// Claude Code provider adapter (CF-417).
//
// Wraps the existing claudeTranscriptService / useClaudeTranscriptFilters / ClaudeFilterDropdown /
// ClaudeTranscriptPane modules to satisfy the `ProviderAdapter` contract.
// No data-layer reimplementation; everything delegates.

import { useEffect } from 'react';
import {
  fetchParsedClaudeTranscript,
  fetchNewClaudeTranscriptMessages,
} from '@/services/claudeTranscriptService';
import { useClaudeTranscriptFilters } from '@/hooks/useClaudeTranscriptFilters';
import {
  DEFAULT_CLAUDE_FILTER_STATE,
  countClaudeCategories,
  claudeItemMatchesFilter,
} from '@/components/session/claudeCategories';
import { isAssistantMessage, type TranscriptLine } from '@/types';
import { computeSessionMeta } from '@/utils/sessionMeta';
import {
  calculateCost,
  cacheWriteTotal,
  FAST_MODE_MULTIPLIER,
  WEB_SEARCH_COST_PER_REQUEST,
} from '@/utils/tokenStats';
import ClaudeFilterDropdown from '@/components/session/ClaudeFilterDropdown';
import ClaudeTranscriptPane from '@/components/session/ClaudeTranscriptPane';
import {
  agentDisplayName,
  agentFileName,
  buildClaudeAgentIndex,
  countAgentFiles,
  normalizeAgentStatus,
} from '@/components/transcript/claude/claudeAgentIndex';
import type { ClaudeAdapter, TranscriptThreadRef } from './types';

/**
 * et0r: subagents launched from one thread's stream, as subtab refs. Labels
 * fall back description → subagent_type → agentId; duplicates get " (n)".
 * we3k: display fields come from the same index, so status follows task
 * notifications as the stream polls.
 */
function discoverClaudeThreads(
  items: TranscriptLine[],
  parentThreadId: string | null,
): TranscriptThreadRef[] {
  const labelCounts = new Map<string, number>();
  return Array.from(buildClaudeAgentIndex(items).agents.values(), (agent) => {
    const base = agentDisplayName(agent);
    const count = (labelCounts.get(base) ?? 0) + 1;
    labelCounts.set(base, count);
    return {
      id: agent.agentId,
      fileName: agent.fileName,
      label: count === 1 ? base : `${base} (${count})`,
      parentThreadId,
      launchTargetId: agent.resultMessageUuid,
      status: normalizeAgentStatus(agent.status),
      subtitle: agent.subagentType,
      model: agent.model,
      durationMs: agent.totalDurationMs,
    };
  });
}

export const claudeAdapter: ClaudeAdapter = {
  id: 'claude-code',
  async fetchInitial(sessionId, fileName, skipCache) {
    const parsed = await fetchParsedClaudeTranscript(sessionId, fileName, skipCache);
    // Claude has no separate "raw" stream — TranscriptLine[] doubles as raw + items.
    return { items: parsed.messages, totalLines: parsed.totalLines, raw: parsed.messages };
  },

  async fetchIncremental(sessionId, fileName, currentLineCount) {
    const { newMessages, newTotalLineCount } = await fetchNewClaudeTranscriptMessages(
      sessionId,
      fileName,
      currentLineCount,
    );
    return { newItems: newMessages, newRaw: newMessages, newTotalLineCount };
  },

  normalize(raw) {
    return raw;
  },

  extractModel(_raw, items) {
    return items.find(isAssistantMessage)?.message.model;
  },

  computeMeta(items, _raw, fallback) {
    return computeSessionMeta(items, {
      firstSeen: fallback.firstSeen ?? undefined,
      lastSyncAt: fallback.lastSyncAt ?? undefined,
    });
  },

  useFilters() {
    const hook = useClaudeTranscriptFilters();
    return {
      state: hook.filterState,
      setState: hook.setFilterState,
      toggles: {
        toggleCategory: hook.toggleCategory,
        toggleUserSubcategory: hook.toggleUserSubcategory,
        toggleAssistantSubcategory: hook.toggleAssistantSubcategory,
        toggleAttachmentSubcategory: hook.toggleAttachmentSubcategory,
      },
    };
  },

  countCategories: countClaudeCategories,
  itemMatchesFilter: claudeItemMatchesFilter,

  threads: {
    discover: discoverClaudeThreads,
    fileNameFor: agentFileName,
    countThreadFiles: countAgentFiles,
  },

  tokensCostTooltip:
    'Estimated API cost based on token usage and model pricing (assumes 5-minute prompt caching)',
  tokensFastTooltip: `Cost from turns using Anthropic fast mode (${FAST_MODE_MULTIPLIER}x base rate; Opus 5 and Opus 4.8 only)`,

  calculateMessageCost(model, usage, message) {
    let cost = calculateCost('claude-code', model, usage);
    // Fast mode (Claude-only) and server-tool dollars live on the wire
    // payload, not the canonical TokenUsage.
    const wire = isAssistantMessage(message) ? message.message.usage : undefined;
    if (wire?.speed === 'fast') cost *= FAST_MODE_MULTIPLIER;
    const stu = wire?.server_tool_use;
    if (stu?.web_search_requests) {
      cost += stu.web_search_requests * WEB_SEARCH_COST_PER_REQUEST;
    }
    return cost;
  },

  extendCostTooltip(base, usage, message) {
    const lines = [...base];
    // Show the full cache-creation count (5m + 1h); the tier split is a billing
    // detail, not surfaced as a separate line (rd9v).
    const cacheWrite = cacheWriteTotal(usage);
    if (cacheWrite) {
      lines.push(`Cache write tokens (write): ${cacheWrite.toLocaleString()}`);
    }
    if (usage.cacheRead) {
      lines.push(`Cache read tokens (hit): ${usage.cacheRead.toLocaleString()}`);
    }
    const wire = isAssistantMessage(message) ? message.message.usage : undefined;
    if (wire?.speed) {
      const multiplier = wire.speed === 'fast' ? ` (${FAST_MODE_MULTIPLIER}x pricing)` : '';
      lines.push('');
      lines.push(`Speed: ${wire.speed}${multiplier}`);
    }
    if (wire?.service_tier) {
      lines.push(`Tier: ${wire.service_tier}`);
    }
    const stu = wire?.server_tool_use;
    if (stu && (stu.web_search_requests || stu.web_fetch_requests || stu.code_execution_requests)) {
      lines.push('');
      if (stu.web_search_requests) {
        const dollars = (stu.web_search_requests * WEB_SEARCH_COST_PER_REQUEST).toFixed(2);
        lines.push(`Web searches: ${stu.web_search_requests} ($${dollars})`);
      }
      if (stu.web_fetch_requests) lines.push(`Web fetches: ${stu.web_fetch_requests}`);
      if (stu.code_execution_requests) lines.push(`Code executions: ${stu.code_execution_requests}`);
    }
    return lines;
  },

  useDeepLinkFilterReset(items, targetId, filters) {
    const { state, setState } = filters;
    useEffect(() => {
      if (!targetId || items.length === 0) return;
      const target = items.find((m) => 'uuid' in m && m.uuid === targetId);
      if (!target) return;
      if (claudeItemMatchesFilter(target, state)) return;
      setState(
        { ...DEFAULT_CLAUDE_FILTER_STATE, system: target.type === 'system' },
        { replace: true },
      );
    }, [targetId, items, state, setState]);
  },

  FilterDropdown({ counts, filters }) {
    return (
      <ClaudeFilterDropdown
        counts={counts}
        filterState={filters.state}
        onToggleCategory={filters.toggles.toggleCategory}
        onToggleUserSubcategory={filters.toggles.toggleUserSubcategory}
        onToggleAssistantSubcategory={filters.toggles.toggleAssistantSubcategory}
        onToggleAttachmentSubcategory={filters.toggles.toggleAttachmentSubcategory}
      />
    );
  },

  TranscriptPane({
    sessionId,
    items,
    filteredItems,
    loading,
    error,
    targetId,
    isCostMode,
    activeThreadId,
    onOpenThread,
    notSynced,
  }) {
    return (
      <ClaudeTranscriptPane
        loading={loading}
        error={error}
        filteredMessages={filteredItems}
        allMessages={items}
        sessionId={sessionId}
        targetMessageUuid={targetId}
        isCostMode={isCostMode}
        activeThreadId={activeThreadId}
        onOpenThread={onOpenThread}
        notSynced={notSynced}
      />
    );
  },
};
