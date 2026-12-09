import type { Meta, StoryObj } from '@storybook/react-vite';
import { MemoryRouter } from 'react-router-dom';
import { AppConfigContext } from '@/contexts/AppConfigContext';
import { defaultAppConfig } from '@/contexts/appConfigDefaults';
import type { AuthProvider } from '@/schemas/api';
import { SeededQueryProvider } from '@/test/SeededQueryProvider';
import LoginPage from './LoginPage';

const PASSWORD: AuthProvider = { name: 'password', display_name: 'Password', login_url: '/auth/password/login' };
const GITHUB: AuthProvider = { name: 'github', display_name: 'GitHub', login_url: '/auth/github/login' };
const GOOGLE: AuthProvider = { name: 'google', display_name: 'Google', login_url: '/auth/google/login' };
const OKTA: AuthProvider = { name: 'oidc', display_name: 'Okta', login_url: '/auth/oidc/login' };

/**
 * The real page, logged out, with `providers` from /auth/config. The auth
 * error and the email hint come from the URL, as they do after an OAuth bounce.
 */
function loginPage(providers: AuthProvider[], search = ''): Story {
  return {
    render: () => (
      <AppConfigContext.Provider
        value={{ ...defaultAppConfig, loaded: true, supportEmail: 'support@example.com', authProviders: providers }}
      >
        <SeededQueryProvider seeds={[{ key: ['auth', 'me'], data: null }]}>
          <MemoryRouter initialEntries={[`/login${search}`]}>
            <LoginPage />
          </MemoryRouter>
        </SeededQueryProvider>
      </AppConfigContext.Provider>
    ),
  };
}

function errorSearch(type: string, description: string): string {
  return `?${new URLSearchParams({ error: type, error_description: description })}`;
}

const meta: Meta<typeof LoginPage> = {
  title: 'Pages/LoginPage',
  component: LoginPage,
  parameters: {
    layout: 'fullscreen',
  },
};

export default meta;
type Story = StoryObj<typeof LoginPage>;

export const GitHubAndGoogle: Story = loginPage([GITHUB, GOOGLE]);

export const AllProviders: Story = loginPage([PASSWORD, GITHUB, GOOGLE, OKTA]);

// With one OAuth provider and no error the page redirects straight to it, so
// its button only shows after a failed attempt bounces back with ?error=.
export const SingleOAuthProvider: Story = {
  ...loginPage([GITHUB], errorSearch('github_error', 'GitHub sign-in was cancelled. Please try again.')),
  name: 'Single OAuth Provider',
};

export const PasswordOnly: Story = loginPage([PASSWORD]);

export const WithError: Story = loginPage(
  [GITHUB, GOOGLE],
  errorSearch('github_error', 'Failed to complete GitHub authentication. Please try again.'),
);

export const WithAccessDeniedError: Story = loginPage(
  [GITHUB],
  errorSearch('access_denied', 'This application has reached its user limit.'),
);

// w8tz: a deactivated user bounced from an OAuth callback sees a generic
// "contact support" message that does not confirm the account is deactivated.
export const WithAccountInactiveError: Story = loginPage(
  [GITHUB, GOOGLE],
  errorSearch('account_inactive', 'Your account is not active. Please contact support.'),
);

export const WithEmailHint: Story = loginPage([GITHUB, GOOGLE], '?email=alice%40example.com');

export const PasswordWithEmailHint: Story = loginPage([PASSWORD, GITHUB], '?email=alice%40example.com');
