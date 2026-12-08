import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render as rtlRender, screen, waitFor, fireEvent, act, within } from '@testing-library/react';
import type { ReactElement } from 'react';
import type { GitHubLink } from '@/services/api';
import { withQueryClient } from '@/test/queryClient';
import GitHubLinksCard from './GitHubLinksCard';

function render(ui: ReactElement) {
  return rtlRender(ui, { wrapper: withQueryClient() });
}

vi.mock('@/services/api', () => ({
  githubLinksAPI: {
    list: vi.fn(),
    create: vi.fn(),
    delete: vi.fn(),
  },
}));

import { githubLinksAPI } from '@/services/api';

const mockList = vi.mocked(githubLinksAPI.list);
const mockCreate = vi.mocked(githubLinksAPI.create);
const mockDelete = vi.mocked(githubLinksAPI.delete);

// vs7j: removal is confirmed in a ConfirmDialog (was window.confirm).
function confirmRemove(): void {
  const dialog = screen.getByRole('dialog', { name: 'Remove GitHub link' });
  fireEvent.click(within(dialog).getByRole('button', { name: 'Remove' }));
}

const ADD_FORM_PLACEHOLDER = 'https://github.com/owner/repo/pull/123';

const prLink: GitHubLink = {
  id: 1,
  session_id: 'session-1',
  link_type: 'pull_request',
  url: 'https://github.com/acme/widgets/pull/42',
  owner: 'acme',
  repo: 'widgets',
  ref: '42',
  title: 'Add widgets',
  source: 'manual',
  created_at: '2026-01-01T00:00:00Z',
};

describe('GitHubLinksCard', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('auto-opens the add form once loading finishes when forceShow is set and there are no links', async () => {
    mockList.mockResolvedValue({ links: [] });

    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);

    expect(await screen.findByPlaceholderText(ADD_FORM_PLACEHOLDER)).toBeInTheDocument();
  });

  it('does not show the add form while links are still loading', () => {
    mockList.mockReturnValue(new Promise(() => {}));

    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);

    expect(screen.getByText('Loading...')).toBeInTheDocument();
    expect(screen.queryByPlaceholderText(ADD_FORM_PLACEHOLDER)).not.toBeInTheDocument();
  });

  it('does not auto-open the add form when links are present', async () => {
    mockList.mockResolvedValue({ links: [prLink] });

    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);

    expect(await screen.findByText('#42')).toBeInTheDocument();
    expect(screen.queryByPlaceholderText(ADD_FORM_PLACEHOLDER)).not.toBeInTheDocument();
  });

  it('keeps the auto-opened add form closed after the user cancels it', async () => {
    mockList.mockResolvedValue({ links: [] });

    const { rerender } = render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);
    await screen.findByPlaceholderText(ADD_FORM_PLACEHOLDER);

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));

    expect(screen.queryByPlaceholderText(ADD_FORM_PLACEHOLDER)).not.toBeInTheDocument();
    expect(screen.getByText('No linked PRs or commits')).toBeInTheDocument();

    rerender(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);
    expect(screen.queryByPlaceholderText(ADD_FORM_PLACEHOLDER)).not.toBeInTheDocument();
  });

  it('reopens the add form when the user clicks "Add link" after cancelling', async () => {
    mockList.mockResolvedValue({ links: [] });

    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);
    await screen.findByPlaceholderText(ADD_FORM_PLACEHOLDER);

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    fireEvent.click(screen.getByRole('button', { name: 'Add link' }));

    expect(screen.getByPlaceholderText(ADD_FORM_PLACEHOLDER)).toBeInTheDocument();
  });

  it('auto-opens the add form again when the card is hidden and revealed after a dismissal', async () => {
    mockList.mockResolvedValue({ links: [] });

    const { rerender } = render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);
    await screen.findByPlaceholderText(ADD_FORM_PLACEHOLDER);
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));

    rerender(<GitHubLinksCard sessionId="session-1" isOwner forceShow={false} />);
    rerender(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);

    expect(screen.getByPlaceholderText(ADD_FORM_PLACEHOLDER)).toBeInTheDocument();
  });

  it('renders nothing for an owner when forceShow is off', async () => {
    mockList.mockResolvedValue({ links: [] });

    const { container } = render(<GitHubLinksCard sessionId="session-1" isOwner />);

    await waitFor(() => expect(mockList).toHaveBeenCalled());
    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });

  it('reports link availability through onHasLinksChange', async () => {
    const onHasLinksChange = vi.fn();
    mockList.mockResolvedValue({ links: [prLink] });

    render(
      <GitHubLinksCard sessionId="session-1" isOwner forceShow onHasLinksChange={onHasLinksChange} />,
    );

    await waitFor(() => expect(onHasLinksChange).toHaveBeenLastCalledWith(true));
  });

  it('reports no links through onHasLinksChange when the list is empty', async () => {
    const onHasLinksChange = vi.fn();
    mockList.mockResolvedValue({ links: [] });

    render(
      <GitHubLinksCard sessionId="session-1" isOwner forceShow onHasLinksChange={onHasLinksChange} />,
    );

    await waitFor(() => expect(onHasLinksChange).toHaveBeenLastCalledWith(false));
    expect(onHasLinksChange).not.toHaveBeenCalledWith(true);
  });
});

const commitLink: GitHubLink = {
  ...prLink,
  id: 2,
  link_type: 'commit',
  url: 'https://github.com/acme/widgets/commit/abcdef1234',
  ref: 'abcdef1234',
  title: undefined,
};

// 897f: one useQuery with refetchInterval replaces the two fetch paths and the
// setInterval + useVisibility poll.
// kqta: the card sits on the shared CardWrapper; the "+" is its header action.
describe('GitHubLinksCard header action', () => {
  const ADD_ACTION = 'Link to GitHub PR or commit';

  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('shows the owner a labelled "+" action in the card header while the add form is closed', () => {
    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow initialLinks={[prLink]} />);

    const button = screen.getByRole('button', { name: ADD_ACTION });
    expect(button).toHaveAttribute('aria-label', ADD_ACTION);
    expect(button).toHaveAttribute('title', ADD_ACTION);
    expect(screen.getByText('GitHub')).toBeInTheDocument();
  });

  it('hides the "+" action while the add form is open', () => {
    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow initialLinks={[prLink]} />);

    fireEvent.click(screen.getByRole('button', { name: ADD_ACTION }));

    expect(screen.getByPlaceholderText(ADD_FORM_PLACEHOLDER)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: ADD_ACTION })).not.toBeInTheDocument();
  });

  it('hides the "+" action while the add form is auto-opened for an empty card', () => {
    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow initialLinks={[]} />);

    expect(screen.getByPlaceholderText(ADD_FORM_PLACEHOLDER)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: ADD_ACTION })).not.toBeInTheDocument();
  });

  it('shows a viewer the links without any "+" action', () => {
    render(<GitHubLinksCard sessionId="session-1" isOwner={false} initialLinks={[prLink]} />);

    expect(screen.getByText('#42')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: ADD_ACTION })).not.toBeInTheDocument();
  });
});

describe('GitHubLinksCard data', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('shows "Failed to load" when the first load fails', async () => {
    mockList.mockRejectedValue(new Error('boom'));

    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);

    expect(await screen.findByText('Failed to load')).toBeInTheDocument();
  });

  it('polls every 60s and shows newly linked items', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    mockList.mockResolvedValue({ links: [prLink] });
    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);
    await screen.findByText('#42');
    mockList.mockResolvedValue({ links: [prLink, commitLink] });

    await act(async () => {
      await vi.advanceTimersByTimeAsync(60_000);
    });

    expect(await screen.findByText('abcdef1')).toBeInTheDocument();
    expect(mockList).toHaveBeenCalledTimes(2);
  });

  it('keeps the links on screen with no error when a poll fails', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    mockList.mockResolvedValue({ links: [prLink] });
    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);
    await screen.findByText('#42');
    mockList.mockRejectedValue(new Error('poll failed'));

    await act(async () => {
      await vi.advanceTimersByTimeAsync(60_000);
    });

    await waitFor(() => expect(mockList).toHaveBeenCalledTimes(2));
    expect(screen.getByText('#42')).toBeInTheDocument();
    expect(screen.queryByText('Failed to load')).not.toBeInTheDocument();
  });

  it('makes no request when initialLinks are given', async () => {
    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow initialLinks={[prLink]} />);

    expect(screen.getByText('#42')).toBeInTheDocument();
    await new Promise((r) => setTimeout(r, 20));
    expect(mockList).not.toHaveBeenCalled();
  });

  it('refetches the links after adding one', async () => {
    mockList.mockResolvedValueOnce({ links: [] }).mockResolvedValue({ links: [prLink] });
    mockCreate.mockResolvedValue(prLink);
    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);
    const input = await screen.findByPlaceholderText(ADD_FORM_PLACEHOLDER);

    fireEvent.change(input, { target: { value: prLink.url } });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));

    expect(await screen.findByText('#42')).toBeInTheDocument();
    expect(mockCreate).toHaveBeenCalledWith('session-1', { url: prLink.url, source: 'manual' });
  });

  it('shows the error message when adding fails and keeps the links', async () => {
    mockList.mockResolvedValue({ links: [prLink] });
    mockCreate.mockRejectedValue(new Error('Not a GitHub URL'));
    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);
    await screen.findByText('#42');

    fireEvent.click(screen.getByTitle('Link to GitHub PR or commit'));
    fireEvent.change(screen.getByPlaceholderText(ADD_FORM_PLACEHOLDER), { target: { value: 'https://x.test' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));

    expect(await screen.findByText('Not a GitHub URL')).toBeInTheDocument();
    expect(screen.getByText('#42')).toBeInTheDocument();
  });

  it('removes a link and refetches', async () => {
    mockList.mockResolvedValueOnce({ links: [prLink] }).mockResolvedValue({ links: [] });
    mockDelete.mockResolvedValue(undefined);
    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);
    await screen.findByText('#42');

    fireEvent.click(screen.getByTitle('Remove link'));
    confirmRemove();

    await waitFor(() => expect(screen.queryByText('#42')).not.toBeInTheDocument());
    expect(mockDelete).toHaveBeenCalledWith('session-1', 1);
  });

  it('shows "Failed to delete" when removing fails', async () => {
    mockList.mockResolvedValue({ links: [prLink] });
    mockDelete.mockRejectedValue(new Error('500'));
    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);
    await screen.findByText('#42');

    fireEvent.click(screen.getByTitle('Remove link'));
    confirmRemove();

    expect(await screen.findByText('Failed to delete')).toBeInTheDocument();
    expect(screen.getByText('#42')).toBeInTheDocument();
  });

  it('asks in an in-app dialog and keeps the link when cancelled', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm');
    mockList.mockResolvedValue({ links: [prLink] });
    render(<GitHubLinksCard sessionId="session-1" isOwner forceShow />);
    await screen.findByText('#42');

    fireEvent.click(screen.getByTitle('Remove link'));
    const dialog = screen.getByRole('dialog', { name: 'Remove GitHub link' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(confirmSpy).not.toHaveBeenCalled();
    expect(mockDelete).not.toHaveBeenCalled();
    expect(screen.getByText('#42')).toBeInTheDocument();
  });
});
