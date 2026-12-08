import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { TrendsToolsCard } from './TrendsToolsCard';
import type { TrendsToolsCard as TrendsToolsCardData } from '@/schemas/api';

function makeData(overrides: Partial<TrendsToolsCardData> = {}): TrendsToolsCardData {
  return {
    total_calls: 1234,
    total_errors: 0,
    tool_stats: {
      Read: { success: 800, errors: 0 },
      Bash: { success: 434, errors: 0 },
    },
    ...overrides,
  };
}

function chartRowCount(container: HTMLElement): number {
  const chart = container.querySelector('[data-row-count]');
  return Number(chart?.getAttribute('data-row-count'));
}

describe('TrendsToolsCard subtitle', () => {
  it('shows only the call count when there are no errors', () => {
    render(<TrendsToolsCard data={makeData()} />);
    expect(screen.getByText(`${(1234).toLocaleString()} calls`)).toBeInTheDocument();
  });

  it('says "1 error" (singular) for exactly one error', () => {
    render(<TrendsToolsCard data={makeData({ total_errors: 1 })} />);
    expect(screen.getByText(`${(1234).toLocaleString()} calls (1 error)`)).toBeInTheDocument();
  });

  it('says "3 errors" (plural) for more than one error', () => {
    render(<TrendsToolsCard data={makeData({ total_errors: 3 })} />);
    expect(screen.getByText(`${(1234).toLocaleString()} calls (3 errors)`)).toBeInTheDocument();
  });

  it('formats a large error count with thousands separators', () => {
    render(<TrendsToolsCard data={makeData({ total_calls: 9000, total_errors: 1500 })} />);
    expect(
      screen.getByText(`${(9000).toLocaleString()} calls (${(1500).toLocaleString()} errors)`),
    ).toBeInTheDocument();
  });
});

describe('TrendsToolsCard chart rows', () => {
  // CF-438: old cached Trends results can still carry the orphan key.
  it('does not draw a "<unknown>" row', () => {
    const { container } = render(
      <TrendsToolsCard
        data={makeData({
          tool_stats: {
            Read: { success: 5, errors: 0 },
            Bash: { success: 4, errors: 0 },
            '<unknown>': { success: 99, errors: 1 },
          },
        })}
      />,
    );
    expect(chartRowCount(container)).toBe(2);
  });

  it('shows at most the top 15 tools', () => {
    const tool_stats = Object.fromEntries(
      Array.from({ length: 20 }, (_, i) => [`tool${i}`, { success: i + 1, errors: 0 }]),
    );
    const { container } = render(<TrendsToolsCard data={makeData({ tool_stats })} />);
    expect(chartRowCount(container)).toBe(15);
  });

  it('draws every tool when there are 15 or fewer', () => {
    const { container } = render(<TrendsToolsCard data={makeData()} />);
    expect(chartRowCount(container)).toBe(2);
  });
});

describe('TrendsToolsCard empty states', () => {
  it('renders nothing for null data', () => {
    const { container } = render(<TrendsToolsCard data={null} />);
    expect(container).toBeEmptyDOMElement();
  });

  it('renders nothing when there were no tool calls', () => {
    const { container } = render(
      <TrendsToolsCard data={makeData({ total_calls: 0, tool_stats: {} })} />,
    );
    expect(container).toBeEmptyDOMElement();
  });
});
