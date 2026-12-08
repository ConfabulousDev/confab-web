package analytics

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestTokensV2Data_CacheScalarsRoundTrip is the pjnz contract: TokensV2Data must
// serialize the new top-level cache-count scalars under the snake_case keys
// total_cache_creation / total_cache_read and read them back unchanged. These
// scalars reproduce the retired flat v1 card's cache columns for the Trends
// daily time-series reader.
func TestTokensV2Data_CacheScalarsRoundTrip(t *testing.T) {
	in := TokensV2Data{
		TotalCostUSD:       "1.25",
		TotalInput:         100,
		TotalOutput:        50,
		TotalCacheCreation: 40,
		TotalCacheRead:     60,
		ByProvider:         map[string]TokensV2Provider{},
	}

	b, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	js := string(b)
	if !strings.Contains(js, `"total_cache_creation":40`) {
		t.Errorf("marshaled JSON missing total_cache_creation key: %s", js)
	}
	if !strings.Contains(js, `"total_cache_read":60`) {
		t.Errorf("marshaled JSON missing total_cache_read key: %s", js)
	}

	var out TokensV2Data
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if out.TotalCacheCreation != 40 {
		t.Errorf("TotalCacheCreation = %d, want 40", out.TotalCacheCreation)
	}
	if out.TotalCacheRead != 60 {
		t.Errorf("TotalCacheRead = %d, want 60", out.TotalCacheRead)
	}
}

func TestSmartRecapCardRecord_HasValidVersion(t *testing.T) {
	tests := []struct {
		name string
		card *SmartRecapCardRecord
		want bool
	}{
		{
			name: "nil card has no valid version",
			card: nil,
			want: false,
		},
		{
			name: "card with correct version",
			card: &SmartRecapCardRecord{
				Version: SmartRecapCardVersion,
			},
			want: true,
		},
		{
			name: "card with wrong version",
			card: &SmartRecapCardRecord{
				Version: SmartRecapCardVersion - 1,
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.card.HasValidVersion()
			if got != tt.want {
				t.Errorf("HasValidVersion() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSmartRecapCardRecord_IsUpToDate(t *testing.T) {
	tests := []struct {
		name             string
		card             *SmartRecapCardRecord
		currentLineCount int64
		want             bool
	}{
		{
			name:             "nil card is not up-to-date",
			card:             nil,
			currentLineCount: 100,
			want:             false,
		},
		{
			name: "card with matching line count is up-to-date",
			card: &SmartRecapCardRecord{
				Version:  SmartRecapCardVersion,
				UpToLine: 100,
			},
			currentLineCount: 100,
			want:             true,
		},
		{
			name: "card with higher line count is up-to-date",
			card: &SmartRecapCardRecord{
				Version:  SmartRecapCardVersion,
				UpToLine: 150,
			},
			currentLineCount: 100,
			want:             true,
		},
		{
			name: "card with lower line count is not up-to-date (has new lines)",
			card: &SmartRecapCardRecord{
				Version:  SmartRecapCardVersion,
				UpToLine: 50,
			},
			currentLineCount: 100,
			want:             false,
		},
		{
			name: "wrong version is not up-to-date",
			card: &SmartRecapCardRecord{
				Version:  SmartRecapCardVersion - 1,
				UpToLine: 100,
			},
			currentLineCount: 100,
			want:             false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.card.IsUpToDate(tt.currentLineCount)
			if got != tt.want {
				t.Errorf("IsUpToDate() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSmartRecapCardRecord_CanAcquireLock(t *testing.T) {
	tests := []struct {
		name               string
		card               *SmartRecapCardRecord
		lockTimeoutSeconds int
		want               bool
	}{
		{
			name:               "nil card can acquire lock",
			card:               nil,
			lockTimeoutSeconds: 60,
			want:               true,
		},
		{
			name: "no lock held can acquire",
			card: &SmartRecapCardRecord{
				ComputingStartedAt: nil,
			},
			lockTimeoutSeconds: 60,
			want:               true,
		},
		{
			name: "fresh lock cannot acquire",
			card: &SmartRecapCardRecord{
				ComputingStartedAt: new(time.Now().Add(-10 * time.Second)), // started 10 seconds ago
			},
			lockTimeoutSeconds: 60,
			want:               false,
		},
		{
			name: "stale lock can acquire",
			card: &SmartRecapCardRecord{
				ComputingStartedAt: new(time.Now().Add(-120 * time.Second)), // started 2 minutes ago
			},
			lockTimeoutSeconds: 60,
			want:               true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.card.CanAcquireLock(tt.lockTimeoutSeconds)
			if got != tt.want {
				t.Errorf("CanAcquireLock() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCards_AllValid(t *testing.T) {
	const upTo = int64(50)

	allFresh := &Cards{
		TokensV2:        &TokensV2CardRecord{Version: TokensV2CardVersion, UpToLine: upTo},
		Session:         &SessionCardRecord{Version: SessionCardVersion, UpToLine: upTo},
		Tools:           &ToolsCardRecord{Version: ToolsCardVersion, UpToLine: upTo},
		CodeActivity:    &CodeActivityCardRecord{Version: CodeActivityCardVersion, UpToLine: upTo},
		Conversation:    &ConversationCardRecord{Version: ConversationCardVersion, UpToLine: upTo},
		AgentsAndSkills: &AgentsAndSkillsCardRecord{Version: AgentsAndSkillsCardVersion, UpToLine: upTo},
		Redactions:      &RedactionsCardRecord{Version: RedactionsCardVersion, UpToLine: upTo},
		Workflows:       &WorkflowsCardRecord{Version: WorkflowsCardVersion, UpToLine: upTo},
	}

	if !allFresh.AllValid(upTo) {
		t.Fatalf("AllValid(%d) returned false for fully fresh card set", upTo)
	}

	if (*Cards)(nil).AllValid(upTo) {
		t.Errorf("nil Cards.AllValid should return false")
	}

	t.Run("any nil card invalidates the set", func(t *testing.T) {
		c := *allFresh
		c.Tools = nil
		if c.AllValid(upTo) {
			t.Errorf("AllValid should be false when Tools is nil")
		}
	})

	t.Run("any stale card invalidates the set", func(t *testing.T) {
		c := *allFresh
		c.Redactions = &RedactionsCardRecord{Version: RedactionsCardVersion, UpToLine: upTo - 1}
		if c.AllValid(upTo) {
			t.Errorf("AllValid should be false when one card is behind on UpToLine")
		}
	})

	t.Run("any wrong-version card invalidates the set", func(t *testing.T) {
		c := *allFresh
		c.Conversation = &ConversationCardRecord{Version: ConversationCardVersion - 1, UpToLine: upTo}
		if c.AllValid(upTo) {
			t.Errorf("AllValid should be false when one card has stale Version")
		}
	})
}
