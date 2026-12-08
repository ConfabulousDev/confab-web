import { useState, useCallback, useEffect, Fragment } from 'react';
import { useDropdown } from '@/hooks';
import { useAnalyticsPolling } from '@/hooks/useAnalyticsPolling';
import { analyticsAPI, APIError, APIValidationError } from '@/services/api';
import { RelativeTime } from '@/components/RelativeTime';
import Alert from '@/components/Alert';
import { MoreVerticalIcon, GitHubIcon } from '@/components/icons';
import CardGrid from '@/components/CardGrid';
import type { SessionAnalytics, GitHubLink, AnalyticsCards } from '@/schemas/api';
import { getOrderedCards, isCardVisible, type CardRenderContext } from './cards';
import GitHubLinksCard from './GitHubLinksCard';
import { findAdapter } from '@/providers/registry';
import styles from './SessionSummaryPanel.module.css';

// Lookup maps for card grid layout classes
const SPAN_CLASSES: Record<string, string | undefined> = {
  full: styles.spanFull,
  '2': styles.span2,
  '3': styles.span3,
};
const SIZE_CLASSES: Record<string, string | undefined> = {
  compact: styles.sizeCompact,
  standard: styles.sizeStandard,
  tall: styles.sizeTall,
};

/**
 * cd3z: turn an opaque analytics-fetch failure into an actionable one-line
 * detail. The bare "Failed to load analytics" gave no clue why Cursor sessions
 * failed; this distinguishes the two real failure modes so future occurrences
 * are diagnosable from a screenshot:
 *   - APIValidationError — the 200 body did not match the Zod schema (a wire /
 *     schema drift); surface the failing fields.
 *   - APIError — a non-2xx HTTP response (e.g. 504 from a slow first-load smart
 *     recap, or a 5xx); surface the status code and backend message.
 *   - any other Error — surface its message (e.g. network/timeout).
 */
function describeAnalyticsError(error: Error): string {
  if (error instanceof APIValidationError) {
    return `Invalid analytics response: ${error.message}`;
  }
  if (error instanceof APIError) {
    return `HTTP ${error.status}: ${error.message}`;
  }
  return error.message;
}

interface SessionSummaryPanelProps {
  sessionId: string;
  isOwner: boolean;
  /** Session provider (e.g. "claude-code" | "codex"). Passed to every card
   *  (`CardProps.provider`) and selects the adapter's `unmeasuredSummaryNote`. */
  provider: string;
  /** For Storybook: pass analytics directly instead of fetching from API */
  initialAnalytics?: SessionAnalytics;
  /** For Storybook: pass GitHub links directly instead of fetching from API */
  initialGithubLinks?: GitHubLink[];
  /** Callback when a suggested title arrives from Smart Recap */
  onSuggestedTitleChange?: (title: string) => void;
}

function SessionSummaryPanel({ sessionId, isOwner, provider, initialAnalytics, initialGithubLinks, onSuggestedTitleChange }: SessionSummaryPanelProps) {
  // Use polling hook for live updates (disabled in Storybook mode)
  const { analytics: polledAnalytics, loading, error, forceRefetch } = useAnalyticsPolling(
    sessionId,
    initialAnalytics === undefined // Disable polling in Storybook mode
  );

  // Use initial analytics for Storybook, polled analytics for real usage
  const analytics = initialAnalytics ?? polledAnalytics;

  // State for revealing GitHub card - default to true if there are initial links
  const hasInitialLinks = (initialGithubLinks?.length ?? 0) > 0;
  const [showGitHubCard, setShowGitHubCard] = useState(hasInitialLinks);

  // State for Smart Recap regeneration
  const [isRegenerating, setIsRegenerating] = useState(false);
  const [regenerateError, setRegenerateError] = useState<string | null>(null);

  // Dropdown for actions menu
  const { isOpen, toggle, containerRef } = useDropdown<HTMLDivElement>();

  // Toggle GitHub card visibility
  const handleToggleGitHubCard = () => {
    setShowGitHubCard(!showGitHubCard);
    toggle();
  };

  // Auto-show card when links are fetched from API
  const handleHasLinksChange = useCallback((hasLinks: boolean) => {
    if (hasLinks) {
      setShowGitHubCard(true);
    }
  }, []);

  // Notify parent when suggested title arrives from analytics
  useEffect(() => {
    const title = analytics?.suggested_session_title;
    if (title && onSuggestedTitleChange) {
      onSuggestedTitleChange(title);
    }
  }, [analytics?.suggested_session_title, onSuggestedTitleChange]);

  // Handle Smart Recap regeneration (owner only)
  // Generation is synchronous - this call blocks until the LLM completes (~60-90s)
  const handleRegenerateSmartRecap = useCallback(async () => {
    if (isRegenerating || initialAnalytics !== undefined) return; // Disabled in Storybook mode
    setIsRegenerating(true);
    setRegenerateError(null); // Clear any previous error
    try {
      // Regeneration is synchronous - waits for LLM to complete
      await analyticsAPI.regenerateSmartRecap(sessionId);
      // Force a fresh fetch to get the newly generated card
      await forceRefetch();
    } catch (err) {
      if (err instanceof APIError) {
        if (err.status === 409) {
          // Generation already in progress - not an error to show user
          console.debug('Smart recap generation already in progress');
        } else if (err.status === 403) {
          // Quota exceeded
          setRegenerateError('Recap limit reached. This limit resets next month.');
        } else {
          console.error('Failed to regenerate smart recap:', err);
          setRegenerateError('Failed to regenerate recap. Please try again.');
        }
      } else {
        console.error('Failed to regenerate smart recap:', err);
        setRegenerateError('Failed to regenerate recap. Please try again.');
      }
    } finally {
      setIsRegenerating(false);
    }
  }, [sessionId, isRegenerating, initialAnalytics, forceRefetch]);

  // Get per-card errors for graceful degradation
  const cardErrors: Record<string, string> = analytics?.card_errors ?? {};

  // Get ordered cards from registry
  const orderedCards = getOrderedCards();

  // Render analytics cards using the registry
  const renderAnalyticsCards = () => {
    if (loading && !analytics) {
      return (
        <div className={styles.card}>
          <div className={styles.cardContent}>
            <div className={styles.loading}>
              <div className={styles.loadingSpinner} />
              <div className={styles.loadingTitle}>Loading analytics...</div>
              <div className={styles.loadingSubtitle}>
                First load includes generating Smart Recap with AI
              </div>
            </div>
          </div>
        </div>
      );
    }

    if (error && !analytics) {
      return (
        <div className={styles.card}>
          <div className={styles.cardContent}>
            <div className={styles.analyticsError}>Failed to load analytics</div>
            <div className={styles.analyticsErrorDetail}>{describeAnalyticsError(error)}</div>
          </div>
        </div>
      );
    }

    if (!analytics) {
      return (
        <div className={styles.card}>
          <div className={styles.cardContent}>
            <div className={styles.analyticsEmpty}>No analytics available</div>
          </div>
        </div>
      );
    }

    const cards: AnalyticsCards = analytics.cards ?? {};
    const ctx: CardRenderContext = {
      provider,
      cards,
      analytics,
      sessionId,
      isOwner,
      isRegenerating,
      onRefresh: handleRegenerateSmartRecap,
    };
    const unmeasuredNote = findAdapter(provider)?.unmeasuredSummaryNote;

    const renderCard = (cardDef: (typeof orderedCards)[number]) => {
      const CardComponent = cardDef.component;
      const cardData = cards[cardDef.key] ?? null;
      const cardError = cardErrors[cardDef.key];

      // wtg6: the registry gate is the only visibility mechanism, applied even
      // while a poll refetches (loading is true on every poll), so absent or
      // empty cards never flash a skeleton or leave an empty grid cell. An
      // errored card always renders, to show its error state.
      const visible = !!cardError || isCardVisible(cardDef, cardData, ctx);

      // 2qwe: the one generic slot. A provider whose adapter sets
      // `unmeasuredSummaryNote` (Cursor) gets a subtle muted note in its own
      // full-width row right after the Smart Recap slot (registry order 0), so
      // the recap leads rather than a prominent banner above the whole grid.
      // It renders whether or not the recap itself is visible.
      const noteAfter = cardDef.key === 'smart_recap' ? unmeasuredNote : undefined;

      if (!visible && !noteAfter) return null;

      const spanClass = SPAN_CLASSES[String(cardDef.span)] ?? '';
      const sizeClass = cardDef.size ? (SIZE_CLASSES[cardDef.size] ?? '') : '';

      return (
        <Fragment key={cardDef.key}>
          {visible && (
            <div className={`${spanClass} ${sizeClass}`.trim()}>
              <CardComponent
                data={cardData}
                loading={loading}
                error={cardError}
                provider={provider}
                {...cardDef.getExtraProps?.(ctx)}
              />
            </div>
          )}
          {noteAfter && (
            <div className={styles.spanFull}>
              <p className={styles.unmeasuredTokensNote}>{noteAfter}</p>
            </div>
          )}
        </Fragment>
      );
    };

    return (
      <>
        {orderedCards.map(renderCard)}
        {/* GitHub Links - visibility controlled by toggle for owners */}
        <GitHubLinksCard
          sessionId={sessionId}
          isOwner={isOwner}
          initialLinks={initialGithubLinks}
          forceShow={showGitHubCard}
          onHasLinksChange={handleHasLinksChange}
        />
      </>
    );
  };

  return (
    <div className={styles.panel}>
      <div className={styles.header}>
        <h2 className={styles.title}>Session Summary</h2>
        <div className={styles.headerRight}>
          {analytics && (
            <div className={styles.lastUpdated} title="When analytics were last computed">
              Updated <RelativeTime date={analytics.computed_at} />
            </div>
          )}
          {isOwner && (
            <div className={styles.menuContainer} ref={containerRef}>
              <button
                className={styles.menuButton}
                onClick={toggle}
                title="Actions"
                aria-label="Actions menu"
                aria-expanded={isOpen}
              >
                {MoreVerticalIcon}
              </button>
              {isOpen && (
                <div className={styles.menuDropdown}>
                  <button
                    className={styles.menuItem}
                    onClick={handleToggleGitHubCard}
                  >
                    <span className={styles.menuItemIcon}>{GitHubIcon}</span>
                    <span className={styles.menuItemLabel}>Show GitHub card</span>
                    <span className={`${styles.toggle} ${showGitHubCard ? styles.on : ''}`}>
                      <span className={styles.toggleKnob} />
                    </span>
                  </button>
                </div>
              )}
            </div>
          )}
        </div>
      </div>

      {regenerateError && (
        <Alert variant="error" onClose={() => setRegenerateError(null)}>
          {regenerateError}
        </Alert>
      )}

      <CardGrid>
        {renderAnalyticsCards()}
      </CardGrid>
    </div>
  );
}

export default SessionSummaryPanel;
