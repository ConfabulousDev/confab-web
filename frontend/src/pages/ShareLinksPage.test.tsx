import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { withQueryClient } from '@/test/queryClient';
import type { SessionShare } from '@/types';
import ShareLinksPage from './ShareLinksPage';

const listShares = vi.hoisted(() => vi.fn());
const revokeShare = vi.hoisted(() => vi.fn());
const appConfig = vi.hoisted(() => ({ sharesEnabled: true, loaded: true }));

vi.mock('@/services/api', () => ({
  sharesAPI: { list: listShares },
  sessionsAPI: { revokeShare },
  AuthenticationError: class AuthenticationError extends Error {},
}));

vi.mock('@/hooks', () => ({
  useAppConfig: () => appConfig,
  useDocumentTitle: vi.fn(),
  useCopyToClipboard: () => ({ copy: vi.fn(), message: null }),
  useSuccessMessage: () => ({ message: null, setMessage: vi.fn() }),
}));

function makeShare(id: number, sessionTitle: string | undefined, createdAt: string): SessionShare {
  return {
    id,
    session_id: `session-${id}`,
    external_id: `external-${id}`,
    session_title: sessionTitle,
    is_public: true,
    created_at: createdAt,
  };
}

function renderPage() {
  const Wrapper = withQueryClient();
  return render(
    <Wrapper>
      <MemoryRouter initialEntries={['/shares']}>
        <Routes>
          <Route path="/shares" element={<ShareLinksPage />} />
          <Route path="/" element={<div data-testid="home" />} />
          <Route path="/sessions" element={<div data-testid="sessions" />} />
        </Routes>
      </MemoryRouter>
    </Wrapper>,
  );
}

function sessionLinkTexts(): string[] {
  return screen
    .getAllByRole('link')
    .filter((a) => a.getAttribute('href')?.startsWith('/sessions/'))
    .map((a) => a.textContent ?? '');
}

describe('ShareLinksPage session title (d9ks)', () => {
  beforeEach(() => {
    listShares.mockReset();
    Object.assign(appConfig, { sharesEnabled: true, loaded: true });
  });

  it('labels each share with the server-computed session_title', async () => {
    listShares.mockResolvedValue([makeShare(1, 'Renamed by owner', '2026-01-01T00:00:00Z')]);
    renderPage();

    expect(await screen.findByText('Renamed by owner')).toBeInTheDocument();
    expect(screen.queryByText('Untitled Session')).not.toBeInTheDocument();
  });

  it('falls back to Untitled Session when session_title is missing or empty', async () => {
    listShares.mockResolvedValue([
      makeShare(1, undefined, '2026-01-01T00:00:00Z'),
      makeShare(2, '', '2026-01-02T00:00:00Z'),
    ]);
    renderPage();

    expect(await screen.findAllByText('Untitled Session')).toHaveLength(2);
  });

  it('sorts the Session column by the displayed title', async () => {
    // created_at order (the default sort, newest first) is Bravo, Charlie, Alpha,
    // so an alphabetical result can only come from sorting by session_title.
    listShares.mockResolvedValue([
      makeShare(1, 'Alpha', '2026-01-01T00:00:00Z'),
      makeShare(2, 'Charlie', '2026-01-02T00:00:00Z'),
      makeShare(3, 'Bravo', '2026-01-03T00:00:00Z'),
    ]);
    renderPage();
    await screen.findByText('Alpha');
    expect(sessionLinkTexts()).toEqual(['Bravo', 'Charlie', 'Alpha']);

    fireEvent.click(screen.getByText('Session'));
    expect(sessionLinkTexts()).toEqual(['Alpha', 'Bravo', 'Charlie']);

    fireEvent.click(screen.getByText('Session'));
    expect(sessionLinkTexts()).toEqual(['Charlie', 'Bravo', 'Alpha']);
  });
});

describe('ShareLinksPage data (897f)', () => {
  beforeEach(() => {
    listShares.mockReset();
    revokeShare.mockReset();
    Object.assign(appConfig, { sharesEnabled: true, loaded: true });
  });

  // The API client already redirects on 401; a page-level navigate('/') is
  // the redirect-loop pattern fixed in 3bd863ed.
  it('does not navigate home on an authentication error', async () => {
    const { AuthenticationError } = await import('@/services/api');
    listShares.mockRejectedValue(new AuthenticationError('Authentication required'));

    renderPage();

    expect(await screen.findByText('Authentication required')).toBeInTheDocument();
    expect(screen.queryByTestId('home')).not.toBeInTheDocument();
  });

  it('shows a load error', async () => {
    listShares.mockRejectedValue(new Error('Failed to load shares'));

    renderPage();

    expect(await screen.findByText('Failed to load shares')).toBeInTheDocument();
  });

  it('refetches the list after revoking a share', async () => {
    listShares.mockResolvedValue([makeShare(7, 'Alpha', '2026-01-01T00:00:00Z')]);
    revokeShare.mockResolvedValue(undefined);
    renderPage();
    await screen.findByText('Alpha');

    fireEvent.click(screen.getByRole('button', { name: 'Revoke' }));
    fireEvent.click(within(screen.getByRole('dialog', { name: 'Revoke share' })).getByRole('button', { name: 'Revoke' }));

    await waitFor(() => expect(listShares).toHaveBeenCalledTimes(2));
    expect(revokeShare).toHaveBeenCalledWith(7);
  });

  it('does not fetch or redirect before the app config has loaded', async () => {
    Object.assign(appConfig, { sharesEnabled: false, loaded: false });
    listShares.mockResolvedValue([]);

    renderPage();

    await new Promise((r) => setTimeout(r, 20));
    expect(screen.queryByTestId('sessions')).not.toBeInTheDocument();
    expect(listShares).not.toHaveBeenCalled();
  });

  it('redirects to the session list once the config says shares are disabled', async () => {
    Object.assign(appConfig, { sharesEnabled: false, loaded: true });

    renderPage();

    expect(await screen.findByTestId('sessions')).toBeInTheDocument();
    expect(listShares).not.toHaveBeenCalled();
  });
});

// vs7j: the native window.confirm before revoking became a ConfirmDialog.
describe('ShareLinksPage revoke confirmation (vs7j)', () => {
  beforeEach(() => {
    listShares.mockReset().mockResolvedValue([makeShare(7, 'Alpha', '2026-01-01T00:00:00Z')]);
    revokeShare.mockReset().mockResolvedValue(undefined);
    Object.assign(appConfig, { sharesEnabled: true, loaded: true });
  });

  it('asks in an in-app dialog, never window.confirm', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm');
    renderPage();
    await screen.findByText('Alpha');

    fireEvent.click(screen.getByRole('button', { name: 'Revoke' }));

    expect(screen.getByRole('dialog', { name: 'Revoke share' })).toBeInTheDocument();
    expect(confirmSpy).not.toHaveBeenCalled();
    confirmSpy.mockRestore();
  });

  it('does not revoke when cancelled', async () => {
    renderPage();
    await screen.findByText('Alpha');

    fireEvent.click(screen.getByRole('button', { name: 'Revoke' }));
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Cancel' }));

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(revokeShare).not.toHaveBeenCalled();
  });
});
