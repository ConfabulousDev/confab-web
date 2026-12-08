import type { Meta, StoryObj } from '@storybook/react-vite';
import { CodeActivityCard } from './CodeActivityCard';

const meta: Meta<typeof CodeActivityCard> = {
  title: 'Session/Cards/CodeActivityCard',
  component: CodeActivityCard,
  args: {
    // Default provider; Codex* stories override. Every provider shows all
    // rows; Codex additionally gets tooltips on 'Files read' and 'Searches'
    // explaining that both come from Codex's own per-command classification,
    // recorded only from CLI 0.149.1 onward (CF-439, m2ky).
    provider: 'claude-code',
  },
  parameters: {
    layout: 'centered',
  },
  decorators: [
    (Story) => (
      <div style={{ width: '280px', maxWidth: '100%' }}>
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof CodeActivityCard>;

export const Default: Story = {
  args: {
    data: {
      files_read: 42,
      files_modified: 12,
      lines_added: 156,
      lines_removed: 23,
      search_count: 18,
      language_breakdown: {
        go: 24,
        typescript: 18,
        css: 5,
        sql: 3,
      },
    },
    loading: false,
  },
};

export const ManyLanguages: Story = {
  args: {
    data: {
      files_read: 85,
      files_modified: 34,
      lines_added: 520,
      lines_removed: 180,
      search_count: 45,
      language_breakdown: {
        go: 30,
        typescript: 28,
        css: 12,
        sql: 8,
        markdown: 6,
        json: 4,
        yaml: 2,
        other: 3,
      },
    },
    loading: false,
  },
};

export const SingleLanguage: Story = {
  args: {
    data: {
      files_read: 15,
      files_modified: 5,
      lines_added: 200,
      lines_removed: 50,
      search_count: 8,
      language_breakdown: {
        go: 18,
      },
    },
    loading: false,
  },
};

export const NoModifications: Story = {
  args: {
    data: {
      files_read: 25,
      files_modified: 0,
      lines_added: 0,
      lines_removed: 0,
      search_count: 12,
      language_breakdown: {
        typescript: 25,
      },
    },
    loading: false,
  },
  parameters: {
    docs: {
      description: {
        story: 'Session where code was only read/searched, not modified.',
      },
    },
  },
};

export const HeavyModification: Story = {
  args: {
    data: {
      files_read: 8,
      files_modified: 45,
      lines_added: 1250,
      lines_removed: 890,
      search_count: 5,
      language_breakdown: {
        go: 40,
        sql: 10,
      },
    },
    loading: false,
  },
  parameters: {
    docs: {
      description: {
        story: 'Session with heavy code modifications (refactoring).',
      },
    },
  },
};

export const SearchOnly: Story = {
  args: {
    data: {
      files_read: 0,
      files_modified: 0,
      lines_added: 0,
      lines_removed: 0,
      search_count: 25,
      language_breakdown: {},
    },
    loading: false,
  },
  parameters: {
    docs: {
      description: {
        story: 'Session with only searches (Glob/Grep), no file reads or modifications.',
      },
    },
  },
};

export const Loading: Story = {
  args: {
    data: undefined,
    loading: true,
  },
};

/**
 * Codex session from before CLI 0.149.1: Files read and Searches are
 * structurally zero, because that era recorded the shell command line with no
 * indication of its purpose. Both rows are still shown, with tooltips
 * explaining the zero rather than hiding the metric (CF-439, m2ky).
 */
export const CodexPreV149: Story = {
  args: {
    provider: 'codex',
    data: {
      files_read: 0,
      files_modified: 12,
      lines_added: 156,
      lines_removed: 23,
      search_count: 0,
      language_breakdown: {
        go: 8,
        python: 4,
      },
    },
    loading: false,
  },
};

/**
 * Codex session from CLI 0.149.1 or later: `parsed_cmd` classifies each shell
 * command, so Files read and Searches carry real values — the regression m2ky
 * fixed, where every modern Codex session reported an all-zero card.
 */
export const CodexModernEra: Story = {
  args: {
    provider: 'codex',
    data: {
      files_read: 17,
      files_modified: 12,
      lines_added: 192,
      lines_removed: 106,
      search_count: 2,
      language_breakdown: {
        go: 14,
        markdown: 4,
      },
    },
    loading: false,
  },
};

/**
 * Codex variant of ManyLanguages: same visual richness, with the Codex
 * Files-read + Searches tooltips applied.
 */
export const CodexManyLanguages: Story = {
  args: {
    provider: 'codex',
    data: {
      files_read: 0,
      files_modified: 34,
      lines_added: 520,
      lines_removed: 180,
      search_count: 0,
      language_breakdown: {
        go: 12,
        typescript: 9,
        css: 4,
        sql: 3,
        markdown: 2,
        json: 2,
        yaml: 1,
        other: 1,
      },
    },
    loading: false,
  },
};

export const NoLanguages: Story = {
  args: {
    data: {
      files_read: 5,
      files_modified: 2,
      lines_added: 50,
      lines_removed: 10,
      search_count: 3,
      language_breakdown: {},
    },
    loading: false,
  },
  parameters: {
    docs: {
      description: {
        story: 'No language data (e.g. Codex reads that name no file) - no language chart shown.',
      },
    },
  },
};

/**
 * h207: files whose extension maps to no known language (Dockerfile, Makefile,
 * .txt) are counted under "other" rather than dropped, so the chart accounts
 * for every distinct file the session touched.
 */
export const WithOtherBucket: Story = {
  args: {
    data: {
      files_read: 6,
      files_modified: 3,
      lines_added: 40,
      lines_removed: 12,
      search_count: 2,
      language_breakdown: {
        other: 4,
        go: 3,
        yaml: 1,
      },
    },
    loading: false,
  },
};
