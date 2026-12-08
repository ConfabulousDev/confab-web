// Package analytics provides session analytics computation and caching.
package analytics

import "time"

// AnalyticsResponse is the API response format for analytics: the per-card
// payloads in Cards plus response-level metadata.
type AnalyticsResponse struct {
	ComputedAt    time.Time `json:"computed_at"`    // When analytics were computed
	ComputedLines int64     `json:"computed_lines"` // Line count when analytics were computed

	// Per-card payloads keyed by card name (tokens_v2, session, ...)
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
