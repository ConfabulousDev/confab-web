// ntb2 spec: one shared fetch + cache + incremental loader for JSONL transcript
// services. Each provider supplies only a parse function; the loader owns the
// cache, the empty-poll short-circuit, the line-offset arithmetic, and the
// once-per-session error report.

import { describe, it, expect, vi, beforeEach } from 'vitest';
import type { TranscriptValidationError } from '@/schemas/claudeTranscript';
import { createJsonlTranscriptLoader } from './jsonlTranscriptLoader';
import * as api from './api';

vi.mock('./api', () => ({
  syncFilesAPI: {
    getContent: vi.fn(),
  },
}));

const getContent = vi.mocked(api.syncFilesAPI.getContent);

/** Test parser: each non-empty line is a raw entry unless it is literally
 *  `bad`, which counts toward totalLines but yields a validation error. */
function parseLines(content: string) {
  const lines = content.split('\n').filter((l) => l.trim());
  const raw: string[] = [];
  const errors: TranscriptValidationError[] = [];
  lines.forEach((line, i) => {
    if (line === 'bad') {
      errors.push({ line: i + 1, rawJson: line, errors: [{ path: '(root)', message: 'bad line' }] });
    } else {
      raw.push(line);
    }
  });
  return { raw, totalLines: lines.length, errors };
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe('createJsonlTranscriptLoader / fetchInitial', () => {
  it('fetches the whole file and returns only raw entries and the total line count', async () => {
    const loader = createJsonlTranscriptLoader(parseLines);
    getContent.mockResolvedValue('a\nb');

    const result = await loader.fetchInitial('s1', 'f.jsonl');

    expect(getContent).toHaveBeenCalledWith('s1', 'f.jsonl');
    expect(result).toEqual({ raw: ['a', 'b'], totalLines: 2 });
  });

  it('counts lines that failed to parse in totalLines', async () => {
    const loader = createJsonlTranscriptLoader(parseLines);
    getContent.mockResolvedValue('a\nbad\nb');

    const result = await loader.fetchInitial('s1', 'f.jsonl');

    expect(result).toEqual({ raw: ['a', 'b'], totalLines: 3 });
  });

  it('serves a repeat fetch of the same session and file from the cache', async () => {
    const loader = createJsonlTranscriptLoader(parseLines);
    getContent.mockResolvedValue('a');

    const first = await loader.fetchInitial('s1', 'f.jsonl');
    const second = await loader.fetchInitial('s1', 'f.jsonl');

    expect(getContent).toHaveBeenCalledTimes(1);
    expect(second).toEqual(first);
  });

  it('refetches and refreshes the cache when skipCache is true', async () => {
    const loader = createJsonlTranscriptLoader(parseLines);
    getContent.mockResolvedValueOnce('a').mockResolvedValueOnce('a\nb');

    await loader.fetchInitial('s1', 'f.jsonl');
    const refreshed = await loader.fetchInitial('s1', 'f.jsonl', true);
    const cached = await loader.fetchInitial('s1', 'f.jsonl');

    expect(getContent).toHaveBeenCalledTimes(2);
    expect(refreshed).toEqual({ raw: ['a', 'b'], totalLines: 2 });
    expect(cached).toEqual(refreshed);
  });

  it('keys the cache by file, so another file of the same session is fetched', async () => {
    const loader = createJsonlTranscriptLoader(parseLines);
    getContent.mockResolvedValueOnce('main').mockResolvedValueOnce('agent');

    const main = await loader.fetchInitial('s1', 'main.jsonl');
    const agent = await loader.fetchInitial('s1', 'agent-a1.jsonl');

    expect(getContent).toHaveBeenCalledTimes(2);
    expect(main.raw).toEqual(['main']);
    expect(agent.raw).toEqual(['agent']);
  });

  it('does not share its cache with another loader', async () => {
    const loaderA = createJsonlTranscriptLoader(parseLines);
    const loaderB = createJsonlTranscriptLoader(parseLines);
    getContent.mockResolvedValueOnce('from-a').mockResolvedValueOnce('from-b');

    await loaderA.fetchInitial('s1', 'f.jsonl');
    const b = await loaderB.fetchInitial('s1', 'f.jsonl');

    expect(getContent).toHaveBeenCalledTimes(2);
    expect(b.raw).toEqual(['from-b']);
  });

  it('rethrows a fetch failure and caches nothing', async () => {
    const loader = createJsonlTranscriptLoader(parseLines);
    getContent.mockRejectedValueOnce(new Error('404')).mockResolvedValueOnce('a');

    await expect(loader.fetchInitial('s1', 'f.jsonl')).rejects.toThrow('404');
    const retry = await loader.fetchInitial('s1', 'f.jsonl');

    expect(retry.raw).toEqual(['a']);
    expect(getContent).toHaveBeenCalledTimes(2);
  });

  it('_resetForTest clears the cache', async () => {
    const loader = createJsonlTranscriptLoader(parseLines);
    getContent.mockResolvedValue('a');

    await loader.fetchInitial('s1', 'f.jsonl');
    loader._resetForTest();
    await loader.fetchInitial('s1', 'f.jsonl');

    expect(getContent).toHaveBeenCalledTimes(2);
  });
});

describe('createJsonlTranscriptLoader / fetchIncremental', () => {
  it('fetches lines after the current offset and adds their count to it', async () => {
    const loader = createJsonlTranscriptLoader(parseLines);
    getContent.mockResolvedValue('c\nd');

    const result = await loader.fetchIncremental('s1', 'f.jsonl', 5);

    expect(getContent).toHaveBeenCalledWith('s1', 'f.jsonl', 5);
    expect(result).toEqual({ newRaw: ['c', 'd'], newTotalLineCount: 7 });
  });

  it('counts lines that failed to parse, so the next offset stays aligned', async () => {
    const loader = createJsonlTranscriptLoader(parseLines);
    getContent.mockResolvedValue('c\nbad');

    const result = await loader.fetchIncremental('s1', 'f.jsonl', 10);

    expect(result).toEqual({ newRaw: ['c'], newTotalLineCount: 12 });
  });

  it('returns no lines and the unchanged offset for an empty response', async () => {
    const loader = createJsonlTranscriptLoader(parseLines);
    getContent.mockResolvedValue('');

    const result = await loader.fetchIncremental('s1', 'f.jsonl', 10);

    expect(result).toEqual({ newRaw: [], newTotalLineCount: 10 });
  });

  it('returns no lines and the unchanged offset for a whitespace-only response', async () => {
    const parse = vi.fn(parseLines);
    const loader = createJsonlTranscriptLoader(parse);
    getContent.mockResolvedValue('   \n  \n');

    const result = await loader.fetchIncremental('s1', 'f.jsonl', 10);

    expect(result).toEqual({ newRaw: [], newTotalLineCount: 10 });
    expect(parse).not.toHaveBeenCalled();
  });

  it('does not touch the initial-load cache', async () => {
    const loader = createJsonlTranscriptLoader(parseLines);
    getContent.mockResolvedValueOnce('a').mockResolvedValueOnce('b');

    await loader.fetchInitial('s1', 'f.jsonl');
    await loader.fetchIncremental('s1', 'f.jsonl', 1);
    const cached = await loader.fetchInitial('s1', 'f.jsonl');

    expect(cached).toEqual({ raw: ['a'], totalLines: 1 });
    expect(getContent).toHaveBeenCalledTimes(2);
  });
});

describe('createJsonlTranscriptLoader / error reporting', () => {
  it('reports parse errors from the initial load', async () => {
    const reportErrors = vi.fn();
    const loader = createJsonlTranscriptLoader(parseLines, { reportErrors });
    getContent.mockResolvedValue('a\nbad');

    await loader.fetchInitial('s1', 'f.jsonl');

    expect(reportErrors).toHaveBeenCalledOnce();
    expect(reportErrors).toHaveBeenCalledWith('s1', [expect.objectContaining({ line: 2 })]);
  });

  it('reports parse errors that first arrive during polling', async () => {
    const reportErrors = vi.fn();
    const loader = createJsonlTranscriptLoader(parseLines, { reportErrors });
    getContent.mockResolvedValueOnce('a').mockResolvedValueOnce('bad');

    await loader.fetchInitial('s1', 'f.jsonl');
    expect(reportErrors).not.toHaveBeenCalled();
    await loader.fetchIncremental('s1', 'f.jsonl', 1);

    expect(reportErrors).toHaveBeenCalledOnce();
    expect(reportErrors).toHaveBeenCalledWith('s1', [expect.objectContaining({ rawJson: 'bad' })]);
  });

  it('reports at most once per session across initial loads and polls', async () => {
    const reportErrors = vi.fn();
    const loader = createJsonlTranscriptLoader(parseLines, { reportErrors });
    getContent.mockResolvedValue('bad');

    await loader.fetchInitial('s1', 'f.jsonl');
    await loader.fetchInitial('s1', 'f.jsonl', true);
    await loader.fetchInitial('s1', 'agent-a1.jsonl');
    await loader.fetchIncremental('s1', 'f.jsonl', 1);

    expect(reportErrors).toHaveBeenCalledOnce();
  });

  it('reports again for a different session', async () => {
    const reportErrors = vi.fn();
    const loader = createJsonlTranscriptLoader(parseLines, { reportErrors });
    getContent.mockResolvedValue('bad');

    await loader.fetchInitial('s1', 'f.jsonl');
    await loader.fetchInitial('s2', 'f.jsonl');

    expect(reportErrors).toHaveBeenCalledTimes(2);
    expect(reportErrors).toHaveBeenLastCalledWith('s2', expect.any(Array));
  });

  it('does not report a clean parse, and a later bad parse still reports', async () => {
    const reportErrors = vi.fn();
    const loader = createJsonlTranscriptLoader(parseLines, { reportErrors });
    getContent.mockResolvedValueOnce('a').mockResolvedValueOnce('bad');

    await loader.fetchInitial('s1', 'f.jsonl');
    expect(reportErrors).not.toHaveBeenCalled();
    await loader.fetchInitial('s1', 'f.jsonl', true);

    expect(reportErrors).toHaveBeenCalledOnce();
  });

  it('works without a reporter even when the parse has errors', async () => {
    const loader = createJsonlTranscriptLoader(parseLines);
    getContent.mockResolvedValue('bad');

    await expect(loader.fetchInitial('s1', 'f.jsonl')).resolves.toEqual({ raw: [], totalLines: 1 });
  });

  it('accepts a parser that returns no errors field', async () => {
    const reportErrors = vi.fn();
    const loader = createJsonlTranscriptLoader(
      (content: string) => ({ raw: [content], totalLines: 1 }),
      { reportErrors },
    );
    getContent.mockResolvedValue('a');

    await loader.fetchInitial('s1', 'f.jsonl');

    expect(reportErrors).not.toHaveBeenCalled();
  });

  it('_resetForTest lets a session report again', async () => {
    const reportErrors = vi.fn();
    const loader = createJsonlTranscriptLoader(parseLines, { reportErrors });
    getContent.mockResolvedValue('bad');

    await loader.fetchInitial('s1', 'f.jsonl');
    loader._resetForTest();
    await loader.fetchInitial('s1', 'f.jsonl');

    expect(reportErrors).toHaveBeenCalledTimes(2);
  });
});
