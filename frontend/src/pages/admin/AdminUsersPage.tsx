import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { adminAPI } from '@/services/api';
import { useAppConfig } from '@/hooks/useAppConfig';
import { useAuth } from '@/hooks/useAuth';
import { useFeedback, useFeedbackMutation, type Feedback } from '@/hooks/useFeedback';
import { formatRelativeTime } from '@/utils';
import type { AdminUserListResponse } from '@/schemas/api';
import Button from '@/components/Button';
import Alert from '@/components/Alert';
import ConfirmDialog from '@/components/ConfirmDialog';
import FormField from '@/components/FormField';
import QueryStatus from '@/components/QueryStatus';
import styles from './AdminUsersPage.module.css';

type ConfirmActionType = 'deactivate' | 'activate' | 'delete' | 'revoke-admin-self';

interface ConfirmAction {
  type: ConfirmActionType;
  userId: number;
  userEmail: string;
}

// kyrr: destructive user actions require the admin to re-type the target email; the
// server verifies the echo before mutating. Activate and self-revoke don't (the
// former is non-destructive, the latter is the user's own account).
function requiresEmailEcho(type: ConfirmActionType): boolean {
  return type === 'deactivate' || type === 'delete';
}

const CONFIRM_LABELS: Record<ConfirmActionType, { title: string; button: string; variant: 'primary' | 'danger' }> = {
  activate: { title: 'Activate User', button: 'Activate', variant: 'primary' },
  deactivate: { title: 'Deactivate User', button: 'Deactivate', variant: 'primary' },
  delete: { title: 'Delete User', button: 'Delete', variant: 'danger' },
  // 5k4v D-S3: removing your OWN admin access is a soft confirm (never blocked).
  'revoke-admin-self': { title: 'Remove your admin access', button: 'Remove admin', variant: 'danger' },
};

type AdminUser = AdminUserListResponse['users'][number];

export interface AdminUsersPageContentProps {
  data: AdminUserListResponse | null;
  isLoading: boolean;
  error: unknown;
  onRetry: () => void;
  feedback: Feedback | null;
  onFeedbackClose: () => void;
  passwordAuthEnabled: boolean;
  /** Email of the signed-in admin, for self-revoke detection (the /me User has no id). */
  currentUserEmail: string | null;
  /** Resolves when the user was created (the form then resets); rejects on failure. */
  onCreate: (input: { email: string; password: string }) => Promise<unknown>;
  isCreating: boolean;
  onGrantAdmin: (id: number) => void;
  onRevokeAdmin: (id: number) => void;
  onActivate: (id: number) => void;
  /** `confirm` is the typed email echo the server verifies (kyrr). */
  onDeactivate: (id: number, confirm: string) => void;
  onDelete: (id: number, confirm: string) => void;
}

export function AdminUsersPageContent({
  data,
  isLoading,
  error,
  onRetry,
  feedback,
  onFeedbackClose,
  passwordAuthEnabled,
  currentUserEmail,
  onCreate,
  isCreating,
  onGrantAdmin,
  onRevokeAdmin,
  onActivate,
  onDeactivate,
  onDelete,
}: AdminUsersPageContentProps) {
  const [showCreateForm, setShowCreateForm] = useState(false);
  const [newEmail, setNewEmail] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmAction, setConfirmAction] = useState<ConfirmAction | null>(null);

  function requestConfirm(type: ConfirmActionType, user: AdminUser): void {
    setConfirmAction({ type, userId: user.id, userEmail: user.email });
  }

  // The dialog closes as soon as the admin confirms; the outcome shows in the
  // feedback Alert. `typed` is the email echo for destructive actions (kyrr).
  function handleConfirm(typed: string): void {
    if (!confirmAction) return;
    const { type, userId } = confirmAction;
    switch (type) {
      case 'deactivate':
        onDeactivate(userId, typed);
        break;
      case 'activate':
        onActivate(userId);
        break;
      case 'delete':
        onDelete(userId, typed);
        break;
      case 'revoke-admin-self':
        onRevokeAdmin(userId);
        break;
    }
    setConfirmAction(null);
  }

  // Toggle the is_admin column. Revoking your OWN access goes through a soft
  // confirm (D-S3); every other grant/revoke applies immediately.
  function handleToggleAdmin(user: AdminUser): void {
    if (!user.is_admin) {
      onGrantAdmin(user.id);
      return;
    }
    // Self-detection by email (the /me User shape doesn't carry id); email is unique.
    if (currentUserEmail === user.email) {
      requestConfirm('revoke-admin-self', user);
      return;
    }
    onRevokeAdmin(user.id);
  }

  function resetCreateForm(): void {
    setShowCreateForm(false);
    setNewEmail('');
    setNewPassword('');
  }

  function handleCreateSubmit(): void {
    if (!newEmail.trim() || !newPassword.trim()) return;
    // A failure is reported through feedback; keep the form for a retry.
    onCreate({ email: newEmail.trim(), password: newPassword }).then(resetCreateForm, () => {});
  }

  const users = data?.users ?? [];
  const totals = data?.totals;
  const confirmLabels = confirmAction ? CONFIRM_LABELS[confirmAction.type] : null;

  return (
    <div>
      {feedback && (
        <Alert variant={feedback.type} onClose={onFeedbackClose}>
          {feedback.message}
        </Alert>
      )}

      {totals && (
        <div className={styles.summaryCards}>
          <div className={styles.summaryCard}>
            <div className={styles.summaryValue}>{totals.total_sessions}</div>
            <div className={styles.summaryLabel}>Total Sessions</div>
          </div>
          <div className={styles.summaryCard}>
            <div className={styles.summaryValue}>{totals.non_empty_sessions}</div>
            <div className={styles.summaryLabel}>Non-Empty Sessions</div>
          </div>
          <div className={styles.summaryCard}>
            <div className={styles.summaryValue}>{totals.sessions_with_cache}</div>
            <div className={styles.summaryLabel}>Sessions w/ Cache</div>
          </div>
          <div className={styles.summaryCard}>
            <div className={styles.summaryValue}>{totals.computations_this_month}</div>
            <div className={styles.summaryLabel}>Computations (Month)</div>
          </div>
        </div>
      )}

      {passwordAuthEnabled && (
        <div className={styles.createSection}>
          {!showCreateForm ? (
            <Button variant="primary" onClick={() => setShowCreateForm(true)}>
              + Create User
            </Button>
          ) : (
            <div className={styles.createForm}>
              <h3>Create New User</h3>
              <FormField label="Email" required>
                <input
                  type="email"
                  placeholder="user@example.com"
                  value={newEmail}
                  onChange={(e) => setNewEmail(e.target.value)}
                  className={styles.input}
                  disabled={isCreating}
                />
              </FormField>
              <FormField label="Password" required>
                <input
                  type="password"
                  placeholder="Password"
                  value={newPassword}
                  onChange={(e) => setNewPassword(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      handleCreateSubmit();
                    }
                  }}
                  className={styles.input}
                  disabled={isCreating}
                />
              </FormField>
              <div className={styles.formActions}>
                <Button variant="primary" onClick={handleCreateSubmit} disabled={isCreating}>
                  {isCreating ? 'Creating...' : 'Create'}
                </Button>
                <Button variant="secondary" onClick={resetCreateForm} disabled={isCreating}>
                  Cancel
                </Button>
              </div>
            </div>
          )}
        </div>
      )}

      <div className={styles.card}>
        <QueryStatus
          isLoading={isLoading}
          error={error}
          errorFallback="Failed to load users."
          retry={onRetry}
          skeleton={{ variant: 'list', count: 5 }}
          isEmpty={users.length === 0}
          empty={<p className={styles.empty}>No users found.</p>}
        >
          <div className={styles.tableWrapper}>
            <table className={styles.table}>
              <thead>
                <tr>
                  <th>Email</th>
                  <th>Name</th>
                  <th>Status</th>
                  <th>Sessions</th>
                  <th>Recap Cache</th>
                  <th>Recaps/Month</th>
                  <th>Last API Key</th>
                  <th>Last Login</th>
                  <th>Created</th>
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                {users.map((user) => (
                  <tr key={user.id}>
                    <td className={styles.emailCell}>{user.email}</td>
                    <td>{user.name || '\u2014'}</td>
                    <td>
                      <span className={`${styles.statusChip} ${styles[`status_${user.status}`] || ''}`}>
                        {user.status}
                      </span>
                    </td>
                    <td>{user.session_count}</td>
                    <td>{user.recap_cache_count}</td>
                    <td>{user.recaps_this_month}</td>
                    <td className={styles.timestamp}>
                      {user.last_api_key_used ? formatRelativeTime(user.last_api_key_used) : '\u2014'}
                    </td>
                    <td className={styles.timestamp}>
                      {user.last_logged_in ? formatRelativeTime(user.last_logged_in) : '\u2014'}
                    </td>
                    <td className={styles.timestamp}>{formatRelativeTime(user.created_at)}</td>
                    <td>
                      <div className={styles.actions}>
                        {user.is_super_admin ? (
                          <span className={styles.adminBadge} title="Admin via SUPER_ADMIN_EMAILS (set in the environment)">
                            Admin · env
                          </span>
                        ) : (
                          <Button
                            size="sm"
                            variant={user.is_admin ? 'secondary' : 'primary'}
                            onClick={() => handleToggleAdmin(user)}
                          >
                            {user.is_admin ? 'Revoke admin' : 'Make admin'}
                          </Button>
                        )}
                        {user.status === 'active' ? (
                          <Button
                            size="sm"
                            variant="secondary"
                            onClick={() => requestConfirm('deactivate', user)}
                          >
                            Deactivate
                          </Button>
                        ) : (
                          <Button
                            size="sm"
                            variant="primary"
                            onClick={() => requestConfirm('activate', user)}
                          >
                            Activate
                          </Button>
                        )}
                        <Button
                          size="sm"
                          variant="danger"
                          onClick={() => requestConfirm('delete', user)}
                        >
                          Delete
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </QueryStatus>
      </div>

      <ConfirmDialog
        isOpen={confirmAction !== null}
        title={confirmLabels?.title ?? ''}
        confirmLabel={confirmLabels?.button ?? ''}
        confirmVariant={confirmLabels?.variant}
        onConfirm={handleConfirm}
        onCancel={() => setConfirmAction(null)}
        requireText={
          confirmAction && requiresEmailEcho(confirmAction.type)
            ? {
                value: confirmAction.userEmail,
                label: `Type ${confirmAction.userEmail} to confirm`,
                // Mirrors the server compare: trim + case-insensitive.
                caseInsensitive: true,
              }
            : undefined
        }
      >
        {confirmAction?.type === 'revoke-admin-self' ? (
          <p>
            You&rsquo;re about to remove <strong>your own</strong> admin access and may lose
            access to this page. You can be re-granted by another admin, or via
            <code> SUPER_ADMIN_EMAILS</code>.
          </p>
        ) : (
          confirmAction && (
            <p>
              Are you sure you want to {confirmAction.type}{' '}
              <strong>{confirmAction.userEmail}</strong>?
              {confirmAction.type === 'delete' && ' This action cannot be undone.'}
            </p>
          )
        )}
      </ConfirmDialog>
    </div>
  );
}

const USERS_QUERY_KEY = ['admin', 'users'];

function AdminUsersPage() {
  const { passwordAuthEnabled } = useAppConfig();
  const { user: currentUser } = useAuth();
  const fb = useFeedback();

  const { data, isLoading, error, refetch } = useQuery({
    queryKey: USERS_QUERY_KEY,
    queryFn: adminAPI.listUsers,
  });

  const invalidate = [USERS_QUERY_KEY];
  const createMutation = useFeedbackMutation(fb, {
    mutationFn: adminAPI.createUser,
    success: (r) => `User ${r.email} created successfully.`,
    failure: 'Failed to create user.',
    invalidate,
  });
  const deactivateMutation = useFeedbackMutation(fb, {
    mutationFn: ({ id, confirm }: { id: number; confirm: string }) => adminAPI.deactivateUser(id, confirm),
    success: 'User deactivated.',
    failure: 'Failed to deactivate user.',
    invalidate,
  });
  const activateMutation = useFeedbackMutation(fb, {
    mutationFn: adminAPI.activateUser,
    success: 'User activated.',
    failure: 'Failed to activate user.',
    invalidate,
  });
  const deleteMutation = useFeedbackMutation(fb, {
    mutationFn: ({ id, confirm }: { id: number; confirm: string }) => adminAPI.deleteUser(id, confirm),
    success: 'User deleted.',
    failure: 'Failed to delete user.',
    invalidate,
  });
  const grantAdminMutation = useFeedbackMutation(fb, {
    mutationFn: adminAPI.grantAdmin,
    success: 'User granted admin.',
    failure: 'Failed to grant admin.',
    invalidate,
  });
  const revokeAdminMutation = useFeedbackMutation(fb, {
    mutationFn: adminAPI.revokeAdmin,
    success: 'Admin access revoked.',
    failure: 'Failed to revoke admin.',
    // Self-revoke loses access to this very page on next gate; refresh /me too.
    invalidate: [USERS_QUERY_KEY, ['auth', 'me']],
  });

  return (
    <AdminUsersPageContent
      data={data ?? null}
      isLoading={isLoading}
      error={error}
      onRetry={() => void refetch()}
      feedback={fb.feedback}
      onFeedbackClose={fb.clear}
      passwordAuthEnabled={passwordAuthEnabled}
      currentUserEmail={currentUser?.email ?? null}
      onCreate={createMutation.mutateAsync}
      isCreating={createMutation.isPending}
      onGrantAdmin={grantAdminMutation.mutate}
      onRevokeAdmin={revokeAdminMutation.mutate}
      onActivate={activateMutation.mutate}
      onDeactivate={(id, confirm) => deactivateMutation.mutate({ id, confirm })}
      onDelete={(id, confirm) => deleteMutation.mutate({ id, confirm })}
    />
  );
}

export default AdminUsersPage;
