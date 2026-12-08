import { authAPI } from '@/services/api';
import type { AppConfig } from './AppConfigContext';
import { defaultAppConfig, defaultVersionInfo } from './appConfigDefaults';

export async function fetchConfigWithRetry(): Promise<AppConfig> {
  const maxRetries = 3;
  const baseDelay = 1000; // 1s, 2s, 4s

  for (let attempt = 0; attempt < maxRetries; attempt++) {
    try {
      const { providers, features, version } = await authAPI.config();
      return {
        sharesEnabled: features?.shares_enabled ?? false,
        saasFooterEnabled: features?.saas_footer_enabled ?? false,
        orgAnalyticsEnabled: features?.org_analytics_enabled ?? false,
        passwordAuthEnabled: features?.password_auth_enabled ?? false,
        smartRecapEnabled: features?.smart_recap_enabled ?? false,
        supportEmail: features?.support_email ?? '',
        version: version
          ? {
              current: version.current ?? '',
              latest: version.latest,
              latestUrl: version.latest_url,
              updateAvailable: version.update_available ?? false,
              updateSeverity: version.update_severity,
              updateCheckDisabled: version.update_check_disabled ?? false,
              updateCheckFailed: version.update_check_failed ?? false,
            }
          : defaultVersionInfo,
        authProviders: providers,
        loaded: true,
      };
    } catch {
      if (attempt < maxRetries - 1) {
        await new Promise((resolve) => setTimeout(resolve, baseDelay * Math.pow(2, attempt)));
      }
    }
  }

  // All retries exhausted: SaaS features off, no login providers. Still
  // `loaded`, so gated UI (LoginPage) renders its fallback instead of nothing.
  return { ...defaultAppConfig, loaded: true };
}
