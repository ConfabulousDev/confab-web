import type { Meta, StoryObj } from '@storybook/react-vite';
import { DailyProviderStackedChart } from './DailyProviderStackedChart';
import { CostAmount } from '@/components/CostAmount';
import { plural } from '@/utils/formatting';
import type { DailyStackInput } from './dailyStackRows';

const meta: Meta<typeof DailyProviderStackedChart> = {
  title: 'Components/Charts/DailyProviderStackedChart',
  component: DailyProviderStackedChart,
  parameters: {
    layout: 'centered',
  },
  decorators: [
    (Story) => (
      <div style={{ width: '400px', maxWidth: '100%' }}>
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof DailyProviderStackedChart>;

const DATES = ['2024-01-08', '2024-01-09', '2024-01-10', '2024-01-11', '2024-01-12', '2024-01-13', '2024-01-14'];

function sessionDays(): DailyStackInput[] {
  return DATES.map((date, i) => {
    const claude = (i * 3) % 7 + 2;
    const codex = i % 3;
    const cursor = i % 2;
    return {
      date,
      total: claude + codex + cursor,
      perProvider: { 'claude-code': claude, codex, cursor },
    };
  });
}

const formatSessions = (n: number) => plural(n, 'session');
const formatCost = (usd: number) => <CostAmount usd={usd} />;

export const SessionsByProvider: Story = {
  args: {
    days: sessionDays(),
    providerIds: ['claude-code', 'codex', 'cursor'],
    height: 140,
    fallbackColor: 'var(--color-accent)',
    formatTotal: formatSessions,
    formatValue: String,
  },
};

export const CostByProvider: Story = {
  args: {
    days: DATES.map((date, i) => {
      const claude = 4.25 + i * 1.5;
      const codex = i % 2 === 0 ? 1.1 : 0;
      return { date, total: claude + codex, perProvider: { 'claude-code': claude, codex } };
    }),
    providerIds: ['claude-code', 'codex'],
    height: 160,
    fallbackColor: 'var(--color-cost)',
    formatTotal: formatCost,
    formatValue: formatCost,
  },
};

// Older backends send no per-provider split: one stack in the fallback colour.
export const FallbackSingleStack: Story = {
  args: {
    days: sessionDays().map((d) => ({ ...d, perProvider: {} })),
    providerIds: [],
    height: 140,
    fallbackColor: 'var(--color-accent)',
    formatTotal: formatSessions,
    formatValue: String,
  },
};
