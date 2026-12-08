package analytics

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// Store provides database operations for session analytics cards.
type Store struct {
	db *sql.DB
}

// NewStore creates a new analytics store.
func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

// =============================================================================
// Conversion helpers
// =============================================================================

// ToCards converts a ComputeResult to Cards for storage. Every card is written:
// each record is a fresh CardHeader plus the result's embedded data for that
// card.
func (r *ComputeResult) ToCards(sessionID string, lineCount int64) *Cards {
	now := time.Now().UTC()
	header := func(version int) CardHeader {
		return CardHeader{SessionID: sessionID, Version: version, ComputedAt: now, UpToLine: lineCount}
	}

	// tokens_v2 is always written (empty data for a token-less session), so it
	// participates in AllValid and the staleness gate exactly like the other
	// cards — mirroring the Workflows card's "always written, empty for N/A
	// sessions" pattern.
	tokensV2 := emptyTokensV2()
	if r.TokensV2 != nil {
		tokensV2 = *r.TokensV2
	}

	// Workflows is always written (empty runs for non-workflow sessions), so the
	// card participates in the all-cards-exist staleness gate like the others.
	workflows := r.WorkflowsCardData
	if workflows.Runs == nil {
		workflows.Runs = []WorkflowRun{}
	}

	return &Cards{
		TokensV2:        &TokensV2CardRecord{header(TokensV2CardVersion), tokensV2},
		Session:         &SessionCardRecord{header(SessionCardVersion), r.SessionCardData},
		Tools:           &ToolsCardRecord{header(ToolsCardVersion), r.ToolsCardData},
		CodeActivity:    &CodeActivityCardRecord{header(CodeActivityCardVersion), r.CodeActivityCardData},
		Conversation:    &ConversationCardRecord{header(ConversationCardVersion), r.ConversationCardData},
		AgentsAndSkills: &AgentsAndSkillsCardRecord{header(AgentsAndSkillsCardVersion), r.AgentsAndSkillsCardData},
		Redactions:      &RedactionsCardRecord{header(RedactionsCardVersion), r.RedactionsCardData},
		Workflows:       &WorkflowsCardRecord{header(WorkflowsCardVersion), workflows},
	}
}

// ToResponse converts Cards to an AnalyticsResponse for the API. Each present
// card's Data is served as is (a value, not a pointer: prepareStats
// type-asserts the values), except for the per-card rules below.
func (c *Cards) ToResponse() *AnalyticsResponse {
	response := &AnalyticsResponse{
		Cards: make(map[string]any),
	}

	// ComputedAt and ComputedLines come from the first present card, in this
	// order (tokens_v2 preferred).
	for _, h := range []*CardHeader{
		c.TokensV2.header(), c.Session.header(), c.Tools.header(), c.CodeActivity.header(),
		c.Conversation.header(), c.AgentsAndSkills.header(), c.Redactions.header(), c.Workflows.header(),
	} {
		if h != nil {
			response.ComputedAt = h.ComputedAt
			response.ComputedLines = h.UpToLine
			break
		}
	}

	// tokens_v2 is the sole tokens card: served only when it carries provider
	// data (i.e. a token-bearing session).
	if c.TokensV2 != nil && len(c.TokensV2.Data.ByProvider) > 0 {
		response.Cards["tokens_v2"] = c.TokensV2.Data
	}

	if c.Session != nil {
		// Defensive coerce: models_used is a required, non-nullable array on the
		// frontend (SessionCardDataSchema). A nil slice marshals to JSON null and
		// fails the whole Summary parse, so guarantee a non-nil slice on the wire
		// for any provider — including cards stored before a provider set it (y0kc).
		// Coerce a copy: the cached *Cards may be shared.
		session := c.Session.Data
		if session.ModelsUsed == nil {
			session.ModelsUsed = []string{}
		}
		response.Cards["session"] = session
	}

	if c.Tools != nil {
		response.Cards["tools"] = c.Tools.Data
	}

	if c.CodeActivity != nil {
		response.Cards["code_activity"] = c.CodeActivity.Data
	}

	if c.Conversation != nil {
		response.Cards["conversation"] = c.Conversation.Data
	}

	if c.AgentsAndSkills != nil {
		response.Cards["agents_and_skills"] = c.AgentsAndSkills.Data
	}

	// Only include redactions card if there are redactions (hide if empty)
	if c.Redactions != nil && c.Redactions.Data.TotalRedactions > 0 {
		response.Cards["redactions"] = c.Redactions.Data
	}

	// Only include workflows card if the session has workflow runs (hide if empty)
	if c.Workflows != nil && len(c.Workflows.Data.Runs) > 0 {
		response.Cards["workflows"] = c.Workflows.Data
	}

	c.setLegacyFlatFields(response)
	return response
}

// setLegacyFlatFields fills the deprecated top-level Tokens/Cost (from
// tokens_v2's scalars, only when it has provider data) and Compaction (from
// the session card). Isolated so its removal is a pure delete.
func (c *Cards) setLegacyFlatFields(response *AnalyticsResponse) {
	if c.TokensV2 != nil && len(c.TokensV2.Data.ByProvider) > 0 {
		v2 := c.TokensV2.Data
		response.Tokens = TokenStats{
			Input:         v2.TotalInput,
			Output:        v2.TotalOutput,
			CacheCreation: v2.TotalCacheCreation,
			CacheRead:     v2.TotalCacheRead,
		}
		estimatedCost, _ := decimal.NewFromString(v2.TotalCostUSD)
		response.Cost = CostStats{EstimatedUSD: estimatedCost}
	}
	if c.Session != nil {
		response.Compaction = CompactionInfo{
			Auto:      c.Session.Data.CompactionAuto,
			Manual:    c.Session.Data.CompactionManual,
			AvgTimeMs: c.Session.Data.CompactionAvgTimeMs,
		}
	}
}

// =============================================================================
// Smart Recap card operations (separate from GetCards/UpsertCards due to
// time-based invalidation and background generation)
// =============================================================================

// GetSmartRecapCard retrieves the smart recap card for a session.
func (s *Store) GetSmartRecapCard(ctx context.Context, sessionID string) (*SmartRecapCardRecord, error) {
	query := `
		SELECT session_id, version, computed_at, up_to_line,
			recap, went_well, went_bad, human_suggestions, environment_suggestions, default_context_suggestions,
			model_used, llm_provider, input_tokens, output_tokens, generation_time_ms,
			computing_started_at
		FROM session_card_smart_recap
		WHERE session_id = $1
	`

	var record SmartRecapCardRecord
	var wentWellJSON, wentBadJSON, humanSuggestionsJSON, envSuggestionsJSON, contextSuggestionsJSON []byte
	var llmProvider sql.NullString

	err := s.db.QueryRowContext(ctx, query, sessionID).Scan(
		&record.SessionID,
		&record.Version,
		&record.ComputedAt,
		&record.UpToLine,
		&record.Recap,
		&wentWellJSON,
		&wentBadJSON,
		&humanSuggestionsJSON,
		&envSuggestionsJSON,
		&contextSuggestionsJSON,
		&record.ModelUsed,
		&llmProvider,
		&record.InputTokens,
		&record.OutputTokens,
		&record.GenerationTimeMs,
		&record.ComputingStartedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	record.LLMProvider = llmProviderOrDefault(llmProvider.String)

	// Unmarshal JSONB arrays
	if err := json.Unmarshal(wentWellJSON, &record.WentWell); err != nil {
		return nil, fmt.Errorf("parsing went_well: %w", err)
	}
	if err := json.Unmarshal(wentBadJSON, &record.WentBad); err != nil {
		return nil, fmt.Errorf("parsing went_bad: %w", err)
	}
	if err := json.Unmarshal(humanSuggestionsJSON, &record.HumanSuggestions); err != nil {
		return nil, fmt.Errorf("parsing human_suggestions: %w", err)
	}
	if err := json.Unmarshal(envSuggestionsJSON, &record.EnvironmentSuggestions); err != nil {
		return nil, fmt.Errorf("parsing environment_suggestions: %w", err)
	}
	if err := json.Unmarshal(contextSuggestionsJSON, &record.DefaultContextSuggestions); err != nil {
		return nil, fmt.Errorf("parsing default_context_suggestions: %w", err)
	}

	return &record, nil
}

// UpsertSmartRecapCard inserts or updates a smart recap card, clearing the computing lock.
func (s *Store) UpsertSmartRecapCard(ctx context.Context, record *SmartRecapCardRecord) error {
	wentWellJSON, err := json.Marshal(record.WentWell)
	if err != nil {
		return fmt.Errorf("marshaling went_well: %w", err)
	}
	wentBadJSON, err := json.Marshal(record.WentBad)
	if err != nil {
		return fmt.Errorf("marshaling went_bad: %w", err)
	}
	humanSuggestionsJSON, err := json.Marshal(record.HumanSuggestions)
	if err != nil {
		return fmt.Errorf("marshaling human_suggestions: %w", err)
	}
	envSuggestionsJSON, err := json.Marshal(record.EnvironmentSuggestions)
	if err != nil {
		return fmt.Errorf("marshaling environment_suggestions: %w", err)
	}
	contextSuggestionsJSON, err := json.Marshal(record.DefaultContextSuggestions)
	if err != nil {
		return fmt.Errorf("marshaling default_context_suggestions: %w", err)
	}

	query := `
		INSERT INTO session_card_smart_recap (
			session_id, version, computed_at, up_to_line,
			recap, went_well, went_bad, human_suggestions, environment_suggestions, default_context_suggestions,
			model_used, llm_provider, input_tokens, output_tokens, generation_time_ms,
			computing_started_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, NULL)
		ON CONFLICT (session_id) DO UPDATE SET
			version = EXCLUDED.version,
			computed_at = EXCLUDED.computed_at,
			up_to_line = EXCLUDED.up_to_line,
			recap = EXCLUDED.recap,
			went_well = EXCLUDED.went_well,
			went_bad = EXCLUDED.went_bad,
			human_suggestions = EXCLUDED.human_suggestions,
			environment_suggestions = EXCLUDED.environment_suggestions,
			default_context_suggestions = EXCLUDED.default_context_suggestions,
			model_used = EXCLUDED.model_used,
			llm_provider = EXCLUDED.llm_provider,
			input_tokens = EXCLUDED.input_tokens,
			output_tokens = EXCLUDED.output_tokens,
			generation_time_ms = EXCLUDED.generation_time_ms,
			computing_started_at = NULL
	`

	_, err = s.db.ExecContext(ctx, query,
		record.SessionID,
		record.Version,
		record.ComputedAt,
		record.UpToLine,
		record.Recap,
		wentWellJSON,
		wentBadJSON,
		humanSuggestionsJSON,
		envSuggestionsJSON,
		contextSuggestionsJSON,
		record.ModelUsed,
		sql.NullString{String: record.LLMProvider, Valid: record.LLMProvider != ""},
		record.InputTokens,
		record.OutputTokens,
		record.GenerationTimeMs,
	)
	return err
}

// AcquireSmartRecapLock attempts to acquire the computing lock for a smart recap.
// Returns true if the lock was acquired, false if another process is already computing.
func (s *Store) AcquireSmartRecapLock(ctx context.Context, sessionID string, lockTimeoutSeconds int) (bool, error) {
	// Atomically set the lock if it doesn't exist or is stale
	query := `
		INSERT INTO session_card_smart_recap (
			session_id, version, computed_at, up_to_line,
			recap, went_well, went_bad, human_suggestions, environment_suggestions, default_context_suggestions,
			model_used, input_tokens, output_tokens,
			computing_started_at
		) VALUES ($1, 0, NOW(), 0, '', '[]', '[]', '[]', '[]', '[]', '', 0, 0, NOW())
		ON CONFLICT (session_id) DO UPDATE SET
			computing_started_at = NOW()
		WHERE session_card_smart_recap.computing_started_at IS NULL
		   OR session_card_smart_recap.computing_started_at < NOW() - INTERVAL '1 second' * $2
		RETURNING session_id
	`

	var returnedID string
	err := s.db.QueryRowContext(ctx, query, sessionID, lockTimeoutSeconds).Scan(&returnedID)
	if err == sql.ErrNoRows {
		// Lock not acquired - another process has it
		return false, nil
	}
	if err != nil {
		return false, err
	}

	return true, nil
}

// ClearSmartRecapLock clears the computing lock (e.g., on error).
func (s *Store) ClearSmartRecapLock(ctx context.Context, sessionID string) error {
	query := `
		UPDATE session_card_smart_recap
		SET computing_started_at = NULL
		WHERE session_id = $1
	`

	_, err := s.db.ExecContext(ctx, query, sessionID)
	return err
}

// =============================================================================
// Search Index operations
// =============================================================================

// UpsertSearchIndex inserts or updates the search index for a session.
// The tsvector is built server-side with weighted components:
//   - Weight A: metadata (titles, summary, first message)
//   - Weight B: smart recap content
//   - Weight C: user messages from transcript
func (s *Store) UpsertSearchIndex(ctx context.Context, record *SearchIndexRecord, content *SearchIndexContent) error {
	query := `
		INSERT INTO session_search_index (
			session_id, version, content_text, search_vector,
			indexed_up_to_line, recap_indexed_at, metadata_hash, updated_at
		) VALUES (
			$1, $2, $3,
			setweight(to_tsvector('english', COALESCE($4, '')), 'A') ||
			setweight(to_tsvector('english', COALESCE($5, '')), 'B') ||
			setweight(to_tsvector('english', COALESCE($6, '')), 'C'),
			$7, $8, $9, NOW()
		)
		ON CONFLICT (session_id) DO UPDATE SET
			version = EXCLUDED.version,
			content_text = EXCLUDED.content_text,
			search_vector = EXCLUDED.search_vector,
			indexed_up_to_line = EXCLUDED.indexed_up_to_line,
			recap_indexed_at = EXCLUDED.recap_indexed_at,
			metadata_hash = EXCLUDED.metadata_hash,
			updated_at = NOW()
	`

	_, err := s.db.ExecContext(ctx, query,
		record.SessionID,         // $1
		record.Version,           // $2
		content.CombinedText(),   // $3
		content.MetadataText,     // $4
		content.RecapText,        // $5
		content.UserMessagesText, // $6
		record.IndexedUpToLine,   // $7
		record.RecapIndexedAt,    // $8
		record.MetadataHash,      // $9
	)
	return err
}

// GetSearchIndex retrieves the search index record for a session.
// Returns nil if no index exists.
func (s *Store) GetSearchIndex(ctx context.Context, sessionID string) (*SearchIndexRecord, error) {
	query := `
		SELECT session_id, version, content_text, indexed_up_to_line,
			recap_indexed_at, metadata_hash, updated_at
		FROM session_search_index
		WHERE session_id = $1
	`

	var record SearchIndexRecord
	err := s.db.QueryRowContext(ctx, query, sessionID).Scan(
		&record.SessionID,
		&record.Version,
		&record.ContentText,
		&record.IndexedUpToLine,
		&record.RecapIndexedAt,
		&record.MetadataHash,
		&record.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return &record, nil
}
