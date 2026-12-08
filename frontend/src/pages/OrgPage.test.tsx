import { describe, it, expect, vi, beforeEach } from 'vitest';
import { useEffect } from 'react';
import { render, act, screen, waitFor } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useNavigate, type NavigateFunction } from 'react-router-dom';
import type { OrgAnalyticsResponse } from '@/schemas/api';
import type { OrgFiltersValue } from '@/components/org/OrgFilters';
import { orgAnalyticsAPI, orgReposAPI } from '@/services/api';
import { withQueryClient } from '@/test/queryClient';
import OrgPage from './OrgPage';

vi.mock('@/services/api', () => ({
  orgAnalyticsAPI: { get: vi.fn() },
  orgReposAPI: { get: vi.fn() },
}));

type FilterBarProps = { value: OrgFiltersValue; availableRepos: string[]; onChange: (v: OrgFiltersValue) => void };
const filterBar = vi.hoisted(() => {
  const captured: { props: FilterBarProps | null } = { props: null };
  return captured;
});
vi.mock('@/components/org/OrgFilters', () => ({
  default: (props: FilterBarProps) => {
    filterBar.props = props;
    return null;
  },
}));

const EMPTY: OrgAnalyticsResponse = {
  computed_at: '2025-01-01T00:00:00Z',
  date_range: { start_date: '2025-01-01', end_date: '2025-01-07' },
  providers_present: [],
  users: [],
};

const nav: { navigate: NavigateFunction | null } = { navigate: null };
function NavigateCapture() {
  const navigate = useNavigate();
  useEffect(() => {
    nav.navigate = navigate;
  }, [navigate]);
  return null;
}

function renderPage(url: string) {
  const Wrapper = withQueryClient();
  return render(
    <Wrapper>
      <MemoryRouter initialEntries={[url]}>
        <NavigateCapture />
        <Routes>
          <Route path="/org" element={<OrgPage />} />
        </Routes>
      </MemoryRouter>
    </Wrapper>,
  );
}

describe('OrgPage data follows the URL filters (897f)', () => {
  beforeEach(() => {
    vi.mocked(orgAnalyticsAPI.get).mockReset().mockResolvedValue(EMPTY);
    vi.mocked(orgReposAPI.get).mockReset().mockResolvedValue({
      computed_at: '2025-01-01T00:00:00Z',
      date_range: { start_date: '2025-01-01', end_date: '2025-01-07' },
      repos: ['acme/widgets'],
    });
  });

  it('a filter-bar change triggers exactly one analytics request', async () => {
    renderPage('/org?start=2025-01-01&end=2025-01-07');
    await waitFor(() => expect(orgAnalyticsAPI.get).toHaveBeenCalledTimes(1));

    act(() => filterBar.props!.onChange({ ...filterBar.props!.value, providers: ['codex'] }));

    await waitFor(() => expect(orgAnalyticsAPI.get).toHaveBeenCalledTimes(2));
    expect(orgAnalyticsAPI.get).toHaveBeenLastCalledWith(expect.objectContaining({ providers: ['codex'] }));
    await new Promise((r) => setTimeout(r, 20));
    expect(orgAnalyticsAPI.get).toHaveBeenCalledTimes(2);
  });

  it('browser back refetches analytics and repos for the earlier date range', async () => {
    renderPage('/org?start=2025-01-01&end=2025-01-07');
    await waitFor(() => expect(filterBar.props?.availableRepos).toEqual(['acme/widgets']));
    act(() => nav.navigate!('/org?start=2025-02-01&end=2025-02-07'));
    await waitFor(() =>
      expect(orgReposAPI.get).toHaveBeenLastCalledWith({ startDate: '2025-02-01', endDate: '2025-02-07' }),
    );

    act(() => nav.navigate!(-1));

    await waitFor(() =>
      expect(orgAnalyticsAPI.get).toHaveBeenLastCalledWith(
        expect.objectContaining({ startDate: '2025-01-01', endDate: '2025-01-07' }),
      ),
    );
    expect(orgReposAPI.get).toHaveBeenLastCalledWith({ startDate: '2025-01-01', endDate: '2025-01-07' });
  });

  it('shows a repos load failure', async () => {
    vi.mocked(orgReposAPI.get).mockRejectedValue(new Error('Failed to load org repos'));

    renderPage('/org?start=2025-01-01&end=2025-01-07');

    expect(await screen.findByText('Failed to load org repos')).toBeInTheDocument();
  });
});
