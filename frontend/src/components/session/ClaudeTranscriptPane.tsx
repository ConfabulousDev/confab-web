// Renders the transcript-tab content for Claude Code sessions.
//
// Thin wrapper around ClaudeMessageTimeline: receives messages, filter results, and
// cost-mode state from SessionViewer (which holds the state so the header can
// render the filter chips and cost toggle alongside the timeline). Encapsulates
// the loading / error / empty / timeline branching so the parent shell stays
// focused on routing.

import type { TranscriptLine } from '@/types';
import ClaudeMessageTimeline from '@/components/transcript/claude/ClaudeMessageTimeline';
import TranscriptPaneStatus from './TranscriptPaneStatus';

interface ClaudeTranscriptPaneProps {
  loading: boolean;
  error: string | null;
  filteredMessages: TranscriptLine[];
  allMessages: TranscriptLine[];
  /** allMessages indices that pass the active filter; greys the timeline bar. */
  visibleIndices?: Set<number>;
  sessionId: string;
  targetMessageUuid?: string;
  isCostMode: boolean;
  /** et0r: the subagent thread shown; null/undefined = Main. */
  activeThreadId?: string | null;
  /** et0r: open a subagent thread from a subagent card. */
  onOpenThread?: (threadId: string) => void;
  /** et0r D7: the thread's file isn't uploaded yet. */
  notSynced?: boolean;
}

export default function ClaudeTranscriptPane({
  loading,
  error,
  filteredMessages,
  allMessages,
  visibleIndices,
  sessionId,
  targetMessageUuid,
  isCostMode,
  activeThreadId,
  onOpenThread,
  notSynced,
}: ClaudeTranscriptPaneProps) {
  if (loading || error || notSynced) {
    return <TranscriptPaneStatus loading={loading} error={error} notSynced={notSynced} />;
  }

  return (
    <ClaudeMessageTimeline
      messages={filteredMessages}
      allMessages={allMessages}
      visibleIndices={visibleIndices}
      targetMessageUuid={targetMessageUuid}
      sessionId={sessionId}
      isCostMode={isCostMode}
      activeThreadId={activeThreadId}
      onOpenThread={onOpenThread}
    />
  );
}
