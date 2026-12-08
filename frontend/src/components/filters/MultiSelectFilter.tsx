import type { ReactNode } from 'react';
import { useDropdown } from '@/hooks';
import { toggleValue } from '@/utils';
import styles from '@/styles/filterDropdown.module.css';

export interface MultiSelectFilterProps {
  /** Icon shown on the button. */
  icon: ReactNode;
  /** Singular dimension name: the button is "<label> Filter", empty reads "All <label>s". */
  label: string;
  /** Lowercase plural for the "N <pluralNoun>" label. */
  pluralNoun: string;
  /** Options in display order. */
  options: string[];
  /** Currently selected options. Empty = all (no filter). */
  selected: string[];
  /** Emits the next selection. */
  onChange: (selected: string[]) => void;
  /** Display text for an option (default: the raw value). */
  labelFor?: (option: string) => string;
  /** Optional per-row icon. */
  iconFor?: (option: string) => ReactNode;
  /** Ellipsize long row text (emails, model names). */
  truncate?: boolean;
}

/**
 * Checkbox-list dropdown for the Trends/Org filter bars (Provider, Owner,
 * Model). Empty `selected` means "All <label>s"; there is no Select-all
 * affordance. The Sessions page's searchable chip dropdown is
 * `DimensionDropdown` in `FilterChipsBar`, a different control.
 */
function MultiSelectFilter({
  icon,
  label,
  pluralNoun,
  options,
  selected,
  onChange,
  labelFor = (o) => o,
  iconFor,
  truncate = false,
}: MultiSelectFilterProps) {
  const { isOpen, toggle, containerRef } = useDropdown<HTMLDivElement>();
  const name = `${label} Filter`;

  function getButtonLabel(): string {
    if (selected.length === 0) return `All ${label}s`;
    if (selected.length === 1) return labelFor(selected[0] ?? '');
    return `${selected.length} ${pluralNoun}`;
  }

  return (
    <div className={styles.filterWrapper} ref={containerRef}>
      <button
        className={`${styles.filterBtn} ${selected.length > 0 ? styles.active : ''}`}
        onClick={toggle}
        title={name}
        aria-label={name}
        aria-expanded={isOpen}
      >
        {icon}
        <span className={styles.filterLabel}>{getButtonLabel()}</span>
      </button>

      {isOpen && (
        <div className={styles.dropdown}>
          <div className={styles.dropdownContent}>
            <div className={styles.section}>
              {options.map((option) => (
                <label key={option} className={styles.checkboxItem}>
                  <input
                    type="checkbox"
                    checked={selected.includes(option)}
                    onChange={() => onChange(toggleValue(selected, option))}
                  />
                  {iconFor && <span className={styles.providerIcon}>{iconFor(option)}</span>}
                  <span className={truncate ? styles.repoName : undefined}>{labelFor(option)}</span>
                </label>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

export default MultiSelectFilter;
