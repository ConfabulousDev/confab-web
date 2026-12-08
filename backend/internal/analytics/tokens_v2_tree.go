package analytics

import "github.com/shopspring/decimal"

// v2Key identifies one tokens_v2 model entry: the canonical provider id it is
// filed under (by_provider key) and its model key within that provider.
type v2Key struct {
	provider, model string
}

// v2ModelAgg accumulates one model's tokens + cost for the tokens_v2 tree.
// reasoning stays 0 for Claude (its usage carries none) and is populated by Codex.
type v2ModelAgg struct {
	input, output, cacheCreation, cacheRead, reasoning int64
	cost                                               decimal.Decimal
}

// v2AggFor returns byModel's aggregate for key, creating it on first use.
func v2AggFor(byModel map[v2Key]*v2ModelAgg, key v2Key) *v2ModelAgg {
	agg := byModel[key]
	if agg == nil {
		agg = &v2ModelAgg{}
		byModel[key] = agg
	}
	return agg
}

// buildV2Tree assembles the tokens_v2 tree from already-aggregated per-model
// entries, grouping them under their provider. Each provider's cost and the
// session totals are the sums of their model entries. Returns nil for a
// token-less session so the card stays empty (unserved). Claude and Codex
// accumulate byModel at their own sites (Claude in ProcessFile/Finalize, Codex
// in computeCodexTokens); OpenCode builds its own tree in opencode_compute.go
// (frozen, zk9n).
func buildV2Tree(byModel map[v2Key]*v2ModelAgg) *TokensV2Data {
	if len(byModel) == 0 {
		return nil
	}
	type providerAcc struct {
		models map[string]TokensV2Model
		cost   decimal.Decimal
	}
	byProvider := make(map[string]*providerAcc)
	out := &TokensV2Data{}
	totalCost := decimal.Zero
	for key, agg := range byModel {
		prov := byProvider[key.provider]
		if prov == nil {
			prov = &providerAcc{models: make(map[string]TokensV2Model)}
			byProvider[key.provider] = prov
		}
		prov.models[key.model] = TokensV2Model{
			Input:      agg.input,
			Output:     agg.output,
			CacheRead:  agg.cacheRead,
			CacheWrite: agg.cacheCreation,
			Reasoning:  agg.reasoning,
			CostUSD:    agg.cost.String(),
		}
		prov.cost = prov.cost.Add(agg.cost)
		out.TotalInput += agg.input
		out.TotalOutput += agg.output
		out.TotalCacheCreation += agg.cacheCreation
		out.TotalCacheRead += agg.cacheRead
		totalCost = totalCost.Add(agg.cost)
	}
	out.TotalCostUSD = totalCost.String()
	out.ByProvider = make(map[string]TokensV2Provider, len(byProvider))
	for id, prov := range byProvider {
		out.ByProvider[id] = TokensV2Provider{CostUSD: prov.cost.String(), Models: prov.models}
	}
	return out
}

// emptyTokensV2 is the always-written tokens_v2 data for a session with no
// token usage: "0" cost and an empty (non-null) by_provider.
func emptyTokensV2() TokensV2Data {
	return TokensV2Data{TotalCostUSD: "0", ByProvider: map[string]TokensV2Provider{}}
}
