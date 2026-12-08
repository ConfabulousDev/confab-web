// Shared fetch + cache + incremental loader for JSONL transcript files (ntb2).
//
// Every JSONL provider service (Claude, Codex, Cursor) supplies only a parse
// function; this owns the rest: the per-loader cache keyed by
// `${sessionId}-${fileName}`, the empty-poll short-circuit, the line-offset
// arithmetic, and the once-per-session validation-error report. Adapters
// assign `fetchInitial` / `fetchIncremental` directly to the ProviderAdapter
// contract, which returns raw lines only — `useTranscriptData` normalizes.
import type { TranscriptValidationError } from '@/schemas/claudeTranscript';
import { syncFilesAPI } from './api';

/** A provider's parse of one JSONL chunk. `totalLines` counts every non-empty
 *  line, including ones that failed to parse, so the next `line_offset` stays
 *  aligned with the file. */
interface ParsedChunk<TRaw> {
  raw: TRaw[];
  totalLines: number;
  errors?: TranscriptValidationError[];
}

interface LoadedTranscript<TRaw> {
  raw: TRaw[];
  totalLines: number;
}

interface JsonlTranscriptLoader<TRaw> {
  /** Fetch and parse the whole file. Served from the cache unless `skipCache`. */
  fetchInitial(sessionId: string, fileName: string, skipCache?: boolean): Promise<LoadedTranscript<TRaw>>;
  /** Fetch and parse the lines after `currentLineCount`. Never touches the cache. */
  fetchIncremental(
    sessionId: string,
    fileName: string,
    currentLineCount: number,
  ): Promise<{ newRaw: TRaw[]; newTotalLineCount: number }>;
  /** Clear the cache and the reported-sessions set (tests only). */
  _resetForTest(): void;
}

interface JsonlTranscriptLoaderOptions {
  /** Called with a session's parse errors, at most once per session, on the
   *  initial load or a poll — whichever first sees an error. */
  reportErrors?: (sessionId: string, errors: TranscriptValidationError[]) => void;
}

export function createJsonlTranscriptLoader<TRaw>(
  parse: (content: string) => ParsedChunk<TRaw>,
  { reportErrors }: JsonlTranscriptLoaderOptions = {},
): JsonlTranscriptLoader<TRaw> {
  const cache = new Map<string, LoadedTranscript<TRaw>>();
  const reported = new Set<string>();

  function parseAndReport(sessionId: string, content: string): ParsedChunk<TRaw> {
    const parsed = parse(content);
    if (parsed.errors?.length && reportErrors && !reported.has(sessionId)) {
      reported.add(sessionId);
      reportErrors(sessionId, parsed.errors);
    }
    return parsed;
  }

  return {
    async fetchInitial(sessionId, fileName, skipCache) {
      const key = `${sessionId}-${fileName}`;
      if (!skipCache) {
        const cached = cache.get(key);
        if (cached) return cached;
      }
      const content = await syncFilesAPI.getContent(sessionId, fileName);
      const { raw, totalLines } = parseAndReport(sessionId, content);
      const entry = { raw, totalLines };
      cache.set(key, entry);
      return entry;
    },

    async fetchIncremental(sessionId, fileName, currentLineCount) {
      const content = await syncFilesAPI.getContent(sessionId, fileName, currentLineCount);
      if (!content.trim()) {
        return { newRaw: [], newTotalLineCount: currentLineCount };
      }
      const { raw, totalLines } = parseAndReport(sessionId, content);
      return { newRaw: raw, newTotalLineCount: currentLineCount + totalLines };
    },

    _resetForTest() {
      cache.clear();
      reported.clear();
    },
  };
}
