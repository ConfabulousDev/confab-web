import { useMemo } from 'react';
import { useDropdown } from '@/hooks';
import { getDatePresets, type DateRange } from '@/utils/dateRange';
import { CalendarIcon, CheckIcon } from '@/components/icons';
import styles from '@/styles/filterDropdown.module.css';

interface DateRangeFilterProps {
  /** Current range. A preset is marked selected when its label matches. */
  value: DateRange;
  /** Emits the chosen preset; the dropdown closes on selection. */
  onChange: (range: DateRange) => void;
}

/**
 * Shared Date Range dropdown for OrgFilters and TrendsFilters: a button showing
 * the current range's label and a list of `getDatePresets()`. A custom range
 * read from the URL (label matches no preset) shows no check mark.
 */
function DateRangeFilter({ value, onChange }: DateRangeFilterProps) {
  const { isOpen, setIsOpen, toggle, containerRef } = useDropdown<HTMLDivElement>();
  const presets = useMemo(() => getDatePresets(), []);

  const handleSelect = (preset: DateRange) => {
    onChange(preset);
    setIsOpen(false);
  };

  return (
    <div className={styles.filterWrapper} ref={containerRef}>
      <button
        className={styles.filterBtn}
        onClick={toggle}
        title="Date Range"
        aria-label="Date Range"
        aria-expanded={isOpen}
      >
        {CalendarIcon}
        <span className={styles.filterLabel}>{value.label}</span>
      </button>

      {isOpen && (
        <div className={styles.dropdown}>
          <div className={styles.dropdownContent}>
            <div className={styles.section}>
              {presets.map((preset) => {
                const isSelected = value.label === preset.label;
                return (
                  <button
                    key={preset.label}
                    className={`${styles.filterItem} ${isSelected ? styles.selected : ''}`}
                    onClick={() => handleSelect(preset)}
                  >
                    <span className={styles.itemLabel}>{preset.label}</span>
                    {isSelected && <span className={styles.checkIcon}>{CheckIcon}</span>}
                  </button>
                );
              })}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

export default DateRangeFilter;
