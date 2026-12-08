package analytics

import (
	"log/slog"

	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/shopspring/decimal"
)

// TokensResult contains token usage and cost metrics.
type TokensResult struct {
	// TokensV2 is the per-provider → per-model breakdown. by_provider has a
	// single canonical-agent key ("claude-code"); model keys are getModelFamily()
	// families, with fast turns under "<family> · fast". Nil for a session with
	// no real (non-synthetic) token usage.
	TokensV2 *TokensV2Data
}

// TokensAnalyzer extracts token usage and cost metrics from transcripts.
// It processes all files (main + agents) for accurate model-specific pricing.
// Falls back to toolUseResult.usage for agents without files.
type TokensAnalyzer struct {
	result   TokensResult
	mainFile *TranscriptFile
	// mainModel is the main session's model, used to price file-less sub-agents
	// (their usage carries no model name). Captured from the main transcript.
	mainModel string
	// log is the session-scoped logger (enriched upstream with session_id +
	// provider) used to attribute unknown-model warnings. Nil on test/Analyze
	// paths; pricingForModel falls back to the default logger.
	log *slog.Logger
	// byModel accumulates the per-model tokens_v2 breakdown under the
	// claude-code provider, keyed by getModelFamily() family (fast turns under
	// "<family> · fast"). Lazily initialized so a zero-value analyzer needs no
	// constructor.
	byModel map[v2Key]*v2ModelAgg
}

// accumulateV2 folds one group/agent's usage and cost into the per-model tree.
// Fast turns route to a synthetic "<family> · fast" key.
func (a *TokensAnalyzer) accumulateV2(model string, fast bool, usage *TokenUsage, cost decimal.Decimal) {
	// <synthetic> turns carry no real model/usage ($0, 0 tokens); exclude them from
	// the v2 tree at the source so no recomputed session surfaces a synthetic model
	// entry on any card (xz6g). A synthetic-only session thus leaves byModel empty,
	// and buildV2Tree returns nil — an unserved/empty card.
	if model == syntheticModelKey {
		return
	}
	key := getModelFamily(model)
	if fast {
		key += fastModelKeySuffix
	}
	if a.byModel == nil {
		a.byModel = make(map[v2Key]*v2ModelAgg)
	}
	agg := v2AggFor(a.byModel, v2Key{provider: models.ProviderClaudeCode, model: key})
	agg.input += usage.InputTokens
	agg.output += usage.OutputTokens
	agg.cacheCreation += usage.CacheCreationInputTokens
	agg.cacheRead += usage.CacheReadInputTokens
	agg.cost = agg.cost.Add(cost)
}

// ProcessFile accumulates token counts from a single file.
func (a *TokensAnalyzer) ProcessFile(file *TranscriptFile, isMain bool) {
	if isMain {
		a.mainFile = file
	}

	for _, group := range file.AssistantMessageGroups() {
		// Capture the first concrete main-session model; file-less sub-agents
		// inherit it for pricing (see Finalize).
		if isMain && a.mainModel == "" && group.Model != "" && group.Model != syntheticModelKey {
			a.mainModel = group.Model
		}

		if group.FinalUsage == nil {
			continue
		}

		usage := group.FinalUsage
		pricing := pricingForModel(a.log, group.Model)
		a.accumulateV2(group.Model, group.IsFastMode, usage, CalculateTotalCost(pricing, usage))
	}
}

// Finalize runs fallback logic for agents without files.
func (a *TokensAnalyzer) Finalize(hasAgentFile func(string) bool) {
	if a.mainFile == nil {
		return
	}
	for _, line := range a.mainFile.Lines {
		for _, agentResult := range line.GetAgentResults() {
			if hasAgentFile(agentResult.AgentID) {
				continue
			}
			if agentResult.Usage == nil {
				continue
			}

			usage := agentResult.Usage
			// File-less sub-agents carry token usage but no model name, so price
			// them at the main session model they were spawned under. If the main
			// session itself has no resolvable model, pricingForModel treats the
			// empty name as an expected sentinel (zero cost, DEBUG, no WARN).
			pricing := pricingForModel(a.log, a.mainModel)
			a.accumulateV2(a.mainModel, usage.Speed == SpeedFast, usage, CalculateTotalCost(pricing, usage))
		}
	}
}

// Result returns the accumulated token metrics, including the per-model tokens_v2
// tree assembled from byModel. Idempotent: callers (claude_compute, Analyze) may
// call it once after ProcessFile/Finalize have run.
func (a *TokensAnalyzer) Result() *TokensResult {
	a.result.TokensV2 = buildV2Tree(a.byModel)
	return &a.result
}
