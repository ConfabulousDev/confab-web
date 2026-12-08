import { describe, it, expect, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { AppConfigContext, type AppConfig } from '@/contexts/AppConfigContext';
import { defaultAppConfig } from '@/contexts/appConfigDefaults';
import AdminPage from './AdminPage';
import { ADMIN_TABS } from './adminTabs';

// Each tab page is stubbed: these tests pin the shell (one tab list drives the
// sidebar and the routes, gated tabs, redirects), not the pages themselves.
vi.mock('./AdminUsersPage', () => ({ default: () => <div>page:users</div> }));
vi.mock('./AdminSystemSharesPage', () => ({ default: () => <div>page:system-shares</div> }));
vi.mock('./AdminSmartRecapPage', () => ({ default: () => <div>page:smart-recap</div> }));
vi.mock('./AdminCardInvalidationsPage', () => ({ default: () => <div>page:cards</div> }));
vi.mock('./AdminUnpricedModelsPage', () => ({ default: () => <div>page:unpriced-models</div> }));
vi.mock('./AdminPrecomputeFailuresPage', () => ({ default: () => <div>page:precompute-failures</div> }));
vi.mock('./AdminSessionInsightsPage', () => ({ default: () => <div>page:session-insights</div> }));

const allOn: AppConfig = { ...defaultAppConfig, sharesEnabled: true, smartRecapEnabled: true, loaded: true };

function renderAt(path: string, config: AppConfig = allOn) {
  const utils = render(
    <AppConfigContext.Provider value={config}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/admin/*" element={<AdminPage />} />
        </Routes>
      </MemoryRouter>
    </AppConfigContext.Provider>,
  );
  const rerenderWith = (next: AppConfig) =>
    utils.rerender(
      <AppConfigContext.Provider value={next}>
        <MemoryRouter initialEntries={[path]}>
          <Routes>
            <Route path="/admin/*" element={<AdminPage />} />
          </Routes>
        </MemoryRouter>
      </AppConfigContext.Provider>,
    );
  return { ...utils, rerenderWith };
}

function sidebarLabels(): string[] {
  return ADMIN_TABS.map((t) => t.label).filter((label) => screen.queryByRole('button', { name: label }));
}

describe('AdminPage tabs (vs7j)', () => {
  it('declares each tab once, with a unique path', () => {
    const paths = ADMIN_TABS.map((t) => t.path);
    expect(new Set(paths).size).toBe(paths.length);
    expect(paths).toEqual([
      'users',
      'system-shares',
      'smart-recap',
      'cards',
      'unpriced-models',
      'precompute-failures',
      'session-insights',
    ]);
  });

  it('renders a sidebar item and a route for every enabled tab', async () => {
    const user = userEvent.setup();
    renderAt('/admin/users');
    expect(sidebarLabels()).toEqual(ADMIN_TABS.map((t) => t.label));

    for (const tab of ADMIN_TABS) {
      await user.click(screen.getByRole('button', { name: tab.label }));
      expect(await screen.findByText(`page:${tab.path}`)).toBeInTheDocument();
    }
  });

  it('hides the Smart Recap and System Shares tabs when their features are off', () => {
    renderAt('/admin/users', { ...allOn, sharesEnabled: false, smartRecapEnabled: false });
    expect(screen.queryByRole('button', { name: 'Smart Recap' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'System Shares' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Users' })).toBeInTheDocument();
  });

  it.each([
    ['/admin/smart-recap', { smartRecapEnabled: false }],
    ['/admin/system-shares', { sharesEnabled: false }],
  ])('redirects the disabled tab URL %s to Users', async (path, off) => {
    renderAt(path, { ...allOn, ...off });
    expect(await screen.findByText('page:users')).toBeInTheDocument();
    expect(screen.queryByText(`page:${path.split('/')[2]}`)).not.toBeInTheDocument();
  });

  it('does not redirect a gated tab before the config has loaded', async () => {
    const { rerenderWith } = renderAt('/admin/smart-recap', { ...defaultAppConfig });
    expect(screen.queryByText('page:users')).not.toBeInTheDocument();
    expect(screen.queryByText('page:smart-recap')).not.toBeInTheDocument();

    rerenderWith(allOn);
    expect(await screen.findByText('page:smart-recap')).toBeInTheDocument();
  });

  it('redirects /admin to Users', async () => {
    renderAt('/admin');
    expect(await screen.findByText('page:users')).toBeInTheDocument();
  });

  it('redirects an unknown tab to Users', async () => {
    renderAt('/admin/nope');
    expect(await screen.findByText('page:users')).toBeInTheDocument();
  });

  it('highlights only the tab matching the URL', async () => {
    renderAt('/admin/cards');
    expect(await screen.findByText('page:cards')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Card Invalidations' }).className).toMatch(/active/);
    expect(screen.getByRole('button', { name: 'Users' }).className).not.toMatch(/active/);
  });
});
