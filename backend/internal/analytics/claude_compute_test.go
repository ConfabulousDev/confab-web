package analytics

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"
)

func TestComputeFromJSONL_TokenStats(t *testing.T) {
	// Sample JSONL with two assistant messages
	jsonl := makeUserMessage("u1", "2025-01-01T00:00:00Z", "hello") + "\n" +
		makeAssistantMessageFull("a1", "2025-01-01T00:00:01Z", "claude-sonnet-4-20241022", 100, 50, 20, 30, []map[string]any{
			makeTextBlock("Hi"),
		}) + "\n" +
		makeAssistantMessageFull("a2", "2025-01-01T00:00:02Z", "claude-sonnet-4-20241022", 200, 100, 0, 50, []map[string]any{
			makeTextBlock("Hello"),
		}) + "\n"

	result, err := ComputeFromJSONL(context.Background(), []byte(jsonl))
	if err != nil {
		t.Fatalf("ComputeFromJSONL failed: %v", err)
	}

	// Check token sums
	if v2Tot(result.TokensV2).Input != 300 {
		t.Errorf("TotalInput = %d, want 300", v2Tot(result.TokensV2).Input)
	}
	if v2Tot(result.TokensV2).Output != 150 {
		t.Errorf("TotalOutput = %d, want 150", v2Tot(result.TokensV2).Output)
	}
	if v2Tot(result.TokensV2).CacheCreation != 20 {
		t.Errorf("TotalCacheCreation = %d, want 20", v2Tot(result.TokensV2).CacheCreation)
	}
	if v2Tot(result.TokensV2).CacheRead != 80 {
		t.Errorf("TotalCacheRead = %d, want 80", v2Tot(result.TokensV2).CacheRead)
	}

	// Check cost is computed
	if v2Tot(result.TokensV2).Cost.IsZero() {
		t.Error("TotalCostUSD should not be zero")
	}
}

func TestComputeFromJSONL_CompactionStats(t *testing.T) {
	// Sample JSONL with compaction boundaries
	jsonl := makeUserMessage("u1", "2025-01-01T00:00:00Z", "hello") + "\n" +
		makeAssistantMessage("a1", "2025-01-01T00:00:10Z", "claude-sonnet-4", 100, 50, []map[string]any{makeTextBlock("Hi")}) + "\n" +
		makeCompactBoundaryMessageWithParent("c1", "2025-01-01T00:00:15Z", "auto", 50000, "a1") + "\n" +
		makeUserMessage("u2", "2025-01-01T00:01:00Z", "continue") + "\n" +
		makeAssistantMessage("a2", "2025-01-01T00:01:10Z", "claude-sonnet-4", 80, 40, []map[string]any{makeTextBlock("Continuing")}) + "\n" +
		makeCompactBoundaryMessageWithParent("c2", "2025-01-01T00:02:00Z", "manual", 60000, "a2") + "\n" +
		makeAssistantMessage("a3", "2025-01-01T00:02:20Z", "claude-sonnet-4", 90, 45, []map[string]any{makeTextBlock("More")}) + "\n" +
		makeCompactBoundaryMessageWithParent("c3", "2025-01-01T00:02:30Z", "auto", 70000, "a3") + "\n"

	result, err := ComputeFromJSONL(context.Background(), []byte(jsonl))
	if err != nil {
		t.Fatalf("ComputeFromJSONL failed: %v", err)
	}

	// Check compaction counts
	if result.CompactionAuto != 2 {
		t.Errorf("CompactionAuto = %d, want 2", result.CompactionAuto)
	}
	if result.CompactionManual != 1 {
		t.Errorf("CompactionManual = %d, want 1", result.CompactionManual)
	}

	// Check average compaction time (only for auto)
	// First auto: 00:00:15 - 00:00:10 = 5 seconds = 5000ms
	// Second auto: 00:02:30 - 00:02:20 = 10 seconds = 10000ms
	// Average = (5000 + 10000) / 2 = 7500ms
	if result.CompactionAvgTimeMs == nil {
		t.Fatal("CompactionAvgTimeMs should not be nil")
	}
	if *result.CompactionAvgTimeMs != 7500 {
		t.Errorf("CompactionAvgTimeMs = %d, want 7500", *result.CompactionAvgTimeMs)
	}
}

func TestComputeFromJSONL_EmptyContent(t *testing.T) {
	result, err := ComputeFromJSONL(context.Background(), []byte{})
	if err != nil {
		t.Fatalf("ComputeFromJSONL failed: %v", err)
	}

	if v2Tot(result.TokensV2).Input != 0 {
		t.Errorf("TotalInput = %d, want 0", v2Tot(result.TokensV2).Input)
	}
	if !v2Tot(result.TokensV2).Cost.Equal(decimal.Zero) {
		t.Errorf("TotalCostUSD = %s, want 0", v2Tot(result.TokensV2).Cost)
	}
	if result.CompactionAvgTimeMs != nil {
		t.Errorf("CompactionAvgTimeMs = %v, want nil", result.CompactionAvgTimeMs)
	}
}

func TestComputeFromJSONL_MalformedLines(t *testing.T) {
	// Should skip malformed lines without error
	jsonl := makeAssistantMessage("a1", "2025-01-01T00:00:01Z", "claude-sonnet-4", 100, 50, []map[string]any{makeTextBlock("Hi")}) + "\n" +
		"not valid json\n" +
		makeAssistantMessage("a2", "2025-01-01T00:00:02Z", "claude-sonnet-4", 100, 50, []map[string]any{makeTextBlock("Hello")}) + "\n"

	result, err := ComputeFromJSONL(context.Background(), []byte(jsonl))
	if err != nil {
		t.Fatalf("ComputeFromJSONL failed: %v", err)
	}

	// Should have processed the two valid lines
	if v2Tot(result.TokensV2).Input != 200 {
		t.Errorf("TotalInput = %d, want 200", v2Tot(result.TokensV2).Input)
	}
}

func TestToCards(t *testing.T) {
	result := &ComputeResult{
		TokensV2: &TokensV2Data{
			TotalCostUSD:       "1.5",
			TotalInput:         1000,
			TotalOutput:        500,
			TotalCacheCreation: 100,
			TotalCacheRead:     200,
			ByProvider:         map[string]TokensV2Provider{"claude-code": {CostUSD: "1.5"}},
		},
		UserTurns:        5,
		AssistantTurns:   4,
		ModelsUsed:       []string{"claude-sonnet-4"},
		CompactionAuto:   2,
		CompactionManual: 1,
	}

	cards := result.ToCards("session-123", 500)

	// tokens_v2 is the sole tokens card (pjnz retired the flat v1 card).
	if cards.TokensV2 == nil {
		t.Fatal("TokensV2 card should not be nil")
	}
	if cards.TokensV2.SessionID != "session-123" {
		t.Errorf("TokensV2.SessionID = %s, want session-123", cards.TokensV2.SessionID)
	}
	if cards.TokensV2.Version != TokensV2CardVersion {
		t.Errorf("TokensV2.Version = %d, want %d", cards.TokensV2.Version, TokensV2CardVersion)
	}
	if cards.TokensV2.UpToLine != 500 {
		t.Errorf("TokensV2.UpToLine = %d, want 500", cards.TokensV2.UpToLine)
	}
	if cards.TokensV2.Data.TotalInput != 1000 {
		t.Errorf("TokensV2.Data.TotalInput = %d, want 1000", cards.TokensV2.Data.TotalInput)
	}
	if cards.TokensV2.Data.TotalCacheCreation != 100 {
		t.Errorf("TokensV2.Data.TotalCacheCreation = %d, want 100", cards.TokensV2.Data.TotalCacheCreation)
	}
	if cards.TokensV2.Data.TotalCostUSD != "1.5" {
		t.Errorf("TokensV2.Data.TotalCostUSD = %s, want 1.5", cards.TokensV2.Data.TotalCostUSD)
	}

	// Verify ComputedAt is in UTC (catches timezone bugs)
	if cards.TokensV2.ComputedAt.Location().String() != "UTC" {
		t.Errorf("TokensV2.ComputedAt should be UTC, got %s", cards.TokensV2.ComputedAt.Location())
	}
	if cards.Session.ComputedAt.Location().String() != "UTC" {
		t.Errorf("Session.ComputedAt should be UTC, got %s", cards.Session.ComputedAt.Location())
	}

	// Check session card (now includes compaction)
	if cards.Session == nil {
		t.Fatal("Session card should not be nil")
	}
	if cards.Session.Data.CompactionAuto != 2 {
		t.Errorf("Session.CompactionAuto = %d, want 2", cards.Session.Data.CompactionAuto)
	}
	if cards.Session.Data.CompactionManual != 1 {
		t.Errorf("Session.CompactionManual = %d, want 1", cards.Session.Data.CompactionManual)
	}
}

func TestCardsToResponse(t *testing.T) {
	avgTime := 5000
	cards := &Cards{
		// The deprecated top-level Tokens/Cost are derived from the tokens_v2
		// top-level scalars, so seed v2 with provider data.
		TokensV2: &TokensV2CardRecord{
			UpToLine: 1500,
			Data: TokensV2Data{
				TotalCostUSD:       "1.5",
				TotalInput:         1000,
				TotalOutput:        500,
				TotalCacheCreation: 100,
				TotalCacheRead:     200,
				ByProvider:         map[string]TokensV2Provider{"claude-code": {CostUSD: "1.5"}},
			},
		},
		Session: &SessionCardRecord{
			Data: SessionCardData{
				ModelsUsed:          []string{"claude-sonnet-4"},
				CompactionAuto:      2,
				CompactionManual:    1,
				CompactionAvgTimeMs: &avgTime,
			},
		},
		Tools: &ToolsCardRecord{
			Data: ToolsCardData{
				TotalToolCalls: 10,
				ToolStats: map[string]*ToolStats{
					"Read": {Success: 5, Errors: 0},
				},
				ToolErrorCount: 0,
			},
		},
	}

	response := cards.ToResponse()

	// Check legacy flat format
	if response.ComputedLines != 1500 {
		t.Errorf("ComputedLines = %d, want 1500", response.ComputedLines)
	}
	if response.Tokens.Input != 1000 {
		t.Errorf("Tokens.Input = %d, want 1000", response.Tokens.Input)
	}
	if response.Tokens.Output != 500 {
		t.Errorf("Tokens.Output = %d, want 500", response.Tokens.Output)
	}
	if !response.Cost.EstimatedUSD.Equal(decimal.NewFromFloat(1.50)) {
		t.Errorf("Cost.EstimatedUSD = %s, want 1.50", response.Cost.EstimatedUSD)
	}
	if response.Compaction.Auto != 2 {
		t.Errorf("Compaction.Auto = %d, want 2", response.Compaction.Auto)
	}
	if *response.Compaction.AvgTimeMs != 5000 {
		t.Errorf("Compaction.AvgTimeMs = %d, want 5000", *response.Compaction.AvgTimeMs)
	}

	// Check new cards format
	if response.Cards == nil {
		t.Fatal("Cards should not be nil")
	}
	// tokens_v2 + session + tools. The flat v1 "tokens" card is never served:
	// tokens_v2 is the sole tokens card.
	if len(response.Cards) != 3 {
		t.Errorf("Cards length = %d, want 3", len(response.Cards))
	}
	if _, ok := response.Cards["tokens"]; ok {
		t.Error("ToResponse must not emit the removed flat tokens card")
	}

	// Verify tokens_v2 card is present (provider data → served).
	if _, ok := response.Cards["tokens_v2"].(TokensV2Data); !ok {
		t.Fatal("tokens_v2 card not found or wrong type")
	}

	// Verify session card (now includes compaction)
	session, ok := response.Cards["session"].(SessionCardData)
	if !ok {
		t.Fatal("session card not found or wrong type")
	}
	if session.CompactionAuto != 2 {
		t.Errorf("cards.session.CompactionAuto = %d, want 2", session.CompactionAuto)
	}

	// Verify tools card
	tools, ok := response.Cards["tools"].(ToolsCardData)
	if !ok {
		t.Fatal("tools card not found or wrong type")
	}
	if tools.TotalToolCalls != 10 {
		t.Errorf("cards.tools.TotalToolCalls = %d, want 10", tools.TotalToolCalls)
	}
}
