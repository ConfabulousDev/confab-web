import { CardWrapper } from './Card';
import { useCardState } from './useCardState';
import { WrenchIcon } from '@/components/icons';
import type { ToolsCardData } from '@/schemas/api';
import type { CardProps } from './types';
import { SuccessErrorBarChart } from '@/components/charts/SuccessErrorBarChart';
import { toSuccessErrorRows } from '@/components/charts/successErrorRows';
import { formatToolName } from '@/utils/chartLabels';

export function ToolsCard({ data, loading, error }: CardProps<ToolsCardData>) {
  const guard = useCardState(data, loading, error, { title: 'Tools', icon: WrenchIcon });
  if (guard) return guard;

  if (!data) return null;

  const rows = toSuccessErrorRows(data.tool_stats, { labelFor: formatToolName });

  const subtitle =
    data.error_count > 0
      ? `${data.total_calls} calls (${data.error_count} error${data.error_count !== 1 ? 's' : ''})`
      : `${data.total_calls} calls`;

  return (
    <CardWrapper title="Tools" icon={WrenchIcon} subtitle={subtitle}>
      <SuccessErrorBarChart rows={rows} />
    </CardWrapper>
  );
}
