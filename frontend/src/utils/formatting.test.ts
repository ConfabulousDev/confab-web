import { describe, it, expect } from 'vitest';
import { formatDuration, formatRelativeTime, formatModelDisplayName, formatRepoName, formatDateString, formatDateTime, formatCalendarDate, plural } from './formatting';

describe('formatDuration', () => {
  describe('without decimalSeconds option', () => {
    it('formats seconds', () => {
      expect(formatDuration(0)).toBe('0s');
      expect(formatDuration(1000)).toBe('1s');
      expect(formatDuration(45000)).toBe('45s');
      expect(formatDuration(59000)).toBe('59s');
    });

    it('formats minutes', () => {
      expect(formatDuration(60000)).toBe('1m');
      expect(formatDuration(120000)).toBe('2m');
      expect(formatDuration(300000)).toBe('5m');
    });

    it('formats minutes with seconds', () => {
      expect(formatDuration(90000)).toBe('1m 30s');
      expect(formatDuration(125000)).toBe('2m 5s');
      expect(formatDuration(179000)).toBe('2m 59s');
    });

    it('formats hours', () => {
      expect(formatDuration(3600000)).toBe('1h');
      expect(formatDuration(7200000)).toBe('2h');
    });

    it('formats hours with minutes', () => {
      expect(formatDuration(3900000)).toBe('1h 5m'); // 65 minutes
      expect(formatDuration(5400000)).toBe('1h 30m'); // 90 minutes
      expect(formatDuration(10800000)).toBe('3h'); // 180 minutes
    });

    it('formats days', () => {
      expect(formatDuration(86400000)).toBe('1d'); // 24 hours
      expect(formatDuration(172800000)).toBe('2d'); // 48 hours
    });

    it('formats days with hours', () => {
      expect(formatDuration(90000000)).toBe('1d 1h'); // 25 hours
      expect(formatDuration(129600000)).toBe('1d 12h'); // 36 hours
    });

    it('rounds to nearest second', () => {
      expect(formatDuration(500)).toBe('1s'); // 0.5s rounds to 1s
      expect(formatDuration(1499)).toBe('1s'); // 1.499s rounds to 1s
      expect(formatDuration(1500)).toBe('2s'); // 1.5s rounds to 2s
    });

    it('handles edge case of 59.5 seconds rounding to 1 minute', () => {
      // 59500ms = 59.5s, rounds to 60s = 1m
      expect(formatDuration(59500)).toBe('1m');
    });

    it('handles edge case of 119.5 seconds', () => {
      // 119500ms = 119.5s, rounds to 120s = 2m
      expect(formatDuration(119500)).toBe('2m');
    });
  });

  describe('with decimalSeconds option', () => {
    it('shows decimal for sub-minute durations', () => {
      expect(formatDuration(0, { decimalSeconds: true })).toBe('0.0s');
      expect(formatDuration(500, { decimalSeconds: true })).toBe('0.5s');
      expect(formatDuration(1000, { decimalSeconds: true })).toBe('1.0s');
      expect(formatDuration(1234, { decimalSeconds: true })).toBe('1.2s');
      expect(formatDuration(4200, { decimalSeconds: true })).toBe('4.2s');
      expect(formatDuration(59000, { decimalSeconds: true })).toBe('59.0s');
    });

    it('still uses integer seconds for minute+ durations', () => {
      expect(formatDuration(60000, { decimalSeconds: true })).toBe('1m');
      expect(formatDuration(90000, { decimalSeconds: true })).toBe('1m 30s');
      expect(formatDuration(3600000, { decimalSeconds: true })).toBe('1h');
      expect(formatDuration(3900000, { decimalSeconds: true })).toBe('1h 5m');
    });
  });
});

// kqta: one formatDuration, three precisions. 'ms' must stay byte-identical to
// the transcript tooltip formatter it replaced (shared TimelineBar, thread tabs,
// subagent cards, ConversationCard); 'minutes' to the old SessionCard copy.
// Golden values were captured from those copies before they were deleted.
describe('formatDuration precision', () => {
  const GOLDEN: Array<[number, string, string]> = [
    // [ms, precision 'ms', precision 'minutes']
    [0, '0ms', '0s'],
    [1, '1ms', '0s'],
    [499, '499ms', '0s'],
    [500, '500ms', '0s'],
    [999, '999ms', '0s'],
    [1000, '1s', '1s'],
    [1499, '1s', '1s'],
    [59_999, '59s', '59s'],
    [60_000, '1m', '1m'],
    [90_500, '1m 30s', '1m'],
    [119_700, '1m 59s', '1m'],
    [3_599_999, '59m 59s', '59m'],
    [3_600_000, '1h', '1h'],
    [3_700_000, '1h 1m', '1h 1m'],
    [86_400_000, '24h', '24h'],
    [90_000_000, '25h', '25h'],
    [-1, '-1ms', '-1s'],
    [-500, '-500ms', '-1s'],
    [-90_000, '-90000ms', '-90s'],
  ];

  it.each(GOLDEN)("precision 'ms' must match the timeline tooltip format for %d", (ms, expected) => {
    expect(formatDuration(ms, { precision: 'ms' })).toBe(expected);
  });

  it.each(GOLDEN)("precision 'minutes' must match the session-card format for %d", (ms, _, expected) => {
    expect(formatDuration(ms, { precision: 'minutes' })).toBe(expected);
  });

  it("precision 'ms' must floor and never roll hours into days", () => {
    expect(formatDuration(90_000_000, { precision: 'ms' })).toBe('25h');
    expect(formatDuration(1_999, { precision: 'ms' })).toBe('1s');
  });

  it("precision 'ms' renders NaN like the timeline tooltip did", () => {
    expect(formatDuration(NaN, { precision: 'ms' })).toBe('NaNh');
  });

  it("precision 'seconds' is the default (round, days)", () => {
    for (const ms of [0, 500, 1499, 59_500, 90_000, 90_000_000]) {
      expect(formatDuration(ms, { precision: 'seconds' })).toBe(formatDuration(ms));
    }
    expect(formatDuration(90_000_000, { precision: 'seconds' })).toBe('1d 1h');
  });
});

describe('formatRelativeTime', () => {
  it('formats recent times', () => {
    const now = new Date();
    const fiveMinAgo = new Date(now.getTime() - 5 * 60 * 1000).toISOString();
    expect(formatRelativeTime(fiveMinAgo)).toBe('5m ago');
  });

  it('formats hours ago', () => {
    const now = new Date();
    const twoHoursAgo = new Date(now.getTime() - 2 * 60 * 60 * 1000).toISOString();
    expect(formatRelativeTime(twoHoursAgo)).toBe('2h ago');
  });

  it('formats days ago', () => {
    const now = new Date();
    const threeDaysAgo = new Date(now.getTime() - 3 * 24 * 60 * 60 * 1000).toISOString();
    expect(formatRelativeTime(threeDaysAgo)).toBe('3d ago');
  });

  it('formats just now', () => {
    const now = new Date().toISOString();
    expect(formatRelativeTime(now)).toBe('just now');
  });
});

describe('formatRepoName', () => {
  it('extracts repo name from GitHub HTTPS URL', () => {
    expect(formatRepoName('https://github.com/user/repo.git')).toBe('user/repo');
    expect(formatRepoName('https://github.com/org/project')).toBe('org/project');
  });

  it('extracts repo name from GitLab HTTPS URL', () => {
    expect(formatRepoName('https://gitlab.com/user/repo.git')).toBe('user/repo');
  });

  it('extracts repo name from SSH URL', () => {
    expect(formatRepoName('git@github.com:user/repo.git')).toBe('user/repo');
  });

  it('handles URLs without .git suffix', () => {
    expect(formatRepoName('https://github.com/user/repo')).toBe('user/repo');
  });

  // h5c5: same algorithm as the backend's db.RepoNameFromURL / SQL fragment.
  it('strips trailing slashes', () => {
    expect(formatRepoName('https://github.com/user/repo/')).toBe('user/repo');
    expect(formatRepoName('https://github.com/user/repo//')).toBe('user/repo');
    expect(formatRepoName('git@github.com:user/repo/')).toBe('user/repo');
  });

  it('strips a .git suffix followed by a trailing slash', () => {
    expect(formatRepoName('https://github.com/user/repo.git/')).toBe('user/repo');
  });

  it('extracts owner/repo from self-hosted SSH remotes', () => {
    expect(formatRepoName('git@git.corp.example:team/repo.git')).toBe('team/repo');
    expect(formatRepoName('github.com:org/repo.git')).toBe('org/repo');
    expect(formatRepoName('ssh://git@github.com:2222/org/repo.git')).toBe('org/repo');
  });

  it('keeps the last two segments of nested groups', () => {
    expect(formatRepoName('https://gitlab.com/group/subgroup/repo.git')).toBe('subgroup/repo');
  });

  it('strips only one .git suffix', () => {
    expect(formatRepoName('https://github.com/org/repo.git.git')).toBe('org/repo.git');
  });

  it('returns the trimmed input when there is no owner/repo', () => {
    expect(formatRepoName('repo')).toBe('repo');
    expect(formatRepoName('repo/')).toBe('repo');
    expect(formatRepoName('org/repo')).toBe('org/repo');
    expect(formatRepoName('')).toBe('');
  });

  it('returns fallback for unknown formats', () => {
    expect(formatRepoName('/local/path/to/repo')).toBe('to/repo');
    expect(formatRepoName('repo')).toBe('repo');
  });
});

describe('formatDateString', () => {
  it('formats ISO date strings', () => {
    // Just verify it returns a non-empty string (locale-dependent)
    const result = formatDateString('2024-01-15T10:30:00Z');
    expect(result).toBeTruthy();
    expect(typeof result).toBe('string');
  });

  it('handles dates without Z suffix', () => {
    const result = formatDateString('2024-01-15T10:30:00');
    expect(result).toBeTruthy();
  });
});

describe('formatDateTime', () => {
  it('formats Date objects', () => {
    const date = new Date('2024-01-15T10:30:00Z');
    const result = formatDateTime(date);
    expect(result).toBeTruthy();
    expect(typeof result).toBe('string');
    // Should include date parts
    expect(result).toMatch(/Jan|15|2024/);
  });
});

// mp4e: formatModelDisplayName is the shared user-friendly model formatter
// (lifted + generalized from the CF-437 SessionCard one). It must handle BOTH
// full model ids (with date suffixes) AND the bare family keys the tokens_v2
// tree stores for Claude/Codex (no `claude-` prefix, no date).
describe('formatModelDisplayName', () => {
  it.each([
    // Bare family keys (tokens_v2 Claude/Codex form)
    ['opus-4-1', 'Opus 4.1'],
    ['opus-4-5', 'Opus 4.5'],
    ['sonnet-4', 'Sonnet 4'],
    ['haiku-4-5', 'Haiku 4.5'],
    // Full Claude ids (OpenCode raw form) — date suffix must not leak into version
    ['claude-sonnet-4-20250514', 'Sonnet 4'],
    ['claude-opus-4-5-20251101', 'Opus 4.5'],
    // OpenAI families
    ['gpt-5', 'GPT-5'],
    ['gpt-4o', 'GPT-4o'],
    ['gpt-5-codex', 'GPT-5 Codex'],
    // OpenAI o-series — preserved lowercase
    ['o3-mini', 'o3-mini'],
    // kqta: legacy Claude ids put the version before the family
    ['claude-3-5-sonnet-20241022', 'Sonnet 3.5'],
    ['claude-3-5-haiku-20241022', 'Haiku 3.5'],
    ['claude-3-7-sonnet-20250219', 'Sonnet 3.7'],
    ['claude-3-opus-20240229', 'Opus 3'],
    ['3-5-sonnet-20241022', 'Sonnet 3.5'], // backend family key for legacy ids
    ['3-5-haiku', 'Haiku 3.5'],
    // kqta: bare family names
    ['opus', 'Opus'],
    ['sonnet', 'Sonnet'],
    ['claude-haiku', 'Haiku'],
    // Not a model family: passthrough
    ['<synthetic>', '<synthetic>'],
    ['3-5', '3-5'],
    ['opus-latest', 'opus-latest'],
    // Unknown / empty → passthrough (the card maps '' to "Unknown")
    ['mistral-7b', 'mistral-7b'],
    ['', ''],
  ])('formats %s -> %s', (input, expected) => {
    expect(formatModelDisplayName(input)).toBe(expected);
  });
});

describe('formatCalendarDate', () => {
  it('formats an ISO date as a long US date', () => {
    expect(formatCalendarDate('2026-01-09')).toBe('January 9, 2026');
    expect(formatCalendarDate('2026-12-31')).toBe('December 31, 2026');
  });

  it('does not shift the first day of a year into the previous year', () => {
    expect(formatCalendarDate('2027-01-01')).toBe('January 1, 2027');
  });
});

describe('plural', () => {
  it('uses the singular for exactly one', () => {
    expect(plural(1, 'edit')).toBe('1 edit');
  });

  it('appends "s" by default for zero and many', () => {
    expect(plural(0, 'edit')).toBe('0 edits');
    expect(plural(4, 'item')).toBe('4 items');
  });

  it('uses an explicit plural form when given', () => {
    expect(plural(2, 'tool use', 'tool uses')).toBe('2 tool uses');
    expect(plural(3, 'query', 'queries')).toBe('3 queries');
    expect(plural(1, 'query', 'queries')).toBe('1 query');
  });
});
