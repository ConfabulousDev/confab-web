import { useEffect, useMemo, useRef } from 'react';

interface DeepLinkFilterResetConfig<TItem, TState> {
  /** The row a `?msg=` value points at, or `undefined` if it isn't loaded (or doesn't exist). */
  findTarget(items: TItem[], targetId: string): TItem | undefined;
  /** The adapter's `itemMatchesFilter`. */
  matches(item: TItem, state: TState): boolean;
  /** The filter state that shows `target`, or `null` when no state can. */
  revealStateFor(target: TItem, state: TState): TState | null;
}

interface ResetFilters<TState> {
  state: TState;
  setState: (state: TState, opts?: { replace?: boolean }) => void;
}

type DeepLinkFilterResetHook<TItem, TState> = (
  items: TItem[],
  targetId: string | undefined,
  filters: ResetFilters<TState>,
) => void;

/**
 * Builds an adapter's `useDeepLinkFilterReset` (1xn8, y1rn).
 *
 * When a `?msg=` deep link targets a row the current filters hide, the hook
 * calls `setState(revealStateFor(target, state), { replace: true })` once so
 * the row shows. Each `targetId` is handled once, the first time its row is
 * found, whether or not it was hidden: `?msg=` stays in the URL after landing,
 * so without the guard a user who hides the target's category again would have
 * the reset undo it. A new `targetId`, or clearing it, re-arms the guard. A
 * target not loaded yet (live session, thread switch) isn't marked handled.
 */
export function makeDeepLinkFilterReset<TItem, TState>(
  cfg: DeepLinkFilterResetConfig<TItem, TState>,
): DeepLinkFilterResetHook<TItem, TState> {
  return function useDeepLinkFilterReset(
    items: TItem[],
    targetId: string | undefined,
    filters: ResetFilters<TState>,
  ): void {
    // Stable deps: `filters` is a fresh literal every render; its members aren't.
    const { state, setState } = filters;
    const target = useMemo(
      () => (targetId ? cfg.findTarget(items, targetId) : undefined),
      [items, targetId],
    );
    const handled = useRef<string | undefined>(undefined);
    useEffect(() => {
      if (!targetId) {
        handled.current = undefined;
        return;
      }
      if (handled.current === targetId || !target) return;
      handled.current = targetId;
      if (cfg.matches(target, state)) return;
      const next = cfg.revealStateFor(target, state);
      if (next) setState(next, { replace: true });
    }, [targetId, target, state, setState]);
  };
}
