import type { ReactNode } from 'react';
import { apiErrorMessage } from '@/services/api';
import LoadingSkeleton from './LoadingSkeleton';
import ErrorDisplay from './ErrorDisplay';

interface QueryStatusProps {
  isLoading: boolean;
  /** Falsy = no error. A string is shown as-is; anything else goes through apiErrorMessage. */
  error?: unknown;
  /** Message for a non-API error (default "Something went wrong."). */
  errorFallback?: string;
  /** Shows a "Try Again" button on error. */
  retry?: () => void;
  isEmpty?: boolean;
  /** Rendered instead of the children when isEmpty. */
  empty?: ReactNode;
  skeleton?: { variant?: 'text' | 'card' | 'list'; count?: number };
  children: ReactNode;
}

/**
 * The standard loading → error → empty → content switch for a query-backed
 * section: LoadingSkeleton, then ErrorDisplay (with retry), then `empty`.
 */
function QueryStatus({
  isLoading,
  error,
  errorFallback = 'Something went wrong.',
  retry,
  isEmpty = false,
  empty,
  skeleton,
  children,
}: QueryStatusProps) {
  if (isLoading) {
    return (
      <div role="status" aria-label="Loading">
        <LoadingSkeleton variant={skeleton?.variant ?? 'list'} count={skeleton?.count ?? 3} />
      </div>
    );
  }
  if (error) {
    const message = typeof error === 'string' ? error : apiErrorMessage(error, errorFallback);
    return <ErrorDisplay message={message} retry={retry} />;
  }
  if (isEmpty) {
    return <>{empty}</>;
  }
  return <>{children}</>;
}

export default QueryStatus;
