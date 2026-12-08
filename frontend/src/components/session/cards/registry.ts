import { TokensV2Card } from './TokensV2Card';
import { SessionCard } from './SessionCard';
import { CodeActivityCard } from './CodeActivityCard';
import { ToolsCard } from './ToolsCard';
import { ConversationCard } from './ConversationCard';
import { AgentsAndSkillsCard } from './AgentsAndSkillsCard';
import { RedactionsCard } from './RedactionsCard';
import { WorkflowsCard } from './WorkflowsCard';
import { SmartRecapCard } from './SmartRecapCard';
import type { CardDefinition, CardRenderContext } from './types';
import type {
  ToolsCardData,
  AgentsAndSkillsCardData,
  RedactionsCardData,
  WorkflowsCardData,
  CodeActivityCardData,
  SmartRecapCardData,
} from '@/schemas/api';
import { computeTokenSpeed } from '@/utils/tokenStats';

/**
 * Registry of all summary cards.
 * Cards are rendered in order by their `order` field.
 *
 * To add a new card:
 * 1. Add the card data type to AnalyticsCards schema
 * 2. Create a card component in this directory
 * 3. Add it to this registry with appropriate order; use `shouldRender(data, ctx)`
 *    for visibility and `getExtraProps(ctx)` for props beyond `CardProps`
 *
 * Note: Cost is included in the Tokens card (tokens_v2), and
 * Compaction stats are included in the Session card.
 */
export const cardRegistry: CardDefinition[] = [
  {
    key: 'smart_recap',
    title: 'Smart Recap',
    component: SmartRecapCard,
    order: 0,
    span: 'full',
    // Shown with a recap, a missing-reason placeholder, or while regenerating.
    shouldRender: (data: SmartRecapCardData | null, ctx) =>
      data != null || ctx.analytics.smart_recap_missing_reason != null || ctx.isRegenerating,
    getExtraProps: (ctx) => ({
      sessionId: ctx.sessionId,
      missingReason: ctx.analytics.smart_recap_missing_reason,
      // Quota is private to the owner, as is the regenerate action.
      ...(ctx.isOwner && {
        quota: ctx.analytics.smart_recap_quota,
        onRefresh: ctx.onRefresh,
        isRefreshing: ctx.isRegenerating,
      }),
    }),
  },
  {
    key: 'tokens_v2',
    title: 'Tokens',
    component: TokensV2Card,
    order: 1,
    size: 'standard',
  },
  {
    key: 'session',
    title: 'Session',
    component: SessionCard,
    order: 2,
    size: 'standard',
  },
  {
    key: 'conversation',
    title: 'Conversation',
    component: ConversationCard,
    order: 3,
    size: 'compact',
    // CF-525: token speed lives on the Conversation card but needs the Tokens
    // (tokens_v2) card's output count; pass a precomputed value so the card
    // never reaches into another card's data. null renders as "—".
    getExtraProps: (ctx) => ({
      tokenSpeed: computeTokenSpeed(
        ctx.cards.tokens_v2?.total_output ?? 0,
        ctx.cards.conversation?.total_assistant_duration_ms ?? 0,
      ),
    }),
  },
  {
    key: 'code_activity',
    title: 'Code Activity',
    component: CodeActivityCard,
    order: 4,
    size: 'standard',
    shouldRender: (data: CodeActivityCardData | null) =>
      !!data && (data.files_read + data.files_modified > 0 || data.search_count > 0),
  },
  {
    key: 'tools',
    title: 'Tools',
    component: ToolsCard,
    order: 5,
    span: 2,
    size: 'tall',
    shouldRender: (data: ToolsCardData | null) => !!data && data.total_calls > 0,
  },
  {
    key: 'agents_and_skills',
    title: 'Agents and Skills',
    component: AgentsAndSkillsCard,
    order: 6,
    span: 2,
    size: 'tall',
    shouldRender: (data: AgentsAndSkillsCardData | null) =>
      !!data && data.agent_invocations + data.skill_invocations > 0,
  },
  {
    key: 'workflows',
    title: 'Workflows',
    component: WorkflowsCard,
    order: 7,
    span: 2,
    size: 'standard',
    shouldRender: (data: WorkflowsCardData | null) =>
      !!data && data.runs.length > 0,
  },
  {
    key: 'redactions',
    title: 'Redactions',
    component: RedactionsCard,
    order: 8,
    size: 'compact',
    shouldRender: (data: RedactionsCardData | null) =>
      !!data && data.total_redactions > 0,
  },
];

/**
 * Get cards sorted by display order.
 */
export function getOrderedCards() {
  return [...cardRegistry].sort((a, b) => a.order - b.order);
}

/**
 * The single visibility gate (wtg6): the card's `shouldRender(data, ctx)`, or
 * `data != null` when it declares none. Card errors are handled by the caller
 * (an errored card always renders, to show the error state).
 */
export function isCardVisible(def: CardDefinition, data: unknown, ctx: CardRenderContext): boolean {
  return def.shouldRender ? def.shouldRender(data, ctx) : data != null;
}
