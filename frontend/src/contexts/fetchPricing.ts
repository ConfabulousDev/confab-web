import { pricingAPI } from '@/services/api';
import { isProviderId } from '@/utils/providers';
import { setPricingTable, type PricingTable } from '@/utils/tokenStats';

// Fetch the effective model price table from this app's own backend
// (GET /api/v1/pricing), validate it, and install it for all cost arithmetic.
// The backend always returns a valid table (its embedded floor, or a freshest
// remote pull from code.confabulous.dev), so there is no client-side fallback
// or version logic.
//
// The wire table is string-keyed and has no `cursor` entry. It is folded onto
// an empty per-provider table: known providers are copied, unknown ones dropped.
//
// Best-effort and single-shot: on failure (network, HTTP or schema) the table
// stays as-is and cost bills $0 until the next load. Cost UI renders only after
// auth + session-data load, well after this bootstrap fetch resolves, so the
// empty window isn't observed.
export async function fetchPricing(): Promise<void> {
  try {
    const { pricing } = await pricingAPI.get();
    if (!pricing) return;
    const table: PricingTable = { 'claude-code': {}, codex: {}, opencode: {}, cursor: {} };
    for (const [provider, models] of Object.entries(pricing)) {
      if (isProviderId(provider)) table[provider] = models;
    }
    setPricingTable(table);
  } catch {
    // Swallow: same-origin call to our own backend; a transient failure just
    // leaves the table as-is.
  }
}
