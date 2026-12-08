import { useState, useCallback } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { SessionShare } from '@/types';
import { sessionsAPI } from '@/services/api';
import { STALE } from '@/queryClient';
import { shareFormSchema, emailSchema, validateForm } from '@/schemas/validation';
import type { ShareFormData } from '@/schemas/validation';

const NO_SHARES: SessionShare[] = [];

interface UseShareDialogOptions {
  sessionId: string;
  userEmail?: string;
  /** Fetch the session's shares only while true (the dialog is open). */
  enabled: boolean;
  onShareCreated?: (shareUrl: string) => void;
}

interface UseShareDialogReturn {
  // Form state
  isPublic: boolean;
  setIsPublic: (isPublic: boolean) => void;
  recipients: string[];
  newEmail: string;
  setNewEmail: (email: string) => void;
  expiresInDays: number | null;
  setExpiresInDays: (days: number | null) => void;

  // Share state
  createdShareURL: string;
  shares: SessionShare[];

  // Loading/error state
  loading: boolean;
  loadingShares: boolean;
  error: string;
  validationErrors: Record<string, string[]> | undefined;

  // Actions
  addEmail: () => void;
  removeEmail: (email: string) => void;
  createShare: () => Promise<void>;
  revokeShare: (shareId: number) => Promise<void>;
  resetForm: () => void;
}

/**
 * Share dialog form state plus the session's shares (React Query, key
 * `['shares', 'session', id]`, refetched each time `enabled` turns on).
 * Creating or revoking a share invalidates every `['shares']` list.
 */
export function useShareDialog({
  sessionId,
  userEmail,
  enabled,
  onShareCreated,
}: UseShareDialogOptions): UseShareDialogReturn {
  const queryClient = useQueryClient();
  const sharesQuery = useQuery({
    queryKey: ['shares', 'session', sessionId],
    queryFn: () => sessionsAPI.getShares(sessionId),
    enabled,
    staleTime: STALE.ALWAYS,
  });

  // Form state
  const [isPublic, setIsPublic] = useState<boolean>(true);
  const [recipients, setRecipients] = useState<string[]>([]);
  const [newEmail, setNewEmail] = useState('');
  const [expiresInDays, setExpiresInDays] = useState<number | null>(7);

  const [createdShareURL, setCreatedShareURL] = useState('');

  // Loading/error state. `error` is the form/action error; a failed shares
  // load shows only when there is none.
  const [loading, setLoading] = useState(false);
  const [formError, setFormError] = useState('');
  const error = formError || (sharesQuery.isError ? 'Failed to load existing shares' : '');
  const [validationErrors, setValidationErrors] = useState<Record<string, string[]>>();

  const resetForm = useCallback(() => {
    setIsPublic(true);
    setRecipients([]);
    setNewEmail('');
    setExpiresInDays(7);
    setCreatedShareURL('');
    setFormError('');
    setValidationErrors(undefined);
  }, []);

  const refreshShares = useCallback(
    () => queryClient.invalidateQueries({ queryKey: ['shares'] }),
    [queryClient],
  );

  const addEmail = useCallback(() => {
    const email = newEmail.trim().toLowerCase();

    if (!email) return;

    // Validate email with Zod
    const result = emailSchema.safeParse(email);
    if (!result.success) {
      setFormError(result.error.issues[0]?.message ?? 'Invalid email');
      return;
    }

    // Prevent self-invite
    if (userEmail && email === userEmail.toLowerCase()) {
      setFormError('You cannot invite yourself');
      return;
    }

    if (recipients.some((e) => e.toLowerCase() === email)) {
      setFormError('Email already added');
      return;
    }

    setRecipients((prev) => [...prev, email]);
    setNewEmail('');
    setFormError('');
    setValidationErrors(undefined);
  }, [newEmail, userEmail, recipients]);

  const removeEmail = useCallback((email: string) => {
    setRecipients((prev) => prev.filter((e) => e !== email));
  }, []);

  const createShare = useCallback(async () => {
    setLoading(true);
    setFormError('');
    setValidationErrors(undefined);

    // Validate form data with Zod
    const formData: ShareFormData = {
      is_public: isPublic,
      recipients: isPublic ? [] : recipients,
      expires_in_days: expiresInDays,
    };

    const validation = validateForm(shareFormSchema, formData);

    if (!validation.success) {
      setValidationErrors(validation.errors);
      setLoading(false);
      return;
    }

    try {
      const result = await sessionsAPI.createShare(sessionId, validation.data);
      setCreatedShareURL(result.share_url);
      onShareCreated?.(result.share_url);
      await refreshShares();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : 'Failed to create share');
    } finally {
      setLoading(false);
    }
  }, [sessionId, isPublic, recipients, expiresInDays, refreshShares, onShareCreated]);

  const revokeShare = useCallback(
    async (shareId: number) => {
      if (!confirm('Are you sure you want to revoke this share?')) {
        return;
      }

      setFormError('');
      try {
        await sessionsAPI.revokeShare(shareId);
        await refreshShares();
      } catch (err) {
        setFormError(err instanceof Error ? err.message : 'Failed to revoke share');
      }
    },
    [refreshShares]
  );

  return {
    // Form state
    isPublic,
    setIsPublic,
    recipients,
    newEmail,
    setNewEmail,
    expiresInDays,
    setExpiresInDays,

    // Share state
    createdShareURL,
    shares: sharesQuery.data ?? NO_SHARES,

    // Loading/error state
    loading,
    loadingShares: sharesQuery.isLoading,
    error,
    validationErrors,

    // Actions
    addEmail,
    removeEmail,
    createShare,
    revokeShare,
    resetForm,
  };
}
