import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { DailyProviderStackedChart, DailyStackTooltip } from './DailyProviderStackedChart';
import {
  buildDailyStackRows,
  FALLBACK_STACK_KEY,
  type DailyStackInput,
  type DailyStackRow,
} from './dailyStackRows';
import { formatChartTooltipDate } from '@/utils/chartLabels';

const DAYS: DailyStackInput[] = [
  { date: '2024-01-08', total: 5, perProvider: { 'claude-code': 5 } },
  { date: '2024-01-09', total: 7, perProvider: { 'claude-code': 5, codex: 2 } },
];

describe('buildDailyStackRows', () => {
  it('emits one value per provider id on every day', () => {
    expect(buildDailyStackRows(DAYS, ['claude-code', 'codex'])).toEqual([
      { date: '2024-01-08', total: 5, 'claude-code': 5, codex: 0 },
      { date: '2024-01-09', total: 7, 'claude-code': 5, codex: 2 },
    ]);
  });

  it('fills a provider missing from a day with 0', () => {
    const rows = buildDailyStackRows([{ date: '2024-01-08', total: 1, perProvider: {} }], ['cursor']);
    expect(rows[0]?.cursor).toBe(0);
  });

  it('stacks the whole daily total under the fallback key when there are no provider ids', () => {
    expect(buildDailyStackRows(DAYS, [])).toEqual([
      { date: '2024-01-08', total: 5, [FALLBACK_STACK_KEY]: 5 },
      { date: '2024-01-09', total: 7, [FALLBACK_STACK_KEY]: 7 },
    ]);
  });

  it('returns no rows for no days', () => {
    expect(buildDailyStackRows([], ['claude-code'])).toEqual([]);
  });
});

describe('DailyStackTooltip', () => {
  const row: DailyStackRow = { date: '2024-01-09', total: 7, 'claude-code': 5, codex: 2, cursor: 0 };
  const payload = [
    { name: 'claude-code', value: 5, color: 'red', payload: row },
    { name: 'codex', value: 2, color: 'blue', payload: row },
    { name: 'cursor', value: 0, color: 'green', payload: row },
  ];

  function renderTooltip(showBreakdown: boolean) {
    return render(
      <DailyStackTooltip
        active
        payload={payload}
        showBreakdown={showBreakdown}
        formatTotal={(n) => `${n} total`}
        formatValue={(n) => `v${n}`}
      />,
    );
  }

  it('shows the weekday date and the formatted daily total', () => {
    renderTooltip(false);
    expect(screen.getByText(formatChartTooltipDate('2024-01-09'))).toBeInTheDocument();
    expect(screen.getByText('7 total')).toBeInTheDocument();
  });

  it('lists each non-zero provider with its formatted value when the breakdown is on', () => {
    renderTooltip(true);
    expect(screen.getByText('Claude Code')).toBeInTheDocument();
    expect(screen.getByText('v5')).toBeInTheDocument();
    expect(screen.getByText('v2')).toBeInTheDocument();
    expect(screen.queryByText('v0')).not.toBeInTheDocument();
  });

  it('hides the breakdown when it is off', () => {
    renderTooltip(false);
    expect(screen.queryByTestId('daily-stack-breakdown')).not.toBeInTheDocument();
  });

  it('renders nothing when inactive', () => {
    const { container } = render(
      <DailyStackTooltip
        active={false}
        payload={payload}
        showBreakdown
        formatTotal={String}
        formatValue={String}
      />,
    );
    expect(container).toBeEmptyDOMElement();
  });
});

describe('DailyProviderStackedChart', () => {
  function renderChart(providerIds: string[]) {
    return render(
      <DailyProviderStackedChart
        days={DAYS}
        providerIds={providerIds}
        height={140}
        fallbackColor="var(--color-accent)"
        formatTotal={String}
        formatValue={String}
      />,
    );
  }

  it('shows the per-provider breakdown in the tooltip with two or more providers', () => {
    renderChart(['claude-code', 'codex']);
    expect(screen.getByTestId('daily-stack-breakdown')).toBeInTheDocument();
  });

  it('hides the breakdown with a single provider', () => {
    renderChart(['claude-code']);
    expect(screen.queryByTestId('daily-stack-breakdown')).not.toBeInTheDocument();
  });

  it('hides the breakdown on the single fallback stack', () => {
    renderChart([]);
    expect(screen.queryByTestId('daily-stack-breakdown')).not.toBeInTheDocument();
  });
});
