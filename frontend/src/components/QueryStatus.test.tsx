import { describe, it, expect, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { APIError } from '@/services/api';
import QueryStatus from './QueryStatus';

describe('QueryStatus', () => {
  it('shows a loading skeleton and hides the children while loading', () => {
    render(
      <QueryStatus isLoading error={null}>
        <p>table</p>
      </QueryStatus>,
    );
    expect(screen.getByRole('status', { name: 'Loading' })).toBeInTheDocument();
    expect(screen.queryByText('table')).not.toBeInTheDocument();
  });

  it('shows a string error with a Try Again button that calls retry', async () => {
    const user = userEvent.setup();
    const retry = vi.fn();
    render(
      <QueryStatus isLoading={false} error="Failed to load things." retry={retry}>
        <p>table</p>
      </QueryStatus>,
    );
    expect(screen.getByText('Failed to load things.')).toBeInTheDocument();
    expect(screen.queryByText('table')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Try Again' }));
    expect(retry).toHaveBeenCalledTimes(1);
  });

  it('shows the APIError message for an API error, else the fallback', () => {
    const apiErr = new APIError('Request failed', 500, 'Internal Server Error', { error: 'db down' });
    const { unmount } = render(
      <QueryStatus isLoading={false} error={apiErr} errorFallback="Failed to load.">
        <p>table</p>
      </QueryStatus>,
    );
    expect(screen.getByText('db down')).toBeInTheDocument();
    unmount();

    render(
      <QueryStatus isLoading={false} error={new TypeError('boom')} errorFallback="Failed to load.">
        <p>table</p>
      </QueryStatus>,
    );
    expect(screen.getByText('Failed to load.')).toBeInTheDocument();
    expect(screen.queryByText('boom')).not.toBeInTheDocument();
  });

  it('omits Try Again when no retry is given', () => {
    render(
      <QueryStatus isLoading={false} error="nope">
        <p>table</p>
      </QueryStatus>,
    );
    expect(screen.queryByRole('button', { name: 'Try Again' })).not.toBeInTheDocument();
  });

  it('shows the empty node when isEmpty', () => {
    render(
      <QueryStatus isLoading={false} error={null} isEmpty empty={<p>Nothing here.</p>}>
        <p>table</p>
      </QueryStatus>,
    );
    expect(screen.getByText('Nothing here.')).toBeInTheDocument();
    expect(screen.queryByText('table')).not.toBeInTheDocument();
  });

  it('renders the children once loaded, without error, and non-empty', () => {
    render(
      <QueryStatus isLoading={false} error={null} isEmpty={false} empty={<p>Nothing here.</p>}>
        <p>table</p>
      </QueryStatus>,
    );
    expect(screen.getByText('table')).toBeInTheDocument();
    expect(screen.queryByText('Nothing here.')).not.toBeInTheDocument();
    expect(screen.queryByRole('status', { name: 'Loading' })).not.toBeInTheDocument();
  });

  it('prefers loading over error, and error over empty', () => {
    const { rerender } = render(
      <QueryStatus isLoading error="nope" isEmpty empty={<p>Nothing here.</p>}>
        <p>table</p>
      </QueryStatus>,
    );
    expect(screen.getByRole('status', { name: 'Loading' })).toBeInTheDocument();
    expect(screen.queryByText('nope')).not.toBeInTheDocument();

    rerender(
      <QueryStatus isLoading={false} error="nope" isEmpty empty={<p>Nothing here.</p>}>
        <p>table</p>
      </QueryStatus>,
    );
    expect(screen.getByText('nope')).toBeInTheDocument();
    expect(screen.queryByText('Nothing here.')).not.toBeInTheDocument();
  });
});
