import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import type { SessionShare } from '@/types';
import ShareLinksPage from './ShareLinksPage';

const listShares = vi.hoisted(() => vi.fn());

vi.mock('@/services/api', () => ({
  sharesAPI: { list: listShares },
  sessionsAPI: { revokeShare: vi.fn() },
  AuthenticationError: class AuthenticationError extends Error {},
}));

vi.mock('@/hooks', () => ({
  useAppConfig: () => ({ sharesEnabled: true }),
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
  return render(
    <MemoryRouter>
      <ShareLinksPage />
    </MemoryRouter>,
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
