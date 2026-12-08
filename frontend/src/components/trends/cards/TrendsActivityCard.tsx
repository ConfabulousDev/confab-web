import { useMemo } from 'react';
import { TrendsCard, StatRow } from './TrendsCard';
import { CodeIcon, FileIcon, PlusIcon, MinusIcon } from '@/components/icons';
import type { TrendsActivityCard as TrendsActivityCardData } from '@/schemas/api';
import { findAdapter } from '@/providers/registry';
import { DailyProviderStackedChart } from '@/components/charts/DailyProviderStackedChart';
import { formatTokenCount } from '@/utils/tokenStats';
import { plural } from '@/utils/formatting';
import styles from './TrendsActivityCard.module.css';

// h207: a session's Files Read/Modified count distinct files; Trends adds those
// per-session counts up, so it is not a count of distinct files across sessions.
const FILES_SUMMED_NOTE = 'Summed per session: a file touched in 3 sessions counts 3 times.';

interface TrendsActivityCardProps {
  data: TrendsActivityCardData | null;
  // Canonical provider ids in the filtered window (TrendsResponse.providers_present).
  // Drives the Files Read row's caveat: appended to that row's ⓘ tooltip
  // whenever a present provider's adapter defines `trendsFilesReadCaveat`
  // (Codex: sessions from before CLI 0.149.1 contribute no file reads, m2ky).
  // The row always renders.
  providersPresent: string[];
}

function formatSessionTotal(count: number): string {
  return plural(count, 'session');
}

function InfoIcon({ text }: { text: string }) {
  return (
    <span className={styles.caveatIcon} title={text} aria-label={text}>
      ⓘ
    </span>
  );
}

export function TrendsActivityCard({ data, providersPresent }: TrendsActivityCardProps) {
  // Stacked-bar series: union of canonical providers across days, alphabetical.
  // With no per_provider data on the wire (older backends) the chart falls back
  // to a single stack.
  const stackProviderIds: string[] = useMemo(() => {
    const seen = new Set<string>();
    for (const d of data?.daily_session_counts ?? []) {
      for (const id of Object.keys(d.per_provider)) {
        if (d.per_provider[id] !== 0) seen.add(id);
      }
    }
    return Array.from(seen).sort();
  }, [data]);

  const dailyCounts = useMemo(
    () =>
      (data?.daily_session_counts ?? []).map((d) => ({
        date: d.date,
        total: d.session_count,
        perProvider: d.per_provider,
      })),
    [data],
  );

  if (!data) return null;

  // Files Read always renders; a present provider's adapter caveat (Codex's
  // pre-0.149.1 era, m2ky) marks a partial total. Unknown ids carry none.
  const filesReadCaveat = providersPresent
    .map((id) => findAdapter(id)?.trendsFilesReadCaveat)
    .find((caveat) => caveat != null);
  const filesReadNote = filesReadCaveat
    ? `${FILES_SUMMED_NOTE}\n${filesReadCaveat}`
    : FILES_SUMMED_NOTE;

  const hasChartData = dailyCounts.length > 1;

  return (
    <TrendsCard title="Code Activity" icon={CodeIcon}>
      <StatRow
        label="Files Read"
        value={
          <>
            {formatTokenCount(data.total_files_read)}
            <InfoIcon text={filesReadNote} />
          </>
        }
        icon={FileIcon}
      />
      <StatRow
        label="Files Modified"
        value={
          <>
            {formatTokenCount(data.total_files_modified)}
            <InfoIcon text={FILES_SUMMED_NOTE} />
          </>
        }
        icon={FileIcon}
      />
      <StatRow
        label="Lines Added"
        value={`+${formatTokenCount(data.total_lines_added)}`}
        icon={PlusIcon}
      />
      <StatRow
        label="Lines Removed"
        value={`-${formatTokenCount(data.total_lines_removed)}`}
        icon={MinusIcon}
      />

      {hasChartData && (
        <div className={styles.chartContainer}>
          <div className={styles.chartLabel}>Sessions per Day</div>
          <DailyProviderStackedChart
            days={dailyCounts}
            providerIds={stackProviderIds}
            height={140}
            fallbackColor="var(--color-accent)"
            formatTotal={formatSessionTotal}
            formatValue={String}
          />
        </div>
      )}
    </TrendsCard>
  );
}
