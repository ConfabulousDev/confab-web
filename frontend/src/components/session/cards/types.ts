import type { AnalyticsCards, SessionAnalytics } from '@/schemas/api';

/**
 * Props passed to each card component.
 * Using a simpler type that accepts the specific card data or null.
 */
export interface CardProps<T> {
  /** Card data from the API, null if not yet loaded */
  data: T | null;
  /** Whether data is currently being fetched */
  loading: boolean;
  /** Error message if computation failed for this card (graceful degradation) */
  error?: string;
  /** Session provider id (e.g. "claude-code" | "codex"). The panel passes it to
   *  every card; provider-aware cards read their copy from `getAdapter(provider)`. */
  provider: string;
}

/**
 * Panel state a registry entry may read to decide visibility (`shouldRender`)
 * or derive extra props (`getExtraProps`). Built once per render by
 * SessionSummaryPanel — the only place holding every card's data.
 */
export interface CardRenderContext {
  provider: string;
  cards: AnalyticsCards;
  analytics: SessionAnalytics;
  sessionId: string;
  isOwner: boolean;
  /** True while an owner-triggered Smart Recap regeneration is in flight. */
  isRegenerating: boolean;
  /** Owner-only Smart Recap regeneration handler. */
  onRefresh: () => void;
}

/**
 * Definition for a summary card in the registry.
 * Using `any` for the component type to avoid complex generic constraints.
 * Type safety is maintained at the card component level.
 */
export interface CardDefinition {
  /** Unique key matching the backend cards map key */
  key: keyof AnalyticsCards;
  /** Display title for the card header */
  title: string;
  /** React component to render the card */
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  component: React.ComponentType<CardProps<any>>;
  /** Display order (lower = earlier) */
  order: number;
  /** Number of grid columns to span (default: 1), 'full' spans all columns */
  span?: 1 | 2 | 3 | 'full';
  /** Height hint for consistent grid alignment (default: 'standard') */
  size?: 'compact' | 'standard' | 'tall';
  /**
   * The single visibility gate (wtg6). When it returns false the card wrapper
   * is not rendered at all, so no empty grid cell remains. Applied whether or
   * not a poll is in flight; a card error always renders the wrapper (to show
   * the error state). Default (omitted): `data != null`.
   */
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  shouldRender?: (data: any, ctx: CardRenderContext) => boolean;
  /**
   * Extra props beyond `CardProps` (e.g. Smart Recap's quota/refresh, the
   * Conversation card's precomputed token speed). Keeps cards presentational:
   * they receive derived values instead of reaching into other cards' data.
   */
  getExtraProps?: (ctx: CardRenderContext) => Record<string, unknown>;
}
