import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { adminAPI } from '@/services/api';
import { useCopyToClipboard } from '@/hooks';
import { useFeedback, useFeedbackMutation, type Feedback } from '@/hooks/useFeedback';
import { formatRelativeTime } from '@/utils';
import { getProviderMetadataOrFallback, providerLabel } from '@/utils/providers';
import type { AdminSystemSharesResponse } from '@/schemas/api';
import Button from '@/components/Button';
import Alert from '@/components/Alert';
import FormField from '@/components/FormField';
import QueryStatus from '@/components/QueryStatus';
import styles from './AdminSystemSharesPage.module.css';

export interface AdminSystemSharesPageContentProps {
  data: AdminSystemSharesResponse | null;
  isLoading: boolean;
  error: unknown;
  onRetry: () => void;
  feedback: Feedback | null;
  onFeedbackClose: () => void;
  sessionId: string;
  onSessionIdChange: (v: string) => void;
  onCreate: () => void;
  isCreating: boolean;
  onCopy: (url: string) => void;
  copyMessage: string | null;
}

export function AdminSystemSharesPageContent({
  data,
  isLoading,
  error,
  onRetry,
  feedback,
  onFeedbackClose,
  sessionId,
  onSessionIdChange,
  onCreate,
  isCreating,
  onCopy,
  copyMessage,
}: AdminSystemSharesPageContentProps) {
  const shares = data?.shares ?? [];

  return (
    <div>
      {copyMessage && <Alert variant="success">{copyMessage}</Alert>}
      {feedback && (
        <Alert variant={feedback.type} onClose={onFeedbackClose}>
          {feedback.message}
        </Alert>
      )}

      <div className={styles.createSection}>
        <div className={styles.createForm}>
          <h3>Create System Share</h3>
          <FormField label="Session ID" required>
            <input
              type="text"
              placeholder="Session UUID"
              value={sessionId}
              onChange={(e) => onSessionIdChange(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  onCreate();
                }
              }}
              className={styles.input}
              disabled={isCreating}
            />
          </FormField>
          <div className={styles.formActions}>
            <Button variant="primary" onClick={onCreate} disabled={isCreating || !sessionId.trim()}>
              {isCreating ? 'Creating...' : 'Create Share'}
            </Button>
          </div>
        </div>
      </div>

      <div className={styles.card}>
        <QueryStatus
          isLoading={isLoading}
          error={error}
          errorFallback="Failed to load system shares."
          retry={onRetry}
          isEmpty={shares.length === 0}
          empty={<p className={styles.empty}>No system shares yet.</p>}
        >
          <div className={styles.tableWrapper}>
            <table className={styles.table}>
              <thead>
                <tr>
                  <th>Provider</th>
                  <th>Session ID</th>
                  <th>External ID</th>
                  <th>Share URL</th>
                  <th>Created</th>
                  <th>Last Accessed</th>
                  <th>Expires</th>
                </tr>
              </thead>
              <tbody>
                {shares.map((share) => {
                  const metadata = getProviderMetadataOrFallback(share.provider, 'neutral');
                  return (
                    <tr key={share.id}>
                      <td>
                        <span className={styles.providerCell}>
                          {metadata && <span className={styles.providerIcon}>{metadata.icon}</span>}
                          {providerLabel(share.provider)}
                        </span>
                      </td>
                      <td>
                        <code className={styles.code}>{share.session_id.substring(0, 8)}</code>
                      </td>
                      <td>
                        <code className={styles.code}>{share.external_id.substring(0, 8)}</code>
                      </td>
                      <td>
                        <div className={styles.urlCell}>
                          <span className={styles.urlText}>{share.share_url}</span>
                          <Button size="sm" onClick={() => onCopy(share.share_url)}>
                            Copy
                          </Button>
                        </div>
                      </td>
                      <td className={styles.timestamp}>{formatRelativeTime(share.created_at)}</td>
                      <td className={styles.timestamp}>
                        {share.last_accessed_at ? formatRelativeTime(share.last_accessed_at) : '\u2014'}
                      </td>
                      <td className={styles.timestamp}>
                        {share.expires_at ? formatRelativeTime(share.expires_at) : 'Never'}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </QueryStatus>
      </div>
    </div>
  );
}

const SHARES_QUERY_KEY = ['admin', 'system-shares'];

// Only routed when shares are enabled (adminTabs gates the tab on sharesEnabled).
function AdminSystemSharesPage() {
  const { copy, message: copyMessage } = useCopyToClipboard({ successMessage: 'Share URL copied!' });
  const [sessionId, setSessionId] = useState('');
  const fb = useFeedback();

  const { data, isLoading, error, refetch } = useQuery({
    queryKey: SHARES_QUERY_KEY,
    queryFn: adminAPI.listSystemShares,
  });

  const createMutation = useFeedbackMutation(fb, {
    mutationFn: adminAPI.createSystemShare,
    success: (r) => `System share created. URL: ${r.share_url}`,
    failure: 'Failed to create system share.',
    invalidate: [SHARES_QUERY_KEY],
    onSuccess: () => setSessionId(''),
  });

  const handleCreate = () => {
    if (!sessionId.trim()) return;
    createMutation.mutate({ session_id: sessionId.trim() });
  };

  return (
    <AdminSystemSharesPageContent
      data={data ?? null}
      isLoading={isLoading}
      error={error}
      onRetry={() => void refetch()}
      feedback={fb.feedback}
      onFeedbackClose={fb.clear}
      sessionId={sessionId}
      onSessionIdChange={setSessionId}
      onCreate={handleCreate}
      isCreating={createMutation.isPending}
      onCopy={copy}
      copyMessage={copyMessage}
    />
  );
}

export default AdminSystemSharesPage;
