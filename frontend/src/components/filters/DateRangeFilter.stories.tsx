import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { userEvent, within } from 'storybook/test';
import DateRangeFilter from './DateRangeFilter';
import { getDatePresets, type DateRange } from '@/utils/dateRange';

const meta: Meta<typeof DateRangeFilter> = {
  title: 'Filters/DateRangeFilter',
  component: DateRangeFilter,
  parameters: {
    layout: 'centered',
  },
};

export default meta;
type Story = StoryObj<typeof DateRangeFilter>;

const LAST_30_DAYS = getDatePresets().find((p) => p.label === 'Last 30 Days') ?? getDatePresets()[0]!;

// Stateful wrapper so selecting a preset updates the button label.
function Stateful({ initial }: { initial: DateRange }) {
  const [value, setValue] = useState<DateRange>(initial);
  return <DateRangeFilter value={value} onChange={setValue} />;
}

// A preset range: the button shows its label.
export const Default: Story = {
  render: () => <Stateful initial={LAST_30_DAYS} />,
};

// Dropdown open: the current preset carries the check mark.
export const Open: Story = {
  render: () => <Stateful initial={LAST_30_DAYS} />,
  play: async ({ canvasElement }) => {
    await userEvent.click(within(canvasElement).getByRole('button', { name: 'Date Range' }));
  },
};

// A custom range from the URL matches no preset, so no row is checked.
export const CustomRangeOpen: Story = {
  render: () => (
    <Stateful initial={{ startDate: '2026-01-03', endDate: '2026-01-09', label: 'Jan 3 – Jan 9, 2026' }} />
  ),
  play: async ({ canvasElement }) => {
    await userEvent.click(within(canvasElement).getByRole('button', { name: 'Date Range' }));
  },
};
