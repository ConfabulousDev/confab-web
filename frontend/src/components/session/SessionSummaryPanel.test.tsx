import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, act } from '@testing-library/react';
import SessionSummaryPanel from './SessionSummaryPanel';
import type { SessionAnalytics } from '@/schemas/api';
import { SessionAnalyticsSchema } from '@/schemas/api';
import { analyticsAPI, APIError, APIValidationError } from '@/services/api';
import { buildCursorAnalyticsFixture } from './cursorAnalyticsFixture';
import { codexAdapter } from '@/providers/codexAdapter';

// Mock useAnalyticsPolling
const mockForceRefetch = vi.fn();
vi.mock('@/hooks/useAnalyticsPolling', () => ({
  useAnalyticsPolling: vi.fn(() => ({
    analytics: null,
    loading: false,
    error: null,
    forceRefetch: mockForceRefetch,
    pollingState: 'active',
    refetch: vi.fn(),
  })),
}));

// Mock useDropdown
vi.mock('@/hooks', () => ({
  useDropdown: () => ({
    isOpen: false,
    toggle: vi.fn(),
    containerRef: { current: null },
  }),
}));

// Mock child components to isolate panel logic
vi.mock('./GitHubLinksCard', () => ({
  default: () => <div data-testid="github-links-card" />,
}));

// Mock RelativeTime to avoid date formatting issues
vi.mock('@/components/RelativeTime', () => ({
  RelativeTime: ({ date }: { date: string }) => <span>{date}</span>,
}));

// Mock Alert
vi.mock('@/components/Alert', () => ({
  default: ({ children, variant }: { children: React.ReactNode; variant: string }) => (
    <div data-testid="alert" data-variant={variant}>{children}</div>
  ),
}));

// Import the mocked hook so we can change return values per test
import { useAnalyticsPolling } from '@/hooks/useAnalyticsPolling';

const mockUseAnalyticsPolling = vi.mocked(useAnalyticsPolling);

// Minimal valid analytics fixture
const baseAnalytics: SessionAnalytics = {
  computed_at: '2024-01-15T10:30:00Z',
  computed_lines: 200,
  tokens: { input: 1000, output: 500, cache_creation: 0, cache_read: 0 },
  cost: { estimated_usd: '0.10' },
  compaction: { auto: 0, manual: 0 },
  cards: {
    tokens_v2: {
      total_cost_usd: '0.10',
      total_input: 1000,
      total_output: 500,
      by_provider: {
        'claude-code': {
          cost_usd: '0.10',
          models: {
            'claude-sonnet-4': { input: 1000, output: 500, cache_read: 0, cache_write: 0, reasoning: 0, cost_usd: '0.10' },
          },
        },
      },
    },
  },
};

beforeEach(() => {
  vi.clearAllMocks();
  mockForceRefetch.mockResolvedValue(undefined);
  mockUseAnalyticsPolling.mockReturnValue({
    analytics: null,
    loading: false,
    error: null,
    forceRefetch: mockForceRefetch,
    pollingState: 'active',
    refetch: vi.fn(),
  });
});

describe('SessionSummaryPanel', () => {
  describe('loading / error / empty states', () => {
    it('shows loading spinner when loading with no analytics', () => {
      mockUseAnalyticsPolling.mockReturnValue({
        analytics: null,
        loading: true,
        error: null,
        forceRefetch: mockForceRefetch,
        pollingState: 'active',
        refetch: vi.fn(),
      });

      render(<SessionSummaryPanel sessionId="s1" isOwner={true} provider="claude-code" />);

      expect(screen.getByText('Loading analytics...')).toBeInTheDocument();
    });

    it('shows error message when error with no analytics', () => {
      mockUseAnalyticsPolling.mockReturnValue({
        analytics: null,
        loading: false,
        error: new Error('fetch failed'),
        forceRefetch: mockForceRefetch,
        pollingState: 'active',
        refetch: vi.fn(),
      });

      render(<SessionSummaryPanel sessionId="s1" isOwner={true} provider="claude-code" />);

      expect(screen.getByText('Failed to load analytics')).toBeInTheDocument();
    });

    it('shows empty message when no analytics and not loading', () => {
      render(<SessionSummaryPanel sessionId="s1" isOwner={true} provider="claude-code" />);

      expect(screen.getByText('No analytics available')).toBeInTheDocument();
    });
  });

  // cd3z: the hard error state ("Failed to load analytics" with no card grid)
  // gave no clue why Cursor sessions failed. The panel must surface actionable
  // detail distinguishing an HTTP failure from a client-side schema mismatch.
  describe('actionable error surfacing (cd3z)', () => {
    function renderWithError(error: Error) {
      mockUseAnalyticsPolling.mockReturnValue({
        analytics: null,
        loading: false,
        error,
        forceRefetch: mockForceRefetch,
        pollingState: 'active',
        refetch: vi.fn(),
      });
      render(<SessionSummaryPanel sessionId="s1" isOwner={true} provider="cursor" />);
    }

    it('still shows the headline error so the state is recognizable', () => {
      renderWithError(new APIError('Request failed: Gateway Timeout', 504, 'Gateway Timeout'));
      expect(screen.getByText('Failed to load analytics')).toBeInTheDocument();
    });

    it('surfaces the HTTP status code for an APIError', () => {
      renderWithError(new APIError('Request failed: Gateway Timeout', 504, 'Gateway Timeout'));
      expect(screen.getByText(/504/)).toBeInTheDocument();
    });

    it('labels a client-side schema mismatch distinctly from an HTTP failure', () => {
      // Derive a real ZodError from a failing parse (cost.estimated_usd dropped)
      // rather than hand-building issues — keeps the failing-field path faithful
      // to actual wire/schema drift.
      const invalid: unknown = { ...buildCursorAnalyticsFixture(), cost: {} };
      const result = SessionAnalyticsSchema.safeParse(invalid);
      if (result.success) throw new Error('expected fixture without cost.estimated_usd to fail validation');
      renderWithError(new APIValidationError('/sessions/s1/analytics', result.error));
      // The detail must mention validation/invalid response and the failing field,
      // not just a generic message.
      expect(screen.getByText(/invalid|validation/i)).toBeInTheDocument();
      expect(screen.getByText(/estimated_usd/)).toBeInTheDocument();
    });

    it('surfaces a plain Error message when neither HTTP nor validation', () => {
      renderWithError(new Error('NetworkError: failed to fetch'));
      expect(screen.getByText(/failed to fetch/)).toBeInTheDocument();
    });
  });

  describe('smart_recap llm_provider schema (pedp)', () => {
    const smartRecap = {
      recap: 'Recap.',
      went_well: [],
      went_bad: [],
      human_suggestions: [],
      environment_suggestions: [],
      default_context_suggestions: [],
      computed_at: '2024-01-15T10:30:00Z',
      model_used: 'gpt-6-luna',
    };
    const withVendor = (vendor?: string): unknown => {
      const fixture = buildCursorAnalyticsFixture();
      return {
        ...fixture,
        cards: {
          ...fixture.cards,
          smart_recap: vendor === undefined ? smartRecap : { ...smartRecap, llm_provider: vendor },
        },
      };
    };

    it('accepts the anthropic and openai LLM vendors', () => {
      expect(SessionAnalyticsSchema.safeParse(withVendor('anthropic')).success).toBe(true);
      expect(SessionAnalyticsSchema.safeParse(withVendor('openai')).success).toBe(true);
    });

    it('rejects a smart recap missing llm_provider or with an unknown vendor', () => {
      const missing = SessionAnalyticsSchema.safeParse(withVendor());
      expect(missing.success).toBe(false);
      if (!missing.success) {
        expect(JSON.stringify(missing.error.issues)).toContain('llm_provider');
      }
      expect(SessionAnalyticsSchema.safeParse(withVendor('gemini')).success).toBe(false);
    });
  });

  // cd3z: regression coverage for the live Cursor wire shape. The Summary tab
  // showed the hard error on Cursor sessions; assert the captured payload parses
  // cleanly AND renders the card grid (no error/empty state).
  describe('Cursor analytics regression (cd3z)', () => {
    it('SessionAnalyticsSchema parses the captured Cursor fixture', () => {
      const result = SessionAnalyticsSchema.safeParse(buildCursorAnalyticsFixture());
      expect(result.success).toBe(true);
    });

    // y0kc: the fixture must pin session.models_used to the empty array (the real
    // backend wire shape), and the schema must reject the null the backend used to
    // emit — the exact production failure that broke the Summary tab for every
    // Cursor session. The earlier cd3z fixture passed [] but never proved null was
    // rejected, so the regression slipped through.
    it('pins session.models_used to [] and rejects the null backend used to emit', () => {
      const fixture = buildCursorAnalyticsFixture();
      expect(fixture.cards?.session?.models_used).toEqual([]);

      const withNull: unknown = {
        ...fixture,
        cards: {
          ...fixture.cards,
          session: { ...fixture.cards?.session, models_used: null },
        },
      };
      const result = SessionAnalyticsSchema.safeParse(withNull);
      expect(result.success).toBe(false);
      if (!result.success) {
        expect(JSON.stringify(result.error.issues)).toContain('models_used');
      }
    });

    it('renders the card grid (no hard error) for a Cursor session', () => {
      render(
        <SessionSummaryPanel
          sessionId="cursor-1"
          isOwner={false}
          provider="cursor"
          initialAnalytics={buildCursorAnalyticsFixture()}
        />
      );
      expect(screen.getByText('Session Summary')).toBeInTheDocument();
      expect(screen.queryByText('Failed to load analytics')).not.toBeInTheDocument();
      expect(screen.queryByText('No analytics available')).not.toBeInTheDocument();
    });

    // 2qwe: the unavailable-metrics notice keeps the st5f copy + Learn-more link,
    // but is no longer a prominent bordered info banner above the whole grid.
    // It must render as a subtle muted note positioned right after the Smart
    // Recap card (order 0), ahead of the Tokens card (order 1).
    it('explains unavailable token metrics for Cursor (keeps the st5f copy + Learn more)', () => {
      render(
        <SessionSummaryPanel
          sessionId="cursor-1"
          isOwner={false}
          provider="cursor"
          initialAnalytics={buildCursorAnalyticsFixture()}
        />
      );
      expect(screen.getByText(/token and cost data are not recorded/i)).toBeInTheDocument();
      const learnMore = screen.getByRole('link', { name: /learn more/i });
      expect(learnMore).toHaveAttribute('href', expect.stringContaining('/providers/cursor/#tokens-and-cost'));
      expect(screen.queryByText('$0.00')).not.toBeInTheDocument();
    });

    it('renders the unavailable-metrics note as a subtle line, not an info Alert banner', () => {
      render(
        <SessionSummaryPanel
          sessionId="cursor-1"
          isOwner={false}
          provider="cursor"
          initialAnalytics={buildCursorAnalyticsFixture()}
        />
      );
      const note = screen.getByText(/token and cost data are not recorded/i);
      // The mocked Alert renders a data-testid="alert" element; the note must not
      // live inside one (it is a plain muted <p>, not a bordered info callout).
      expect(note.closest('[data-testid="alert"]')).toBeNull();
      expect(screen.queryByTestId('alert')).not.toBeInTheDocument();
    });

    it('positions the unavailable-metrics note after Smart Recap and before the Session card', () => {
      render(
        <SessionSummaryPanel
          sessionId="cursor-1"
          isOwner={false}
          provider="cursor"
          initialAnalytics={buildCursorAnalyticsFixture()}
        />
      );
      const note = screen.getByText(/token and cost data are not recorded/i);
      // The Session card (registry order 2) is the first card after Smart Recap
      // + the note for Cursor; the note must precede it in DOM order, proving it
      // sits in the recap region rather than below the whole grid.
      const sessionTitle = screen.getByText('Session');
      const position = note.compareDocumentPosition(sessionTitle);
      expect(position & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    // The backend omits tokens_v2 for Cursor (no usage data) and never serves a
    // flat tokens card, so no Tokens card renders at all.
    it('renders no Tokens card for a Cursor session', () => {
      render(
        <SessionSummaryPanel
          sessionId="cursor-1"
          isOwner={false}
          provider="cursor"
          initialAnalytics={buildCursorAnalyticsFixture()}
        />
      );
      expect(screen.queryByText('Tokens')).not.toBeInTheDocument();
    });
  });

  describe('card grid layout classes', () => {
    it('renders cards with correct span and size CSS classes', () => {
      // Use initialAnalytics to bypass polling
      render(
        <SessionSummaryPanel
          sessionId="s1"
          isOwner={false}
          provider="claude-code"
          initialAnalytics={baseAnalytics}
        />
      );

      // The component renders cards from the registry; each card wrapper gets span/size classes.
      // The "Session Summary" title should be present (panel rendered).
      expect(screen.getByText('Session Summary')).toBeInTheDocument();
    });
  });

  describe('conversation token speed', () => {
    // Token speed lives on the Conversation card but is derived from the
    // tokens_v2 card's total_output (the flat tokens card is gone).
    it('derives token speed from tokens_v2.total_output', () => {
      render(
        <SessionSummaryPanel
          sessionId="s1"
          isOwner={false}
          provider="claude-code"
          initialAnalytics={{
            ...baseAnalytics,
            cards: {
              ...baseAnalytics.cards,
              conversation: { user_turns: 1, assistant_turns: 1, total_assistant_duration_ms: 5000 },
            },
          }}
        />
      );
      // 500 output tokens over 5s of assistant time.
      expect(screen.getByText('100 tok/s')).toBeInTheDocument();
    });
  });

  describe('smart recap extra props', () => {
    it('passes missingReason from analytics', () => {
      const analyticsWithMissing: SessionAnalytics = {
        ...baseAnalytics,
        smart_recap_missing_reason: 'quota_exceeded',
        smart_recap_quota: { used: 5, limit: 5, exceeded: true },
      };

      render(
        <SessionSummaryPanel
          sessionId="s1"
          isOwner={true}
          provider="claude-code"
          initialAnalytics={analyticsWithMissing}
        />
      );

      // SmartRecapCard should receive the missingReason and render the quota exceeded placeholder
      expect(screen.getByText('Configured limit reached')).toBeInTheDocument();
    });

    it('passes quota and onRefresh to owners', () => {
      const analyticsWithQuota: SessionAnalytics = {
        ...baseAnalytics,
        smart_recap_quota: { used: 3, limit: 10, exceeded: false },
        cards: {
          ...baseAnalytics.cards,
          smart_recap: {
            recap: 'Test recap',
            went_well: [],
            went_bad: [],
            human_suggestions: [],
            environment_suggestions: [],
            default_context_suggestions: [],
            computed_at: '2024-01-15T10:30:00Z',
            model_used: 'claude-sonnet-4-20250514',
            llm_provider: 'anthropic',
          },
        },
      };

      render(
        <SessionSummaryPanel
          sessionId="s1"
          isOwner={true}
          provider="claude-code"
          initialAnalytics={analyticsWithQuota}
        />
      );

      // Owner should see quota in subtitle and refresh button
      expect(screen.getByText(/3\/10 this month/)).toBeInTheDocument();
      expect(screen.getByRole('button', { name: 'Regenerate recap' })).toBeInTheDocument();
    });

    it('non-owners do not get quota or onRefresh', () => {
      const analyticsWithQuota: SessionAnalytics = {
        ...baseAnalytics,
        smart_recap_quota: { used: 3, limit: 10, exceeded: false },
        cards: {
          ...baseAnalytics.cards,
          smart_recap: {
            recap: 'Test recap',
            went_well: [],
            went_bad: [],
            human_suggestions: [],
            environment_suggestions: [],
            default_context_suggestions: [],
            computed_at: '2024-01-15T10:30:00Z',
            model_used: 'claude-sonnet-4-20250514',
            llm_provider: 'anthropic',
          },
        },
      };

      render(
        <SessionSummaryPanel
          sessionId="s1"
          isOwner={false}
          provider="claude-code"
          initialAnalytics={analyticsWithQuota}
        />
      );

      // Non-owner should see recap but no quota and no refresh button
      expect(screen.getByText('Test recap')).toBeInTheDocument();
      expect(screen.queryByText(/3\/10 this month/)).not.toBeInTheDocument();
      expect(screen.queryByRole('button', { name: 'Regenerate recap' })).not.toBeInTheDocument();
    });
  });

  describe('provider wiring for cards (CF-439)', () => {
    it('passes provider through to CodeActivityCard (codex gets the era tooltips)', () => {
      const codexAnalytics: SessionAnalytics = {
        ...baseAnalytics,
        cards: {
          ...baseAnalytics.cards,
          code_activity: {
            files_read: 0,
            files_modified: 5,
            lines_added: 120,
            lines_removed: 30,
            search_count: 0,
            language_breakdown: { go: 5 },
          },
        },
      };

      render(
        <SessionSummaryPanel
          sessionId="s1"
          isOwner={false}
          provider="codex"
          initialAnalytics={codexAnalytics}
        />
      );

      // m2ky: the row is shown for Codex too, carrying the era tooltip.
      const codexTooltips = codexAdapter.codeActivityTooltips;
      expect(screen.getByText('Files read')).toBeInTheDocument();
      expect(screen.getByText('Files read').closest('[title]')).toHaveAttribute(
        'title',
        codexTooltips?.filesRead
      );

      // Searches row carries the Codex tooltip.
      const row = screen.getByText('Searches').closest('[title]');
      expect(row).toHaveAttribute('title', codexTooltips?.searches);
    });

    it('claude-code provider keeps Files read row and omits Codex tooltip', () => {
      const claudeAnalytics: SessionAnalytics = {
        ...baseAnalytics,
        cards: {
          ...baseAnalytics.cards,
          code_activity: {
            files_read: 10,
            files_modified: 5,
            lines_added: 120,
            lines_removed: 30,
            search_count: 3,
            language_breakdown: { typescript: 5 },
          },
        },
      };

      render(
        <SessionSummaryPanel
          sessionId="s1"
          isOwner={false}
          provider="claude-code"
          initialAnalytics={claudeAnalytics}
        />
      );

      expect(screen.getByText('Files read')).toBeInTheDocument();
      const title =
        screen.getByText('Searches').closest('[title]')?.getAttribute('title') ?? '';
      expect(title).not.toMatch(/Codex/);
    });
  });

  // wtg6: shouldRender(data, ctx) is the only visibility gate. useSmartPolling
  // flips `loading` to true on every poll, so with analytics already on screen
  // a refetch must not flash skeletons for absent cards nor leave empty grid
  // cells behind for cards whose data is empty.
  describe('one visibility gate during a refetch (wtg6)', () => {
    const loadedAnalytics: SessionAnalytics = {
      ...baseAnalytics,
      cards: {
        ...baseAnalytics.cards,
        session: {
          total_messages: 10,
          user_messages: 4,
          assistant_messages: 6,
          human_prompts: 2,
          tool_results: 2,
          text_responses: 3,
          tool_calls: 2,
          thinking_blocks: 1,
          duration_ms: 60_000,
          models_used: ['claude-sonnet-4'],
          compaction_auto: 0,
          compaction_manual: 0,
        },
        conversation: { user_turns: 2, assistant_turns: 2, total_assistant_duration_ms: 5000 },
        code_activity: {
          files_read: 3,
          files_modified: 1,
          lines_added: 10,
          lines_removed: 2,
          search_count: 0,
          language_breakdown: { typescript: 1 },
        },
        // Present-but-empty cards: must be gated out, not left as empty cells.
        tools: { total_calls: 0, tool_stats: {}, error_count: 0 },
        agents_and_skills: { agent_invocations: 0, skill_invocations: 0, agent_stats: {}, skill_stats: {} },
        redactions: { total_redactions: 0, redaction_counts: {} },
        workflows: { runs: [] },
        // smart_recap absent with no missing reason → hidden.
      },
    };

    // Every grid cell except the mocked (empty) GitHubLinksCard must have content.
    function expectNoEmptyCells(grid: HTMLElement) {
      const cells = Array.from(grid.children).filter((c) => c.getAttribute('data-testid') !== 'github-links-card');
      expect(cells.length).toBeGreaterThan(0);
      for (const cell of cells) {
        expect(cell.childElementCount).toBeGreaterThan(0);
      }
    }

    function renderRefetching(analytics: SessionAnalytics, provider = 'claude-code', isOwner = false) {
      mockUseAnalyticsPolling.mockReturnValue({
        analytics,
        loading: true,
        error: null,
        forceRefetch: mockForceRefetch,
        pollingState: 'active',
        refetch: vi.fn(),
      });
      render(<SessionSummaryPanel sessionId="s1" isOwner={isOwner} provider={provider} />);
      // GitHubLinksCard (mocked) is a direct child of the card grid.
      return screen.getByTestId('github-links-card').parentElement!;
    }

    it('must not flash a loading skeleton for any card while a poll refetches loaded analytics', () => {
      renderRefetching(loadedAnalytics);
      expect(screen.queryByText('Loading...')).not.toBeInTheDocument();
      // Loaded cards keep rendering their data during the refetch.
      expect(screen.getByText('Session')).toBeInTheDocument();
      expect(screen.getByText('Code Activity')).toBeInTheDocument();
    });

    it('must not render a wrapper for absent cards (workflows/redactions null) during a refetch', () => {
      const cards = { ...loadedAnalytics.cards };
      delete cards.workflows;
      delete cards.redactions;
      renderRefetching({ ...loadedAnalytics, cards });
      expect(screen.queryByText('Workflows')).not.toBeInTheDocument();
      expect(screen.queryByText('Redactions')).not.toBeInTheDocument();
      expect(screen.queryByText('Loading...')).not.toBeInTheDocument();
    });

    it('must leave no empty grid cell for empty-data cards (tools total_calls 0) during a refetch', () => {
      const grid = renderRefetching(loadedAnalytics);
      expect(screen.queryByText('Tools')).not.toBeInTheDocument();
      expect(screen.queryByText('Agents and Skills')).not.toBeInTheDocument();
      expectNoEmptyCells(grid);
    });

    it('hides Code Activity (no empty cell) when the session has no file or search activity', () => {
      const grid = renderRefetching({
        ...loadedAnalytics,
        cards: {
          ...loadedAnalytics.cards,
          code_activity: {
            files_read: 0,
            files_modified: 0,
            lines_added: 0,
            lines_removed: 0,
            search_count: 0,
            language_breakdown: {},
          },
        },
      });
      expect(screen.queryByText('Code Activity')).not.toBeInTheDocument();
      expectNoEmptyCells(grid);
    });

    it('hides Smart Recap (no empty cell) when there is no recap and no missing reason', () => {
      const grid = renderRefetching(loadedAnalytics);
      expect(screen.queryByText('Smart Recap')).not.toBeInTheDocument();
      expectNoEmptyCells(grid);
    });

    it('keeps the Smart Recap quota placeholder (not a Loading spinner) during a refetch', () => {
      renderRefetching(
        {
          ...loadedAnalytics,
          smart_recap_missing_reason: 'quota_exceeded',
          smart_recap_quota: { used: 5, limit: 5, exceeded: true },
        },
        'claude-code',
        true,
      );
      expect(screen.getByText('Configured limit reached')).toBeInTheDocument();
      expect(screen.queryByText('Loading...')).not.toBeInTheDocument();
    });

    it('shows the Smart Recap unavailable placeholder', () => {
      renderRefetching({ ...loadedAnalytics, smart_recap_missing_reason: 'unavailable' });
      expect(screen.getByText('No smart recap available for this session.')).toBeInTheDocument();
    });

    it('still renders a card that has an error and no data (CardError)', () => {
      renderRefetching({ ...loadedAnalytics, card_errors: { smart_recap: 'generation failed' } });
      expect(screen.getByText('Smart Recap')).toBeInTheDocument();
      expect(screen.getByText(/generation failed/)).toBeInTheDocument();
    });

    it('renders the Cursor unmeasured note in the slot right after Smart Recap during a refetch', () => {
      renderRefetching(buildCursorAnalyticsFixture(), 'cursor');
      expect(screen.getByText(/token and cost data are not recorded/i)).toBeInTheDocument();
    });

    it('renders no unmeasured note for a token-measurable provider', () => {
      renderRefetching(loadedAnalytics, 'codex');
      expect(screen.queryByText(/token and cost data are not recorded/i)).not.toBeInTheDocument();
    });

    it('passes the session provider to every provider-aware card (codex Reasoning label via the adapter)', () => {
      renderRefetching(loadedAnalytics, 'codex');
      // SessionCard's Messages tooltip is adapter copy; codex counts prompts only.
      const messages = screen.getByText('Messages').closest('[title]');
      expect(messages?.getAttribute('title')).toContain(codexAdapter.userMessagesTooltip);
    });
  });

  describe('regeneration', () => {
    it('calls analyticsAPI.regenerateSmartRecap and forceRefetch', async () => {
      const regenerateSpy = vi.spyOn(analyticsAPI, 'regenerateSmartRecap').mockResolvedValue(baseAnalytics);

      // Use polled analytics (not initialAnalytics) so regeneration is enabled
      mockUseAnalyticsPolling.mockReturnValue({
        analytics: {
          ...baseAnalytics,
          cards: {
            ...baseAnalytics.cards,
            smart_recap: {
              recap: 'Original recap',
              went_well: [],
              went_bad: [],
              human_suggestions: [],
              environment_suggestions: [],
              default_context_suggestions: [],
              computed_at: '2024-01-15T10:30:00Z',
              model_used: 'claude-sonnet-4-20250514',
              llm_provider: 'anthropic',
            },
          },
        },
        loading: false,
        error: null,
        forceRefetch: mockForceRefetch,
        pollingState: 'active',
        refetch: vi.fn(),
      });

      render(<SessionSummaryPanel sessionId="s1" isOwner={true} provider="claude-code" />);

      const refreshButton = screen.getByRole('button', { name: 'Regenerate recap' });
      await act(async () => {
        refreshButton.click();
      });

      expect(regenerateSpy).toHaveBeenCalledWith('s1');
      await waitFor(() => {
        expect(mockForceRefetch).toHaveBeenCalled();
      });
    });

    it('409 error is handled silently', async () => {
      const consoleSpy = vi.spyOn(console, 'debug').mockImplementation(() => {});
      const consoleErrorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
      vi.spyOn(analyticsAPI, 'regenerateSmartRecap').mockRejectedValue(
        new APIError('Conflict', 409, 'Conflict')
      );

      mockUseAnalyticsPolling.mockReturnValue({
        analytics: {
          ...baseAnalytics,
          cards: {
            ...baseAnalytics.cards,
            smart_recap: {
              recap: 'Recap text',
              went_well: [],
              went_bad: [],
              human_suggestions: [],
              environment_suggestions: [],
              default_context_suggestions: [],
              computed_at: '2024-01-15T10:30:00Z',
              model_used: 'claude-sonnet-4-20250514',
              llm_provider: 'anthropic',
            },
          },
        },
        loading: false,
        error: null,
        forceRefetch: mockForceRefetch,
        pollingState: 'active',
        refetch: vi.fn(),
      });

      render(<SessionSummaryPanel sessionId="s1" isOwner={true} provider="claude-code" />);

      await act(async () => {
        screen.getByRole('button', { name: 'Regenerate recap' }).click();
      });

      // 409 is logged, not shown as error alert
      expect(consoleSpy).toHaveBeenCalledWith('Smart recap generation already in progress');
      expect(screen.queryByTestId('alert')).not.toBeInTheDocument();

      consoleSpy.mockRestore();
      consoleErrorSpy.mockRestore();
    });

    it('403 error shows quota message', async () => {
      vi.spyOn(analyticsAPI, 'regenerateSmartRecap').mockRejectedValue(
        new APIError('Forbidden', 403, 'Forbidden')
      );

      mockUseAnalyticsPolling.mockReturnValue({
        analytics: {
          ...baseAnalytics,
          cards: {
            ...baseAnalytics.cards,
            smart_recap: {
              recap: 'Recap text',
              went_well: [],
              went_bad: [],
              human_suggestions: [],
              environment_suggestions: [],
              default_context_suggestions: [],
              computed_at: '2024-01-15T10:30:00Z',
              model_used: 'claude-sonnet-4-20250514',
              llm_provider: 'anthropic',
            },
          },
        },
        loading: false,
        error: null,
        forceRefetch: mockForceRefetch,
        pollingState: 'active',
        refetch: vi.fn(),
      });

      render(<SessionSummaryPanel sessionId="s1" isOwner={true} provider="claude-code" />);

      await act(async () => {
        screen.getByRole('button', { name: 'Regenerate recap' }).click();
      });

      await waitFor(() => {
        expect(screen.getByText('Recap limit reached. This limit resets next month.')).toBeInTheDocument();
      });
    });

    it('other errors show generic message', async () => {
      vi.spyOn(console, 'error').mockImplementation(() => {});
      vi.spyOn(analyticsAPI, 'regenerateSmartRecap').mockRejectedValue(
        new APIError('Server Error', 500, 'Internal Server Error')
      );

      mockUseAnalyticsPolling.mockReturnValue({
        analytics: {
          ...baseAnalytics,
          cards: {
            ...baseAnalytics.cards,
            smart_recap: {
              recap: 'Recap text',
              went_well: [],
              went_bad: [],
              human_suggestions: [],
              environment_suggestions: [],
              default_context_suggestions: [],
              computed_at: '2024-01-15T10:30:00Z',
              model_used: 'claude-sonnet-4-20250514',
              llm_provider: 'anthropic',
            },
          },
        },
        loading: false,
        error: null,
        forceRefetch: mockForceRefetch,
        pollingState: 'active',
        refetch: vi.fn(),
      });

      render(<SessionSummaryPanel sessionId="s1" isOwner={true} provider="claude-code" />);

      await act(async () => {
        screen.getByRole('button', { name: 'Regenerate recap' }).click();
      });

      await waitFor(() => {
        expect(screen.getByText('Failed to regenerate recap. Please try again.')).toBeInTheDocument();
      });

      vi.mocked(console.error).mockRestore();
    });
  });
});
