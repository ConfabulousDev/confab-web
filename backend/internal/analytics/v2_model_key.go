package analytics

import (
	"github.com/ConfabulousDev/confab-web/internal/models"
)

// v2_model_key.go: provider-aware normalization of session_card_tokens_v2 model
// keys (2hh1). The aggregation timeout predicate lives in trends_shared.go.
//
// The v2 tree stores model keys differently per provider (verified 7eje):
//   - claude-code / codex: keys are already getModelFamily() families, and Claude
//     bakes the " · fast" suffix into the key. They must NOT be re-normalized
//     (getModelFamily on "opus-4-5 · fast" would mangle it).
//   - opencode: keyed by vendor with RAW model ids (e.g. "claude-opus-4-5-
//     20251101"); these need getModelFamily() at read time to collapse to a
//     family.
//
// normalizeV2ModelKey centralizes that provider-aware rule so the breakdown
// aggregation, the model filter, and the filter-options list all group
// identically (and y1w5 can reuse it).

// syntheticModelKey is the sentinel Claude Code emits for synthetic assistant
// turns (no real model, no real usage). It carries 0 tokens / $0 cost, so it is
// noise in the per-model cost surfaces and is excluded from them (vtrz). The
// Claude analyzers skip it too (main-model pick and tokens_v2 in
// analyzer_tokens_claude.go, models_used in analyzer_session_claude.go).
// getModelFamily passes it through unchanged, so the normalized key equals this
// literal.
const syntheticModelKey = "<synthetic>"

// normalizeV2ModelKey maps a raw v2 model key to its display/grouping family,
// given the (any-form) session provider. Empty keys pass through as "" (the
// Unknown row). Only OpenCode's raw vendor keys are run through getModelFamily;
// Claude/Codex keys are already families and are returned verbatim so the
// " · fast" suffix survives intact.
func normalizeV2ModelKey(provider, rawKey string) string {
	if rawKey == "" {
		return ""
	}
	if models.NormalizeProvider(provider) == models.ProviderOpencode {
		return getModelFamily(rawKey)
	}
	return rawKey
}
