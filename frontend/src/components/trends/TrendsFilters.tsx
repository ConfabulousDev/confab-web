import { useMemo } from 'react';
import type { DateRange } from '@/utils/dateRange';
import { UserIcon, TokenIcon } from '@/components/icons';
import { PROVIDER_VALUES } from '@/utils/providers';
import { formatModelKey } from '@/utils/formatting';
import DateRangeFilter from '@/components/filters/DateRangeFilter';
import MultiSelectFilter from '@/components/filters/MultiSelectFilter';
import ProviderFilter from '@/components/filters/ProviderFilter';
import RepoFilter from '@/components/filters/RepoFilter';
import styles from '@/styles/filterDropdown.module.css';

export interface TrendsFiltersValue {
  dateRange: DateRange;
  repos: string[];
  includeNoRepo: boolean;
  // CF-424: canonical providers (`claude-code`, `codex`). Empty array =
  // aggregate across all providers (distinct from selecting every provider).
  providers: string[];
  // CF-495: owner emails (lowercased). Empty array = aggregate across all
  // visible owners (distinct from selecting every owner).
  owners: string[];
  // 2hh1: model-family keys (e.g. "opus-4-5", "opus-4-5 · fast"). Empty array =
  // all models. Session-level filter (AND-combined with providers): narrows the
  // whole view to sessions that used a selected model.
  models: string[];
}

interface TrendsFiltersProps {
  repos: string[];
  // CF-495: owner dropdown source. Frontend pins viewer's own email to the
  // top in the rendered dropdown.
  owners: string[];
  // CF-495: viewer's own email (used for self-first ordering in the owner
  // dropdown). Optional — when omitted, owners render in source order.
  selfEmail?: string;
  // 2hh1: model dropdown source (normalized family keys from filter_options).
  models: string[];
  value: TrendsFiltersValue;
  onChange: (value: TrendsFiltersValue) => void;
}

function TrendsFilters({ repos, owners, selfEmail, models, value, onChange }: TrendsFiltersProps) {
  // CF-495: owner dropdown source with viewer's own email pinned to the
  // top. Memoized to keep stable identity for the keyed list.
  const orderedOwners = useMemo(() => {
    if (!selfEmail) return owners;
    const self = selfEmail.toLowerCase();
    if (!owners.some((o) => o.toLowerCase() === self)) return owners;
    return [self, ...owners.filter((o) => o.toLowerCase() !== self)];
  }, [owners, selfEmail]);

  return (
    <div className={styles.container}>
      {/* Provider Filter (CF-424) — leftmost, mirroring FilterChipsBar's coarsest-cut ordering */}
      <ProviderFilter
        availableProviders={[...PROVIDER_VALUES]}
        selectedProviders={value.providers}
        onChange={(providers) => onChange({ ...value, providers })}
      />

      <DateRangeFilter value={value.dateRange} onChange={(dateRange) => onChange({ ...value, dateRange })} />

      <RepoFilter
        availableRepos={repos}
        selectedRepos={value.repos}
        includeNoRepo={value.includeNoRepo}
        onChange={(next) => onChange({ ...value, ...next })}
      />

      {/* Owner Filter (CF-495) — hidden when no owners are visible to the
          caller (single-user self-hosted with no shares). Self is pinned to
          the top of the dropdown so the dominant case is one click. */}
      {orderedOwners.length > 0 && (
        <MultiSelectFilter
          icon={UserIcon}
          label="Owner"
          pluralNoun="owners"
          options={orderedOwners}
          selected={value.owners}
          onChange={(owners) => onChange({ ...value, owners })}
          truncate
        />
      )}

      {/* Model Filter (2hh1) — family-grain; AND-combined with the provider
          filter. Hidden until the visible session set has any per-model data. */}
      {models.length > 0 && (
        <MultiSelectFilter
          icon={TokenIcon}
          label="Model"
          pluralNoun="models"
          options={models}
          selected={value.models}
          onChange={(models) => onChange({ ...value, models })}
          labelFor={formatModelKey}
          truncate
        />
      )}
    </div>
  );
}

export default TrendsFilters;
