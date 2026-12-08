import { describe, it, expect, vi } from 'vitest';
import { render, screen, within, fireEvent } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ComponentProps } from 'react';
import ConfirmDialog from './ConfirmDialog';

type Props = ComponentProps<typeof ConfirmDialog>;

function renderDialog(over: Partial<Props> = {}) {
  const props: Props = {
    isOpen: true,
    title: 'Delete thing',
    confirmLabel: 'Delete',
    onConfirm: vi.fn(),
    onCancel: vi.fn(),
    children: <p>Are you sure?</p>,
    ...over,
  };
  const utils = render(<ConfirmDialog {...props} />);
  return { ...utils, props };
}

function dialog(): HTMLElement {
  return screen.getByRole('dialog', { name: 'Delete thing' });
}

function confirmButton(name = 'Delete'): HTMLElement {
  return within(dialog()).getByRole('button', { name });
}

describe('ConfirmDialog', () => {
  it('renders nothing when closed', () => {
    renderDialog({ isOpen: false });
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('renders the title and body in a dialog portaled to document.body', () => {
    const { container } = renderDialog();
    expect(within(dialog()).getByRole('heading', { name: 'Delete thing' })).toBeInTheDocument();
    expect(within(dialog()).getByText('Are you sure?')).toBeInTheDocument();
    // Portaled: not inside the render container.
    expect(container.contains(dialog())).toBe(false);
  });

  it('calls onConfirm when the confirm button is clicked', async () => {
    const user = userEvent.setup();
    const { props } = renderDialog();
    await user.click(confirmButton());
    expect(props.onConfirm).toHaveBeenCalledTimes(1);
    expect(props.onCancel).not.toHaveBeenCalled();
  });

  it('calls onCancel from the Cancel button', async () => {
    const user = userEvent.setup();
    const { props } = renderDialog();
    await user.click(within(dialog()).getByRole('button', { name: 'Cancel' }));
    expect(props.onCancel).toHaveBeenCalledTimes(1);
    expect(props.onConfirm).not.toHaveBeenCalled();
  });

  it('cancels on Escape', () => {
    const { props } = renderDialog();
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(props.onCancel).toHaveBeenCalledTimes(1);
  });

  it('cancels on an overlay click but not on a click inside the dialog', () => {
    const { props } = renderDialog();
    fireEvent.click(within(dialog()).getByText('Are you sure?'));
    expect(props.onCancel).not.toHaveBeenCalled();
    fireEvent.click(dialog().parentElement!);
    expect(props.onCancel).toHaveBeenCalledTimes(1);
  });

  it('ignores Escape once closed', () => {
    const { props, rerender } = renderDialog();
    rerender(<ConfirmDialog {...props} isOpen={false} />);
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(props.onCancel).not.toHaveBeenCalled();
  });

  it('uses the danger variant by default and primary when asked', () => {
    const { props, rerender } = renderDialog();
    expect(confirmButton().className).toMatch(/danger/);
    rerender(<ConfirmDialog {...props} confirmVariant="primary" />);
    expect(confirmButton().className).toMatch(/primary/);
  });

  describe('busy', () => {
    it('disables both buttons and shows the busy label', () => {
      renderDialog({ busy: true, busyLabel: 'Deleting...' });
      expect(confirmButton('Deleting...')).toBeDisabled();
      expect(within(dialog()).getByRole('button', { name: 'Cancel' })).toBeDisabled();
    });

    it('keeps the confirm label when no busy label is given', () => {
      renderDialog({ busy: true });
      expect(confirmButton()).toBeDisabled();
    });

    it('blocks Escape, overlay and close-button dismissal', () => {
      const { props } = renderDialog({ busy: true });
      fireEvent.keyDown(document, { key: 'Escape' });
      fireEvent.click(dialog().parentElement!);
      fireEvent.click(within(dialog()).getByRole('button', { name: 'Close' }));
      expect(props.onCancel).not.toHaveBeenCalled();
    });
  });

  it('disables confirm (but not cancel) when confirmDisabled is set', () => {
    renderDialog({ confirmDisabled: true });
    expect(confirmButton()).toBeDisabled();
    expect(within(dialog()).getByRole('button', { name: 'Cancel' })).toBeEnabled();
  });

  it('renders an inline error', () => {
    renderDialog({ error: 'delete exploded' });
    expect(within(dialog()).getByText('delete exploded')).toBeInTheDocument();
  });

  describe('requireText', () => {
    const requireText = { value: 'target@example.com', label: 'Type target@example.com to confirm' };

    function input(): HTMLElement {
      return within(dialog()).getByLabelText('Type target@example.com to confirm');
    }

    it('keeps confirm disabled until the typed text matches', async () => {
      const user = userEvent.setup();
      renderDialog({ requireText });
      expect(confirmButton()).toBeDisabled();
      await user.type(input(), 'wrong@example.com');
      expect(confirmButton()).toBeDisabled();
      await user.clear(input());
      await user.type(input(), 'target@example.com');
      expect(confirmButton()).toBeEnabled();
    });

    it('trims, and is case-sensitive unless caseInsensitive is set', async () => {
      const user = userEvent.setup();
      const { props, rerender } = renderDialog({ requireText });
      await user.type(input(), '  Target@Example.COM  ');
      expect(confirmButton()).toBeDisabled();
      rerender(<ConfirmDialog {...props} requireText={{ ...requireText, caseInsensitive: true }} />);
      expect(confirmButton()).toBeEnabled();
    });

    it('passes the trimmed typed text to onConfirm', async () => {
      const user = userEvent.setup();
      const { props } = renderDialog({ requireText });
      await user.type(input(), ' target@example.com ');
      await user.click(confirmButton());
      expect(props.onConfirm).toHaveBeenCalledWith('target@example.com');
    });

    it('submits on Enter only when the text matches', async () => {
      const user = userEvent.setup();
      const { props } = renderDialog({ requireText });
      await user.type(input(), 'nope{Enter}');
      expect(props.onConfirm).not.toHaveBeenCalled();
      await user.clear(input());
      await user.type(input(), 'target@example.com{Enter}');
      expect(props.onConfirm).toHaveBeenCalledTimes(1);
    });

    it('does not submit on Enter while busy', async () => {
      const user = userEvent.setup();
      const { props, rerender } = renderDialog({ requireText });
      await user.type(input(), 'target@example.com');
      rerender(<ConfirmDialog {...props} busy />);
      fireEvent.keyDown(input(), { key: 'Enter' });
      expect(props.onConfirm).not.toHaveBeenCalled();
    });

    it('uses the expected value as the placeholder and the requested inputMode', () => {
      renderDialog({ requireText: { ...requireText, inputMode: 'numeric' } });
      expect(input()).toHaveAttribute('placeholder', 'target@example.com');
      expect(input()).toHaveAttribute('inputmode', 'numeric');
    });

    it('clears the typed text when reopened', async () => {
      const user = userEvent.setup();
      const { props, rerender } = renderDialog({ requireText });
      await user.type(input(), 'target@example.com');
      rerender(<ConfirmDialog {...props} isOpen={false} />);
      rerender(<ConfirmDialog {...props} isOpen />);
      expect(input()).toHaveValue('');
      expect(confirmButton()).toBeDisabled();
    });
  });
});
