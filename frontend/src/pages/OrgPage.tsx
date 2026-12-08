import { useMemo } from 'react';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useDocumentTitle, useOrgAnalytics, useURLFilters } from '@/hooks';
import type { URLFiltersConfig } from '@/hooks';
import { orgReposAPI } from '@/services/api';
import { STALE } from '@/queryClient';
import { getDefaultDateRange } from '@/utils';
import { PROVIDER_VALUES } from '@/utils/providers';
import PageHeader from '@/components/PageHeader';
import OrgFilters, { type OrgFiltersValue } from '@/components/org/OrgFilters';
import OrgTable from '@/components/org/OrgTable';
import Alert from '@/components/Alert';
import styles from './OrgPage.module.css';

const NO_REPOS: string[] = [];

function OrgPage() {
  useDocumentTitle('Organization');

  const config: URLFiltersConfig<OrgFiltersValue> = {
    dateRange: { type: 'dateRange', default: getDefaultDateRange(), paramName: { start: 'start', end: 'end' } },
    providers: { type: 'string[]', default: [], paramName: 'provider' },
    repos: { type: 'string[]', default: [], paramName: 'repo' },
    includeNoRepo: { type: 'boolean', default: true, paramName: 'includeNoRepo' },
  };

  const { filters, setAll } = useURLFilters<OrgFiltersValue>(config);

  const range = { startDate: filters.dateRange.startDate, endDate: filters.dateRange.endDate };
  const reposQuery = useQuery({
    queryKey: ['org', 'repos', range],
    queryFn: () => orgReposAPI.get(range),
    placeholderData: keepPreviousData,
    staleTime: STALE.ALWAYS,
  });
  const availableRepos = reposQuery.data?.repos ?? NO_REPOS;

  // The params are the query key: the URL filters alone drive the data.
  const { data, loading, error } = useOrgAnalytics({
    startDate: filters.dateRange.startDate,
    endDate: filters.dateRange.endDate,
    providers: filters.providers,
    repos: filters.repos,
    includeNoRepo: filters.includeNoRepo,
  });

  // Narrow the provider dropdown to providers with data in range once the
  // first response lands; before then, offer the full canonical list so the
  // dropdown is usable on initial paint.
  const availableProviders = useMemo<string[]>(() => {
    if (data && data.providers_present.length > 0) return data.providers_present;
    return [...PROVIDER_VALUES];
  }, [data]);

  const isInitialLoading = !data && !error && loading;
  const allEmpty = data !== null && data.users.every(u => u.session_count === 0);
  const showEmpty = !loading && allEmpty;
  // The table stays up (previous or cached data) while a refetch runs.
  const hasData = data !== null && data.users.length > 0 && !allEmpty;

  return (
    <div className={styles.pageWrapper}>
      <div className={styles.mainContent}>
        <PageHeader
          leftContent={<h1 className={styles.title}>Organization</h1>}
          actions={
            <OrgFilters
              availableProviders={availableProviders}
              availableRepos={availableRepos}
              value={filters}
              onChange={setAll}
            />
          }
        />

        <div className={styles.container}>
          {reposQuery.error && <Alert variant="error">{reposQuery.error.message}</Alert>}
          {error && <Alert variant="error">{error.message}</Alert>}

          {isInitialLoading && (
            <div className={styles.loading}>Loading organization analytics...</div>
          )}

          {showEmpty && (
            <div className={styles.emptyState}>
              <div className={styles.emptyStateTitle}>No session data available</div>
              <div className={styles.emptyStateText}>
                No session data available for this period. Sessions appear here once analytics have been computed.
              </div>
            </div>
          )}

          {hasData && (
            <>
              <div className={styles.caption}>
                Averages are per-session. Costs are estimates based on token usage.
              </div>
              <OrgTable users={data.users} />
            </>
          )}
        </div>
      </div>
    </div>
  );
}

export default OrgPage;
