import { createContext, useEffect, useState, type ReactNode } from 'react';
import { fetchConfigWithRetry } from './fetchAppConfig';
import { fetchPricing } from './fetchPricing';
import { defaultAppConfig } from './appConfigDefaults';
import type { AuthProvider } from '@/schemas/api';

export interface VersionInfo {
  current: string;
  latest?: string;
  latestUrl?: string;
  updateAvailable: boolean;
  updateSeverity?: 'available' | 'recommended';
  updateCheckDisabled: boolean;
  updateCheckFailed: boolean;
}

export interface AppConfig {
  sharesEnabled: boolean;
  saasFooterEnabled: boolean;
  orgAnalyticsEnabled: boolean;
  passwordAuthEnabled: boolean;
  smartRecapEnabled: boolean;
  supportEmail: string;
  version: VersionInfo;
  /** Enabled login providers (password first), from GET /auth/config. */
  authProviders: AuthProvider[];
  /**
   * False until /auth/config has resolved (or its retries are exhausted).
   * Gate on it wherever the defaults (features off, no providers) would
   * cause a wrong redirect or a flash, e.g. LoginPage.
   */
  loaded: boolean;
}

const AppConfigContext = createContext<AppConfig>(defaultAppConfig);

interface AppConfigProviderProps {
  children: ReactNode;
}

export function AppConfigProvider({ children }: AppConfigProviderProps) {
  const [config, setConfig] = useState<AppConfig>(defaultAppConfig);

  useEffect(() => {
    fetchConfigWithRetry().then(setConfig);
    // Install the model price table from our backend, concurrently. Not gated:
    // cost UI renders well after this resolves (CF-515).
    void fetchPricing();
  }, []);

  return (
    <AppConfigContext.Provider value={config}>
      {children}
    </AppConfigContext.Provider>
  );
}

export { AppConfigContext };
