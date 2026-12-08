// Package analytics provides session analytics computation and caching.
package analytics

import (
	"time"

	"github.com/shopspring/decimal"
)

// AnalyticsResponse is the API response format for analytics.
// This response includes both the legacy flat format (Tokens, Cost, Compaction)
// and the new cards-based format (Cards map). During migration, frontend can
// transition from flat fields to Cards. Once complete, flat fields will be removed.
type AnalyticsResponse struct {
	ComputedAt    time.Time `json:"computed_at"`    // When analytics were computed
	ComputedLines int64     `json:"computed_lines"` // Line count when analytics were computed

	// Legacy flat format (deprecated - use Cards instead)
	Tokens     TokenStats     `json:"tokens"`
	Cost       CostStats      `json:"cost"`
	Compaction CompactionInfo `json:"compaction"`

	// New cards-based format
	Cards map[string]any `json:"cards"`

	// Smart recap quota information (separate from cards since it's user-level, not session-level)
	SmartRecapQuota *SmartRecapQuotaInfo `json:"smart_recap_quota,omitempty"`

	// Why smart recap card data is missing (omitted when card data is present or feature is disabled)
	// Values: "quota_exceeded" (owner), "unavailable" (non-owner)
	SmartRecapMissingReason *string `json:"smart_recap_missing_reason,omitempty"`

	// Suggested session title from Smart Recap (if generated)
	SuggestedSessionTitle *string `json:"suggested_session_title,omitempty"`

	// Validation stats (only present on fresh computation, not cached)
	ValidationErrorCount int `json:"validation_error_count,omitempty"`

	// Per-card errors (graceful degradation). Only smart_recap sets one today:
	// a failed generation maps "smart_recap" to its error message.
	CardErrors map[string]string `json:"card_errors,omitempty"`
}

// TokenStats contains token usage information (legacy flat format).
type TokenStats struct {
	Input         int64 `json:"input"`
	Output        int64 `json:"output"`
	CacheCreation int64 `json:"cache_creation"`
	CacheRead     int64 `json:"cache_read"`
}

// CostStats contains cost information (legacy flat format).
type CostStats struct {
	EstimatedUSD decimal.Decimal `json:"estimated_usd"`
}

// CompactionInfo contains compaction statistics (legacy flat format).
type CompactionInfo struct {
	Auto      int  `json:"auto"`
	Manual    int  `json:"manual"`
	AvgTimeMs *int `json:"avg_time_ms,omitempty"`
}
