import styles from '../SessionSummaryPanel.module.css';
import cardStyles from './Card.module.css';

interface CardWrapperProps {
  title: string;
  subtitle?: React.ReactNode;
  icon?: React.ReactNode;
  /** Optional action element (e.g., refresh button) shown in header */
  action?: React.ReactNode;
  children: React.ReactNode;
  /**
   * Optional muted footer below the stat rows (zsk4). Use to explain why a
   * metric is absent by design rather than padding the card with placeholder
   * rows (e.g. Cursor's missing per-turn timing).
   */
  footer?: React.ReactNode;
  /** Extra class on the card root, e.g. GitHubLinksCard's reveal animation. */
  className?: string;
}

/**
 * Base wrapper for summary cards. Provides consistent header and styling.
 */
export function CardWrapper({ title, subtitle, icon, action, children, footer, className }: CardWrapperProps) {
  return (
    <div className={className ? `${styles.card} ${className}` : styles.card}>
      <div className={styles.cardHeader}>
        <span className={styles.cardTitle}>
          {icon && <span className={styles.cardTitleIcon}>{icon}</span>}
          {title}
        </span>
        <span className={styles.cardHeaderRight}>
          {subtitle && <span className={styles.cardSubtitle}>{subtitle}</span>}
          {action}
        </span>
      </div>
      <div className={styles.cardContent}>{children}</div>
      {footer && <div className={cardStyles.cardFooter}>{footer}</div>}
    </div>
  );
}

interface StatRowProps {
  label: string;
  value: React.ReactNode;
  icon?: React.ReactNode;
  tooltip?: string;
  valueClassName?: string;
}

/**
 * A single stat row within a card.
 */
export function StatRow({ label, value, icon, tooltip, valueClassName }: StatRowProps) {
  return (
    <div className={styles.statRow} title={tooltip}>
      <span className={styles.statLabel}>
        {icon && <span className={styles.statIcon}>{icon}</span>}
        {label}
      </span>
      <span className={`${styles.statValue} ${valueClassName ?? ''}`}>{value}</span>
    </div>
  );
}

/**
 * Loading placeholder for a card.
 */
export function CardLoading() {
  return <div className={styles.loading}>Loading...</div>;
}

interface CardErrorProps {
  title: string;
  error: string;
  icon?: React.ReactNode;
}

/**
 * Error state for a card that failed to compute.
 * Shows the card header with an error message in the content area.
 */
export function CardError({ title, error, icon }: CardErrorProps) {
  return (
    <CardWrapper title={title} icon={icon}>
      <div className={styles.cardError}>Failed to compute: {error}</div>
    </CardWrapper>
  );
}

interface SectionHeaderProps {
  label: string;
  icon?: React.ReactNode;
}

/**
 * A section header within a card to group related stats.
 */
export function SectionHeader({ label, icon }: SectionHeaderProps) {
  return (
    <div className={styles.sectionHeader}>
      {icon && <span className={styles.sectionHeaderIcon}>{icon}</span>}
      {label}
    </div>
  );
}
