import type { Meta, StoryObj } from '@storybook/react-vite';
import { MemoryRouter } from 'react-router-dom';
import { SeededQueryProvider } from '@/test/SeededQueryProvider';
import HomePage from './HomePage';

// The real page, logged out: a signed-in user is redirected to /sessions.
const meta: Meta<typeof HomePage> = {
  title: 'Pages/HomePage',
  component: HomePage,
  parameters: {
    layout: 'fullscreen',
  },
  decorators: [
    (Story) => (
      <SeededQueryProvider seeds={[{ key: ['auth', 'me'], data: null }]}>
        <MemoryRouter>
          <Story />
        </MemoryRouter>
      </SeededQueryProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof HomePage>;

export const Default: Story = {};
