import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/react';
import DateRangeFilter from './DateRangeFilter';
import { getDatePresets, type DateRange } from '@/utils/dateRange';

function presetByLabel(label: string): DateRange {
  const preset = getDatePresets().find((p) => p.label === label);
  if (!preset) throw new Error(`no preset labelled ${label}`);
  return preset;
}

describe('DateRangeFilter', () => {
  it('shows the current range label on a "Date Range" button', () => {
    render(<DateRangeFilter value={presetByLabel('Last 30 Days')} onChange={vi.fn()} />);
    expect(screen.getByRole('button', { name: 'Date Range' })).toHaveTextContent('Last 30 Days');
  });

  it('is closed until the button is clicked, then lists every preset', () => {
    render(<DateRangeFilter value={presetByLabel('Last 7 Days')} onChange={vi.fn()} />);
    const trigger = screen.getByRole('button', { name: 'Date Range' });
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByRole('button', { name: 'Last Month' })).toBeNull();

    fireEvent.click(trigger);

    expect(trigger).toHaveAttribute('aria-expanded', 'true');
    for (const preset of getDatePresets()) {
      expect(screen.getByRole('button', { name: preset.label })).toBeInTheDocument();
    }
  });

  it('selecting a preset calls onChange with that range and closes the dropdown', () => {
    const onChange = vi.fn();
    render(<DateRangeFilter value={presetByLabel('Last 7 Days')} onChange={onChange} />);
    fireEvent.click(screen.getByRole('button', { name: 'Date Range' }));
    fireEvent.click(screen.getByRole('button', { name: 'Last Month' }));

    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith(presetByLabel('Last Month'));
    expect(screen.queryByRole('button', { name: 'Last Month' })).toBeNull();
    expect(screen.getByRole('button', { name: 'Date Range' })).toHaveAttribute('aria-expanded', 'false');
  });

  it('marks only the preset whose label matches the current range as selected', () => {
    render(<DateRangeFilter value={presetByLabel('This Month')} onChange={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: 'Date Range' }));

    expect(screen.getByRole('button', { name: 'This Month' }).className).toMatch(/selected/);
    expect(screen.getByRole('button', { name: 'Last Week' }).className).not.toMatch(/selected/);
  });

  it('marks no preset as selected for a custom range from the URL', () => {
    const custom: DateRange = { startDate: '2026-01-03', endDate: '2026-01-09', label: 'Jan 3 – Jan 9' };
    render(<DateRangeFilter value={custom} onChange={vi.fn()} />);
    expect(screen.getByRole('button', { name: 'Date Range' })).toHaveTextContent('Jan 3 – Jan 9');

    fireEvent.click(screen.getByRole('button', { name: 'Date Range' }));
    for (const preset of getDatePresets()) {
      expect(screen.getByRole('button', { name: preset.label }).className).not.toMatch(/selected/);
    }
  });
});
