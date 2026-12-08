import { useState } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { adminAPI, APIError, apiErrorMessage } from '@/services/api';
import { formatRelativeTime } from '@/utils';
import { PROVIDER_VALUES, providerLabel } from '@/utils/providers';
import Button from '@/components/Button';
import Alert from '@/components/Alert';
import ConfirmDialog from '@/components/ConfirmDialog';
import QueryStatus from '@/components/QueryStatus';
import { useFeedback, type Feedback } from '@/hooks/useFeedback';
import {
  InvalidateCardsResponseSchema,
  type InvalidateCardsResponse,
  type CardInvalidationsListResponse,
} from '@/schemas/api';
import { buildInvalidateCardsRequest, SESSION_TITLE_TARGET } from './invalidateCardsRequest';
import styles from './AdminCardInvalidationsPage.module.css';

// partialFailureFrom extracts the structured partial-failure body from an APIError
// (500 response shaped like InvalidateCardsResponse).
function partialFailureFrom(err: unknown): InvalidateCardsResponse | null {
  if (!(err instanceof APIError)) return null;
  const parsed = InvalidateCardsResponseSchema.safeParse(err.data);
  return parsed.success ? parsed.data : null;
}

function TargetLabel({ name }: { name: string }) {
  if (name === SESSION_TITLE_TARGET) {
    return (
      <span>
        Session title: re-derive missing Codex titles / strip Cursor <code>&lt;user_query&gt;</code> tags
      </span>
    );
  }
  return <code>{name}</code>;
}

export interface AdminCardInvalidationsPageContentProps {
  /** Invalidation targets served by the backend (GET /admin/cards/types). */
  cardTypes: string[];
  startDate: string;
  endDate: string;
  selectedCards: Set<string>;
  /** Canonical providers to scope to; empty means all providers. */
  selectedProviders: Set<string>;
  reason: string;
  preview: InvalidateCardsResponse | null;

  onStartDateChange: (v: string) => void;
  onEndDateChange: (v: string) => void;
  onToggleCard: (card: string) => void;
  onToggleProvider: (provider: string) => void;
  onReasonChange: (v: string) => void;

  onPreview: () => void;
  isPreviewing: boolean;

  onExecuteClick: () => void;
  showConfirmModal: boolean;
  onConfirmClose: () => void;
  /** kyrr: receives the typed affected-session count, which the server re-checks. */
  onConfirmExecute: (confirm: string) => void;
  isExecuting: boolean;

  feedback: Feedback | null;
  onFeedbackClose: () => void;

  history: CardInvalidationsListResponse | null;
  historyLoading: boolean;
  historyError: unknown;
  onHistoryRetry: () => void;
}

export function AdminCardInvalidationsPageContent({
  cardTypes,
  startDate,
  endDate,
  selectedCards,
  selectedProviders,
  reason,
  preview,
  onStartDateChange,
  onEndDateChange,
  onToggleCard,
  onToggleProvider,
  onReasonChange,
  onPreview,
  isPreviewing,
  onExecuteClick,
  showConfirmModal,
  onConfirmClose,
  onConfirmExecute,
  isExecuting,
  feedback,
  onFeedbackClose,
  history,
  historyLoading,
  historyError,
  onHistoryRetry,
}: AdminCardInvalidationsPageContentProps) {
  const canPreview = startDate.trim() !== '' && selectedCards.size > 0 && reason.trim() !== '';
  const canExecute = canPreview && preview !== null;

  return (
    <div>
      {feedback && (
        <Alert variant={feedback.type} onClose={onFeedbackClose}>
          {feedback.message}
        </Alert>
      )}

      <div className={styles.card}>
        <h3>Invalidate Cards &amp; Session Titles</h3>
        <p className={styles.description}>
          Deletes <code>session_card_*</code> rows for sessions in the selected window.
          The worker will recompute them with current logic/pricing on the next tick.
          Typical use: true-up cost after a pricing update.
        </p>

        <div className={styles.formRow}>
          <label className={styles.label}>
            Start (UTC) <span className={styles.required}>*</span>
            <input
              type="datetime-local"
              className={styles.input}
              value={startDate}
              onChange={(e) => onStartDateChange(e.target.value)}
            />
          </label>
          <label className={styles.label}>
            End (UTC, optional)
            <input
              type="datetime-local"
              className={styles.input}
              value={endDate}
              onChange={(e) => onEndDateChange(e.target.value)}
            />
          </label>
        </div>

        <fieldset className={styles.cardTypesGroup}>
          <legend className={styles.legend}>
            Targets <span className={styles.required}>*</span>
          </legend>
          {cardTypes.length === 0 ? (
            // Empty while the GET /admin/cards/types fetch is loading or failed;
            // with no checkboxes nothing is selectable, so the form stays disabled.
            <p className={styles.cardTypesEmpty}>Card types unavailable.</p>
          ) : (
            cardTypes.map((name) => (
              <label key={name} className={styles.checkboxLabel}>
                <input
                  type="checkbox"
                  checked={selectedCards.has(name)}
                  onChange={() => onToggleCard(name)}
                />
                <TargetLabel name={name} />
              </label>
            ))
          )}
          {cardTypes.includes(SESSION_TITLE_TARGET) && (
            <p className={styles.description}>
              Session title recompute runs in the background worker and only repairs Codex sessions
              with no title and Cursor titles wrapped in <code>&lt;user_query&gt;</code>. It does not
              recompute cards; select card types for that.
            </p>
          )}
        </fieldset>

        <fieldset className={styles.cardTypesGroup}>
          <legend className={styles.legend}>Providers</legend>
          {PROVIDER_VALUES.map((p) => (
            <label key={p} className={styles.checkboxLabel}>
              <input
                type="checkbox"
                checked={selectedProviders.has(p)}
                onChange={() => onToggleProvider(p)}
              />
              {providerLabel(p)}
            </label>
          ))}
          <p className={styles.description}>None selected means all providers.</p>
        </fieldset>

        <label className={styles.label}>
          Reason <span className={styles.required}>*</span>
          <textarea
            className={styles.textarea}
            value={reason}
            onChange={(e) => onReasonChange(e.target.value)}
            maxLength={500}
            placeholder="e.g. Opus 4.7 pricing backfill"
          />
          <span className={styles.charCount}>{reason.length} / 500</span>
        </label>

        <div className={styles.actions}>
          <Button variant="secondary" onClick={onPreview} disabled={!canPreview || isPreviewing}>
            {isPreviewing ? 'Previewing...' : 'Preview'}
          </Button>
          <Button variant="danger" onClick={onExecuteClick} disabled={!canExecute || isExecuting}>
            {isExecuting ? 'Executing...' : 'Execute'}
          </Button>
        </div>

        {preview && (
          <div className={styles.previewBox}>
            <h4>Preview</h4>
            <div><strong>{preview.affected_sessions.toLocaleString()}</strong> sessions would be invalidated.</div>
            <ul className={styles.cardCounts}>
              {Object.entries(preview.affected_cards)
                .filter(([, n]) => n > 0)
                .map(([name, n]) => (
                  <li key={name}>
                    <code>{name}</code>: {n.toLocaleString()} {name === SESSION_TITLE_TARGET ? 'sessions' : 'rows'}
                  </li>
                ))}
            </ul>
            <div className={styles.correlationHint}>
              correlation_id: <code>{preview.correlation_id}</code>
            </div>
          </div>
        )}
      </div>

      <div className={styles.card}>
        <h3>Recent Invalidations</h3>
        <QueryStatus
          isLoading={historyLoading}
          error={historyError}
          errorFallback="Failed to load invalidation history."
          retry={onHistoryRetry}
          isEmpty={(history?.rows.length ?? 0) === 0}
          empty={<div className={styles.historyStatus}>No invalidations yet.</div>}
        >
          <div className={styles.tableWrapper}>
            <table className={styles.table}>
              <thead>
                <tr>
                  <th>When</th>
                  <th>Admin</th>
                  <th>Session</th>
                  <th>Card Types</th>
                  <th>Reason</th>
                  <th>Correlation</th>
                </tr>
              </thead>
              <tbody>
                {history?.rows.map((row) => (
                  <tr key={row.id}>
                    <td className={styles.timestamp}>{formatRelativeTime(row.invalidated_at)}</td>
                    <td>{row.admin_email || `#${row.admin_user_id}`}</td>
                    <td><code>{row.session_id.slice(0, 8)}</code></td>
                    <td>
                      {row.card_types.map((ct) => (
                        <code key={ct} className={styles.cardTypePill}>{ct}</code>
                      ))}
                    </td>
                    <td>{row.reason}</td>
                    <td><code>{row.correlation_id.slice(0, 8)}</code></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </QueryStatus>
      </div>

      {/* kyrr: the admin must echo the previewed affected-session count to execute. */}
      <ConfirmDialog
        isOpen={showConfirmModal}
        title="Execute invalidation?"
        confirmLabel="Confirm & Execute"
        busy={isExecuting}
        busyLabel="Executing..."
        onConfirm={onConfirmExecute}
        onCancel={onConfirmClose}
        confirmDisabled={preview === null}
        requireText={{
          value: String(preview?.affected_sessions ?? ''),
          label: `Type the affected-session count (${preview?.affected_sessions ?? '?'}) to confirm`,
          inputMode: 'numeric',
        }}
      >
        <p>
          This will invalidate{' '}
          <strong>{preview?.affected_sessions.toLocaleString() ?? '?'}</strong> sessions
          across <strong>{selectedCards.size}</strong> target(s): selected cards are DELETED and
          recomputed, session titles are queued for re-derivation. This action cannot be undone.
        </p>
      </ConfirmDialog>
    </div>
  );
}

const HISTORY_QUERY_KEY = ['admin', 'card-invalidations', 'history'];

function AdminCardInvalidationsPage() {
  const queryClient = useQueryClient();
  const [startDate, setStartDate] = useState('');
  const [endDate, setEndDate] = useState('');
  const [selectedCards, setSelectedCards] = useState<Set<string>>(new Set());
  const [selectedProviders, setSelectedProviders] = useState<Set<string>>(new Set());
  const [reason, setReason] = useState('');
  const [preview, setPreview] = useState<InvalidateCardsResponse | null>(null);
  const [showConfirmModal, setShowConfirmModal] = useState(false);
  const { feedback, show: showFeedback, clear: clearFeedback } = useFeedback();

  const {
    data: history,
    isLoading: historyLoading,
    error: historyError,
    refetch: refetchHistory,
  } = useQuery({
    queryKey: HISTORY_QUERY_KEY,
    queryFn: () => adminAPI.listCardInvalidations(),
  });

  // vd31: the target checkboxes are sourced from the backend
  // (analytics.AllInvalidationTargets) so they can't drift from a hardcoded list.
  const { data: cardTypesData } = useQuery({
    queryKey: ['admin', 'card-types'],
    queryFn: () => adminAPI.getCardTypes(),
  });
  // On loading/error this is empty → no checkboxes render → submit stays disabled.
  const cardTypes = cardTypesData?.card_types ?? [];

  // Any edit to the form drops the stale preview so the user can't execute
  // against counts that no longer reflect the current inputs.
  function setAndInvalidatePreview<T>(setter: (v: T) => void) {
    return (v: T) => {
      setter(v);
      setPreview(null);
    };
  }

  function toggleIn(setter: (update: (prev: Set<string>) => Set<string>) => void) {
    return (name: string) => {
      setter((prev) => {
        const next = new Set(prev);
        if (next.has(name)) {
          next.delete(name);
        } else {
          next.add(name);
        }
        return next;
      });
      setPreview(null);
    };
  }

  function buildRequest(dryRun: boolean, confirmInput = '') {
    return buildInvalidateCardsRequest({
      startDate,
      endDate,
      selectedCards,
      selectedProviders,
      reason,
      confirmInput,
      dryRun,
    });
  }

  // Preview and execute keep bespoke feedback (preview clears it; a partial
  // failure gets its own message), so they use plain useMutation + useFeedback.
  const previewMutation = useMutation({
    mutationFn: () => adminAPI.invalidateCards(buildRequest(true)),
    onSuccess: (resp) => {
      setPreview(resp);
      clearFeedback();
    },
    onError: (err) => {
      setPreview(null);
      showFeedback('error', apiErrorMessage(err, 'Failed to preview invalidation.'));
    },
  });

  const executeMutation = useMutation({
    mutationFn: (confirmInput: string) => adminAPI.invalidateCards(buildRequest(false, confirmInput)),
    onSuccess: (resp) => {
      setShowConfirmModal(false);
      showFeedback(
        'success',
        `Invalidated ${resp.affected_sessions.toLocaleString()} sessions. correlation_id: ${resp.correlation_id}`,
      );
      setPreview(null);
      queryClient.invalidateQueries({ queryKey: HISTORY_QUERY_KEY });
    },
    onError: (err) => {
      setShowConfirmModal(false);
      const partial = partialFailureFrom(err);
      if (partial) {
        showFeedback(
          'error',
          `Invalidation partial: ${partial.affected_sessions_executed ?? 0} / ${preview?.affected_sessions ?? partial.affected_sessions} sessions ` +
            `(${partial.completed_batches ?? 0} batches). Re-run to finish. correlation_id: ${partial.correlation_id}`,
        );
        queryClient.invalidateQueries({ queryKey: HISTORY_QUERY_KEY });
        return;
      }
      showFeedback('error', apiErrorMessage(err, 'Failed to execute invalidation.'));
    },
  });

  return (
    <AdminCardInvalidationsPageContent
      cardTypes={cardTypes}
      startDate={startDate}
      endDate={endDate}
      selectedCards={selectedCards}
      selectedProviders={selectedProviders}
      reason={reason}
      preview={preview}
      onStartDateChange={setAndInvalidatePreview(setStartDate)}
      onEndDateChange={setAndInvalidatePreview(setEndDate)}
      onToggleCard={toggleIn(setSelectedCards)}
      onToggleProvider={toggleIn(setSelectedProviders)}
      onReasonChange={setAndInvalidatePreview(setReason)}
      onPreview={() => previewMutation.mutate()}
      isPreviewing={previewMutation.isPending}
      onExecuteClick={() => setShowConfirmModal(true)}
      showConfirmModal={showConfirmModal}
      onConfirmClose={() => setShowConfirmModal(false)}
      onConfirmExecute={(confirm) => executeMutation.mutate(confirm)}
      isExecuting={executeMutation.isPending}
      feedback={feedback}
      onFeedbackClose={clearFeedback}
      history={history ?? null}
      historyLoading={historyLoading}
      historyError={historyError}
      onHistoryRetry={() => void refetchHistory()}
    />
  );
}

export default AdminCardInvalidationsPage;
