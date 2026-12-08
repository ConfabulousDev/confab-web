import { describe, it, expect, vi } from 'vitest';
import { cardRegistry, getOrderedCards, isCardVisible } from './registry';
import type { CardDefinition, CardRenderContext } from './types';
import type { AnalyticsCards, SessionAnalytics } from '@/schemas/api';
import { computeTokenSpeed } from '@/utils/tokenStats';

function card(key: keyof AnalyticsCards): CardDefinition {
  const def = cardRegistry.find((c) => c.key === key);
  if (!def) throw new Error(`no registry entry for ${key}`);
  return def;
}

function makeCtx(overrides: Partial<CardRenderContext> = {}): CardRenderContext {
  const analytics: SessionAnalytics = overrides.analytics ?? {
    computed_at: '2024-01-15T10:30:00Z',
    computed_lines: 1,
    tokens: { input: 0, output: 0, cache_creation: 0, cache_read: 0 },
    cost: { estimated_usd: '0' },
    compaction: { auto: 0, manual: 0 },
    cards: overrides.cards ?? {},
  };
  return {
    provider: 'claude-code',
    cards: analytics.cards ?? {},
    analytics,
    sessionId: 's1',
    isOwner: false,
    isRegenerating: false,
    onRefresh: vi.fn(),
    ...overrides,
  };
}

describe('cardRegistry', () => {
  it('contains expected cards', () => {
    const keys = cardRegistry.map((c) => c.key);

    expect(keys).not.toContain('tokens');
    expect(keys).toContain('tokens_v2');
    expect(keys).toContain('session');
    expect(keys).toContain('conversation');
    expect(keys).toContain('code_activity');
    expect(keys).toContain('tools');
    expect(keys).toContain('agents_and_skills');
    expect(keys).toContain('workflows');
    expect(keys).toContain('redactions');
    expect(keys).toContain('smart_recap');
    // Note: compaction is part of session card
    // Note: agents and skills are now combined into a single card
    // tokens_v2 (per-provider/per-model breakdown) is the sole tokens card; the
    // flat v1 tokens card was removed (x7tv).
    expect(keys).toHaveLength(9);
  });

  it('has unique keys', () => {
    const keys = cardRegistry.map((c) => c.key);
    const uniqueKeys = new Set(keys);

    expect(uniqueKeys.size).toBe(keys.length);
  });

  it('has unique order values', () => {
    const orders = cardRegistry.map((c) => c.order);
    const uniqueOrders = new Set(orders);

    expect(uniqueOrders.size).toBe(orders.length);
  });

  it('all cards have required properties', () => {
    for (const card of cardRegistry) {
      expect(card.key).toBeDefined();
      expect(card.title).toBeDefined();
      expect(card.component).toBeDefined();
      expect(typeof card.order).toBe('number');
    }
  });
});

describe('getOrderedCards', () => {
  it('returns cards sorted by order', () => {
    const ordered = getOrderedCards();

    for (let i = 1; i < ordered.length; i++) {
      expect(ordered[i]!.order).toBeGreaterThan(ordered[i - 1]!.order);
    }
  });

  it('returns a new array (does not mutate registry)', () => {
    const ordered = getOrderedCards();

    expect(ordered).not.toBe(cardRegistry);
    expect(ordered).toEqual(cardRegistry); // Same content initially
  });

  it('returns all cards in expected order', () => {
    const ordered = getOrderedCards();
    const keys = ordered.map((c) => c.key);

    expect(keys).toEqual(['smart_recap', 'tokens_v2', 'session', 'conversation', 'code_activity', 'tools', 'agents_and_skills', 'workflows', 'redactions']);
  });
});

// wtg6: shouldRender(data, ctx) is the single visibility gate; the default
// (omitted) gate is `data != null`. Cards no longer need *ForRegistry wrappers
// because the panel passes `provider` to every card.
describe('registry contract (wtg6)', () => {
  it('registers plain card components, never a *ForRegistry wrapper', () => {
    for (const def of cardRegistry) {
      expect(def.component.name).not.toMatch(/ForRegistry$/);
    }
  });

  it('hides every card whose data is absent (default gate is data != null)', () => {
    const ctx = makeCtx();
    for (const def of cardRegistry) {
      expect(isCardVisible(def, null, ctx), def.key).toBe(false);
    }
  });

  it('shows session / conversation / tokens_v2 when their data is present', () => {
    const ctx = makeCtx();
    expect(isCardVisible(card('session'), {}, ctx)).toBe(true);
    expect(isCardVisible(card('conversation'), {}, ctx)).toBe(true);
    expect(isCardVisible(card('tokens_v2'), {}, ctx)).toBe(true);
  });

  it('gates empty-data cards: tools, agents_and_skills, workflows, redactions, code_activity', () => {
    const ctx = makeCtx();
    expect(isCardVisible(card('tools'), { total_calls: 0 }, ctx)).toBe(false);
    expect(isCardVisible(card('tools'), { total_calls: 1 }, ctx)).toBe(true);
    expect(isCardVisible(card('agents_and_skills'), { agent_invocations: 0, skill_invocations: 0 }, ctx)).toBe(false);
    expect(isCardVisible(card('agents_and_skills'), { agent_invocations: 0, skill_invocations: 1 }, ctx)).toBe(true);
    expect(isCardVisible(card('workflows'), { runs: [] }, ctx)).toBe(false);
    expect(isCardVisible(card('workflows'), { runs: [{}] }, ctx)).toBe(true);
    expect(isCardVisible(card('redactions'), { total_redactions: 0 }, ctx)).toBe(false);
    expect(isCardVisible(card('redactions'), { total_redactions: 2 }, ctx)).toBe(true);
    const noActivity = { files_read: 0, files_modified: 0, search_count: 0 };
    expect(isCardVisible(card('code_activity'), noActivity, ctx)).toBe(false);
    expect(isCardVisible(card('code_activity'), { ...noActivity, files_modified: 1 }, ctx)).toBe(true);
    expect(isCardVisible(card('code_activity'), { ...noActivity, search_count: 1 }, ctx)).toBe(true);
  });

  describe('smart_recap visibility uses ctx', () => {
    const recap = card('smart_recap');

    it('is hidden with no data and no missing reason', () => {
      expect(isCardVisible(recap, null, makeCtx())).toBe(false);
    });

    it('is visible for quota_exceeded and unavailable', () => {
      for (const reason of ['quota_exceeded', 'unavailable'] as const) {
        const ctx = makeCtx();
        ctx.analytics.smart_recap_missing_reason = reason;
        expect(isCardVisible(recap, null, ctx), reason).toBe(true);
      }
    });

    it('stays visible while regenerating with no prior recap', () => {
      expect(isCardVisible(recap, null, makeCtx({ isRegenerating: true }))).toBe(true);
    });

    it('is visible when it has data', () => {
      expect(isCardVisible(recap, {}, makeCtx())).toBe(true);
    });
  });

  describe('getExtraProps', () => {
    it('only smart_recap and conversation declare extra props', () => {
      const withExtra = cardRegistry.filter((c) => c.getExtraProps).map((c) => c.key).sort();
      expect(withExtra).toEqual(['conversation', 'smart_recap']);
    });

    it('conversation gets tokenSpeed from tokens_v2.total_output and its own assistant time', () => {
      const ctx = makeCtx({
        cards: {
          tokens_v2: { total_cost_usd: '0', total_input: 0, total_output: 500, by_provider: {} },
          conversation: { user_turns: 1, assistant_turns: 1, total_assistant_duration_ms: 5000 },
        },
      });
      expect(card('conversation').getExtraProps!(ctx)).toEqual({ tokenSpeed: computeTokenSpeed(500, 5000) });
    });

    it('conversation tokenSpeed is null when tokens_v2 is absent (renders "—")', () => {
      const ctx = makeCtx({
        cards: { conversation: { user_turns: 1, assistant_turns: 1, total_assistant_duration_ms: 5000 } },
      });
      expect(card('conversation').getExtraProps!(ctx)).toEqual({ tokenSpeed: computeTokenSpeed(0, 5000) });
    });

    it('smart_recap gives owners quota + refresh, non-owners only sessionId + missingReason', () => {
      const owner = makeCtx({ isOwner: true, isRegenerating: true });
      owner.analytics.smart_recap_quota = { used: 1, limit: 5, exceeded: false };
      owner.analytics.smart_recap_missing_reason = 'unavailable';
      expect(card('smart_recap').getExtraProps!(owner)).toEqual({
        sessionId: 's1',
        missingReason: 'unavailable',
        quota: { used: 1, limit: 5, exceeded: false },
        onRefresh: owner.onRefresh,
        isRefreshing: true,
      });

      const viewer = makeCtx();
      viewer.analytics.smart_recap_quota = { used: 1, limit: 5, exceeded: false };
      expect(card('smart_recap').getExtraProps!(viewer)).toEqual({
        sessionId: 's1',
        missingReason: undefined,
      });
    });
  });
});
