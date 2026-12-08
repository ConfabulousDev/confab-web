import { useMemo, useRef, useCallback, useState, useEffect } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import type { TranscriptLine } from '@/types';
import type { TokenUsage } from '@/utils/tokenStats';
import { isAssistantMessage, isToolUseBlock } from '@/types';
import { useTranscriptSearch } from '@/hooks/useTranscriptSearch';
import { extractClaudeMessageText } from '@/services/claudeMessageParser';
import { claudeAdapter } from '@/providers/claudeAdapter';
import { normalizeClaudeUsage } from '@/utils/tokenStats';
import ClaudeTimelineMessage from './ClaudeTimelineMessage';
import TranscriptSearchBar from '@/components/session/TranscriptSearchBar';
import { getClaudeRoleLabel } from '@/components/session/claudeCategories';
import ScrollNavButtons from '@/components/ScrollNavButtons';
import TimelineBar from '@/components/transcript/TimelineBar';
import { CostBar } from '@/components/transcript/CostBar';
import {
  addCmdFListener,
  firstIndexAtOrAfter,
  retryOnAnimationFrame,
  scrollToSearchMatch,
  scrollVirtualizerToEnd,
  scrollVirtualizerToStart,
  SCROLL_NAV_COST_MODE_RIGHT,
} from '@/components/transcript/timelineUtils';
import { TimeSeparator } from '@/components/transcript/TimeSeparator';
import { useSegmentLayout } from '@/components/transcript/timelineSegments';
import { useFirstVisibleIndex } from '@/components/transcript/useFirstVisibleIndex';
import { buildVirtualItems, type VirtualItem } from './claudeVirtualItems';
import { buildClaudeAgentIndex } from './claudeAgentIndex';
import { ClaudeThreadContext, type ClaudeThreadContextValue } from './claudeThreadContext';
import styles from './ClaudeMessageTimeline.module.css';

interface ClaudeMessageTimelineProps {
  messages: TranscriptLine[];
  allMessages: TranscriptLine[]; // Used for building tool name map
  targetMessageUuid?: string; // Deep-link target message UUID
  sessionId?: string; // Session ID for copy-link URLs
  isCostMode?: boolean; // When true, show cost heatmap and per-message cost badges
  activeThreadId?: string | null; // et0r: subagent thread shown; null/undefined = Main
  onOpenThread?: (threadId: string) => void; // et0r: open a subagent thread from its card
}

/**
 * Build a map of tool_use_id -> tool name for matching tool results
 */
function buildToolNameMap(messages: TranscriptLine[]): Map<string, string> {
  const map = new Map<string, string>();

  for (const message of messages) {
    if (isAssistantMessage(message)) {
      for (const block of message.message.content) {
        if (isToolUseBlock(block)) {
          map.set(block.id, block.name);
        }
      }
    }
  }

  return map;
}

// CF-362: CostBar moved to a provider-agnostic API. The Claude wrapper here
// owns the dedup-by-message.id math (multiple JSONL lines per logical call)
// so CostBar itself stays transcript-shape-free. It takes the caller's layout
// (shared with the TimelineBar) instead of computing its own.
interface CostBarSlotProps {
  messages: TranscriptLine[];
  layout: ReturnType<typeof useSegmentLayout>;
  messageCosts: Map<number, number>;
  totalCost: number;
  onSeek: (startIndex: number) => void;
}

function CostBarSlot({ messages, layout, messageCosts, totalCost, onSeek }: CostBarSlotProps) {
  const segmentUniqueCounts = useMemo(() => {
    return layout.segments.map((seg) => {
      const seen = new Set<string>();
      for (let i = seg.startIndex; i <= seg.endIndex; i++) {
        const msg = messages[i];
        if (msg && isAssistantMessage(msg)) {
          seen.add(msg.message.id);
        }
      }
      return seen.size;
    });
  }, [layout.segments, messages]);

  return (
    <CostBar
      layout={layout}
      costByIndex={messageCosts}
      segmentUniqueCounts={segmentUniqueCounts}
      totalCost={totalCost}
      onSeek={onSeek}
    />
  );
}

function ClaudeMessageTimeline({ messages, allMessages, targetMessageUuid, sessionId, isCostMode, activeThreadId, onOpenThread }: ClaudeMessageTimelineProps) {
  const parentRef = useRef<HTMLDivElement>(null);
  const [selectedIndex, setSelectedIndex] = useState<number | null>(null);
  const hasScrolledToTarget = useRef(false);

  // Transcript search
  const search = useTranscriptSearch(messages, extractClaudeMessageText);

  // Build tool name map from all messages (not just filtered)
  const toolNameMap = useMemo(() => buildToolNameMap(allMessages), [allMessages]);

  // et0r: subagent index over the full stream (not just filtered) so a card
  // resolves its agent even when the launching tool_use row is filtered out.
  const threadContext = useMemo<ClaudeThreadContextValue>(
    () => ({
      agentIndex: buildClaudeAgentIndex(allMessages),
      onOpenThread,
      activeThreadId: activeThreadId ?? null,
    }),
    [allMessages, onOpenThread, activeThreadId],
  );

  // Compute per-message cost map (allMessages index → $ cost) — only when cost mode is on.
  // Deduplicates by message.id: multiple JSONL lines share the same message.id
  // (one per content block), and context replay can re-log the same message.id later.
  // Cost is assigned only at the first occurrence, using the final (last) usage values.
  const { messageCosts, correctedUsageByIndex } = useMemo(() => {
    const costMap = new Map<number, number>();
    const usageMap = new Map<number, TokenUsage>();
    if (!isCostMode) return { messageCosts: costMap, correctedUsageByIndex: usageMap };

    // Pass 1: Build map of messageId → { firstIndex, lastIndex }
    const messageIdInfo = new Map<string, { firstIndex: number; lastIndex: number }>();
    for (let i = 0; i < allMessages.length; i++) {
      const msg = allMessages[i]!;
      if (!isAssistantMessage(msg)) continue;
      const msgId = msg.message.id;
      const existing = messageIdInfo.get(msgId);
      if (!existing) {
        messageIdInfo.set(msgId, { firstIndex: i, lastIndex: i });
      } else {
        existing.lastIndex = i;
      }
    }

    // Pass 2: Assign cost at firstIndex using usage from lastIndex
    for (const [, info] of messageIdInfo) {
      const finalMsg = allMessages[info.lastIndex]!;
      if (!isAssistantMessage(finalMsg)) continue;
      const usage = finalMsg.tokenUsage ?? normalizeClaudeUsage(finalMsg.message.usage);
      const cost = claudeAdapter.calculateMessageCost(finalMsg.message.model, usage, finalMsg);
      if (cost > 0) costMap.set(info.firstIndex, cost);
      // Store canonical usage for tooltip display.
      usageMap.set(info.firstIndex, usage);
    }

    return { messageCosts: costMap, correctedUsageByIndex: usageMap };
  }, [allMessages, isCostMode]);

  const totalCost = useMemo(() => {
    let sum = 0;
    for (const cost of messageCosts.values()) sum += cost;
    return sum;
  }, [messageCosts]);

  // Build UUID-to-allMessages-index map for deep-linking
  const uuidToAllIndex = useMemo(() => {
    const map = new Map<string, number>();
    for (const [i, msg] of allMessages.entries()) {
      if ('uuid' in msg && typeof msg.uuid === 'string') {
        map.set(msg.uuid, i);
      }
    }
    return map;
  }, [allMessages]);

  // Derive the allMessages index for the deep-link target
  const targetMessageAllIndex = targetMessageUuid !== undefined
    ? uuidToAllIndex.get(targetMessageUuid) ?? null
    : null;

  // Build a map from message reference to its index in allMessages
  // This is needed because TimelineBar uses allMessages indices
  const messageToAllIndex = useMemo(() => {
    const map = new Map<TranscriptLine, number>();
    allMessages.forEach((msg, idx) => map.set(msg, idx));
    return map;
  }, [allMessages]);

  // Set of allMessages indices that are in the filtered view
  // Used by TimelineBar to show filtered-out segments as grey
  const visibleIndices = useMemo(() => {
    const set = new Set<number>();
    messages.forEach((msg) => {
      const idx = messageToAllIndex.get(msg);
      if (idx !== undefined) set.add(idx);
    });
    return set;
  }, [messages, messageToAllIndex]);

  // Build virtual items list with time/day separators (extracted to
  // claudeVirtualItems.ts — 6h7m).
  // Note: item.index is the index in allMessages (for TimelineBar compatibility)
  // item.filteredIndex is the index in the filtered messages array
  const virtualItems = useMemo<VirtualItem[]>(
    () => buildVirtualItems(messages, messageToAllIndex),
    [messages, messageToAllIndex],
  );

  // Precompute next/prev same-role indices for skip navigation
  const { nextOfSameRole, prevOfSameRole } = useMemo(() => {
    const next = new Map<number, number>();
    const prev = new Map<number, number>();
    // Track last seen index per role label
    const lastSeenByRole = new Map<string, number>();

    for (let i = 0; i < messages.length; i++) {
      const msg = messages[i];
      if (!msg) continue;
      const label = getClaudeRoleLabel(msg);
      const prevIdx = lastSeenByRole.get(label);
      if (prevIdx !== undefined) {
        next.set(prevIdx, i);
        prev.set(i, prevIdx);
      }
      lastSeenByRole.set(label, i);
    }

    return { nextOfSameRole: next, prevOfSameRole: prev };
  }, [messages]);

  // Setup virtual scrolling
  // eslint-disable-next-line react-hooks/incompatible-library -- TanStack Virtual is the best option for virtualization; the warning is a known limitation
  const virtualizer = useVirtualizer({
    count: virtualItems.length,
    getScrollElement: () => parentRef.current,
    estimateSize: (index) => {
      const item = virtualItems[index];
      if (!item) return 100;

      if (item.type === 'separator') {
        return 40;
      }

      // Estimate based on message type
      const msg = item.message;
      if (msg.type === 'user') return 80;
      if (msg.type === 'assistant') {
        const contentLength = JSON.stringify(msg).length;
        if (contentLength > 2000) return 400;
        if (contentLength > 1000) return 250;
        if (contentLength > 500) return 150;
        return 100;
      }
      return 80;
    },
    overscan: 5,
  });

  // Build a map from message index to virtual item index for scrollToMessage
  const messageIndexToVirtualIndex = useMemo(() => {
    const map = new Map<number, number>();
    virtualItems.forEach((item, virtualIndex) => {
      if (item.type === 'message') {
        map.set(item.index, virtualIndex);
      }
    });
    return map;
  }, [virtualItems]);

  // Reset scroll guard when target changes
  useEffect(() => {
    hasScrolledToTarget.current = false;
  }, [targetMessageUuid]);

  // Scroll to deep-link target on load
  useEffect(() => {
    if (targetMessageAllIndex === null || hasScrolledToTarget.current) return;

    const virtualIndex = messageIndexToVirtualIndex.get(targetMessageAllIndex);
    if (virtualIndex === undefined) return;

    retryOnAnimationFrame(
      () => virtualizer.scrollToIndex(virtualIndex, { align: 'center' }),
      () => false, // always retry - sizes are estimated until measured
    );
    setSelectedIndex(targetMessageAllIndex);
    hasScrolledToTarget.current = true;
  }, [targetMessageAllIndex, messageIndexToVirtualIndex, virtualizer]);

  // Intercept Cmd/Ctrl+F to open transcript search
  useEffect(() => addCmdFListener(search.open), [search.open]);

  // Scroll to current search match, then scroll first <mark> into view within the message
  useEffect(() => {
    if (search.currentMatchFilteredIndex === null) return;

    // Convert filteredIndex → allMessages index → virtualIndex
    const matchedMessage = messages[search.currentMatchFilteredIndex];
    if (!matchedMessage) return;
    const allIndex = messageToAllIndex.get(matchedMessage);
    if (allIndex === undefined) return;
    const virtualIndex = messageIndexToVirtualIndex.get(allIndex);
    if (virtualIndex === undefined) return;

    const cancel = scrollToSearchMatch(virtualizer, () => parentRef.current, virtualIndex);
    setSelectedIndex(allIndex);
    return cancel;
  }, [search.currentMatchFilteredIndex, messages, messageToAllIndex, messageIndexToVirtualIndex, virtualizer]);

  // Track first visible message (skipping separators) for the TimelineBar
  // position indicator
  const firstVisibleIndex = useFirstVisibleIndex(parentRef, virtualizer, virtualItems, 'message');

  // CF-361/41a9: bar click → scroll to the first visible message at or after
  // the segment's start (allMessages index), as Codex/Cursor do. The shared
  // TimelineBar never fires on fully filtered segments; a CostBar click on one
  // jumps forward. CostBar.onSeek passes (start, end); the end arg is ignored.
  const seekFromBar = useCallback((startIndex: number) => {
    const allIndex = firstIndexAtOrAfter(allMessages, startIndex, (msg) => {
      const i = messageToAllIndex.get(msg);
      return i !== undefined && messageIndexToVirtualIndex.has(i) ? i : undefined;
    });
    if (allIndex === undefined) return;
    virtualizer.scrollToIndex(messageIndexToVirtualIndex.get(allIndex)!, { align: 'start' });
    setSelectedIndex(allIndex);
  }, [allMessages, messageToAllIndex, messageIndexToVirtualIndex, virtualizer]);

  // Handle message hover
  const handleMessageHover = useCallback((messageIndex: number | null) => {
    setSelectedIndex(messageIndex);
  }, []);

  // Scroll to a message by its filtered index (used by skip navigation)
  const scrollToFilteredIndex = useCallback((filteredIndex: number) => {
    const msg = messages[filteredIndex];
    if (!msg) return;
    const allIndex = messageToAllIndex.get(msg);
    if (allIndex === undefined) return;
    const virtualIndex = messageIndexToVirtualIndex.get(allIndex);
    if (virtualIndex === undefined) return;
    retryOnAnimationFrame(
      () => virtualizer.scrollToIndex(virtualIndex, { align: 'center' }),
      () => false,
    );
    setSelectedIndex(allIndex);
  }, [messages, messageToAllIndex, messageIndexToVirtualIndex, virtualizer]);

  // Selected message drives the position indicator
  // Falls back to first visible message when nothing is explicitly selected
  const effectiveSelectedIndex = selectedIndex ?? firstVisibleIndex;

  // CF-362: one segment layout instance feeds both the TimelineBar and the
  // CostBar so the two side-by-side rails line up row-for-row. Computed above
  // the empty-state return to keep hook order stable.
  const segmentLayout = useSegmentLayout(allMessages, effectiveSelectedIndex);

  const scrollToTop = useCallback(() => {
    scrollVirtualizerToStart(virtualizer);
  }, [virtualizer]);

  const scrollToBottom = useCallback(() => {
    scrollVirtualizerToEnd(virtualizer, virtualItems.length - 1);
  }, [virtualizer, virtualItems.length]);

  if (messages.length === 0) {
    return (
      <div className={styles.emptyState}>
        <p>No messages to display</p>
        <p className={styles.emptyHint}>Try adjusting your filters</p>
      </div>
    );
  }

  return (
    <ClaudeThreadContext.Provider value={threadContext}>
      <div className={styles.timelineContainer}>
        <div ref={parentRef} className={styles.timeline}>
          <ScrollNavButtons
            scrollRef={parentRef}
            onScrollToTop={scrollToTop}
            onScrollToBottom={scrollToBottom}
            contentDependency={messages.length}
            onSearchClick={search.open}
            rightOffset={isCostMode ? SCROLL_NAV_COST_MODE_RIGHT : undefined}
          />

          <div
            style={{
              height: `${virtualizer.getTotalSize()}px`,
              width: '100%',
              position: 'relative',
            }}
          >
            {virtualizer.getVirtualItems().map((virtualItem) => {
              const item = virtualItems[virtualItem.index];
              if (!item) return null;

              const isMessage = item.type === 'message';
              const isSelected = isMessage && item.index === selectedIndex;

              return (
                <div
                  key={virtualItem.index}
                  style={{
                    position: 'absolute',
                    top: 0,
                    left: 0,
                    width: '100%',
                    transform: `translateY(${virtualItem.start}px)`,
                  }}
                  ref={virtualizer.measureElement}
                  data-index={virtualItem.index}
                  onMouseEnter={isMessage ? () => handleMessageHover(item.index) : undefined}
                >
                  {item.type === 'separator' ? (
                    <TimeSeparator label={item.label} />
                  ) : (
                    <ClaudeTimelineMessage
                      message={item.message}
                      toolNameMap={toolNameMap}
                      previousMessage={item.filteredIndex > 0 ? messages[item.filteredIndex - 1] : undefined}
                      isSelected={isSelected}
                      isDeepLinkTarget={targetMessageAllIndex !== null && item.index === targetMessageAllIndex}
                      isCurrentSearchMatch={search.currentMatchFilteredIndex === item.filteredIndex}
                      searchQuery={search.isOpen ? search.highlightQuery : undefined}
                      sessionId={sessionId}
                      roleLabel={getClaudeRoleLabel(item.message)}
                      isCostMode={isCostMode}
                      messageCost={isCostMode ? messageCosts.get(item.index) : undefined}
                      correctedTokenUsage={isCostMode ? correctedUsageByIndex.get(item.index) : undefined}
                      onSkipToNext={nextOfSameRole.has(item.filteredIndex)
                        ? () => scrollToFilteredIndex(nextOfSameRole.get(item.filteredIndex)!)
                        : undefined}
                      onSkipToPrevious={prevOfSameRole.has(item.filteredIndex)
                        ? () => scrollToFilteredIndex(prevOfSameRole.get(item.filteredIndex)!)
                        : undefined}
                    />
                  )}
                </div>
              );
            })}
          </div>
        </div>

        <div className={`${styles.costBarWrapper} ${isCostMode ? styles.costBarWrapperVisible : ''}`}>
          {isCostMode && (
            <CostBarSlot
              messages={allMessages}
              layout={segmentLayout}
              messageCosts={messageCosts}
              totalCost={totalCost}
              onSeek={seekFromBar}
            />
          )}
        </div>

        <TimelineBar
          layout={segmentLayout}
          visibleIndices={visibleIndices}
          onSeek={seekFromBar}
          assistantLabel="Claude"
        />

        {search.isOpen && (
          <TranscriptSearchBar
            query={search.query}
            onQueryChange={search.setQuery}
            currentMatch={search.matches.length > 0 ? search.currentMatchIndex + 1 : 0}
            totalMatches={search.matches.length}
            onNext={search.goToNextMatch}
            onPrev={search.goToPreviousMatch}
            onClose={search.close}
            inputRef={search.inputRef}
          />
        )}
      </div>
    </ClaudeThreadContext.Provider>
  );
}

export default ClaudeMessageTimeline;
