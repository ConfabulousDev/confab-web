import type { Meta, StoryObj } from '@storybook/react-vite';
import { SuccessErrorBarChart } from './SuccessErrorBarChart';
import { byTotalDesc, toSuccessErrorRows } from './successErrorRows';
import { formatToolName } from '@/utils/chartLabels';
import { agentSkillBadge, agentSkillColors } from '@/utils/agentSkillChart';

const meta: Meta<typeof SuccessErrorBarChart> = {
  title: 'Components/Charts/SuccessErrorBarChart',
  component: SuccessErrorBarChart,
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
type Story = StoryObj<typeof SuccessErrorBarChart>;

export const Tools: Story = {
  args: {
    rows: toSuccessErrorRows(
      {
        Read: { success: 1834, errors: 12 },
        Bash: { success: 942, errors: 87 },
        Edit: { success: 610, errors: 4 },
        'mcp__linear-server__create_issue': { success: 41, errors: 3 },
        Grep: { success: 320, errors: 0 },
        '<unknown>': { success: 9, errors: 0 },
      },
      { labelFor: formatToolName },
    ),
  },
};

export const LongMCPLabels: Story = {
  args: {
    rows: toSuccessErrorRows(
      {
        'mcp__claude_ai_Linear__save_issue': { success: 12, errors: 1 },
        'mcp__github-enterprise-server__create_pull_request_review_comment': { success: 7, errors: 0 },
        Bash: { success: 30, errors: 2 },
      },
      { labelFor: formatToolName },
    ),
  },
};

// Max total 2: the count axis is hidden rather than showing "0 1 2".
export const TinyCounts: Story = {
  args: {
    rows: toSuccessErrorRows({ Read: { success: 2, errors: 0 }, Bash: { success: 1, errors: 1 } }),
  },
};

export const AgentsAndSkillsCompact: Story = {
  args: {
    density: 'compact',
    colorsFor: agentSkillColors,
    badgeFor: agentSkillBadge,
    rows: [
      ...toSuccessErrorRows(
        { 'code-reviewer': { success: 6, errors: 1 }, Explore: { success: 4, errors: 0 } },
        { type: 'agent' },
      ),
      ...toSuccessErrorRows({ 'frontend-design': { success: 3, errors: 0 } }, { type: 'skill' }),
    ].sort(byTotalDesc),
  },
};

export const Empty: Story = {
  args: { rows: [] },
};
