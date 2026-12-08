import type { TranscriptLine } from '@/types';
import { isUserMessage, isAssistantMessage } from '@/types';
import type { SessionMetaFallback, SessionMetaResult } from '@/providers/types';

/** Epoch ms of an ISO string, or NaN when missing or unparseable. */
function parseEpoch(value: string | null | undefined): number {
  return value ? Date.parse(value) : NaN;
}

/**
 * y1rn: session duration and date from a provider's per-line epochs, shared by
 * the Claude, Codex and Cursor adapters (OpenCode is frozen, zk9n).
 *
 * Duration spans the earliest to the latest epoch, which matches how the
 * backend analytics computes `duration_ms` and beats `first_seen`/`last_sync_at`
 * for resumed sessions. With fewer than two distinct epochs it falls back to
 * the `firstSeen` → `lastSyncAt` span (D2). The date is the earliest epoch,
 * else `firstSeen`. NaN epochs and unparseable bounds count as missing.
 */
export function sessionMetaFromEpochs(
  epochs: Iterable<number>,
  fallback: SessionMetaFallback,
): SessionMetaResult {
  let first: number | undefined;
  let last: number | undefined;
  for (const ts of epochs) {
    if (Number.isNaN(ts)) continue;
    if (first === undefined || ts < first) first = ts;
    if (last === undefined || ts > last) last = ts;
  }

  const start = parseEpoch(fallback.firstSeen);
  const end = parseEpoch(fallback.lastSyncAt);

  let durationMs: number | undefined;
  if (first !== undefined && last !== undefined && last > first) {
    durationMs = last - first;
  } else if (end > start) {
    // NaN compares false, so a missing or unparseable bound gives no duration.
    durationMs = end - start;
  }

  let sessionDate: Date | undefined;
  if (first !== undefined) {
    sessionDate = new Date(first);
  } else if (!Number.isNaN(start)) {
    sessionDate = new Date(start);
  }

  return { durationMs, sessionDate };
}

/**
 * Claude session meta: epochs come from user and assistant messages only (the
 * lines that carry a real conversation timestamp).
 */
export function computeSessionMeta(
  messages: TranscriptLine[],
  fallback: SessionMetaFallback,
): SessionMetaResult {
  const epochs: number[] = [];
  for (const msg of messages) {
    if (isUserMessage(msg) || isAssistantMessage(msg)) {
      epochs.push(Date.parse(msg.timestamp));
    }
  }
  return sessionMetaFromEpochs(epochs, fallback);
}
