import { CardWrapper, StatRow } from './Card';
import { useCardState } from './useCardState';
import { UsersIcon, ZapIcon } from '@/components/icons';
import type { AgentsAndSkillsCardData } from '@/schemas/api';
import type { CardProps } from './types';
import { SuccessErrorBarChart } from '@/components/charts/SuccessErrorBarChart';
import { byTotalDesc, toSuccessErrorRows } from '@/components/charts/successErrorRows';
import { AGENT_SKILL_COLORS, agentSkillBadge, agentSkillColors } from '@/utils/agentSkillChart';
import styles from './AgentsAndSkillsCard.module.css';

export function AgentsAndSkillsCard({ data, loading, error }: CardProps<AgentsAndSkillsCardData>) {
  const guard = useCardState(data, loading, error, { title: 'Agents and Skills', icon: UsersIcon });
  if (guard) return guard;

  if (!data) return null;

  // Agents and skills share one chart, longest bar first.
  const chartData = [
    ...toSuccessErrorRows(data.agent_stats, { type: 'agent' }),
    ...toSuccessErrorRows(data.skill_stats, { type: 'skill' }),
  ].sort(byTotalDesc);

  return (
    <CardWrapper title="Agents and Skills" icon={UsersIcon}>
      <StatRow label="Agent invocations" value={data.agent_invocations} icon={UsersIcon} />
      <StatRow label="Skill invocations" value={data.skill_invocations} icon={ZapIcon} />

      {chartData.length > 0 && (
        <>
          <div className={styles.legend} style={{ marginTop: 'var(--spacing-sm)' }}>
            <div className={styles.legendItem}>
              <span className={styles.legendDot} style={{ backgroundColor: AGENT_SKILL_COLORS.agent.success }} />
              <span>Agents</span>
            </div>
            <div className={styles.legendItem}>
              <span className={styles.legendDot} style={{ backgroundColor: AGENT_SKILL_COLORS.skill.success }} />
              <span>Skills</span>
            </div>
          </div>

          <SuccessErrorBarChart
            rows={chartData}
            colorsFor={agentSkillColors}
            badgeFor={agentSkillBadge}
            density="compact"
          />
        </>
      )}
    </CardWrapper>
  );
}
