import { useState, useEffect, useRef, useCallback, Fragment, type ReactNode } from 'react';
import { useDropdown } from '@/hooks';
import { SearchIcon, RepoIcon, BranchIcon, UserIcon, CheckIcon, RobotIcon } from './icons';
import { getProviderIcon } from './providerIcon';
import type { SessionFilterOptions } from '@/schemas/api';
import { PROVIDER_VALUES, providerLabel } from '@/utils/providers';
import styles from './FilterChipsBar.module.css';

interface FilterChipsBarProps {
  filters: {
    repos: string[];
    branches: string[];
    owners: string[];
    providers: string[];
    query: string;
  };
  // Provider options are static and live on the frontend; only the
  // data-driven dimensions (repos/branches/owners) come from the backend.
  filterOptions: Pick<SessionFilterOptions, 'repos' | 'branches' | 'owners'> | null;
  currentUserEmail: string | null;
  onToggleRepo: (value: string) => void;
  onToggleBranch: (value: string) => void;
  onToggleOwner: (value: string) => void;
  onToggleProvider: (value: string) => void;
  onQueryChange: (value: string) => void;
  onClearAll: () => void;
  onCommitHistory?: () => void;
  // CF-393: Provider chip is opt-in.
  showProviderFilter?: boolean;
}

/**
 * One filter dimension of the bar: its dropdown and its active-value chips.
 * The two visibility flags differ on purpose: a data-driven dropdown hides
 * when it has no options (or `filterOptions` hasn't loaded), but its chips
 * still render from URL state so a filter in the URL can always be removed.
 */
interface Dimension {
  /** Lowercase name; prefixes each chip (`repo: web`) and keys the rows. */
  id: string;
  /** Dropdown button label. */
  label: string;
  icon: ReactNode;
  options: string[];
  selected: string[];
  onToggle: (value: string) => void;
  iconFor?: (option: string) => ReactNode;
  labelFor?: (option: string) => string;
  currentUserEmail?: string | null;
  showDropdown: boolean;
  showChips: boolean;
}

interface DimensionDropdownProps {
  label: string;
  icon: React.ReactNode;
  options: string[];
  selected: string[];
  currentUserEmail?: string | null;
  onToggle: (value: string) => void;
  // Optional per-option icon and display-label overrides. When omitted,
  // rows render exactly as before (no icon column, raw option as label).
  iconFor?: (option: string) => React.ReactNode;
  labelFor?: (option: string) => string;
  initialOpen?: boolean;
}

export function DimensionDropdown({
  label,
  icon,
  options,
  selected,
  currentUserEmail,
  onToggle,
  iconFor,
  labelFor,
  initialOpen = false,
}: DimensionDropdownProps) {
  const { isOpen, toggle, containerRef } = useDropdown<HTMLDivElement>(initialOpen);
  const [search, setSearch] = useState('');

  const handleToggle = () => {
    if (!isOpen) setSearch('');
    toggle();
  };

  const filtered = search
    ? options.filter((o) => o.toLowerCase().includes(search.toLowerCase()))
    : options;

  // Sort: selected first, then alphabetical by display label
  const sorted = [...filtered].sort((a, b) => {
    const aSelected = selected.includes(a) ? 0 : 1;
    const bSelected = selected.includes(b) ? 0 : 1;
    if (aSelected !== bSelected) return aSelected - bSelected;
    const aLabel = labelFor ? labelFor(a) : a;
    const bLabel = labelFor ? labelFor(b) : b;
    return aLabel.localeCompare(bLabel);
  });

  // Show a divider between the selected group and the unselected group.
  const selectedCount = sorted.filter((o) => selected.includes(o)).length;
  const showDivider = selectedCount > 0 && selectedCount < sorted.length;

  return (
    <div className={styles.dimensionContainer} ref={containerRef}>
      <button
        className={`${styles.dimensionBtn} ${selected.length > 0 ? styles.dimensionActive : ''}`}
        onClick={handleToggle}
        aria-expanded={isOpen}
      >
        <span className={styles.dimensionIcon}>{icon}</span>
        {label}
        {selected.length > 0 && <span className={styles.dimensionBadge}>{selected.length}</span>}
      </button>
      {isOpen && (
        <div className={styles.dimensionDropdown}>
          {options.length > 5 && (
            <div className={styles.dimensionSearch}>
              <input
                type="text"
                placeholder={`Search ${label.toLowerCase()}...`}
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                className={styles.dimensionSearchInput}
                autoFocus
              />
            </div>
          )}
          <div className={styles.dimensionList}>
            {sorted.map((opt, idx) => {
              const isSelected = selected.includes(opt);
              const baseLabel = labelFor ? labelFor(opt) : opt;
              const displayLabel =
                currentUserEmail && opt.toLowerCase() === currentUserEmail.toLowerCase()
                  ? `${baseLabel} (you)`
                  : baseLabel;
              return (
                <Fragment key={opt}>
                  {showDivider && idx === selectedCount && (
                    <div data-testid="dimension-divider" className={styles.dimensionDivider} aria-hidden="true" />
                  )}
                  <button
                    className={`${styles.dimensionItem} ${isSelected ? styles.dimensionItemSelected : ''}`}
                    onClick={() => onToggle(opt)}
                  >
                    <span className={`${styles.checkbox} ${isSelected ? styles.checked : ''}`}>
                      {CheckIcon}
                    </span>
                    {iconFor && <span className={styles.dimensionIcon}>{iconFor(opt)}</span>}
                    <span className={styles.dimensionLabel}>{displayLabel}</span>
                  </button>
                </Fragment>
              );
            })}
            {sorted.length === 0 && (
              <div className={styles.dimensionEmpty}>No matches</div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

function FilterChipsBar({
  filters,
  filterOptions,
  currentUserEmail,
  onToggleRepo,
  onToggleBranch,
  onToggleOwner,
  onToggleProvider,
  onQueryChange,
  onClearAll,
  onCommitHistory,
  showProviderFilter = true,
}: FilterChipsBarProps) {
  // Debounce search: keep local state responsive, defer URL/API update
  const [localQuery, setLocalQuery] = useState(filters.query);
  const [prevQuery, setPrevQuery] = useState(filters.query);
  const timerRef = useRef<ReturnType<typeof setTimeout>>(undefined);

  // Sync local state when external filters change (e.g. clear all, back/forward nav)
  // Uses the React-recommended "adjusting state during rendering" pattern
  if (filters.query !== prevQuery) {
    setPrevQuery(filters.query);
    setLocalQuery(filters.query);
  }

  const handleQueryChange = useCallback(
    (value: string) => {
      setLocalQuery(value);
      clearTimeout(timerRef.current);
      timerRef.current = setTimeout(() => onQueryChange(value), 300);
    },
    [onQueryChange]
  );

  // Cleanup timer on unmount
  useEffect(() => () => clearTimeout(timerRef.current), []);

  const repoOptions = filterOptions?.repos ?? [];
  const branchOptions = filterOptions?.branches ?? [];
  const ownerOptions = filterOptions?.owners ?? [];
  // CF-393: Provider first — the coarsest cut. Its options are static.
  const dimensions: Dimension[] = [
    {
      id: 'provider',
      label: 'Provider',
      icon: RobotIcon,
      options: [...PROVIDER_VALUES],
      selected: filters.providers,
      onToggle: onToggleProvider,
      iconFor: getProviderIcon,
      labelFor: providerLabel,
      showDropdown: showProviderFilter,
      showChips: showProviderFilter,
    },
    {
      id: 'repo',
      label: 'Repo',
      icon: RepoIcon,
      options: repoOptions,
      selected: filters.repos,
      onToggle: onToggleRepo,
      showDropdown: repoOptions.length > 0,
      showChips: true,
    },
    {
      id: 'branch',
      label: 'Branch',
      icon: BranchIcon,
      options: branchOptions,
      selected: filters.branches,
      onToggle: onToggleBranch,
      showDropdown: branchOptions.length > 0,
      showChips: true,
    },
    {
      id: 'owner',
      label: 'Owner',
      icon: UserIcon,
      options: ownerOptions,
      selected: filters.owners,
      onToggle: onToggleOwner,
      currentUserEmail,
      showDropdown: ownerOptions.length > 0,
      showChips: true,
    },
  ];

  const chipDimensions = dimensions.filter((d) => d.showChips);
  const hasActiveFilters =
    chipDimensions.some((d) => d.selected.length > 0) || filters.query !== '';

  return (
    <div className={styles.container}>
      <div className={styles.controlsRow}>
        <div className={styles.searchWrapper}>
          <span className={styles.searchIcon}>{SearchIcon}</span>
          <input
            type="text"
            className={styles.searchInput}
            placeholder="Search sessions..."
            value={localQuery}
            onChange={(e) => handleQueryChange(e.target.value)}
            onBlur={onCommitHistory}
          />
        </div>
        <div className={styles.dimensionButtons}>
          {dimensions
            .filter((d) => d.showDropdown)
            .map((d) => (
              <DimensionDropdown
                key={d.id}
                label={d.label}
                icon={d.icon}
                options={d.options}
                selected={d.selected}
                onToggle={d.onToggle}
                iconFor={d.iconFor}
                labelFor={d.labelFor}
                currentUserEmail={d.currentUserEmail}
              />
            ))}
        </div>
      </div>

      {hasActiveFilters && (
        <div className={styles.chipsRow}>
          {chipDimensions.flatMap((d) =>
            d.selected.map((value) => {
              const display = d.labelFor ? d.labelFor(value) : value;
              return (
                <button
                  key={`${d.id}:${value}`}
                  className={styles.chip}
                  onClick={() => d.onToggle(value)}
                  aria-label={`${d.id}: ${display}`}
                >
                  {d.iconFor && <span className={styles.dimensionIcon}>{d.iconFor(value)}</span>}
                  <span className={styles.chipDimension}>{d.id}:</span> {display}{' '}
                  <span className={styles.chipRemove}>&times;</span>
                </button>
              );
            }),
          )}
          <button className={styles.clearBtn} onClick={onClearAll}>
            Clear all
          </button>
        </div>
      )}
    </div>
  );
}

export default FilterChipsBar;
