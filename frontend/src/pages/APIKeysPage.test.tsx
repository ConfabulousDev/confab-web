import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, within, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { withQueryClient } from '@/test/queryClient';
import { keysAPI } from '@/services/api';
import APIKeysPage from './APIKeysPage';

const key = { id: 7, name: 'laptop', created_at: '2026-01-01T00:00:00Z', last_used_at: null };

function renderPage() {
  const Wrapper = withQueryClient();
  return render(
    <Wrapper>
      <APIKeysPage />
    </Wrapper>,
  );
}

// vs7j: the native window.confirm before deleting a key became a ConfirmDialog.
describe('APIKeysPage delete confirmation (vs7j)', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(keysAPI, 'list').mockResolvedValue([key]);
  });

  async function openDialog(user: ReturnType<typeof userEvent.setup>): Promise<HTMLElement> {
    renderPage();
    await screen.findByText('laptop');
    await user.click(screen.getByRole('button', { name: 'Delete' }));
    return screen.getByRole('dialog', { name: 'Delete API key' });
  }

  it('asks in an in-app dialog, never window.confirm', async () => {
    const user = userEvent.setup();
    const confirmSpy = vi.spyOn(window, 'confirm');
    const dialog = await openDialog(user);
    expect(within(dialog).getByText(/laptop/)).toBeInTheDocument();
    expect(confirmSpy).not.toHaveBeenCalled();
  });

  it('does not delete when cancelled', async () => {
    const user = userEvent.setup();
    const del = vi.spyOn(keysAPI, 'delete').mockResolvedValue(undefined);
    const dialog = await openDialog(user);
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(del).not.toHaveBeenCalled();
  });

  it('deletes the key when confirmed and closes the dialog', async () => {
    const user = userEvent.setup();
    const del = vi.spyOn(keysAPI, 'delete').mockResolvedValue(undefined);
    const dialog = await openDialog(user);
    await user.click(within(dialog).getByRole('button', { name: 'Delete' }));
    await waitFor(() => expect(del).toHaveBeenCalledWith(7));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  });
});
