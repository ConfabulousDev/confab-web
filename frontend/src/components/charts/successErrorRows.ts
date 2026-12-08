// Row prep for SuccessErrorBarChart: one horizontal bar per tool, agent or
// skill, stacked success + errors.

/** One bar of a SuccessErrorBarChart. */
export interface SuccessErrorRow {
  /** Full identifier, shown in the tooltip. */
  name: string;
  /** Axis label (may be shortened, e.g. an MCP tool without its server). */
  label: string;
  success: number;
  errors: number;
  total: number;
  /** Optional category the caller colours and badges by (e.g. 'agent' / 'skill'). */
  type?: string;
}

interface SuccessErrorStats {
  success: number;
  errors: number;
}

interface ToSuccessErrorRowsOptions {
  /** Copied onto every row. */
  type?: string;
  /** Axis label for a name; defaults to the name itself. */
  labelFor?: (name: string) => string;
  /** Keep only the largest N rows. */
  maxRows?: number;
}

// CF-438: the backend analyzer skips orphan tool results, but ComputeResults
// cached before that fix may still hold this literal key.
const ORPHAN_KEY = '<unknown>';

/** Sorts rows by total, largest first (the longest bar on top). */
export function byTotalDesc(a: SuccessErrorRow, b: SuccessErrorRow): number {
  return b.total - a.total;
}

/**
 * Build chart rows from a `{ name: { success, errors } }` stats map: drops the
 * CF-438 orphan key, sorts by total (largest first) and applies `maxRows`.
 */
export function toSuccessErrorRows(
  stats: Readonly<Record<string, SuccessErrorStats>>,
  { type, labelFor, maxRows }: ToSuccessErrorRowsOptions = {},
): SuccessErrorRow[] {
  const rows = Object.entries(stats)
    .filter(([name]) => name !== ORPHAN_KEY)
    .map(([name, s]): SuccessErrorRow => ({
      name,
      label: labelFor ? labelFor(name) : name,
      success: s.success,
      errors: s.errors,
      total: s.success + s.errors,
      ...(type !== undefined && { type }),
    }))
    .sort(byTotalDesc);
  return maxRows === undefined ? rows : rows.slice(0, maxRows);
}
