// y1rn: the per-row time-of-day formatter shared by Claude, Codex and Cursor
// rows. Assertions are shape-based so they hold in any runner time zone.

import { describe, it, expect } from 'vitest';
import { formatRowTime } from './timelineFormat';

// en-US 12-hour time with seconds. Newer ICU puts a narrow no-break space
// (U+202F) before the meridiem, which `\s` matches.
const ROW_TIME = /^\d{2}:\d{2}:\d{2}\s(AM|PM)$/;

describe('formatRowTime', () => {
  it('formats an ISO timestamp as a zero-padded 12-hour time with seconds', () => {
    expect(formatRowTime('2026-05-13T18:04:05Z')).toMatch(ROW_TIME);
  });

  it('renders the seconds of the timestamp', () => {
    const local = new Date(2026, 4, 13, 9, 7, 3).toISOString();
    expect(formatRowTime(local)).toMatch(/^09:07:03\sAM$/);
  });

  it('uses PM for afternoon times', () => {
    const local = new Date(2026, 4, 13, 15, 30, 0).toISOString();
    expect(formatRowTime(local)).toMatch(/^03:30:00\sPM$/);
  });

  it('does not throw on an unparseable timestamp', () => {
    expect(() => formatRowTime('not-a-date')).not.toThrow();
    expect(formatRowTime('not-a-date')).not.toMatch(ROW_TIME);
  });
});
