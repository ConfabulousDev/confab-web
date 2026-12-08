package analytics

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/codex"
)

// assertStoredMapsAreEmptyObjects checks that every map-valued card column a
// ComputeResult feeds into ToCards serializes as `{}`, never `null`: the
// frontend Zod record schemas for these fields are not nullable, so a stored
// null would fail the whole /analytics response.
func assertStoredMapsAreEmptyObjects(t *testing.T, result *ComputeResult) {
	t.Helper()
	if result == nil {
		t.Fatal("compute result must not be nil")
	}
	cards := result.ToCards("session-id", 0)
	columns := map[string]any{
		"tool_stats":         cards.Tools.Data.ToolStats,
		"language_breakdown": cards.CodeActivity.Data.LanguageBreakdown,
		"agent_stats":        cards.AgentsAndSkills.Data.AgentStats,
		"skill_stats":        cards.AgentsAndSkills.Data.SkillStats,
		"redaction_counts":   cards.Redactions.Data.RedactionCounts,
	}
	for name, value := range columns {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshal %s: %v", name, err)
		}
		if string(raw) != "{}" {
			t.Errorf("%s must be stored as {} for an empty result, got %s", name, raw)
		}
	}
}

func TestNewComputeResultInitializesEveryMap(t *testing.T) {
	assertStoredMapsAreEmptyObjects(t, newComputeResult())
}

func TestCodexComputeWithNoRolloutsReturnsEmptyMapsNotNull(t *testing.T) {
	assertStoredMapsAreEmptyObjects(t, computeFromCodexRollout(context.Background(), nil))
}

func TestCodexComputeWithNilMainRolloutReturnsEmptyMapsNotNull(t *testing.T) {
	assertStoredMapsAreEmptyObjects(t, computeFromCodexRollout(context.Background(), []*codex.ParsedRollout{nil}))
}

func TestOpenCodeComputeWithNoRolloutsReturnsEmptyMapsNotNull(t *testing.T) {
	assertStoredMapsAreEmptyObjects(t, ComputeFromOpenCodeRollout(context.Background(), nil))
}

func TestOpenCodeComputeWithEmptyMainRolloutReturnsEmptyMapsNotNull(t *testing.T) {
	assertStoredMapsAreEmptyObjects(t, ComputeFromOpenCodeRollout(context.Background(), [][]*OpenCodeMessage{{}}))
}

func TestCursorComputeWithNoRolloutsReturnsEmptyMapsNotNull(t *testing.T) {
	assertStoredMapsAreEmptyObjects(t, computeFromCursorRollout(context.Background(), nil, cursorSessionMeta{}))
}

func TestOpenCodeComputeCardsWithForeignRolloutReturnsEmptyMapsNotNull(t *testing.T) {
	p := &opencodeProvider{}
	assertStoredMapsAreEmptyObjects(t, p.ComputeCards(context.Background(), &codexRollout{}))
	var nilRollout *opencodeRollout
	assertStoredMapsAreEmptyObjects(t, p.ComputeCards(context.Background(), nilRollout))
}
