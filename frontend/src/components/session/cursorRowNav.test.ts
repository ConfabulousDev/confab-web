// Spec tests for the Cursor row kind-label / copy-payload helpers (a9gr).
// Same-kind skip-nav is covered by `buildSameKeyNav` in timelineUtils.test.ts.

import { describe, it, expect } from 'vitest';
import type { CursorRenderItem } from './cursorCategories';
import { cursorRowKindLabel, buildCursorRowCopyText } from './cursorRowNav';

const u = (id: string, text = 'hi'): CursorRenderItem => ({ kind: 'user', id, text });
const a = (id: string, text = 'hello'): CursorRenderItem => ({ kind: 'assistant', id, text });
const t = (id: string, input?: string): CursorRenderItem => ({
  kind: 'tool',
  id,
  toolName: 'Read',
  input,
});

describe('cursorRowKindLabel', () => {
  it('labels each kind', () => {
    expect(cursorRowKindLabel(u('0'))).toBe('user prompt');
    expect(cursorRowKindLabel(a('1'))).toBe('assistant message');
    expect(cursorRowKindLabel(t('1-0'))).toBe('tool call');
  });
});

describe('buildCursorRowCopyText', () => {
  it('copies the user prompt text', () => {
    expect(buildCursorRowCopyText(u('0', 'add validation'))).toBe('add validation');
  });

  it('copies the assistant narrative source', () => {
    expect(buildCursorRowCopyText(a('1', '**bold** answer'))).toBe('**bold** answer');
  });

  it('copies the tool input summary', () => {
    expect(buildCursorRowCopyText(t('1-0', 'gh api dependabot/alerts'))).toBe(
      'gh api dependabot/alerts',
    );
  });

  it('returns undefined for an empty assistant payload', () => {
    expect(buildCursorRowCopyText(a('1', ''))).toBeUndefined();
  });

  it('returns undefined for a tool row with no input', () => {
    expect(buildCursorRowCopyText(t('1-0', undefined))).toBeUndefined();
  });
});
