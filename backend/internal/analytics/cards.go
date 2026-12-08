package analytics

import (
	"strings"
	"time"
)

// Card version constants - increment when compute logic changes
const (
	TokensV2CardVersion        = 4 // v4: top-level total_cache_creation/total_cache_read scalars (pjnz)
	SessionCardVersion         = 6 // v6: Codex list-shaped tool outputs count as tool results (zt7k)
	ToolsCardVersion           = 4 // v4: Codex exec/wait "Script failed" outputs count as errors (zt7k)
	CodeActivityCardVersion    = 3 // v3: distinct files per session + language labels for Claude/Codex/Cursor (h207)
	ConversationCardVersion    = 3 // v3: AssistantTurns = user-prompt-triggered sequences (deduped)
	AgentsAndSkillsCardVersion = 2 // v2: Codex subagent + skill support (CF-443)
	RedactionsCardVersion      = 3 // v3: markers inside Codex list-shaped tool outputs counted (zt7k)
	WorkflowsCardVersion       = 1 // v1: per-run workflow subagent aggregates (CF-534)
	SmartRecapCardVersion      = 1 // v1: initial AI-powered session recap
	SearchIndexVersion         = 2 // v2: recap items flattened via SmartRecapCardRecord.SearchText (8ge0)
)

// =============================================================================
// Database record types (stored in session_card_* tables)
// =============================================================================

// fastModelKeySuffix marks a fast-mode model entry in the tokens_v2 tree. Fast
// turns are split into a synthetic "<family> · fast" model key (billed at the 2×
// fast rate, fastModeMultiplier) alongside the base family key, so the per-model breakdown and the
// model filter surface fast usage as its own line without a schema change.
const fastModelKeySuffix = " · fast"

// TokensV2Model is one model's token + cost breakdown within a provider. It is
// both the JSONB storage shape (nested under TokensV2Data) and the API wire
// shape, so json tags are snake_case to match the frontend Zod schema. Costs
// are decimal strings for precision.
type TokensV2Model struct {
	Input      int64  `json:"input"`
	Output     int64  `json:"output"`
	CacheRead  int64  `json:"cache_read"`
	CacheWrite int64  `json:"cache_write"`
	Reasoning  int64  `json:"reasoning"`
	CostUSD    string `json:"cost_usd"`
}

// TokensV2Provider aggregates one provider's models and total cost.
type TokensV2Provider struct {
	CostUSD string                   `json:"cost_usd"`
	Models  map[string]TokensV2Model `json:"models"`
}

// TokensV2Data is the hierarchical token-usage tree: session totals plus a
// per-provider → per-model breakdown. Stored verbatim as JSONB in
// session_card_tokens_v2.data and served verbatim as the tokens_v2 card.
type TokensV2Data struct {
	TotalCostUSD       string                      `json:"total_cost_usd"`
	TotalInput         int64                       `json:"total_input"`
	TotalOutput        int64                       `json:"total_output"`
	TotalCacheCreation int64                       `json:"total_cache_creation"`
	TotalCacheRead     int64                       `json:"total_cache_read"`
	ByProvider         map[string]TokensV2Provider `json:"by_provider"`
}

// CardHeader is the identity and freshness stamp every regular card record
// carries: the session, the card's compute version, when it was computed and
// the transcript line count it covers. Each XCardRecord is a CardHeader plus
// Data, the card's API wire shape (XCardData), which ToResponse serves as is.
type CardHeader struct {
	SessionID  string    `json:"session_id"`
	Version    int       `json:"version"`
	ComputedAt time.Time `json:"computed_at"`
	UpToLine   int64     `json:"up_to_line"`
}

// isValid reports whether the header exists, was computed at version and
// covers exactly line transcript lines. Nil-safe, so a missing card (nil
// record, nil header()) is never valid.
func (h *CardHeader) isValid(version int, line int64) bool {
	return h != nil && h.Version == version && h.UpToLine == line
}

// TokensV2CardRecord is the DB record for the hierarchical (per-provider /
// per-model) tokens card. It is a universal card written for every session and
// participates in Cards.AllValid and the staleness gate exactly like the others
// — a token-less session is written with empty Data, mirroring the Workflows
// card's "always written, empty for N/A sessions" pattern. It is served
// (ToResponse) only when it has provider data, so token-less API responses are
// unchanged. It is the sole tokens card: its top-level scalars (total_input/
// total_output/total_cache_creation/total_cache_read/total_cost_usd) are the
// source for every per-session cost/token reader.
type TokensV2CardRecord struct {
	CardHeader
	Data TokensV2Data `json:"data"`
}

// SessionCardData is the session card's wire shape (includes compaction and
// message breakdown). Note: Turn counts are in the Conversation card.
type SessionCardData struct {
	// Message counts (raw line counts)
	TotalMessages     int `json:"total_messages"`
	UserMessages      int `json:"user_messages"`
	AssistantMessages int `json:"assistant_messages"`

	// Message type breakdown
	HumanPrompts   int `json:"human_prompts"`
	ToolResults    int `json:"tool_results"`
	TextResponses  int `json:"text_responses"`
	ToolCalls      int `json:"tool_calls"`
	ThinkingBlocks int `json:"thinking_blocks"`

	// Session metadata
	DurationMs *int64   `json:"duration_ms,omitempty"`
	ModelsUsed []string `json:"models_used"`

	// Compaction stats
	CompactionAuto      int  `json:"compaction_auto"`
	CompactionManual    int  `json:"compaction_manual"`
	CompactionAvgTimeMs *int `json:"compaction_avg_time_ms,omitempty"`
}

// SessionCardRecord is the DB record for the session card.
type SessionCardRecord struct {
	CardHeader
	Data SessionCardData `json:"data"`
}

// ToolsCardData is the tools card's wire shape. The Go names carry the
// ComputeResult spelling (it embeds this type), so they differ from the json
// names: TotalToolCalls is total_calls, ToolErrorCount is error_count.
type ToolsCardData struct {
	TotalToolCalls int                   `json:"total_calls"`
	ToolStats      map[string]*ToolStats `json:"tool_stats"` // Per-tool success/error counts
	ToolErrorCount int                   `json:"error_count"`
}

// ToolsCardRecord is the DB record for the tools card.
type ToolsCardRecord struct {
	CardHeader
	Data ToolsCardData `json:"data"`
}

// CodeActivityCardData is the code activity card's wire shape.
type CodeActivityCardData struct {
	FilesRead         int            `json:"files_read"`
	FilesModified     int            `json:"files_modified"`
	LinesAdded        int            `json:"lines_added"`
	LinesRemoved      int            `json:"lines_removed"`
	SearchCount       int            `json:"search_count"`
	LanguageBreakdown map[string]int `json:"language_breakdown"` // language label -> distinct files
}

// CodeActivityCardRecord is the DB record for the code activity card.
type CodeActivityCardRecord struct {
	CardHeader
	Data CodeActivityCardData `json:"data"`
}

// ConversationCardData is the conversation card's wire shape: turn counts plus
// the shared ConversationTiming fields.
type ConversationCardData struct {
	UserTurns      int `json:"user_turns"`      // Count of human prompts
	AssistantTurns int `json:"assistant_turns"` // Count of prompt-triggered response sequences
	ConversationTiming
}

// ConversationCardRecord is the DB record for the conversation card.
type ConversationCardRecord struct {
	CardHeader
	Data ConversationCardData `json:"data"`
}

// AgentStats holds success and error counts for a single agent type.
type AgentStats struct {
	Success int `json:"success"`
	Errors  int `json:"errors"`
}

// SkillStats holds success and error counts for a single skill.
type SkillStats struct {
	Success int `json:"success"`
	Errors  int `json:"errors"`
}

// AgentsAndSkillsCardData is the combined agents and skills card's wire shape.
// The Go names carry the ComputeResult spelling (it embeds this type):
// TotalAgentInvocations is agent_invocations, TotalSkillInvocations is
// skill_invocations.
type AgentsAndSkillsCardData struct {
	TotalAgentInvocations int                    `json:"agent_invocations"`
	TotalSkillInvocations int                    `json:"skill_invocations"`
	AgentStats            map[string]*AgentStats `json:"agent_stats"` // Per-agent-type success/error counts
	SkillStats            map[string]*SkillStats `json:"skill_stats"` // Per-skill success/error counts
}

// AgentsAndSkillsCardRecord is the DB record for the combined agents and skills card.
type AgentsAndSkillsCardRecord struct {
	CardHeader
	Data AgentsAndSkillsCardData `json:"data"`
}

// RedactionsCardData is the redactions card's wire shape.
type RedactionsCardData struct {
	TotalRedactions int            `json:"total_redactions"`
	RedactionCounts map[string]int `json:"redaction_counts"` // Type -> count (e.g., "GITHUB_TOKEN" -> 5)
}

// RedactionsCardRecord is the DB record for the redactions card.
type RedactionsCardRecord struct {
	CardHeader
	Data RedactionsCardData `json:"data"`
}

// WorkflowRun is a single workflow run's aggregate. It is both the JSONB
// storage shape (in session_card_workflows.runs) and the API wire shape, so
// json tags are snake_case to match the frontend. Runs are stored already
// ordered (by start time), so StartedAt is used only at compute time for
// sorting and is not serialized.
type WorkflowRun struct {
	RunID           string    `json:"run_id"`
	AgentCount      int       `json:"agent_count"`
	InputTokens     int64     `json:"input_tokens"`
	OutputTokens    int64     `json:"output_tokens"`
	CacheCreation   int64     `json:"cache_creation"`
	CacheRead       int64     `json:"cache_read"`
	EstimatedUSD    string    `json:"estimated_usd"` // Decimal as string for precision
	SucceededAgents int       `json:"succeeded_agents"`
	HasJournal      bool      `json:"has_journal"`
	DurationMs      int64     `json:"duration_ms"`
	StartedAt       time.Time `json:"-"` // compute-time ordering only; not persisted/served
}

// WorkflowsCardData is the workflows card's wire shape.
type WorkflowsCardData struct {
	Runs []WorkflowRun `json:"runs"`
}

// WorkflowsCardRecord is the DB record for the workflows card.
type WorkflowsCardRecord struct {
	CardHeader
	Data WorkflowsCardData `json:"data"`
}

// SmartRecapCardRecord is the DB record for the AI-generated smart recap card.
// Unlike other cards, this uses time-based invalidation due to LLM cost.
type SmartRecapCardRecord struct {
	SessionID  string    `json:"session_id"`
	Version    int       `json:"version"`
	ComputedAt time.Time `json:"computed_at"`
	UpToLine   int64     `json:"up_to_line"`

	// LLM-generated content
	Recap                     string          `json:"recap"`
	WentWell                  []AnnotatedItem `json:"went_well"`
	WentBad                   []AnnotatedItem `json:"went_bad"`
	HumanSuggestions          []AnnotatedItem `json:"human_suggestions"`
	EnvironmentSuggestions    []AnnotatedItem `json:"environment_suggestions"`
	DefaultContextSuggestions []AnnotatedItem `json:"default_context_suggestions"`

	// LLM metadata
	ModelUsed        string `json:"model_used"`
	LLMProvider      string `json:"llm_provider"` // LLMProviderAnthropic | LLMProviderOpenAI; legacy NULL rows read as anthropic
	InputTokens      int    `json:"input_tokens"`
	OutputTokens     int    `json:"output_tokens"`
	GenerationTimeMs *int   `json:"generation_time_ms,omitempty"`

	// Race prevention (optimistic lock)
	ComputingStartedAt *time.Time `json:"computing_started_at,omitempty"`
}

// SearchIndexRecord is the DB record for the full-text search index.
// Unlike other cards, this is not a card but a search index with independent freshness tracking.
type SearchIndexRecord struct {
	SessionID       string     `json:"session_id"`
	Version         int        `json:"version"`
	ContentText     string     `json:"content_text"`
	IndexedUpToLine int64      `json:"indexed_up_to_line"`
	RecapIndexedAt  *time.Time `json:"recap_indexed_at,omitempty"`
	MetadataHash    string     `json:"metadata_hash"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// Cards aggregates all card data for a session.
type Cards struct {
	TokensV2        *TokensV2CardRecord
	Session         *SessionCardRecord
	Tools           *ToolsCardRecord
	CodeActivity    *CodeActivityCardRecord
	Conversation    *ConversationCardRecord
	AgentsAndSkills *AgentsAndSkillsCardRecord
	Redactions      *RedactionsCardRecord
	Workflows       *WorkflowsCardRecord
}

// =============================================================================
// API response types (returned in JSON)
// =============================================================================

// The regular cards' wire shapes are their XCardData types above (each card
// record's Data); ToResponse serves them as is.

// SmartRecapCardData is the API response format for the AI-generated smart recap card.
type SmartRecapCardData struct {
	Recap                     string          `json:"recap"`
	WentWell                  []AnnotatedItem `json:"went_well"`
	WentBad                   []AnnotatedItem `json:"went_bad"`
	HumanSuggestions          []AnnotatedItem `json:"human_suggestions"`
	EnvironmentSuggestions    []AnnotatedItem `json:"environment_suggestions"`
	DefaultContextSuggestions []AnnotatedItem `json:"default_context_suggestions"`
	ComputedAt                string          `json:"computed_at"`
	ModelUsed                 string          `json:"model_used"`
	LLMProvider               string          `json:"llm_provider"` // "anthropic" | "openai"
}

// SmartRecapQuotaInfo contains quota information for smart recap generation.
type SmartRecapQuotaInfo struct {
	Used     int  `json:"used"`
	Limit    int  `json:"limit"`
	Exceeded bool `json:"exceeded"`
}

// =============================================================================
// Validation helpers
// =============================================================================

// cardValidator is the interface that all regular card records implement.
// Each card must check both its version constant and line count watermark.
type cardValidator interface {
	IsValid(currentLineCount int64) bool
}

// Compile-time checks that all card types implement cardValidator.
var (
	_ cardValidator = (*TokensV2CardRecord)(nil)
	_ cardValidator = (*SessionCardRecord)(nil)
	_ cardValidator = (*ToolsCardRecord)(nil)
	_ cardValidator = (*CodeActivityCardRecord)(nil)
	_ cardValidator = (*ConversationCardRecord)(nil)
	_ cardValidator = (*AgentsAndSkillsCardRecord)(nil)
	_ cardValidator = (*RedactionsCardRecord)(nil)
	_ cardValidator = (*WorkflowsCardRecord)(nil)
)

// Per-record accessors. header returns the record's CardHeader, or nil for a
// nil record (a promoted method or field on a nil record would panic). IsValid
// reports whether the card exists at its current version and covers exactly
// currentLineCount lines.

func (c *TokensV2CardRecord) header() *CardHeader {
	if c == nil {
		return nil
	}
	return &c.CardHeader
}

// IsValid reports whether the TokensV2 card is current (see CardHeader.isValid).
func (c *TokensV2CardRecord) IsValid(currentLineCount int64) bool {
	return c.header().isValid(TokensV2CardVersion, currentLineCount)
}

func (c *SessionCardRecord) header() *CardHeader {
	if c == nil {
		return nil
	}
	return &c.CardHeader
}

// IsValid reports whether the Session card is current (see CardHeader.isValid).
func (c *SessionCardRecord) IsValid(currentLineCount int64) bool {
	return c.header().isValid(SessionCardVersion, currentLineCount)
}

func (c *ToolsCardRecord) header() *CardHeader {
	if c == nil {
		return nil
	}
	return &c.CardHeader
}

// IsValid reports whether the Tools card is current (see CardHeader.isValid).
func (c *ToolsCardRecord) IsValid(currentLineCount int64) bool {
	return c.header().isValid(ToolsCardVersion, currentLineCount)
}

func (c *CodeActivityCardRecord) header() *CardHeader {
	if c == nil {
		return nil
	}
	return &c.CardHeader
}

// IsValid reports whether the CodeActivity card is current (see CardHeader.isValid).
func (c *CodeActivityCardRecord) IsValid(currentLineCount int64) bool {
	return c.header().isValid(CodeActivityCardVersion, currentLineCount)
}

func (c *ConversationCardRecord) header() *CardHeader {
	if c == nil {
		return nil
	}
	return &c.CardHeader
}

// IsValid reports whether the Conversation card is current (see CardHeader.isValid).
func (c *ConversationCardRecord) IsValid(currentLineCount int64) bool {
	return c.header().isValid(ConversationCardVersion, currentLineCount)
}

func (c *AgentsAndSkillsCardRecord) header() *CardHeader {
	if c == nil {
		return nil
	}
	return &c.CardHeader
}

// IsValid reports whether the AgentsAndSkills card is current (see CardHeader.isValid).
func (c *AgentsAndSkillsCardRecord) IsValid(currentLineCount int64) bool {
	return c.header().isValid(AgentsAndSkillsCardVersion, currentLineCount)
}

func (c *RedactionsCardRecord) header() *CardHeader {
	if c == nil {
		return nil
	}
	return &c.CardHeader
}

// IsValid reports whether the Redactions card is current (see CardHeader.isValid).
func (c *RedactionsCardRecord) IsValid(currentLineCount int64) bool {
	return c.header().isValid(RedactionsCardVersion, currentLineCount)
}

func (c *WorkflowsCardRecord) header() *CardHeader {
	if c == nil {
		return nil
	}
	return &c.CardHeader
}

// IsValid reports whether the Workflows card is current (see CardHeader.isValid).
func (c *WorkflowsCardRecord) IsValid(currentLineCount int64) bool {
	return c.header().isValid(WorkflowsCardVersion, currentLineCount)
}

// SearchText flattens the recap's human-readable text for the search index
// (Weight B): Recap, then the Text of every item in WentWell, WentBad,
// HumanSuggestions, EnvironmentSuggestions and DefaultContextSuggestions,
// skipping empty strings and joined by newlines. A nil receiver yields "".
// Every string / []AnnotatedItem field must be consumed here or listed in
// searchTextExcludedFields (enforced by TestSmartRecapSearchTextCoversAllFields).
func (c *SmartRecapCardRecord) SearchText() string {
	if c == nil {
		return ""
	}
	var parts []string
	if c.Recap != "" {
		parts = append(parts, c.Recap)
	}
	for _, items := range [][]AnnotatedItem{
		c.WentWell, c.WentBad, c.HumanSuggestions, c.EnvironmentSuggestions, c.DefaultContextSuggestions,
	} {
		for _, item := range items {
			if item.Text != "" {
				parts = append(parts, item.Text)
			}
		}
	}
	return strings.Join(parts, "\n")
}

// HasValidVersion checks if a smart recap card record exists with the correct version.
// Used by API handlers to determine if a cached card can be returned.
func (c *SmartRecapCardRecord) HasValidVersion() bool {
	return c != nil && c.Version == SmartRecapCardVersion
}

// IsUpToDate checks if a smart recap card is up-to-date with the current line count.
// Used by precomputer to determine if regeneration is needed.
func (c *SmartRecapCardRecord) IsUpToDate(currentLineCount int64) bool {
	return c != nil && c.Version == SmartRecapCardVersion && c.UpToLine >= currentLineCount
}

// CanAcquireLock checks if we can acquire the computing lock.
// Returns true if no lock exists or the lock is stale (older than lockTimeoutSeconds).
func (c *SmartRecapCardRecord) CanAcquireLock(lockTimeoutSeconds int) bool {
	if c == nil || c.ComputingStartedAt == nil {
		return true
	}
	// Lock is stale if older than timeout
	return time.Since(*c.ComputingStartedAt).Seconds() >= float64(lockTimeoutSeconds)
}

// AllValid checks if all cards are valid for the current line count.
func (c *Cards) AllValid(currentLineCount int64) bool {
	if c == nil {
		return false
	}
	return c.TokensV2.IsValid(currentLineCount) &&
		c.Session.IsValid(currentLineCount) &&
		c.Tools.IsValid(currentLineCount) &&
		c.CodeActivity.IsValid(currentLineCount) &&
		c.Conversation.IsValid(currentLineCount) &&
		c.AgentsAndSkills.IsValid(currentLineCount) &&
		c.Redactions.IsValid(currentLineCount) &&
		c.Workflows.IsValid(currentLineCount)
}

// ServableStale reports whether the cards may be served while a newer
// compute is pending: every card exists at its current schema version, and
// only UpToLine may lag the session's line count. A missing card or a version
// bump is never servable. When servable, it also returns the oldest card's
// ComputedAt (the age that gates a background refresh).
func (c *Cards) ServableStale() (oldestComputedAt time.Time, ok bool) {
	if c == nil || c.TokensV2 == nil || c.Session == nil || c.Tools == nil ||
		c.CodeActivity == nil || c.Conversation == nil || c.AgentsAndSkills == nil ||
		c.Redactions == nil || c.Workflows == nil {
		return time.Time{}, false
	}
	// IsValid(own UpToLine) == "present at the current version".
	stamps := []struct {
		currentVersion bool
		computedAt     time.Time
	}{
		{c.TokensV2.IsValid(c.TokensV2.UpToLine), c.TokensV2.ComputedAt},
		{c.Session.IsValid(c.Session.UpToLine), c.Session.ComputedAt},
		{c.Tools.IsValid(c.Tools.UpToLine), c.Tools.ComputedAt},
		{c.CodeActivity.IsValid(c.CodeActivity.UpToLine), c.CodeActivity.ComputedAt},
		{c.Conversation.IsValid(c.Conversation.UpToLine), c.Conversation.ComputedAt},
		{c.AgentsAndSkills.IsValid(c.AgentsAndSkills.UpToLine), c.AgentsAndSkills.ComputedAt},
		{c.Redactions.IsValid(c.Redactions.UpToLine), c.Redactions.ComputedAt},
		{c.Workflows.IsValid(c.Workflows.UpToLine), c.Workflows.ComputedAt},
	}
	oldestComputedAt = stamps[0].computedAt
	for _, s := range stamps {
		if !s.currentVersion {
			return time.Time{}, false
		}
		if s.computedAt.Before(oldestComputedAt) {
			oldestComputedAt = s.computedAt
		}
	}
	return oldestComputedAt, true
}
