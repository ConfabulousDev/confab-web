import { describe, it, expect } from 'vitest';
import { render } from '@testing-library/react';
import { ToolsCard } from './ToolsCard';
import type { ToolsCardData } from '@/schemas/api';

function makeData(overrides: Partial<ToolsCardData> = {}): ToolsCardData {
  return {
    total_calls: 5,
    tool_stats: { Bash: { success: 5, errors: 0 } },
    error_count: 0,
    ...overrides,
  };
}

describe('ToolsCard', () => {
  it('renders subtitle "N calls" when error_count is 0', () => {
    const { getByText } = render(<ToolsCard provider="claude-code" data={makeData()} loading={false} />);
    expect(getByText('5 calls')).toBeInTheDocument();
  });

  it('renders subtitle with plural "errors" when error_count > 1', () => {
    const { getByText } = render(
      <ToolsCard provider="claude-code"
        data={makeData({ total_calls: 10, error_count: 3 })}
        loading={false}
      />
    );
    expect(getByText('10 calls (3 errors)')).toBeInTheDocument();
  });

  it('renders subtitle with singular "error" when error_count === 1', () => {
    const { getByText } = render(
      <ToolsCard provider="claude-code" data={makeData({ total_calls: 4, error_count: 1 })} loading={false} />
    );
    expect(getByText('4 calls (1 error)')).toBeInTheDocument();
  });

  it('renders loading state with title only', () => {
    const { getByText } = render(<ToolsCard provider="claude-code" data={null} loading={true} />);
    expect(getByText('Tools')).toBeInTheDocument();
    expect(getByText('Loading...')).toBeInTheDocument();
  });

  it('renders CardError when error and no data', () => {
    const { getByText } = render(<ToolsCard provider="claude-code" data={null} loading={false} error="nope" />);
    expect(getByText(/Failed to compute: nope/)).toBeInTheDocument();
  });

  it('renders recharts stub when tools are present', () => {
    const { getAllByTestId } = render(<ToolsCard provider="claude-code" data={makeData()} loading={false} />);
    expect(getAllByTestId('recharts-stub').length).toBeGreaterThan(0);
  });

  // CF-438: cached ComputeResults predating the backend skip may still
  // contain orphan "<unknown>" entries; the chart never paints that bar.
  describe('CF-438 orphan filter', () => {
    function chartRowCount(container: HTMLElement): number {
      return Number(container.querySelector('[data-row-count]')?.getAttribute('data-row-count'));
    }

    it('drops "<unknown>" entries from the chart', () => {
      const { container } = render(
        <ToolsCard provider="claude-code"
          data={makeData({
            tool_stats: {
              Bash: { success: 5, errors: 1 },
              '<unknown>': { success: 10, errors: 2 },
            },
          })}
          loading={false}
        />
      );
      expect(chartRowCount(container)).toBe(1);
    });

    it('keeps the card header with an empty chart when "<unknown>" is the only entry', () => {
      const { container, getByText } = render(
        <ToolsCard provider="claude-code"
          data={makeData({ tool_stats: { '<unknown>': { success: 3, errors: 0 } } })}
          loading={false}
        />
      );
      expect(getByText('Tools')).toBeInTheDocument();
      expect(chartRowCount(container)).toBe(0);
    });
  });
});
