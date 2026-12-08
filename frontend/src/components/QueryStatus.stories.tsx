import type { Meta, StoryObj } from '@storybook/react-vite';
import QueryStatus from './QueryStatus';

const meta: Meta<typeof QueryStatus> = {
  title: 'Components/QueryStatus',
  component: QueryStatus,
  parameters: { layout: 'padded' },
  args: {
    isLoading: false,
    error: null,
    children: <p>The loaded content (a table, a chart, ...).</p>,
  },
};

export default meta;
type Story = StoryObj<typeof QueryStatus>;

export const Loading: Story = { args: { isLoading: true } };

export const LoadingCards: Story = { args: { isLoading: true, skeleton: { variant: 'card', count: 2 } } };

export const ErrorWithRetry: Story = {
  args: { error: 'Failed to load precompute failures.', retry: () => {} },
};

export const Empty: Story = {
  args: { isEmpty: true, empty: <p>No quarantined sessions. The worker is retrying everything.</p> },
};

export const Loaded: Story = {};
