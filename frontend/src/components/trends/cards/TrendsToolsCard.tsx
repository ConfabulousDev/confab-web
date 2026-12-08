import { TrendsCard } from './TrendsCard';
import { WrenchIcon } from '@/components/icons';
import type { TrendsToolsCard as TrendsToolsCardData } from '@/schemas/api';
import { SuccessErrorBarChart } from '@/components/charts/SuccessErrorBarChart';
import { toSuccessErrorRows } from '@/components/charts/successErrorRows';
import { formatToolName } from '@/utils/chartLabels';

interface TrendsToolsCardProps {
  data: TrendsToolsCardData | null;
}

const MAX_TOOL_ROWS = 15;

export function TrendsToolsCard({ data }: TrendsToolsCardProps) {
  if (!data || data.total_calls === 0) return null;

  const rows = toSuccessErrorRows(data.tool_stats, {
    labelFor: formatToolName,
    maxRows: MAX_TOOL_ROWS,
  });

  const calls = `${data.total_calls.toLocaleString()} calls`;
  const errors = data.total_errors;
  const subtitle =
    errors > 0 ? `${calls} (${errors.toLocaleString()} error${errors === 1 ? '' : 's'})` : calls;

  return (
    <TrendsCard title="Tools" icon={WrenchIcon} subtitle={subtitle}>
      <SuccessErrorBarChart rows={rows} />
    </TrendsCard>
  );
}
