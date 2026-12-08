import { useMemo, type ReactNode } from 'react';
import { BarChart, Bar, XAxis, YAxis, Tooltip, ResponsiveContainer } from 'recharts';
import { providerLabel, providerChartColor } from '@/utils/providers';
import { formatChartDate, formatChartTooltipDate } from '@/utils/chartLabels';
import {
  buildDailyStackRows,
  stackKeys,
  FALLBACK_STACK_KEY,
  type DailyStackInput,
  type DailyStackRow,
} from './dailyStackRows';
import tooltipStyles from './chartTooltip.module.css';
import styles from './DailyProviderStackedChart.module.css';

type Formatter = (value: number) => ReactNode;

interface DailyStackTooltipProps {
  active?: boolean;
  payload?: ReadonlyArray<{ name: string; value: number; color: string; payload: DailyStackRow }>;
  /** Per-provider lines under the total; only meaningful with 2+ stacks. */
  showBreakdown: boolean;
  formatTotal: Formatter;
  formatValue: Formatter;
}

export function DailyStackTooltip({
  active,
  payload,
  showBreakdown,
  formatTotal,
  formatValue,
}: DailyStackTooltipProps) {
  const row = active ? payload?.[0]?.payload : undefined;
  if (!row || !payload) return null;
  const nonZero = payload.filter((p) => p.value > 0);

  return (
    <div className={tooltipStyles.tooltip}>
      <div className={tooltipStyles.tooltipDate}>{formatChartTooltipDate(row.date)}</div>
      <div className={tooltipStyles.tooltipValue}>{formatTotal(row.total)}</div>
      {showBreakdown && nonZero.length > 0 && (
        <div className={styles.breakdown} data-testid="daily-stack-breakdown">
          {nonZero.map((p) => (
            <div key={p.name} className={tooltipStyles.tooltipRow}>
              <span className={tooltipStyles.tooltipDot} style={{ background: p.color }} />
              <span className={styles.providerLabel}>{providerLabel(p.name)}</span>
              <span className={styles.providerValue}>{formatValue(p.value)}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

interface DailyProviderStackedChartProps {
  days: readonly DailyStackInput[];
  /** Stack order, bottom to top. Empty: one stack of the daily total. */
  providerIds: readonly string[];
  /** Chart height (px), including the rotated date axis. */
  height: number;
  /** Colour of the single fallback stack. */
  fallbackColor: string;
  /** The day's total in the tooltip headline. */
  formatTotal: Formatter;
  /** One provider's value in the tooltip breakdown. */
  formatValue: Formatter;
}

/** Daily bars stacked by provider, with a date axis and a breakdown tooltip. */
export function DailyProviderStackedChart({
  days,
  providerIds,
  height,
  fallbackColor,
  formatTotal,
  formatValue,
}: DailyProviderStackedChartProps) {
  const rows = useMemo(() => buildDailyStackRows(days, providerIds), [days, providerIds]);
  const keys = stackKeys(providerIds);

  return (
    <ResponsiveContainer width="100%" height={height}>
      <BarChart data={rows} margin={{ top: 8, right: 0, left: 0, bottom: 24 }}>
        <XAxis
          dataKey="date"
          tickFormatter={formatChartDate}
          tick={{ fontSize: 10, fill: 'var(--color-text-muted)' }}
          axisLine={false}
          tickLine={false}
          angle={-45}
          textAnchor="end"
          tickMargin={10}
          height={56}
        />
        <YAxis hide domain={[0, 'dataMax']} />
        <Tooltip
          content={
            <DailyStackTooltip
              showBreakdown={keys.length > 1}
              formatTotal={formatTotal}
              formatValue={formatValue}
            />
          }
          cursor={{ fill: 'var(--color-bg-hover)', opacity: 0.5 }}
        />
        {keys.map((key) => (
          <Bar
            key={key}
            dataKey={key}
            stackId="stack"
            fill={key === FALLBACK_STACK_KEY ? fallbackColor : providerChartColor(key)}
            isAnimationActive={false}
          />
        ))}
      </BarChart>
    </ResponsiveContainer>
  );
}
