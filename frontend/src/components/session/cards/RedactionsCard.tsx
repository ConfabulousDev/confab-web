import { CardWrapper, StatRow } from './Card';
import { useCardState } from './useCardState';
import { ShieldIcon } from '@/components/icons';
import type { RedactionsCardData } from '@/schemas/api';
import type { CardProps } from './types';

/**
 * Displays counts of redacted secrets by type. The registry's `shouldRender`
 * hides the card when no redactions were found.
 */
export function RedactionsCard({ data, loading, error }: CardProps<RedactionsCardData>) {
  const guard = useCardState(data, loading, error, { title: 'Redactions', icon: ShieldIcon });
  if (guard) return guard;

  if (!data) return null;

  // Sort by count descending
  const sortedEntries = Object.entries(data.redaction_counts).sort(
    ([, a], [, b]) => b - a
  );

  const subtitle = `${data.total_redactions} total`;

  return (
    <CardWrapper title="Redactions" icon={ShieldIcon} subtitle={subtitle}>
      {sortedEntries.map(([type, count]) => (
        <StatRow
          key={type}
          label={type}
          value={count}
          tooltip={`${count} occurrence${count !== 1 ? 's' : ''} of [REDACTED:${type}]`}
        />
      ))}
    </CardWrapper>
  );
}
