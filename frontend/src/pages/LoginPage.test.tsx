import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import LoginPage from './LoginPage';
import { clearDemoIdentityMeta, setDemoIdentityMeta } from '@/test/demoIdentityMeta';
import { AppConfigContext, type AppConfig } from '@/contexts/AppConfigContext';
import { defaultAppConfig } from '@/contexts/appConfigDefaults';
import type { AuthProvider } from '@/schemas/api';

// Mock useAuth
const mockUseAuth = vi.fn();
vi.mock('@/hooks/useAuth', () => ({
  useAuth: () => mockUseAuth(),
}));

// Mock useNavigate
const mockNavigate = vi.fn();
vi.mock('react-router-dom', async () => {
  const actual = await vi.importActual('react-router-dom');
  return {
    ...actual,
    useNavigate: () => mockNavigate,
  };
});

// Standard 2-provider config (avoids single-provider auto-redirect)
const twoProviders = [
  { name: 'github', display_name: 'GitHub', login_url: '/auth/github/login' },
  { name: 'google', display_name: 'Google', login_url: '/auth/google/login' },
];

// t9d8: LoginPage reads providers from AppConfig (one /auth/config request
// app-wide) instead of fetching them itself.
let appConfig: AppConfig = defaultAppConfig;

function mockFetchConfig(providers: AuthProvider[]) {
  appConfig = { ...defaultAppConfig, authProviders: providers, loaded: true };
}

function renderWithRouter(initialEntry = '/login') {
  return render(
    <AppConfigContext.Provider value={appConfig}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <LoginPage />
      </MemoryRouter>
    </AppConfigContext.Provider>
  );
}

describe('LoginPage', () => {
  const originalLocation = window.location;

  beforeEach(() => {
    appConfig = defaultAppConfig;
    mockUseAuth.mockReturnValue({
      isAuthenticated: false,
      loading: false,
      user: null,
    });
    mockNavigate.mockClear();
    clearDemoIdentityMeta();
  });

  afterEach(() => {
    clearDemoIdentityMeta();
    vi.restoreAllMocks();
    Object.defineProperty(window, 'location', { writable: true, value: originalLocation });
  });

  it('renders OAuth provider buttons', async () => {
    mockFetchConfig(twoProviders);

    renderWithRouter();

    await waitFor(() => {
      expect(screen.getByText('Continue with GitHub')).toBeInTheDocument();
    });
    expect(screen.getByText('Continue with Google')).toBeInTheDocument();
  });

  it('renders password form when password provider is present', async () => {
    mockFetchConfig([
      { name: 'password', display_name: 'Password', login_url: '/auth/password/login' },
      { name: 'github', display_name: 'GitHub', login_url: '/auth/github/login' },
    ]);

    renderWithRouter();

    await waitFor(() => {
      expect(screen.getByPlaceholderText('Email')).toBeInTheDocument();
    });
    expect(screen.getByPlaceholderText('Password')).toBeInTheDocument();
    expect(screen.getByText('Sign in')).toBeInTheDocument();
    expect(screen.getByText('or continue with')).toBeInTheDocument();
  });

  it('does not show divider with only OAuth providers', async () => {
    mockFetchConfig(twoProviders);

    renderWithRouter();

    await waitFor(() => {
      expect(screen.getByText('Continue with GitHub')).toBeInTheDocument();
    });
    expect(screen.queryByText('or continue with')).not.toBeInTheDocument();
  });

  it('displays error from URL params', async () => {
    mockFetchConfig(twoProviders);

    renderWithRouter('/login?error=github_error&error_description=Something+went+wrong');

    await waitFor(() => {
      expect(screen.getByText('Something went wrong')).toBeInTheDocument();
    });
  });

  it('displays access denied with contact link', async () => {
    mockFetchConfig(twoProviders);

    renderWithRouter('/login?error=access_denied&error_description=User+limit+reached');

    await waitFor(() => {
      expect(screen.getByText(/Please request access/)).toBeInTheDocument();
    });
  });

  // w8tz: a deactivated user is rejected at the OAuth callback and bounced to
  // /login?error=account_inactive. The page must show a generic, friendly
  // message ("contact support") and must NOT confirm the account is
  // deactivated (don't reveal too much).
  it('shows a generic contact-support message for account_inactive', async () => {
    mockFetchConfig(twoProviders);

    renderWithRouter('/login?error=account_inactive&error_description=ignored');

    // The generic message is present (split across text + a "support" link).
    expect(await screen.findByText(/your account is not active/i)).toBeInTheDocument();
    const supportLink = screen.getByRole('link', { name: /support/i });
    expect(supportLink.getAttribute('href') ?? '').toMatch(/^mailto:/);
    // The server-supplied description is ignored, not rendered.
    expect(screen.queryByText('ignored')).not.toBeInTheDocument();
    // Must not leak that the account specifically is deactivated.
    expect(screen.queryByText(/deactivat/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/disabled/i)).not.toBeInTheDocument();
  });

  it('redirects to /sessions when already authenticated', async () => {
    mockUseAuth.mockReturnValue({
      isAuthenticated: true,
      loading: false,
      user: { id: 1, email: 'test@example.com' },
    });

    mockFetchConfig(twoProviders);

    renderWithRouter();

    await waitFor(() => {
      expect(mockNavigate).toHaveBeenCalledWith('/sessions', { replace: true });
    });
  });

  // CF-483: the demo identity is auto-impersonated on /me, so without this
  // exception clicking "Log in as yourself" would bounce them right back to
  // /sessions and they could never escape the demo session.
  it('does NOT redirect when authenticated user is the demo identity', async () => {
    setDemoIdentityMeta('demo@example.com');
    mockUseAuth.mockReturnValue({
      isAuthenticated: true,
      loading: false,
      user: { id: 99, email: 'demo@example.com' },
    });

    mockFetchConfig(twoProviders);

    renderWithRouter();

    // Form must actually render — not be hidden by the early-return
    // `if (isAuthenticated) return null` short-circuit.
    await waitFor(() => {
      expect(screen.getByText('Continue with GitHub')).toBeInTheDocument();
    });
    expect(mockNavigate).not.toHaveBeenCalled();
  });

  // Real user (not demo identity) while demo mode is on still gets redirected.
  it('still redirects real authenticated users when demo mode is configured', async () => {
    setDemoIdentityMeta('demo@example.com');
    mockUseAuth.mockReturnValue({
      isAuthenticated: true,
      loading: false,
      user: { id: 1, email: 'alice@example.com' },
    });

    mockFetchConfig(twoProviders);

    renderWithRouter();

    await waitFor(() => {
      expect(mockNavigate).toHaveBeenCalledWith('/sessions', { replace: true });
    });
  });

  it('renders nothing while auth is loading', () => {
    mockUseAuth.mockReturnValue({
      isAuthenticated: false,
      loading: true,
      user: null,
    });

    mockFetchConfig([]);

    const { container } = renderWithRouter();
    expect(container.innerHTML).toBe('');
  });

  it('shows email hint in subtitle when email param present', async () => {
    mockFetchConfig(twoProviders);

    renderWithRouter('/login?email=alice@example.com');

    await waitFor(() => {
      expect(screen.getByText(/Sign in with/)).toBeInTheDocument();
    });
    expect(screen.getByText('alice@example.com')).toBeInTheDocument();
  });

  it('passes redirect and email to OAuth URLs', async () => {
    mockFetchConfig(twoProviders);

    renderWithRouter('/login?redirect=%2Fsessions%2F123&email=alice@example.com');

    await waitFor(() => {
      const link = screen.getByText('Continue with GitHub').closest('a');
      expect(link).toHaveAttribute(
        'href',
        expect.stringContaining('/auth/github/login?')
      );
      expect(link?.getAttribute('href')).toContain('redirect=%2Fsessions%2F123');
      expect(link?.getAttribute('href')).toContain('email=alice%40example.com');
    });
  });

  it('renders OIDC provider with custom display name', async () => {
    mockFetchConfig([
      { name: 'oidc', display_name: 'Okta', login_url: '/auth/oidc/login' },
      { name: 'github', display_name: 'GitHub', login_url: '/auth/github/login' },
    ]);

    renderWithRouter();

    await waitFor(() => {
      expect(screen.getByText('Continue with Okta')).toBeInTheDocument();
    });
  });

  // CF-571: the login screen surfaces docs + report-issue links so users
  // (incl. self-hosters on a password/multi-provider screen) can find help
  // before signing in.
  it('renders a Docs link to the docs site', async () => {
    mockFetchConfig(twoProviders);
    renderWithRouter();
    await waitFor(() => {
      expect(screen.getByText('Continue with GitHub')).toBeInTheDocument();
    });
    const link = screen.getByRole('link', { name: 'Docs' });
    expect(link).toHaveAttribute('href', 'https://code-docs.confabulous.dev');
    expect(link).toHaveAttribute('target', '_blank');
    expect(link).toHaveAttribute('rel', 'noopener noreferrer');
  });

  it('renders a Report an issue link to the GitHub issues page', async () => {
    mockFetchConfig(twoProviders);
    renderWithRouter();
    await waitFor(() => {
      expect(screen.getByText('Continue with GitHub')).toBeInTheDocument();
    });
    const link = screen.getByRole('link', { name: 'Report an issue' });
    expect(link).toHaveAttribute('href', 'https://github.com/ConfabulousDev/confab-web/issues');
    expect(link).toHaveAttribute('target', '_blank');
    expect(link).toHaveAttribute('rel', 'noopener noreferrer');
  });

  it('returns null for single OAuth provider and auto-redirects to its login URL', async () => {
    Object.defineProperty(window, 'location', { writable: true, value: { href: '/login' } });
    mockFetchConfig([
      { name: 'github', display_name: 'GitHub', login_url: '/auth/github/login' },
    ]);

    const { container } = renderWithRouter('/login?redirect=%2Fsessions');

    await waitFor(() => {
      expect(window.location.href).toBe('/auth/github/login?redirect=%2Fsessions');
    });
    expect(container.innerHTML).toBe('');
  });

  it('renders nothing while the app config has not loaded', () => {
    appConfig = { ...defaultAppConfig, authProviders: twoProviders, loaded: false };

    const { container } = renderWithRouter();

    expect(container.innerHTML).toBe('');
  });

  it('renders the empty form once config loaded with no providers (backend unreachable)', () => {
    mockFetchConfig([]);

    renderWithRouter();

    expect(screen.getByText('Log in')).toBeInTheDocument();
    expect(screen.queryByPlaceholderText('Email')).not.toBeInTheDocument();
  });

  it('does not fetch /auth/config itself', () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch');
    mockFetchConfig(twoProviders);

    renderWithRouter();

    expect(fetchSpy).not.toHaveBeenCalled();
  });
});
