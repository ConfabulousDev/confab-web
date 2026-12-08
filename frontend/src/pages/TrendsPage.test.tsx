import { describe, it, expect, vi, beforeEach } from 'vitest';
import { useEffect } from 'react';
import { render, act, waitFor } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useNavigate, type NavigateFunction } from 'react-router-dom';
import type { TrendsResponse } from '@/schemas/api';
import type { TrendsFiltersValue } from '@/components/trends/TrendsFilters';
import { trendsAPI } from '@/services/api';
import { withQueryClient } from '@/test/queryClient';
import TrendsPage from './TrendsPage';

vi.mock('@/services/api', () => ({ trendsAPI: { get: vi.fn() } }));

vi.mock('@/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks')>()),
  useAuth: () => ({ user: null }),
}));

// The filter bar's own UI is covered by its tests; capture its onChange here.
type FilterBarProps = { value: TrendsFiltersValue; onChange: (v: TrendsFiltersValue) => void };
const filterBar = vi.hoisted(() => {
  const captured: { props: FilterBarProps | null } = { props: null };
  return captured;
});
vi.mock('@/components/trends/TrendsFilters', () => ({
  default: (props: FilterBarProps) => {
    filterBar.props = props;
    return null;
  },
}));

const EMPTY: TrendsResponse = {
  computed_at: '2025-01-01T00:00:00Z',
  date_range: { start_date: '2025-01-01', end_date: '2025-01-07' },
  session_count: 0,
  repos_included: [],
  include_no_repo: true,
  providers_present: [],
  filter_options: { owners: [], repos: [], models: [] },
  cards: {
    overview: null, tokens: null, activity: null, tools: null, utilization: null,
    agents_and_skills: null, top_sessions: null, cost_by_model: null, cost_distribution: null,
  },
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
          <Route path="/trends" element={<TrendsPage />} />
        </Routes>
      </MemoryRouter>
    </Wrapper>,
  );
}

const RANGE = 'start=2025-01-01&end=2025-01-07';

describe('TrendsPage data follows the URL filters (897f)', () => {
  beforeEach(() => {
    vi.mocked(trendsAPI.get).mockReset().mockResolvedValue(EMPTY);
  });

  it('a filter-bar change triggers exactly one request with the new filters', async () => {
    renderPage(`/trends?${RANGE}`);
    await waitFor(() => expect(trendsAPI.get).toHaveBeenCalledTimes(1));

    act(() => filterBar.props!.onChange({ ...filterBar.props!.value, providers: ['codex'] }));

    await waitFor(() => expect(trendsAPI.get).toHaveBeenCalledTimes(2));
    expect(trendsAPI.get).toHaveBeenLastCalledWith(expect.objectContaining({ providers: ['codex'] }));
    await new Promise((r) => setTimeout(r, 20));
    expect(trendsAPI.get).toHaveBeenCalledTimes(2);
  });

  it('browser back refetches the data for the earlier URL', async () => {
    renderPage(`/trends?${RANGE}`);
    await waitFor(() => expect(trendsAPI.get).toHaveBeenCalledTimes(1));
    act(() => nav.navigate!(`/trends?${RANGE}&provider=codex`));
    await waitFor(() =>
      expect(trendsAPI.get).toHaveBeenLastCalledWith(expect.objectContaining({ providers: ['codex'] })),
    );

    act(() => nav.navigate!(-1));

    await waitFor(() =>
      expect(trendsAPI.get).toHaveBeenLastCalledWith(expect.objectContaining({ providers: [] })),
    );
    expect(filterBar.props!.value.providers).toEqual([]);
  });
});
