import { useQuery } from '@tanstack/react-query';
import { adminAPI, apiErrorMessage } from '@/services/api';
import { formatRelativeTime } from '@/utils';
import { providerLabel } from '@/utils/providers';
import QueryStatus from '@/components/QueryStatus';
import type { UnpricedModelsResponse } from '@/schemas/api';
import styles from './AdminUnpricedModelsPage.module.css';

export interface AdminUnpricedModelsPageContentProps {
  data: UnpricedModelsResponse | null;
  isLoading: boolean;
  error: string | null;
  onRetry?: () => void;
}

export function AdminUnpricedModelsPageContent({
  data,
  isLoading,
  error,
  onRetry,
}: AdminUnpricedModelsPageContentProps) {
  const rows = data?.models ?? [];

  return (
    <div>
      <div className={styles.card}>
        <h3>Unpriced Models</h3>
        <p className={styles.description}>
          Model families seen in stored session data whose family is absent from the active
          pricing table (<code>pricing.json</code>). These cost out at $0 until priced, and emit a
          backend <code>unknown model for pricing</code> warning. Add the family to pricing, then
          invalidate the affected cards to true-up cost. <strong>Last seen</strong> is the most
          recent analytics recompute time (a proxy, not a true ingestion time).
        </p>

        <QueryStatus
          isLoading={isLoading}
          error={error}
          retry={onRetry}
          isEmpty={rows.length === 0}
          empty={
            <div className={styles.status}>
              No unpriced models. Every model family in session data is priced.
            </div>
          }
        >
          <div className={styles.tableWrapper}>
            <table className={styles.table}>
              <thead>
                <tr>
                  <th>Provider</th>
                  <th>Family</th>
                  <th>Sessions</th>
                  <th>Last seen</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((row) => (
                  <tr key={`${row.provider}\u0000${row.family}`}>
                    <td>{providerLabel(row.provider)}</td>
                    <td>
                      <code className={styles.family}>{row.family}</code>
                    </td>
                    <td>{row.session_count.toLocaleString()}</td>
                    <td className={styles.timestamp}>{formatRelativeTime(row.last_seen)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </QueryStatus>
      </div>
    </div>
  );
}

function errorMessage(error: unknown): string | null {
  if (!error) {
    return null;
  }
  return apiErrorMessage(error, 'Failed to load unpriced models.');
}

function AdminUnpricedModelsPage() {
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ['admin', 'unpriced-models'],
    queryFn: () => adminAPI.getUnpricedModels(),
  });

  return (
    <AdminUnpricedModelsPageContent
      data={data ?? null}
      isLoading={isLoading}
      error={errorMessage(error)}
      onRetry={() => void refetch()}
    />
  );
}

export default AdminUnpricedModelsPage;
