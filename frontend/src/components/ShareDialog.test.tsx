import { describe, it, expect, vi } from 'vitest';
import { render, screen, within, fireEvent } from '@testing-library/react';
import type { SessionShare } from '@/types';
import ShareDialog from './ShareDialog';

vi.mock('@/hooks', () => ({
  useAuth: () => ({ user: { email: 'owner@example.com' } }),
  useCopyToClipboard: () => ({ copy: vi.fn(), copied: false }),
  useShareDialog: vi.fn(),
}));

import { useShareDialog } from '@/hooks';

function makeShare(overrides: Partial<SessionShare> = {}): SessionShare {
  return {
    id: 1,
    session_id: 'session-1',
    external_id: 'ext-1',
    is_public: false,
    recipients: null,
    expires_at: null,
    created_at: '2024-01-01T00:00:00Z',
    last_accessed_at: null,
    ...overrides,
  };
}

function mockShareDialog(overrides: Record<string, unknown> = {}): void {
  vi.mocked(useShareDialog).mockReturnValue({
    isPublic: true,
    setIsPublic: vi.fn(),
    recipients: [],
    newEmail: '',
    setNewEmail: vi.fn(),
    expiresInDays: 7,
    setExpiresInDays: vi.fn(),
    createdShareURL: '',
    shares: [],
    loading: false,
    loadingShares: false,
    error: '',
    validationErrors: undefined,
    addEmail: vi.fn(),
    removeEmail: vi.fn(),
    createShare: vi.fn(),
    revokeShare: vi.fn(),
    resetForm: vi.fn(),
    ...overrides,
  });
}

function renderDialog(): void {
  render(<ShareDialog sessionId="session-1" isOpen={true} onClose={vi.fn()} />);
}

describe('ShareDialog', () => {
  it('shows recipient emails for a private share with recipients', () => {
    mockShareDialog({
      shares: [makeShare({ recipients: ['alice@example.com', 'bob@example.com'] })],
    });

    renderDialog();
    expect(screen.getByText('alice@example.com, bob@example.com')).toBeInTheDocument();
  });

  it('shows "No recipients" for a private share with empty recipients', () => {
    mockShareDialog({
      shares: [makeShare({ recipients: [] })],
    });

    renderDialog();
    expect(screen.getByText('No recipients')).toBeInTheDocument();
  });

  it('shows "No recipients" for a private share with null recipients', () => {
    mockShareDialog({
      shares: [makeShare({ recipients: null })],
    });

    renderDialog();
    expect(screen.getByText('No recipients')).toBeInTheDocument();
  });

  it('does not show "No recipients" for a public share', () => {
    mockShareDialog({
      shares: [makeShare({ is_public: true })],
    });

    renderDialog();
    expect(screen.queryByText('No recipients')).not.toBeInTheDocument();
  });

  // 897f: the shares query runs only while the dialog is open.
  it('enables the shares fetch only while open', () => {
    mockShareDialog();
    const { rerender } = render(<ShareDialog sessionId="session-1" isOpen={false} onClose={vi.fn()} />);
    expect(useShareDialog).toHaveBeenLastCalledWith(expect.objectContaining({ sessionId: 'session-1', enabled: false }));

    rerender(<ShareDialog sessionId="session-1" isOpen onClose={vi.fn()} />);
    expect(useShareDialog).toHaveBeenLastCalledWith(expect.objectContaining({ enabled: true }));
  });

  it('resets the form each time the dialog opens', () => {
    const resetForm = vi.fn();
    mockShareDialog({ resetForm });
    const { rerender } = render(<ShareDialog sessionId="session-1" isOpen={false} onClose={vi.fn()} />);
    expect(resetForm).not.toHaveBeenCalled();

    rerender(<ShareDialog sessionId="session-1" isOpen onClose={vi.fn()} />);
    expect(resetForm).toHaveBeenCalledTimes(1);
  });
});

// vs7j: revoking asks in a ConfirmDialog (was window.confirm inside the hook).
// The dialog is portaled, so clicks in it must not reach the share modal.
describe('ShareDialog revoke confirmation (vs7j)', () => {
  function openRevoke(): { revokeShare: ReturnType<typeof vi.fn>; onClose: ReturnType<typeof vi.fn> } {
    const revokeShare = vi.fn();
    const onClose = vi.fn();
    mockShareDialog({ shares: [makeShare({ id: 9, is_public: true })], revokeShare });
    render(<ShareDialog sessionId="session-1" isOpen onClose={onClose} />);
    fireEvent.click(screen.getByRole('button', { name: 'Revoke' }));
    return { revokeShare, onClose };
  }

  it('asks before revoking and revokes on confirm', () => {
    const confirmSpy = vi.spyOn(window, 'confirm');
    const { revokeShare, onClose } = openRevoke();
    const dialog = screen.getByRole('dialog', { name: 'Revoke share' });
    expect(revokeShare).not.toHaveBeenCalled();

    fireEvent.click(within(dialog).getByRole('button', { name: 'Revoke' }));

    expect(revokeShare).toHaveBeenCalledWith(9);
    expect(screen.queryByRole('dialog', { name: 'Revoke share' })).not.toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
    expect(confirmSpy).not.toHaveBeenCalled();
    confirmSpy.mockRestore();
  });

  it('does not revoke or close the share dialog when cancelled', () => {
    const { revokeShare, onClose } = openRevoke();
    const dialog = screen.getByRole('dialog', { name: 'Revoke share' });

    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));

    expect(revokeShare).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByRole('dialog', { name: 'Share Session' })).toBeInTheDocument();
  });

  it('does not close the share dialog on a click on the confirm overlay', () => {
    const { onClose } = openRevoke();
    const dialog = screen.getByRole('dialog', { name: 'Revoke share' });

    fireEvent.click(dialog.parentElement!);

    expect(screen.queryByRole('dialog', { name: 'Revoke share' })).not.toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
  });
});
