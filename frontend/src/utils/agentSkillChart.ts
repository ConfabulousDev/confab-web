// Agent / skill styling for the Agents & Skills success/error bar charts.
// Used by both the session-level and trends-level AgentsAndSkillsCard.

/** Color schemes for agent vs skill bars */
export const AGENT_SKILL_COLORS = {
  agent: {
    success: '#3B82F6', // Blue
    error: '#EF4444', // Red
  },
  skill: {
    success: '#8B5CF6', // Purple
    error: '#EF4444', // Red
  },
} as const;

/** A chart row tagged with `type: 'skill'` is a skill; anything else an agent. */
type AgentSkillRow = { type?: string };

/** Bar colours for a row built with `toSuccessErrorRows(..., { type })`. */
export function agentSkillColors(row: AgentSkillRow): { success: string; error: string } {
  return AGENT_SKILL_COLORS[row.type === 'skill' ? 'skill' : 'agent'];
}

/** Tooltip badge for a row: "Agent" or "Skill". */
export function agentSkillBadge(row: AgentSkillRow): string {
  return row.type === 'skill' ? 'Skill' : 'Agent';
}
