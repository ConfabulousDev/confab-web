import { useState, useMemo } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { keysAPI, APIError } from '@/services/api';
import { useDocumentTitle, useCopyToClipboard } from '@/hooks';
import { formatRelativeTime } from '@/utils';
import { createAPIKeySchema, validateForm, getFieldError } from '@/schemas/validation';
import type { CreateAPIKeyData } from '@/schemas/validation';
import PageHeader from '@/components/PageHeader';
import PageSidebar, { SidebarItem } from '@/components/PageSidebar';
import FormField from '@/components/FormField';
import LoadingSkeleton from '@/components/LoadingSkeleton';
import ErrorDisplay from '@/components/ErrorDisplay';
import Button from '@/components/Button';
import Alert from '@/components/Alert';
import ConfirmDialog from '@/components/ConfirmDialog';
import { KeyIcon, ActiveIcon, AlertCircleIcon, ClockIcon } from '@/components/icons';
import styles from './APIKeysPage.module.css';

function getCreateErrorContent(error: Error): React.ReactNode {
  if (error instanceof APIError && error.message.includes('limit')) {
    return (
      <>
        <strong>API Key Limit Reached</strong>
        <p>{error.message}</p>
      </>
    );
  }
  if (error instanceof APIError && error.message.includes('already exists')) {
    return (
      <>
        <strong>Duplicate Key Name</strong>
        <p>An API key with this name already exists. Please choose a different name.</p>
      </>
    );
  }
  return error.message || 'Failed to create key';
}

type FilterType = 'all' | 'active' | 'unused';

function APIKeysPage() {
  useDocumentTitle('API Keys');
  const queryClient = useQueryClient();
  const [newKeyName, setNewKeyName] = useState('');
  const [createdKey, setCreatedKey] = useState<{ key: string; name: string } | null>(null);
  const [showCreateForm, setShowCreateForm] = useState(false);
  const [validationErrors, setValidationErrors] = useState<Record<string, string[]>>();
  const { copy, copied } = useCopyToClipboard();
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [filter, setFilter] = useState<FilterType>('all');
  const [pendingDelete, setPendingDelete] = useState<{ id: number; name: string } | null>(null);

  // Fetch API keys
  const { data: keys = [], isLoading, error, refetch } = useQuery({
    queryKey: ['apiKeys'],
    queryFn: keysAPI.list,
  });

  // Filter counts
  const counts = useMemo(() => {
    const active = keys.filter((k) => k.last_used_at).length;
    const unused = keys.filter((k) => !k.last_used_at).length;
    return { all: keys.length, active, unused };
  }, [keys]);

  // Filtered keys
  const filteredKeys = useMemo(() => {
    switch (filter) {
      case 'active':
        return keys.filter((k) => k.last_used_at);
      case 'unused':
        return keys.filter((k) => !k.last_used_at);
      default:
        return keys;
    }
  }, [keys, filter]);

  // Create API key mutation
  const createMutation = useMutation({
    mutationFn: (name: string) => keysAPI.create(name),
    onSuccess: (result) => {
      setCreatedKey({ key: result.key, name: result.name });
      setNewKeyName('');
      setShowCreateForm(false);
      queryClient.invalidateQueries({ queryKey: ['apiKeys'] });
    },
  });

  // Delete API key mutation
  const deleteMutation = useMutation({
    mutationFn: (id: number) => keysAPI.delete(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['apiKeys'] });
    },
  });

  const createKey = async () => {
    setValidationErrors(undefined);

    // Validate form data with Zod
    const formData: CreateAPIKeyData = { name: newKeyName };
    const validation = validateForm(createAPIKeySchema, formData);

    if (!validation.success) {
      setValidationErrors(validation.errors);
      return;
    }

    createMutation.mutate(validation.data.name);
  };

  // The dialog closes on confirm; a failure shows in the delete error Alert.
  const confirmDelete = () => {
    if (!pendingDelete) return;
    deleteMutation.mutate(pendingDelete.id);
    setPendingDelete(null);
  };

  return (
    <div className={styles.pageWrapper}>
      <PageSidebar
        title="API Keys"
        collapsed={sidebarCollapsed}
        onToggleCollapse={() => setSidebarCollapsed(!sidebarCollapsed)}
      >
        <SidebarItem
          icon={KeyIcon}
          label="All Keys"
          count={counts.all}
          active={filter === 'all'}
          onClick={() => setFilter('all')}
          collapsed={sidebarCollapsed}
        />
        <SidebarItem
          icon={ActiveIcon}
          label="Recently Used"
          count={counts.active}
          active={filter === 'active'}
          onClick={() => setFilter('active')}
          collapsed={sidebarCollapsed}
          disabled={counts.active === 0}
        />
        <SidebarItem
          icon={<AlertCircleIcon size={16} />}
          label="Never Used"
          count={counts.unused}
          active={filter === 'unused'}
          onClick={() => setFilter('unused')}
          collapsed={sidebarCollapsed}
          disabled={counts.unused === 0}
        />
      </PageSidebar>

      <div className={`${styles.mainContent} ${sidebarCollapsed ? styles.sidebarCollapsed : ''}`}>
        <PageHeader
          title="API Keys"
          subtitle={`${filteredKeys.length} key${filteredKeys.length !== 1 ? 's' : ''}`}
          actions={
            !showCreateForm && (
              <Button variant="primary" onClick={() => setShowCreateForm(true)}>
                + Create New Key
              </Button>
            )
          }
        />

        <div className={styles.container}>
          {createdKey && (
            <Alert variant="success" onClose={() => setCreatedKey(null)}>
              <div className={styles.successContent}>
                <strong>API Key Created Successfully</strong>
                <p>Name: {createdKey.name}</p>
                <div className={styles.keyDisplay}>
                  <code>{createdKey.key}</code>
                  <Button size="sm" onClick={() => copy(createdKey.key)}>
                    {copied ? 'Copied!' : 'Copy'}
                  </Button>
                </div>
                <Alert variant="warning">
                  This is the only time you'll see this key. Save it securely!
                </Alert>
              </div>
            </Alert>
          )}

          {error && <ErrorDisplay message={error instanceof Error ? error.message : 'Failed to load API keys'} retry={refetch} />}
          {createMutation.error && (
            <Alert variant="error">
              {getCreateErrorContent(createMutation.error instanceof Error ? createMutation.error : new Error('Failed to create key'))}
            </Alert>
          )}
          {deleteMutation.error && <Alert variant="error">{deleteMutation.error instanceof Error ? deleteMutation.error.message : 'Failed to delete key'}</Alert>}

          {showCreateForm && (
            <div className={styles.createForm}>
              <h3>Create New API Key</h3>
              <FormField
                label="Key name"
                required
                error={getFieldError(validationErrors, 'name')}
              >
                <input
                  type="text"
                  placeholder="e.g., Production Server, My Laptop"
                  value={newKeyName}
                  onChange={(e) => {
                    setNewKeyName(e.target.value);
                    setValidationErrors(undefined);
                  }}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      createKey();
                    }
                  }}
                  className={styles.input}
                  disabled={createMutation.isPending}
                />
              </FormField>
              <div className={styles.formActions}>
                <Button
                  variant="primary"
                  onClick={createKey}
                  disabled={createMutation.isPending}
                >
                  {createMutation.isPending ? 'Creating...' : 'Create Key'}
                </Button>
                <Button
                  variant="secondary"
                  onClick={() => {
                    setShowCreateForm(false);
                    setValidationErrors(undefined);
                    setNewKeyName('');
                  }}
                  disabled={createMutation.isPending}
                >
                  Cancel
                </Button>
              </div>
            </div>
          )}

          <div className={styles.card}>
            {isLoading ? (
              <LoadingSkeleton variant="list" count={3} />
            ) : filteredKeys.length === 0 ? (
              <p className={styles.empty}>
                {filter === 'all'
                  ? 'No API keys yet. Create one to get started!'
                  : filter === 'active'
                    ? 'No recently used keys.'
                    : 'No unused keys.'}
              </p>
            ) : (
              <div className={styles.keysList}>
                {filteredKeys.map((key) => (
                  <div key={key.id} className={styles.keyItem}>
                    <div className={styles.keyIcon}>
                      {KeyIcon}
                    </div>
                    <div className={styles.keyInfo}>
                      <h3>{key.name}</h3>
                      <div className={styles.keyMeta}>
                        <span className={styles.metaItem}>
                          {ClockIcon}
                          Created {formatRelativeTime(key.created_at)}
                        </span>
                        <span className={styles.metaItem}>
                          {key.last_used_at ? (
                            <>Last used {formatRelativeTime(key.last_used_at)}</>
                          ) : (
                            <span className={styles.unused}>Never used</span>
                          )}
                        </span>
                      </div>
                    </div>
                    <Button
                      variant="danger"
                      size="sm"
                      onClick={() => setPendingDelete({ id: key.id, name: key.name })}
                    >
                      Delete
                    </Button>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      </div>

      <ConfirmDialog
        isOpen={pendingDelete !== null}
        title="Delete API key"
        confirmLabel="Delete"
        onConfirm={confirmDelete}
        onCancel={() => setPendingDelete(null)}
      >
        <p>
          Are you sure you want to delete <strong>{pendingDelete?.name}</strong>? This cannot be undone.
        </p>
      </ConfirmDialog>
    </div>
  );
}

export default APIKeysPage;
