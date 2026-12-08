import type { Meta, StoryObj } from '@storybook/react-vite';
import ConfirmDialog from './ConfirmDialog';
import Alert from './Alert';

const noop = () => {};

const meta: Meta<typeof ConfirmDialog> = {
  title: 'Components/ConfirmDialog',
  component: ConfirmDialog,
  parameters: { layout: 'fullscreen' },
  args: {
    isOpen: true,
    title: 'Delete API key',
    confirmLabel: 'Delete',
    onConfirm: noop,
    onCancel: noop,
    children: (
      <p>
        Are you sure you want to delete <strong>laptop</strong>? This cannot be undone.
      </p>
    ),
  },
};

export default meta;
type Story = StoryObj<typeof ConfirmDialog>;

export const Plain: Story = {};

export const PrimaryAction: Story = {
  args: {
    title: 'Regenerate All Recaps',
    confirmLabel: 'Regenerate',
    confirmVariant: 'primary',
    children: <p>This will re-run LLM inference for up to 1,234 sessions. Are you sure?</p>,
  },
};

// Destructive admin action: confirm stays disabled until the email is typed.
export const RequireText: Story = {
  args: {
    title: 'Delete User',
    children: (
      <p>
        Are you sure you want to delete <strong>a-very-long-address.for-wrapping@example-company.com</strong>?
        This action cannot be undone.
      </p>
    ),
    requireText: {
      value: 'a-very-long-address.for-wrapping@example-company.com',
      label: 'Type a-very-long-address.for-wrapping@example-company.com to confirm',
      caseInsensitive: true,
    },
  },
};

export const Busy: Story = {
  args: {
    title: 'Delete Session',
    confirmLabel: 'Delete Session',
    busy: true,
    busyLabel: 'Deleting...',
    children: <p>Are you sure you want to delete this session?</p>,
  },
};

export const WithError: Story = {
  args: {
    title: 'Delete Session',
    confirmLabel: 'Delete Session',
    error: 'delete exploded',
    children: (
      <>
        <p>Are you sure you want to delete this session?</p>
        <Alert variant="warning">
          <strong>Warning:</strong> This action cannot be undone. All associated files will be permanently
          deleted from storage.
        </Alert>
      </>
    ),
  },
};
