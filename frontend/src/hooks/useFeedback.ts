import { useCallback, useState } from 'react';
import { useMutation, useQueryClient, type QueryKey } from '@tanstack/react-query';
import { apiErrorMessage } from '@/services/api';

/** A dismissible status message shown above a page (rendered as an Alert). */
export interface Feedback {
  type: 'success' | 'error' | 'info';
  message: string;
}

interface FeedbackState {
  feedback: Feedback | null;
  show: (type: Feedback['type'], message: string) => void;
  clear: () => void;
}

/** Holds one page-level Feedback message. */
export function useFeedback(): FeedbackState {
  const [feedback, setFeedback] = useState<Feedback | null>(null);
  const show = useCallback((type: Feedback['type'], message: string) => setFeedback({ type, message }), []);
  const clear = useCallback(() => setFeedback(null), []);
  return { feedback, show, clear };
}

interface FeedbackMutationOptions<TData, TVars> {
  mutationFn: (vars: TVars) => Promise<TData>;
  /** Success message, fixed or built from the result. */
  success: string | ((data: TData, vars: TVars) => string);
  /** Error message when the error isn't an APIError (else its message is shown). */
  failure: string;
  /** Query keys to invalidate once the mutation settles (success or failure). */
  invalidate?: QueryKey[];
  onSuccess?: (data: TData, vars: TVars) => void;
  onSettled?: () => void;
}

/**
 * useMutation that reports its outcome through `fb.show`: the success message,
 * or `apiErrorMessage(err, failure)`; then invalidates `invalidate`.
 */
export function useFeedbackMutation<TData, TVars = void>(
  fb: Pick<FeedbackState, 'show'>,
  { mutationFn, success, failure, invalidate = [], onSuccess, onSettled }: FeedbackMutationOptions<TData, TVars>,
) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn,
    onSuccess: (data, vars) => {
      fb.show('success', typeof success === 'function' ? success(data, vars) : success);
      onSuccess?.(data, vars);
    },
    onError: (err) => fb.show('error', apiErrorMessage(err, failure)),
    onSettled: () => {
      for (const queryKey of invalidate) void queryClient.invalidateQueries({ queryKey });
      onSettled?.();
    },
  });
}
