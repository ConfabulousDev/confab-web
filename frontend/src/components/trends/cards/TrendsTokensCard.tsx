import { useMemo } from 'react';
import { TrendsCard, StatRow } from './TrendsCard';
import { TokenIcon } from '@/components/icons';
import { CostAmount } from '@/components/CostAmount';
import { formatTokenCount } from '@/utils/tokenStats';
import { providerLabel } from '@/utils/providers';
import { getAdapter, isTokensMeasurable } from '@/providers/registry';
import type {
  TrendsTokensCard as TrendsTokensCardData,
  TrendsTokensPerProvider,
} from '@/schemas/api';
import { DailyProviderStackedChart } from '@/components/charts/DailyProviderStackedChart';
import styles from './TrendsTokensCard.module.css';

interface TrendsTokensCardProps {
  data: TrendsTokensCardData | null;
  // 2hh1: when a model filter is active, flag that it's session-level — these
  // totals still reflect full-session cost, not just the selected model.
  modelFilterActive?: boolean;
  /** Provider ids present in the trends window (st5f unmeasured-cost caveat). */
  providersPresent?: string[];
}

const MODEL_FILTER_CAVEAT =
  'A model filter is active. It narrows to sessions that used the selected model(s); these totals still reflect full-session cost, not just that model.';

/** st5f caveat naming the present providers whose transcripts lack token data. */
function unmeasuredTokensCaveat(providerIds: string[]): string {
  const labels = providerIds.map(providerLabel).join(', ');
  return `Some providers (${labels}) don't include token or cost data in synced transcripts; their sections show as unavailable rather than $0.`;
}

function UnavailableMetric({ tooltip }: { tooltip?: string }) {
  return (
    <span className={styles.unavailableMetric} title={tooltip}>
      Not available
    </span>
  );
}

function renderCost(usd: number) {
  return <CostAmount usd={usd} />;
}

// Elevated grand-total headline, rendered identically in single- and
// multi-provider modes so the total cost reads the same regardless of layout.
function TotalCostRow({ usd }: { usd: string }) {
  return (
    <div className={styles.totalCostRow} data-testid="trends-total-cost">
      <span className={styles.totalCostLabel}>Total Cost</span>
      <CostAmount usd={parseFloat(usd)} className={styles.totalCostValue} />
    </div>
  );
}

// Tri-state cache row, shared by single-provider and per-provider sections.
// The "Create" half is shown purely when the provider actually has
// cache_creation > 0 in the data (vcpa — no provider-id allowlist). Returns
// null when both numbers are 0.
function CacheRow({
  cacheCreation,
  cacheRead,
}: {
  cacheCreation: number;
  cacheRead: number;
}) {
  const hasCreate = cacheCreation > 0;
  if (hasCreate) {
    return (
      <StatRow
        label="Cache (Create / Read)"
        value={`${formatTokenCount(cacheCreation)} / ${formatTokenCount(cacheRead)}`}
      />
    );
  }
  if (cacheRead > 0) {
    return <StatRow label="Cache Read" value={formatTokenCount(cacheRead)} />;
  }
  return null;
}

// Inner rows shared by single-provider mode and per-provider sections.
function TokensStatRows({
  data,
  unmeasured = false,
  tooltip,
}: {
  data: TrendsTokensPerProvider;
  unmeasured?: boolean;
  tooltip?: string;
}) {
  const totalTokens = data.total_input_tokens + data.total_output_tokens;
  return (
    <>
      <StatRow
        label="Total Tokens"
        value={unmeasured ? <UnavailableMetric tooltip={tooltip} /> : formatTokenCount(totalTokens)}
      />
      <StatRow
        label="Input / Output"
        value={
          unmeasured
            ? <UnavailableMetric tooltip={tooltip} />
            : `${formatTokenCount(data.total_input_tokens)} / ${formatTokenCount(data.total_output_tokens)}`
        }
      />
      {!unmeasured && (
        <CacheRow
          cacheCreation={data.total_cache_creation_tokens}
          cacheRead={data.total_cache_read_tokens}
        />
      )}
    </>
  );
}

interface TrendsTokensPerProviderListProps {
  entries: Array<[string, TrendsTokensPerProvider]>;
}

function TrendsTokensPerProviderList({ entries }: TrendsTokensPerProviderListProps) {
  return (
    <div className={styles.providerSections}>
      {entries.map(([providerId, e]) => {
        const measurable = isTokensMeasurable(providerId);
        const tooltip = measurable ? undefined : getAdapter(providerId).tokensCostTooltip;
        return (
          <section key={providerId} className={styles.providerSection}>
            <header className={styles.providerHeader}>{providerLabel(providerId)}</header>
            <div className={styles.providerRows}>
              <StatRow
                label="Cost"
                value={
                  measurable
                    ? <CostAmount usd={parseFloat(e.total_cost_usd)} />
                    : <UnavailableMetric tooltip={tooltip} />
                }
              />
              <TokensStatRows
                data={e}
                unmeasured={!measurable}
                tooltip={tooltip}
              />
            </div>
          </section>
        );
      })}
    </div>
  );
}

export function TrendsTokensCard({
  data,
  modelFilterActive = false,
  providersPresent = [],
}: TrendsTokensCardProps) {
  const perProviderEntries = useMemo(
    () =>
      data
        ? Object.entries(data.per_provider).sort(([a], [b]) => a.localeCompare(b))
        : [],
    [data],
  );

  // Stacked series order matches the per-provider sections above so the bar
  // segment colors line up with the section labels. With no per-provider
  // breakdown the chart falls back to a single stack.
  const stackProviderIds = useMemo(
    () => perProviderEntries.map(([id]) => id),
    [perProviderEntries],
  );

  const dailyCosts = useMemo(
    () =>
      (data?.daily_costs ?? []).map((d) => ({
        date: d.date,
        total: parseFloat(d.cost_usd),
        perProvider: Object.fromEntries(
          Object.entries(d.per_provider).map(([id, usd]) => [id, parseFloat(usd)]),
        ),
      })),
    [data],
  );

  if (!data) return null;

  const multiProvider = perProviderEntries.length >= 2;
  const hasChartData = dailyCosts.length > 1;
  const unmeasuredPresent = providersPresent.filter((id) => !isTokensMeasurable(id));
  const singleProviderId = perProviderEntries.length === 1 ? perProviderEntries[0]![0] : null;
  const singleUnmeasured =
    !multiProvider && singleProviderId != null && !isTokensMeasurable(singleProviderId);
  const singleTooltip = singleUnmeasured ? getAdapter(singleProviderId!).tokensCostTooltip : undefined;
  const cardCaveat = modelFilterActive
    ? MODEL_FILTER_CAVEAT
    : unmeasuredPresent.length > 0
      ? unmeasuredTokensCaveat(unmeasuredPresent)
      : undefined;

  return (
    <TrendsCard
      title="Tokens & Cost"
      icon={TokenIcon}
      caveat={cardCaveat}
    >
      {/* h7xe: the grand-total headline renders identically in both modes, so
          it lives above the layout branch rather than inside each one. */}
      {singleUnmeasured ? (
        <div className={styles.totalCostRow} data-testid="trends-total-cost">
          <span className={styles.totalCostLabel}>Total Cost</span>
          <UnavailableMetric tooltip={singleTooltip} />
        </div>
      ) : (
        <TotalCostRow usd={data.total_cost_usd} />
      )}
      {multiProvider ? (
        <TrendsTokensPerProviderList entries={perProviderEntries} />
      ) : (
        <TokensStatRows
          data={data}
          unmeasured={singleUnmeasured}
          tooltip={singleTooltip}
        />
      )}

      {hasChartData && (
        <div className={styles.chartContainer}>
          <div className={styles.chartLabel}>Daily Cost</div>
          <DailyProviderStackedChart
            days={dailyCosts}
            providerIds={stackProviderIds}
            height={160}
            fallbackColor="var(--color-cost)"
            formatTotal={renderCost}
            formatValue={renderCost}
          />
        </div>
      )}
    </TrendsCard>
  );
}
