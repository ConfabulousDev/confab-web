import { describe, it, expect } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import { SuccessErrorBarChart, SuccessErrorTooltip } from './SuccessErrorBarChart';
import { toSuccessErrorRows, type SuccessErrorRow } from './successErrorRows';

function row(overrides: Partial<SuccessErrorRow> = {}): SuccessErrorRow {
  return { name: 'Bash', label: 'Bash', success: 3, errors: 0, total: 3, ...overrides };
}

describe('toSuccessErrorRows', () => {
  // CF-438: cached results predating the backend skip may still contain the
  // literal "<unknown>" key; neither the session nor the Trends chart draws it.
  it('drops the "<unknown>" entry', () => {
    const rows = toSuccessErrorRows({
      Bash: { success: 5, errors: 1 },
      '<unknown>': { success: 10, errors: 2 },
    });
    expect(rows.map((r) => r.name)).toEqual(['Bash']);
  });

  it('returns no rows when "<unknown>" is the only entry', () => {
    expect(toSuccessErrorRows({ '<unknown>': { success: 3, errors: 0 } })).toEqual([]);
  });

  it('returns no rows for empty stats', () => {
    expect(toSuccessErrorRows({})).toEqual([]);
  });

  it('sorts rows by total calls, largest first', () => {
    const rows = toSuccessErrorRows({
      Read: { success: 1, errors: 0 },
      Bash: { success: 2, errors: 3 },
      Edit: { success: 4, errors: 0 },
    });
    expect(rows.map((r) => [r.name, r.total])).toEqual([
      ['Bash', 5],
      ['Edit', 4],
      ['Read', 1],
    ]);
  });

  it('keeps errors-only and all-zero rows with their totals', () => {
    const rows = toSuccessErrorRows({
      Broken: { success: 0, errors: 2 },
      Idle: { success: 0, errors: 0 },
    });
    expect(rows).toEqual([
      { name: 'Broken', label: 'Broken', success: 0, errors: 2, total: 2 },
      { name: 'Idle', label: 'Idle', success: 0, errors: 0, total: 0 },
    ]);
  });

  it('uses labelFor for the axis label and keeps the full name for the tooltip', () => {
    const rows = toSuccessErrorRows(
      { 'mcp__github__create_issue': { success: 1, errors: 0 } },
      { labelFor: (name) => name.toUpperCase() },
    );
    expect(rows[0]).toMatchObject({
      name: 'mcp__github__create_issue',
      label: 'MCP__GITHUB__CREATE_ISSUE',
    });
  });

  it('labels each row with its own name when no labelFor is given', () => {
    const rows = toSuccessErrorRows({ 'code-reviewer': { success: 1, errors: 0 } });
    expect(rows[0]?.label).toBe('code-reviewer');
  });

  it('tags every row with the given type', () => {
    const rows = toSuccessErrorRows({ a: { success: 1, errors: 0 } }, { type: 'skill' });
    expect(rows[0]?.type).toBe('skill');
  });

  it('caps the rows at maxRows, keeping the largest', () => {
    const stats = Object.fromEntries(
      Array.from({ length: 20 }, (_, i) => [`tool${i}`, { success: i, errors: 0 }]),
    );
    const rows = toSuccessErrorRows(stats, { maxRows: 15 });
    expect(rows).toHaveLength(15);
    expect(rows[0]?.name).toBe('tool19');
    expect(rows[14]?.name).toBe('tool5');
  });

  it('returns every row when maxRows exceeds the row count', () => {
    const rows = toSuccessErrorRows({ a: { success: 1, errors: 0 } }, { maxRows: 15 });
    expect(rows).toHaveLength(1);
  });
});

describe('SuccessErrorTooltip', () => {
  function renderTooltip(r: SuccessErrorRow, extra: { badgeFor?: (r: SuccessErrorRow) => string } = {}) {
    return render(<SuccessErrorTooltip active payload={[{ payload: r }]} {...extra} />);
  }

  it('shows the full name, not the shortened axis label', () => {
    renderTooltip(row({ name: 'mcp__github__create_issue', label: 'create_issue' }));
    expect(screen.getByText('mcp__github__create_issue')).toBeInTheDocument();
    expect(screen.queryByText('create_issue')).not.toBeInTheDocument();
  });

  it('formats counts with thousands separators', () => {
    renderTooltip(row({ success: 1234, errors: 5678, total: 6912 }));
    expect(screen.getByText(`Success: ${(1234).toLocaleString()}`)).toBeInTheDocument();
    expect(screen.getByText(`Errors: ${(5678).toLocaleString()}`)).toBeInTheDocument();
    expect(screen.getByText(`Total: ${(6912).toLocaleString()}`)).toBeInTheDocument();
  });

  it('omits the error line when there are no errors', () => {
    renderTooltip(row({ success: 3, errors: 0, total: 3 }));
    expect(screen.getByText('Success: 3')).toBeInTheDocument();
    expect(screen.queryByText(/Errors:/)).not.toBeInTheDocument();
  });

  it('shows the type badge when badgeFor is given', () => {
    renderTooltip(row({ type: 'skill' }), { badgeFor: () => 'Skill' });
    expect(screen.getByText('Skill')).toBeInTheDocument();
  });

  it('renders nothing when inactive or without a payload', () => {
    const inactive = render(<SuccessErrorTooltip active={false} payload={[{ payload: row() }]} />);
    expect(inactive.container).toBeEmptyDOMElement();
    const empty = render(<SuccessErrorTooltip active payload={[]} />);
    expect(empty.container).toBeEmptyDOMElement();
  });
});

describe('SuccessErrorBarChart', () => {
  function rows(n: number): SuccessErrorRow[] {
    return Array.from({ length: n }, (_, i) => row({ name: `t${i}`, label: `t${i}` }));
  }

  function chartHeight(container: HTMLElement): string {
    return within(container).getByTestId('success-error-chart').style.height;
  }

  it('regular density: 28px per row with a 120px floor', () => {
    expect(chartHeight(render(<SuccessErrorBarChart rows={rows(2)} />).container)).toBe('120px');
    expect(chartHeight(render(<SuccessErrorBarChart rows={rows(10)} />).container)).toBe('280px');
  });

  it('compact density: 24px per row with an 80px floor', () => {
    expect(
      chartHeight(render(<SuccessErrorBarChart rows={rows(2)} density="compact" />).container),
    ).toBe('80px');
    expect(
      chartHeight(render(<SuccessErrorBarChart rows={rows(10)} density="compact" />).container),
    ).toBe('240px');
  });

  it('minHeight overrides the preset floor', () => {
    expect(
      chartHeight(render(<SuccessErrorBarChart rows={rows(1)} minHeight={80} />).container),
    ).toBe('80px');
  });

  it('prints axis ticks with thousands separators and leaves the zero tick blank', () => {
    render(<SuccessErrorBarChart rows={rows(3)} />);
    const ticks = Array.from(screen.getByTestId('recharts-xaxis').querySelectorAll('text')).map(
      (t) => t.textContent,
    );
    expect(ticks).toEqual(['', '5', (5000).toLocaleString()]);
  });
});
