import { RobotIcon } from '@/components/icons';
import { getProviderIcon } from '@/components/providerIcon';
import { providerLabel } from '@/utils/providers';
import MultiSelectFilter from './MultiSelectFilter';

export interface ProviderFilterProps {
  /** Canonical providers to offer (e.g. PROVIDER_VALUES, or a narrowed list). */
  availableProviders: string[];
  /** Currently selected providers. Empty = all providers. */
  selectedProviders: string[];
  /** Emits the next provider selection. */
  onChange: (providers: string[]) => void;
}

/**
 * Shared Provider dropdown for OrgFilters and TrendsFilters (CF-508). The
 * option source is supplied via `availableProviders` (Org narrows to
 * `providers_present`; Trends passes the full `PROVIDER_VALUES`). Preserves
 * the CF-424 contract: empty `providers[]` = "All Providers" and there is no
 * Select-all affordance.
 */
function ProviderFilter({ availableProviders, selectedProviders, onChange }: ProviderFilterProps) {
  return (
    <MultiSelectFilter
      icon={RobotIcon}
      label="Provider"
      pluralNoun="providers"
      options={availableProviders}
      selected={selectedProviders}
      onChange={onChange}
      labelFor={providerLabel}
      iconFor={getProviderIcon}
    />
  );
}

export default ProviderFilter;
