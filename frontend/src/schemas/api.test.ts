import { describe, it, expect } from 'vitest';
import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { z } from 'zod';
import {
  AuthConfigSchema,
  DecimalStringSchema,
  OrgAnalyticsResponseSchema,
  PricingResponseSchema,
  SessionAnalyticsSchema,
  TrendsResponseSchema,
  SessionDetailSchema,
  SessionListResponseSchema,
  validateResponse,
} from './api';
import { isRecord } from '../utils/utils';

const baseDetail = {
  id: '123e4567-e89b-12d3-a456-426614174000',
  external_id: 'ext-1',
  provider: 'claude-code',
  first_seen: '2026-01-01T00:00:00Z',
  files: [],
  owner_email: 'owner@example.com',
};

// xtrf: GET /sessions/{id} carries how the viewer reached the session.
describe('SessionDetailSchema access_type', () => {
  it.each(['owner', 'recipient', 'system', 'public', 'admin'])('accepts %s', (accessType) => {
    const parsed = SessionDetailSchema.parse({ ...baseDetail, access_type: accessType });
    expect(parsed.access_type).toBe(accessType);
  });

  it('accepts a response without access_type (older backends)', () => {
    expect(SessionDetailSchema.parse(baseDetail).access_type).toBeUndefined();
  });

  it('rejects an unknown access_type', () => {
    expect(SessionDetailSchema.safeParse({ ...baseDetail, access_type: 'superuser' }).success).toBe(false);
  });
});

// wadh: GET /sessions uses its own access_type vocabulary (owner |
// private_share | system_share). public_share was never emitted.
describe('SessionListResponseSchema access_type', () => {
  const listWith = (accessType: string) => ({
    sessions: [
      {
        id: '123e4567-e89b-12d3-a456-426614174000',
        external_id: 'ext-1',
        first_seen: '2026-01-01T00:00:00Z',
        file_count: 1,
        provider: 'claude-code',
        total_lines: 10,
        is_owner: accessType === 'owner',
        access_type: accessType,
        owner_email: 'owner@example.com',
      },
    ],
    has_more: false,
    next_cursor: '',
    page_size: 50,
    filter_options: { repos: [], branches: [], owners: [], providers: [] },
  });

  it.each(['owner', 'private_share', 'system_share'])('accepts %s', (accessType) => {
    const parsed = SessionListResponseSchema.parse(listWith(accessType));
    expect(parsed.sessions[0]?.access_type).toBe(accessType);
  });

  it.each(['public_share', 'recipient'])('rejects %s', (accessType) => {
    expect(SessionListResponseSchema.safeParse(listWith(accessType)).success).toBe(false);
  });
});

describe('SessionAnalyticsSchema deprecated flat fields', () => {
  const minimal = { computed_at: '2026-01-02T03:01:00Z', computed_lines: 101, cards: {} };

  it('parses an analytics response without top-level tokens/cost/compaction', () => {
    const result = SessionAnalyticsSchema.safeParse(minimal);
    expect(result.success).toBe(true);
  });

  it('still parses an older response that sends them, and drops them', () => {
    const legacy = {
      ...minimal,
      tokens: { input: 1, output: 2, cache_creation: 3, cache_read: 4 },
      cost: { estimated_usd: '0.01' },
      compaction: { auto: 1, manual: 0 },
    };
    const result = SessionAnalyticsSchema.safeParse(legacy);
    expect(result.success).toBe(true);
    if (result.success) {
      expect(result.data).not.toHaveProperty('tokens');
      expect(result.data).not.toHaveProperty('cost');
      expect(result.data).not.toHaveProperty('compaction');
    }
  });

  it('still rejects a response missing computed_lines', () => {
    expect(SessionAnalyticsSchema.safeParse({ ...minimal, computed_lines: undefined }).success).toBe(false);
  });
});

// xsch: Go-written golden wire fixtures, parsed with the real Zod schemas.
// The backend regenerates them with `go test <pkg> -run <Golden test> -update`
// (sessions list: internal/db TestSessionListResult_Golden; analytics:
// internal/analytics TestToResponse_Golden).

/** Paths (dotted, `[]` for array elements, `{}` for record values) of keys the
 *  schema declares but `value` lacks. Optional, nullable and defaulted keys
 *  count: a full golden must carry every key the frontend can read. */
function missingSchemaKeys(schema: z.core.$ZodType, value: unknown, path = ''): string[] {
  if (schema instanceof z.ZodOptional || schema instanceof z.ZodNullable || schema instanceof z.ZodDefault) {
    return value == null ? [] : missingSchemaKeys(schema.unwrap(), value, path);
  }
  if (schema instanceof z.ZodArray && Array.isArray(value)) {
    return value.flatMap((item) => missingSchemaKeys(schema.element, item, `${path}[]`));
  }
  if (schema instanceof z.ZodRecord && isRecord(value)) {
    return Object.values(value).flatMap((item) => missingSchemaKeys(schema.valueType, item, `${path}{}`));
  }
  if (schema instanceof z.ZodObject && isRecord(value)) {
    return Object.entries(schema.shape).flatMap(([key, child]) => {
      const childPath = path ? `${path}.${key}` : key;
      return key in value ? missingSchemaKeys(child, value[key], childPath) : [childPath];
    });
  }
  return [];
}

function unique(paths: string[]): string[] {
  return [...new Set(paths)].sort();
}

function loadGoldens(...dir: string[]): Map<string, unknown> {
  const abs = resolve(process.cwd(), '..', 'backend', 'internal', ...dir);
  const files = readdirSync(abs).filter((f) => f.endsWith('.json')).sort();
  return new Map<string, unknown>(files.map((f) => [f, JSON.parse(readFileSync(resolve(abs, f), 'utf-8'))]));
}

describe('missingSchemaKeys', () => {
  const schema = z.object({
    a: z.string(),
    b: z.number().nullable().optional(),
    list: z.array(z.object({ x: z.string() })),
    byName: z.record(z.string(), z.object({ y: z.number() })),
  });

  it('returns nothing when every declared key is present', () => {
    expect(missingSchemaKeys(schema, { a: '', b: 1, list: [{ x: '' }], byName: { k: { y: 1 } } })).toEqual([]);
  });

  it('reports absent optional keys and nested keys inside arrays and records', () => {
    expect(missingSchemaKeys(schema, { a: '', list: [{}], byName: { k: {} } })).toEqual([
      'b',
      'list[].x',
      'byName{}.y',
    ]);
  });
});

describe('sessions-list golden fixtures vs SessionListResponseSchema', () => {
  const goldens = loadGoldens('db', 'testdata', 'sessions_list_response');

  it('finds the full and minimal goldens', () => {
    expect([...goldens.keys()]).toEqual(['full.json', 'minimal.json']);
  });

  it.each([...goldens.entries()])('%s parses with the real schema', (file, golden) => {
    expect(() => validateResponse(SessionListResponseSchema, golden, `golden ${file}`)).not.toThrow();
  });

  it('full.json carries every key the schema declares', () => {
    expect(unique(missingSchemaKeys(SessionListResponseSchema, goldens.get('full.json')))).toEqual([]);
  });

  it('minimal.json omits the optional keys (pins omitempty)', () => {
    expect(unique(missingSchemaKeys(SessionListResponseSchema, goldens.get('minimal.json')))).toEqual([
      'next_cursor',
      'sessions[].custom_title',
      'sessions[].estimated_cost_usd',
      'sessions[].first_user_message',
      'sessions[].git_branch',
      'sessions[].git_repo',
      'sessions[].git_repo_url',
      'sessions[].github_commits',
      'sessions[].github_prs',
      'sessions[].last_sync_time',
      'sessions[].shared_by_email',
      'sessions[].suggested_session_title',
      'sessions[].summary',
    ]);
  });

  it('rejects a golden whose required key was renamed (the check can fail)', () => {
    const full = goldens.get('full.json');
    if (!isRecord(full) || !Array.isArray(full.sessions) || !isRecord(full.sessions[0])) {
      throw new Error('full.json must carry a sessions[0] object');
    }
    const { owner_email, ...renamed } = full.sessions[0];
    const mutated = { ...full, sessions: [{ ...renamed, owner: owner_email }] };
    expect(() => validateResponse(SessionListResponseSchema, mutated, 'mutated')).toThrow(/owner_email/);
  });
});

describe('analytics golden fixtures vs SessionAnalyticsSchema', () => {
  const goldens = loadGoldens('analytics', 'testdata', 'analytics_response');

  it('finds the ToResponse goldens, including full.json', () => {
    expect(goldens.size).toBeGreaterThanOrEqual(5);
    expect(goldens.has('full.json')).toBe(true);
  });

  it.each([...goldens.entries()])('%s parses with the real schema', (file, golden) => {
    expect(() => validateResponse(SessionAnalyticsSchema, golden, `golden ${file}`)).not.toThrow();
  });

  // ToResponse serves only the computed cards. The HTTP handler adds these
  // afterwards (smart recap, quota, title, card errors), so the goldens
  // cannot carry them; every other declared key must appear in full.json.
  it('full.json carries every key the schema declares except the handler-added ones', () => {
    expect(unique(missingSchemaKeys(SessionAnalyticsSchema, goldens.get('full.json')))).toEqual([
      'card_errors',
      'cards.smart_recap',
      'smart_recap_missing_reason',
      'smart_recap_quota',
      'suggested_session_title',
    ]);
  });

  it('rejects a golden whose card payload changed type (the check can fail)', () => {
    const full = goldens.get('full.json');
    if (!isRecord(full) || !isRecord(full.cards) || !isRecord(full.cards.tools)) {
      throw new Error('full.json must carry a cards.tools object');
    }
    const mutated = { ...full, cards: { ...full.cards, tools: { ...full.cards.tools, total_calls: '31' } } };
    expect(() => validateResponse(SessionAnalyticsSchema, mutated, 'mutated')).toThrow(/cards\.tools\.total_calls/);
  });
});

// t9d8: every money field is a backend decimal.String()/StringFixed(2).
describe('DecimalStringSchema', () => {
  it.each(['0', '-0.5', '12.00', '1234.567890'])('accepts %s', (v) => {
    expect(DecimalStringSchema.parse(v)).toBe(v);
  });

  it.each(['', '1e-7', 'abc', '1.', '.5', ' 1', 'NaN'])('rejects %j', (v) => {
    expect(DecimalStringSchema.safeParse(v).success).toBe(false);
  });
});

const trendsWithMoney = {
  computed_at: '2026-01-01T00:00:00Z',
  date_range: { start_date: '2026-01-01', end_date: '2026-01-31' },
  session_count: 1,
  repos_included: [],
  include_no_repo: true,
  providers_present: ['claude-code'],
  filter_options: { owners: [], repos: [] },
  cards: {
    overview: null,
    tokens: {
      total_input_tokens: 1,
      total_output_tokens: 1,
      total_cache_creation_tokens: 0,
      total_cache_read_tokens: 0,
      total_cost_usd: '1.25',
      daily_costs: [{ date: '2026-01-01', cost_usd: '1.25', per_provider: { 'claude-code': '1.25' } }],
      per_provider: {
        'claude-code': {
          total_input_tokens: 1,
          total_output_tokens: 1,
          total_cache_creation_tokens: 0,
          total_cache_read_tokens: 0,
          total_cost_usd: '1.25',
        },
      },
    },
    activity: null,
    tools: null,
    utilization: null,
    agents_and_skills: null,
    top_sessions: {
      sessions: [{ id: 's', title: 't', provider: 'claude-code', estimated_cost_usd: '1.25' }],
    },
    cost_by_model: {
      rows: [{ model: 'opus', provider: 'claude-code', cost_usd: '1.25', pct_of_total: 100, input: 1, output: 1, cache_read: 0, cache_write: 0, session_count: 1 }],
      covered_session_count: 1,
      total_session_count: 1,
      timed_out: false,
    },
    cost_distribution: {
      buckets: [{ label: '$1 – $10', lo: 1, hi: 10, session_count: 1, total_usd: '1.25' }],
      stats: { p50: '1.25', p90: '1.25', p99: '1.25', avg: '1.25' },
      covered_session_count: 1,
      total_session_count: 1,
      timed_out: false,
    },
  },
};

describe('TrendsResponseSchema money fields are decimal strings', () => {
  it('parses a fixture with every money field populated', () => {
    expect(TrendsResponseSchema.safeParse(trendsWithMoney).success).toBe(true);
  });

  it.each([
    ['tokens.total_cost_usd', (t: typeof trendsWithMoney) => { t.cards.tokens.total_cost_usd = 'abc'; }],
    ['daily cost', (t: typeof trendsWithMoney) => { t.cards.tokens.daily_costs[0]!.cost_usd = ''; }],
    ['daily per-provider cost', (t: typeof trendsWithMoney) => { t.cards.tokens.daily_costs[0]!.per_provider['claude-code'] = 'x'; }],
    ['top session cost', (t: typeof trendsWithMoney) => { t.cards.top_sessions.sessions[0]!.estimated_cost_usd = '$1'; }],
    ['cost-by-model row', (t: typeof trendsWithMoney) => { t.cards.cost_by_model.rows[0]!.cost_usd = '1e3'; }],
    ['distribution bucket', (t: typeof trendsWithMoney) => { t.cards.cost_distribution.buckets[0]!.total_usd = 'n/a'; }],
    ['distribution p99', (t: typeof trendsWithMoney) => { t.cards.cost_distribution.stats.p99 = ''; }],
  ])('rejects a malformed %s', (_name, mutate) => {
    const t = structuredClone(trendsWithMoney);
    mutate(t);
    expect(TrendsResponseSchema.safeParse(t).success).toBe(false);
  });
});

describe('OrgAnalyticsResponseSchema money fields are decimal strings', () => {
  const base = {
    computed_at: 'x',
    date_range: { start_date: 'a', end_date: 'b' },
    providers_present: [],
    users: [{
      user: { id: 1, email: 'a@example.com' },
      session_count: 1,
      total_cost_usd: '10.00',
      total_duration_ms: 1,
      total_assistant_time_ms: 1,
      total_user_time_ms: 1,
      avg_cost_usd: '10.00',
    }],
  };

  it('parses decimal cost strings', () => {
    expect(OrgAnalyticsResponseSchema.safeParse(base).success).toBe(true);
  });

  it('rejects a non-decimal avg cost', () => {
    const bad = structuredClone(base);
    bad.users[0]!.avg_cost_usd = 'ten';
    expect(OrgAnalyticsResponseSchema.safeParse(bad).success).toBe(false);
  });
});

// t9d8: GET /api/v1/auth/config (backend api/auth_config.go).
describe('AuthConfigSchema', () => {
  it('parses the full backend shape', () => {
    const parsed = AuthConfigSchema.parse({
      providers: [{ name: 'github', display_name: 'GitHub', login_url: '/auth/github/login' }],
      features: {
        shares_enabled: true,
        saas_footer_enabled: false,
        org_analytics_enabled: true,
        password_auth_enabled: false,
        smart_recap_enabled: true,
        support_email: 'help@example.com',
      },
      version: { current: 'v1.2.3', update_available: false, update_check_disabled: true, update_check_failed: false },
    });
    expect(parsed.providers[0]?.login_url).toBe('/auth/github/login');
    expect(parsed.features?.support_email).toBe('help@example.com');
    expect(parsed.version?.current).toBe('v1.2.3');
  });

  it('accepts a response with only providers (features/version optional)', () => {
    const parsed = AuthConfigSchema.parse({ providers: [] });
    expect(parsed.features).toBeUndefined();
    expect(parsed.version).toBeUndefined();
  });

  it('defaults a missing providers list to []', () => {
    expect(AuthConfigSchema.parse({}).providers).toEqual([]);
  });

  it('tolerates an unknown update_severity (drops it rather than failing the config)', () => {
    const parsed = AuthConfigSchema.parse({ providers: [], version: { current: 'v1', update_severity: 'critical' } });
    expect(parsed.version?.update_severity).toBeUndefined();
  });

  it('rejects a provider without a login_url', () => {
    expect(AuthConfigSchema.safeParse({ providers: [{ name: 'github', display_name: 'GitHub' }] }).success).toBe(false);
  });
});

// t9d8: GET /api/v1/pricing (backend pricingsource; keys are claude-code/codex/opencode).
describe('PricingResponseSchema', () => {
  const model = { input: 5, output: 25, cacheWrite: 6.25, cacheWrite1h: 10, cacheRead: 0.5 };

  it('accepts a cursor-less, string-keyed provider table', () => {
    const parsed = PricingResponseSchema.parse({
      schema_version: 0,
      updated_at: '2026-01-01T00:00:00Z',
      pricing: { 'claude-code': { opus: model }, codex: {}, opencode: {} },
    });
    expect(parsed.pricing?.['claude-code']?.opus?.input).toBe(5);
  });

  it('keeps unknown provider keys at the schema layer (dropped by fetchPricing)', () => {
    const parsed = PricingResponseSchema.parse({ pricing: { 'future-agent': { m: model } } });
    expect(Object.keys(parsed.pricing ?? {})).toEqual(['future-agent']);
  });

  it('rejects a model entry missing a rate', () => {
    const partial = { input: 5, output: 25, cacheWrite: 6.25, cacheWrite1h: 10 }; // no cacheRead
    expect(PricingResponseSchema.safeParse({ pricing: { codex: { m: partial } } }).success).toBe(false);
  });
});
