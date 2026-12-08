import { BarChart, Bar, XAxis, YAxis, Tooltip, ResponsiveContainer, Cell } from 'recharts';
import { TruncatedYAxisTick } from './TruncatedYAxisTick';
import { truncatedYAxisWidth } from '@/utils/chartLabels';
import type { SuccessErrorRow } from './successErrorRows';
import tooltipStyles from './chartTooltip.module.css';
import styles from './SuccessErrorBarChart.module.css';

interface SuccessErrorColors {
  success: string;
  error: string;
}

type ColorsFor = (row: SuccessErrorRow) => SuccessErrorColors;
type BadgeFor = (row: SuccessErrorRow) => string;

const DEFAULT_COLORS: SuccessErrorColors = {
  success: 'var(--color-success)',
  error: 'var(--color-error)',
};
const defaultColorsFor: ColorsFor = () => DEFAULT_COLORS;

// Bar geometry presets. 'compact' is the session Agents & Skills card, which
// sits under two stat rows; every other success/error chart is 'regular'.
const DENSITY = {
  regular: { rowHeight: 28, minHeight: 120, barSize: 16, minLabelChars: 4 },
  compact: { rowHeight: 24, minHeight: 80, barSize: 14, minLabelChars: 6 },
} as const;

// Counts are integers: at most this many ticks, and none at all for a max of
// 2 or less, where "0 1 2" adds nothing the bar lengths don't already show.
const MAX_TICKS = 6;
const MIN_TICKED_TOTAL = 3;

function formatCount(value: number): string {
  return value === 0 ? '' : value.toLocaleString();
}

interface SuccessErrorTooltipProps {
  active?: boolean;
  payload?: ReadonlyArray<{ payload: SuccessErrorRow }>;
  colorsFor?: ColorsFor;
  badgeFor?: BadgeFor;
}

export function SuccessErrorTooltip({
  active,
  payload,
  colorsFor = defaultColorsFor,
  badgeFor,
}: SuccessErrorTooltipProps) {
  const row = active ? payload?.[0]?.payload : undefined;
  if (!row) return null;
  const colors = colorsFor(row);

  return (
    <div className={tooltipStyles.tooltip}>
      <div className={styles.title}>
        {row.name}
        {badgeFor && <span className={styles.badge}>{badgeFor(row)}</span>}
      </div>
      <div className={tooltipStyles.tooltipRow}>
        <span className={tooltipStyles.tooltipDot} style={{ backgroundColor: colors.success }} />
        <span>Success: {row.success.toLocaleString()}</span>
      </div>
      {row.errors > 0 && (
        <div className={tooltipStyles.tooltipRow}>
          <span className={tooltipStyles.tooltipDot} style={{ backgroundColor: colors.error }} />
          <span>Errors: {row.errors.toLocaleString()}</span>
        </div>
      )}
      <div className={tooltipStyles.tooltipTotal}>Total: {row.total.toLocaleString()}</div>
    </div>
  );
}

interface SuccessErrorBarChartProps {
  /** Bars top to bottom; build with `toSuccessErrorRows`. */
  rows: readonly SuccessErrorRow[];
  /** Per-row bar colours; defaults to the success / error theme tokens. */
  colorsFor?: ColorsFor;
  /** Optional tooltip badge next to the name (e.g. "Agent"). */
  badgeFor?: BadgeFor;
  density?: keyof typeof DENSITY;
  /** Overrides the preset's minimum chart height (px). */
  minHeight?: number;
}

/** Horizontal stacked success/error bars, one per row, with a hover tooltip. */
export function SuccessErrorBarChart({
  rows,
  colorsFor = defaultColorsFor,
  badgeFor,
  density = 'regular',
  minHeight,
}: SuccessErrorBarChartProps) {
  const geometry = DENSITY[density];
  const height = Math.max(minHeight ?? geometry.minHeight, rows.length * geometry.rowHeight);
  const yAxisWidth = truncatedYAxisWidth(
    rows.map((r) => r.label),
    geometry.minLabelChars,
  );
  const maxTotal = rows.reduce((max, r) => Math.max(max, r.total), 0);

  return (
    <div className={styles.chart} style={{ height }} data-testid="success-error-chart">
      <ResponsiveContainer width="100%" height="100%">
        <BarChart
          data={rows}
          layout="vertical"
          margin={{ top: 0, right: 24, left: 0, bottom: 0 }}
          barSize={geometry.barSize}
        >
          <XAxis
            type="number"
            axisLine={false}
            tickLine={false}
            tick={
              maxTotal >= MIN_TICKED_TOTAL
                ? { fontSize: 10, fill: 'var(--color-text-tertiary)' }
                : false
            }
            tickCount={Math.min(maxTotal + 1, MAX_TICKS)}
            allowDecimals={false}
            tickFormatter={formatCount}
          />
          <YAxis
            type="category"
            dataKey="label"
            axisLine={false}
            tickLine={false}
            tick={<TruncatedYAxisTick />}
            width={yAxisWidth}
            interval={0}
          />
          <Tooltip
            content={<SuccessErrorTooltip colorsFor={colorsFor} badgeFor={badgeFor} />}
            cursor={{ fill: 'var(--color-bg-hover)', opacity: 0.5 }}
            wrapperStyle={{ zIndex: 9999, pointerEvents: 'none', transition: 'none' }}
            allowEscapeViewBox={{ x: true, y: true }}
            isAnimationActive={false}
          />
          <Bar dataKey="success" stackId="stack" radius={[2, 2, 2, 2]} isAnimationActive={false}>
            {rows.map((r, i) => (
              <Cell key={i} fill={colorsFor(r).success} />
            ))}
          </Bar>
          <Bar dataKey="errors" stackId="stack" radius={[2, 2, 2, 2]} isAnimationActive={false}>
            {rows.map((r, i) => (
              <Cell key={i} fill={colorsFor(r).error} />
            ))}
          </Bar>
        </BarChart>
      </ResponsiveContainer>
    </div>
  );
}
