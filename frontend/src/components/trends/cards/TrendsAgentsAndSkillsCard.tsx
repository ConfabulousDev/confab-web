import { TrendsCard } from './TrendsCard';
import { UsersIcon } from '@/components/icons';
import type { TrendsAgentsAndSkillsCard as TrendsAgentsAndSkillsCardData } from '@/schemas/api';
import { SuccessErrorBarChart } from '@/components/charts/SuccessErrorBarChart';
import { toSuccessErrorRows, type SuccessErrorRow } from '@/components/charts/successErrorRows';
import { agentSkillBadge, agentSkillColors } from '@/utils/agentSkillChart';
import styles from './TrendsAgentsAndSkillsCard.module.css';

// Each section is short (often one or two rows), so it keeps a lower floor
// than the regular preset's 120px.
const SECTION_MIN_HEIGHT = 80;

function SectionChart({ rows }: { rows: SuccessErrorRow[] }) {
  return (
    <SuccessErrorBarChart
      rows={rows}
      colorsFor={agentSkillColors}
      badgeFor={agentSkillBadge}
      minHeight={SECTION_MIN_HEIGHT}
    />
  );
}

interface TrendsAgentsAndSkillsCardProps {
  data: TrendsAgentsAndSkillsCardData | null;
}

export function TrendsAgentsAndSkillsCard({ data }: TrendsAgentsAndSkillsCardProps) {
  if (!data) return null;

  const totalInvocations = data.total_agent_invocations + data.total_skill_invocations;
  if (totalInvocations === 0) return null;

  const agentChartData = toSuccessErrorRows(data.agent_stats, { type: 'agent' });
  const skillChartData = toSuccessErrorRows(data.skill_stats, { type: 'skill' });

  // Build subtitle
  let subtitle: string;
  if (data.total_agent_invocations > 0 && data.total_skill_invocations > 0) {
    subtitle = `${data.total_agent_invocations.toLocaleString()} agent + ${data.total_skill_invocations.toLocaleString()} skill invocations`;
  } else if (data.total_agent_invocations > 0) {
    subtitle = `${data.total_agent_invocations.toLocaleString()} agent invocations`;
  } else {
    subtitle = `${data.total_skill_invocations.toLocaleString()} skill invocations`;
  }

  return (
    <div className={styles.wrapper}>
      <TrendsCard title="Agents & Skills" icon={UsersIcon} subtitle={subtitle}>
        <div className={styles.sectionHeading}>Agents</div>
        {agentChartData.length > 0 ? (
          <SectionChart rows={agentChartData} />
        ) : (
          <div className={styles.emptyMessage}>None</div>
        )}

        <div className={styles.sectionHeading}>Skills</div>
        {skillChartData.length > 0 ? (
          <SectionChart rows={skillChartData} />
        ) : (
          <div className={styles.emptyMessage}>None</div>
        )}
      </TrendsCard>
    </div>
  );
}
