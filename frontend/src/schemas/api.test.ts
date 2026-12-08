import { describe, it, expect } from 'vitest';
import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { z } from 'zod';
import {
  SessionAnalyticsSchema,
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
