// CF-417 spec: registry maps every canonical provider to an adapter whose
// `id` matches, and throws cleanly on unknown providers.

import { describe, expect, it } from 'vitest';
import { PROVIDER_VALUES } from '@/utils/providers';
import { findAdapter, getAdapter, isTokensMeasurable } from './registry';

describe('provider registry', () => {
  it.each(PROVIDER_VALUES)('returns adapter whose id matches "%s"', (id) => {
    const adapter = getAdapter(id);
    expect(adapter.id).toBe(id);
  });

  it('every PROVIDER_VALUES entry resolves to a distinct adapter (drift guard)', () => {
    const adapters = PROVIDER_VALUES.map((id) => getAdapter(id));
    const ids = new Set(adapters.map((a) => a.id));
    expect(ids.size).toBe(PROVIDER_VALUES.length);
  });

  it('normalizes "Claude Code" to claude-code', () => {
    expect(getAdapter('Claude Code').id).toBe('claude-code');
  });

  it('normalizes mixed-case "Codex" to codex', () => {
    expect(getAdapter('Codex').id).toBe('codex');
  });

  it('throws on unknown provider', () => {
    expect(() => getAdapter('windsurf')).toThrowError(/no adapter registered/);
  });

  it('throws on empty string', () => {
    expect(() => getAdapter('')).toThrowError();
  });

  describe('isTokensMeasurable (st5f)', () => {
    it('returns false for cursor', () => {
      expect(isTokensMeasurable('cursor')).toBe(false);
    });

    it.each(['claude-code', 'codex', 'opencode'] as const)(
      'returns true for measurable provider "%s"',
      (id) => {
        expect(isTokensMeasurable(id)).toBe(true);
      },
    );

    it('returns true for unknown provider ids (defaults measurable)', () => {
      expect(isTokensMeasurable('gemini')).toBe(true);
    });
  });

  describe('findAdapter (tolerant lookup)', () => {
    it('resolves canonical and legacy ids', () => {
      expect(findAdapter('codex')?.id).toBe('codex');
      expect(findAdapter('Claude Code')?.id).toBe('claude-code');
    });

    it('returns undefined for unknown ids instead of throwing', () => {
      expect(findAdapter('windsurf')).toBeUndefined();
      expect(findAdapter('')).toBeUndefined();
    });
  });

  // wtg6: provider-specific card copy lives on the adapter, not in card
  // literals. Values are unchanged from the pre-wtg6 hardcoded checks.
  describe('card copy on adapters (wtg6)', () => {
    it('codex labels the reasoning bar "Reasoning" and collapses equal tool results', () => {
      const codex = getAdapter('codex');
      expect(codex.reasoningLabel).toEqual({ short: 'Reasoning', full: 'Reasoning steps' });
      expect(codex.collapsesEqualToolResults).toBe(true);
      expect(codex.userMessagesTooltip).toMatch(/human prompts only/);
      expect(codex.codeActivityTooltips?.searches).toMatch(/0\.149\.1/);
      expect(codex.codeActivityTooltips?.filesRead).toMatch(/0\.149\.1/);
      expect(codex.trendsFilesReadCaveat).toMatch(/Excludes Codex sessions from before CLI 0\.149\.1/);
    });

    it.each(['claude-code', 'opencode', 'cursor'] as const)(
      '%s keeps the default Thinking copy and no codex-only fields',
      (id) => {
        const adapter = getAdapter(id);
        expect(adapter.reasoningLabel).toBeUndefined();
        expect(adapter.collapsesEqualToolResults).toBeFalsy();
        expect(adapter.userMessagesTooltip).toBeUndefined();
        expect(adapter.codeActivityTooltips).toBeUndefined();
        expect(adapter.trendsFilesReadCaveat).toBeUndefined();
      },
    );

    it('only cursor carries the session-summary unmeasured note', () => {
      expect(getAdapter('cursor').unmeasuredSummaryNote).toBeTruthy();
      for (const id of ['claude-code', 'codex', 'opencode'] as const) {
        expect(getAdapter(id).unmeasuredSummaryNote, id).toBeUndefined();
      }
    });
  });
});
