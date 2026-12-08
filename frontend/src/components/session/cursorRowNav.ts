// a9gr: pure helpers for the Cursor transcript pane's per-row action cluster
// (shared `RowActions`): the kind label and the per-row copy payload. The
// same-kind skip-nav maps come from the shared `buildSameKeyNav` (y1rn).

import type { CursorRenderItem } from './cursorCategories';

/** Human-readable kind label for the row's aria-label/title (skip + actions). */
export function cursorRowKindLabel(item: CursorRenderItem): string {
  switch (item.kind) {
    case 'user':
      return 'user prompt';
    case 'assistant':
      return 'assistant message';
    case 'tool':
      return 'tool call';
  }
}

/**
 * The raw text copied by a row's copy-text button (D3). User/assistant rows
 * copy their narrative source (`item.text`, the paste-friendly markdown
 * source, NOT rendered HTML); tool rows copy the input summary (`item.input`).
 * Returns `undefined` when there is nothing to copy, so `RowActions` hides the
 * button (it also guards against whitespace-only values).
 */
export function buildCursorRowCopyText(item: CursorRenderItem): string | undefined {
  switch (item.kind) {
    case 'user':
    case 'assistant':
      return item.text || undefined;
    case 'tool':
      return item.input || undefined;
  }
}
