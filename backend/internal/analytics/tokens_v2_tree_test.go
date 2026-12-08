package analytics

import (
	"encoding/json"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/shopspring/decimal"
)

// Spec for the shared tokens_v2 tree builder (axgz): aggregates keyed by
// (provider, model) assemble into one by_provider tree; nil when empty.

func TestBuildV2TreeGroupsModelsUnderTheirProvider(t *testing.T) {
	byModel := map[v2Key]*v2ModelAgg{
		{provider: models.ProviderClaudeCode, model: "sonnet"}: {
			input: 10, output: 20, cacheCreation: 3, cacheRead: 4, cost: decimal.RequireFromString("0.5"),
		},
		{provider: models.ProviderCodex, model: "gpt-5"}: {
			input: 100, output: 200, cacheRead: 40, reasoning: 7, cost: decimal.RequireFromString("1.25"),
		},
		{provider: models.ProviderCodex, model: "gpt-5-mini"}: {
			input: 1, output: 2, cacheCreation: 5, cost: decimal.RequireFromString("0.01"),
		},
	}

	got := buildV2Tree(byModel)
	if got == nil {
		t.Fatal("buildV2Tree returned nil for non-empty aggregates")
	}
	if got.TotalCostUSD != "1.76" {
		t.Errorf("TotalCostUSD = %q, want %q", got.TotalCostUSD, "1.76")
	}
	if got.TotalInput != 111 || got.TotalOutput != 222 || got.TotalCacheCreation != 8 || got.TotalCacheRead != 44 {
		t.Errorf("totals = in %d out %d cw %d cr %d, want 111/222/8/44",
			got.TotalInput, got.TotalOutput, got.TotalCacheCreation, got.TotalCacheRead)
	}
	if len(got.ByProvider) != 2 {
		t.Fatalf("ByProvider has %d providers, want 2: %v", len(got.ByProvider), got.ByProvider)
	}

	claude := got.ByProvider[models.ProviderClaudeCode]
	if claude.CostUSD != "0.5" || len(claude.Models) != 1 {
		t.Errorf("claude-code provider = %+v, want cost 0.5 with 1 model", claude)
	}
	if m := claude.Models["sonnet"]; m != (TokensV2Model{Input: 10, Output: 20, CacheWrite: 3, CacheRead: 4, CostUSD: "0.5"}) {
		t.Errorf("claude-code/sonnet = %+v", m)
	}

	codex := got.ByProvider[models.ProviderCodex]
	if codex.CostUSD != "1.26" || len(codex.Models) != 2 {
		t.Errorf("codex provider = %+v, want cost 1.26 with 2 models", codex)
	}
	if m := codex.Models["gpt-5"]; m != (TokensV2Model{Input: 100, Output: 200, CacheRead: 40, Reasoning: 7, CostUSD: "1.25"}) {
		t.Errorf("codex/gpt-5 = %+v", m)
	}
	if m := codex.Models["gpt-5-mini"]; m != (TokensV2Model{Input: 1, Output: 2, CacheWrite: 5, CostUSD: "0.01"}) {
		t.Errorf("codex/gpt-5-mini = %+v", m)
	}
	requireV2CostReconciles(t, got)
}

func TestBuildV2TreeReturnsNilWhenEmpty(t *testing.T) {
	if got := buildV2Tree(nil); got != nil {
		t.Errorf("buildV2Tree(nil) = %+v, want nil", got)
	}
	if got := buildV2Tree(map[v2Key]*v2ModelAgg{}); got != nil {
		t.Errorf("buildV2Tree(empty) = %+v, want nil", got)
	}
}

// TestEmptyTokensV2IsByteIdenticalOnTheWire pins the always-written empty card
// (Cursor, and ToCards for a token-less session) to the exact JSON it had as a
// hand-written literal: "0" cost and an empty, non-null by_provider.
func TestEmptyTokensV2IsByteIdenticalOnTheWire(t *testing.T) {
	got, err := json.Marshal(emptyTokensV2())
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"total_cost_usd":"0","total_input":0,"total_output":0,"total_cache_creation":0,"total_cache_read":0,"by_provider":{}}`
	if string(got) != want {
		t.Errorf("emptyTokensV2 JSON =\n  %s\nwant\n  %s", got, want)
	}
}
