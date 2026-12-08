import { describe, it, expect } from 'vitest';
import { render } from '@testing-library/react';
import { CodeActivityCard, LanguageTooltip } from './CodeActivityCard';
import type { CodeActivityCardData } from '@/schemas/api';
import { codexAdapter } from '@/providers/codexAdapter';

const CODEX_TOOLTIPS = codexAdapter.codeActivityTooltips;

function makeData(overrides: Partial<CodeActivityCardData> = {}): CodeActivityCardData {
  return {
    files_read: 10,
    files_modified: 5,
    lines_added: 200,
    lines_removed: 50,
    search_count: 3,
    language_breakdown: { typescript: 8, python: 4 },
    ...overrides,
  };
}

describe('CodeActivityCard', () => {
  it('renders all stat rows', () => {
    const { getByText } = render(
      <CodeActivityCard data={makeData()} loading={false} provider="claude-code" />
    );
    expect(getByText('Files read')).toBeInTheDocument();
    expect(getByText('Files modified')).toBeInTheDocument();
    expect(getByText('Lines added')).toBeInTheDocument();
    expect(getByText('Lines removed')).toBeInTheDocument();
    expect(getByText('Searches')).toBeInTheDocument();
  });

  it('shows Languages section and chart when language_breakdown is non-empty', () => {
    const { getByText, getAllByTestId } = render(
      <CodeActivityCard data={makeData()} loading={false} provider="claude-code" />
    );
    expect(getByText('Languages')).toBeInTheDocument();
    expect(getAllByTestId('recharts-stub').length).toBeGreaterThan(0);
  });

  it('omits chart when language_breakdown is empty', () => {
    const { queryByText, queryByTestId } = render(
      <CodeActivityCard
        data={makeData({ language_breakdown: {} })}
        loading={false}
        provider="claude-code"
      />
    );
    expect(queryByText('Languages')).toBeNull();
    expect(queryByTestId('recharts-stub')).toBeNull();
  });

  // h207: language_breakdown keys are language labels ("typescript", "other"),
  // not raw extensions, for every provider — so no "." prefix.
  describe('language tooltip (h207)', () => {
    function renderTooltip(language: string, count: number) {
      return render(
        <LanguageTooltip
          active
          payload={[{ name: 'count', value: count, dataKey: 'count', payload: { language, count } }]}
        />
      );
    }

    it('shows the language label without a leading dot', () => {
      const { getByText, queryByText } = renderTooltip('typescript', 3);
      expect(getByText('typescript')).toBeInTheDocument();
      expect(queryByText('.typescript')).toBeNull();
      expect(getByText('3 files')).toBeInTheDocument();
    });

    it('shows the other bucket and a singular file count', () => {
      const { getByText } = renderTooltip('other', 1);
      expect(getByText('other')).toBeInTheDocument();
      expect(getByText('1 file')).toBeInTheDocument();
    });

    it('renders nothing when inactive', () => {
      const { container } = render(<LanguageTooltip active={false} payload={[]} />);
      expect(container).toBeEmptyDOMElement();
    });
  });

  it('renders loading state', () => {
    const { getByText } = render(
      <CodeActivityCard data={null} loading={true} provider="claude-code" />
    );
    expect(getByText('Code Activity')).toBeInTheDocument();
    expect(getByText('Loading...')).toBeInTheDocument();
  });

  it('renders CardError', () => {
    const { getByText } = render(
      <CodeActivityCard data={null} loading={false} error="bad" provider="claude-code" />
    );
    expect(getByText(/Failed to compute: bad/)).toBeInTheDocument();
  });

  describe('provider-aware UX (CF-439)', () => {
    // m2ky: the Files-read row used to be hidden for Codex because the value
    // was structurally always 0. Codex >=0.149.1 reports it for real, so the
    // row is shown for every provider and a tooltip explains the older-era 0.
    it('shows Files read row with an era tooltip when provider is codex', () => {
      const { getByText } = render(
        <CodeActivityCard
          data={makeData({ files_read: 17, files_modified: 5 })}
          loading={false}
          provider="codex"
        />
      );
      expect(getByText('Files read')).toBeInTheDocument();
      expect(getByText('17')).toBeInTheDocument();
      expect(getByText('Files read').closest('[title]')).toHaveAttribute(
        'title',
        CODEX_TOOLTIPS?.filesRead
      );
      // Other rows still render.
      expect(getByText('Files modified')).toBeInTheDocument();
      expect(getByText('Lines added')).toBeInTheDocument();
      expect(getByText('Lines removed')).toBeInTheDocument();
      expect(getByText('Searches')).toBeInTheDocument();
    });

    // The copy is the user's only explanation for a zero on an old session, so
    // pin the one fact it must carry rather than the whole sentence.
    it('names the Codex version that starts recording both figures', () => {
      expect(CODEX_TOOLTIPS?.filesRead).toContain('0.149.1');
      expect(CODEX_TOOLTIPS?.searches).toContain('0.149.1');
    });

    it('shows Files read row when provider is claude-code', () => {
      const { getByText } = render(
        <CodeActivityCard
          data={makeData({ files_read: 10, files_modified: 5 })}
          loading={false}
          provider="claude-code"
        />
      );
      expect(getByText('Files read')).toBeInTheDocument();
    });

    it('sets the Codex tooltip on the Searches row when provider is codex', () => {
      const { getByText } = render(
        <CodeActivityCard
          data={makeData({ files_modified: 5, search_count: 0 })}
          loading={false}
          provider="codex"
        />
      );
      // The StatRow places `title` on its outer wrapper (`.statRow`).
      const row = getByText('Searches').closest('[title]');
      expect(row).toHaveAttribute('title', CODEX_TOOLTIPS?.searches);
    });

    it('does not set a Codex tooltip on Searches row when provider is claude-code', () => {
      const { getByText } = render(
        <CodeActivityCard
          data={makeData({ files_modified: 5, search_count: 3 })}
          loading={false}
          provider="claude-code"
        />
      );
      // Either no title attribute, or a falsy/empty title — no Codex-specific text.
      const title = getByText('Searches').closest('[title]')?.getAttribute('title') ?? '';
      expect(title).not.toMatch(/Codex/);
      expect(title).not.toMatch(/web_search_call/);
    });
  });
});
