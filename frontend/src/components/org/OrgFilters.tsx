import type { DateRange } from '@/utils/dateRange';
import DateRangeFilter from '@/components/filters/DateRangeFilter';
import ProviderFilter from '@/components/filters/ProviderFilter';
import RepoFilter from '@/components/filters/RepoFilter';
import styles from '@/styles/filterDropdown.module.css';

export interface OrgFiltersValue {
  dateRange: DateRange;
  // Canonical providers (`claude-code`, `codex`). Empty = aggregate across all
  // providers — same wire semantics as the trends filter.
  providers: string[];
  // Repo names (owner/name form) to include. Empty = include every repo
  // (CF-506 semantics, matching /sessions). `includeNoRepo` independently
  // controls whether sessions without a repo count.
  repos: string[];
  includeNoRepo: boolean;
}

interface OrgFiltersProps {
  /**
   * Canonical providers to offer in the dropdown. The page narrows this to
   * `providers_present` after the first response lands so empty providers
   * don't appear; before then it passes the full canonical list.
   */
  availableProviders: string[];
  /** Org-wide repos in the current date range (from `/org/repos`). */
  availableRepos: string[];
  value: OrgFiltersValue;
  onChange: (value: OrgFiltersValue) => void;
}

function OrgFilters({ availableProviders, availableRepos, value, onChange }: OrgFiltersProps) {
  return (
    <div className={styles.container}>
      <ProviderFilter
        availableProviders={availableProviders}
        selectedProviders={value.providers}
        onChange={(providers) => onChange({ ...value, providers })}
      />

      <DateRangeFilter value={value.dateRange} onChange={(dateRange) => onChange({ ...value, dateRange })} />

      <RepoFilter
        availableRepos={availableRepos}
        selectedRepos={value.repos}
        includeNoRepo={value.includeNoRepo}
        onChange={(next) => onChange({ ...value, ...next })}
      />
    </div>
  );
}

export default OrgFilters;
