// Row prep for DailyProviderStackedChart: one bar per day, stacked by provider.

/**
 * Synthetic stack key used when no per-provider breakdown is on the wire
 * (older backends). Cannot collide with a canonical provider id.
 */
export const FALLBACK_STACK_KEY = '__total__';

/** One day as the caller sees it: the day's total and its per-provider split. */
export interface DailyStackInput {
  date: string;
  total: number;
  perProvider: Readonly<Record<string, number>>;
}

/** One bar: the day, its total, and one numeric value per stack key. */
export interface DailyStackRow {
  date: string;
  total: number;
  [stackKey: string]: string | number;
}

/** The series to stack: the caller's provider ids, or the single fallback stack. */
export function stackKeys(providerIds: readonly string[]): readonly string[] {
  return providerIds.length > 0 ? providerIds : [FALLBACK_STACK_KEY];
}

/**
 * One row per day with a value for every stack key. A provider missing from a
 * day is 0; with no provider ids, the whole total goes under FALLBACK_STACK_KEY.
 */
export function buildDailyStackRows(
  days: readonly DailyStackInput[],
  providerIds: readonly string[],
): DailyStackRow[] {
  const keys = stackKeys(providerIds);
  return days.map((d) => {
    const row: DailyStackRow = { date: d.date, total: d.total };
    for (const key of keys) {
      row[key] = key === FALLBACK_STACK_KEY ? d.total : (d.perProvider[key] ?? 0);
    }
    return row;
  });
}
