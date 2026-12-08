package analytics

// ComputeResult contains the computed analytics from a session.
// It is the provider-agnostic aggregate produced by each provider's
// orchestrator (computeStreaming for Claude Code, computeFromCodexRollout,
// ComputeFromOpenCodeRollout, computeFromCursorRollout), then mapped onto the
// per-card DB records by ToCards (store.go).
type ComputeResult struct {
	// Hierarchical per-provider/per-model token breakdown (from TokensAnalyzer):
	// the sole token and cost output.
	// Populated by every provider (Claude and Codex via buildV2Tree, OpenCode
	// directly, Cursor as emptyTokensV2), but may be nil when a session has no
	// real per-model token data (e.g. a synthetic-only Claude session, where
	// buildV2Tree returns nil).
	// ToCards still always writes a tokens_v2 record (empty data when this is
	// nil), so the card participates uniformly in AllValid and staleness; only
	// the API serialization omits it when it has no provider data.
	TokensV2 *TokensV2Data

	// One embedded wire-shape type per card. Their fields are promoted, so
	// providers write them flat (out.TotalMessages, out.ToolStats, ...), and
	// ToCards copies each struct whole into its card record's Data. No field
	// name may occur in two of them (TestComputeResult_NoPromotedNameCollisions).
	SessionCardData         // from SessionAnalyzer
	ToolsCardData           // from ToolsAnalyzer
	CodeActivityCardData    // from CodeActivityAnalyzer / codeActivityAcc
	ConversationCardData    // turns + ConversationTiming (shared turnTimer walk)
	AgentsAndSkillsCardData // from AgentsAnalyzer + SkillsAnalyzer
	RedactionsCardData      // from RedactionsAnalyzer
	WorkflowsCardData       // Runs, from WorkflowsAnalyzer (empty for non-workflow sessions)

	// Validation stats (from parsing)
	ValidationErrorCount int
}

// newComputeResult returns an empty ComputeResult with every map initialized.
// Every provider orchestrator starts from it, including its early returns, so
// the map-valued card columns are stored as {} rather than JSON null (the
// frontend's record schemas for them are not nullable).
func newComputeResult() *ComputeResult {
	return &ComputeResult{
		ToolStats:         make(map[string]*ToolStats),
		LanguageBreakdown: make(map[string]int),
		AgentStats:        make(map[string]*AgentStats),
		SkillStats:        make(map[string]*SkillStats),
		RedactionCounts:   make(map[string]int),
	}
}
