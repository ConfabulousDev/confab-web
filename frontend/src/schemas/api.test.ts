import { describe, it, expect } from 'vitest';
import { SessionAnalyticsSchema, SessionDetailSchema, SessionListResponseSchema } from './api';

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
