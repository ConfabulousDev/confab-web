import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { userEvent, within } from 'storybook/test';
import MultiSelectFilter from './MultiSelectFilter';
import { TokenIcon, UserIcon } from '@/components/icons';
import { formatModelKey } from '@/utils/formatting';

const meta: Meta<typeof MultiSelectFilter> = {
  title: 'Filters/MultiSelectFilter',
  component: MultiSelectFilter,
  parameters: {
    layout: 'centered',
  },
};

export default meta;
type Story = StoryObj<typeof MultiSelectFilter>;

const OWNERS = [
  'alice@example.com',
  'bob@example.com',
  'a.very.long.owner.address.that.must.ellipsize@subsidiary.example.com',
];
const MODELS = ['opus-4-5', 'opus-4-5 · fast', 'sonnet-4-5', 'gpt-5-codex'];

// Stateful wrapper so the checkboxes toggle and the label follows.
function Owner({ initial = [] }: { initial?: string[] }) {
  const [selected, setSelected] = useState<string[]>(initial);
  return (
    <MultiSelectFilter
      icon={UserIcon}
      label="Owner"
      pluralNoun="owners"
      options={OWNERS}
      selected={selected}
      onChange={setSelected}
      truncate
    />
  );
}

function Model({ initial = [] }: { initial?: string[] }) {
  const [selected, setSelected] = useState<string[]>(initial);
  return (
    <MultiSelectFilter
      icon={TokenIcon}
      label="Model"
      pluralNoun="models"
      options={MODELS}
      selected={selected}
      onChange={setSelected}
      labelFor={formatModelKey}
      truncate
    />
  );
}

const openOwner: Story['play'] = async ({ canvasElement }) => {
  await userEvent.click(within(canvasElement).getByRole('button', { name: 'Owner Filter' }));
};

// Nothing selected: "All Owners".
export const Default: Story = {
  render: () => <Owner />,
};

// One owner selected: the button shows it.
export const OneSelected: Story = {
  render: () => <Owner initial={['bob@example.com']} />,
};

// Several selected: "2 owners", button highlighted.
export const ManySelected: Story = {
  render: () => <Owner initial={['alice@example.com', 'bob@example.com']} />,
};

// Open, with a long email that must ellipsize at 375px.
export const OpenWithLongOption: Story = {
  render: () => <Owner initial={['alice@example.com']} />,
  play: openOwner,
};

// labelFor formats the raw model keys in rows and the single-selection label.
export const ModelOpen: Story = {
  render: () => <Model initial={['opus-4-5 · fast']} />,
  play: async ({ canvasElement }) => {
    await userEvent.click(within(canvasElement).getByRole('button', { name: 'Model Filter' }));
  },
};
