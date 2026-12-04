package api

import (
	"slices"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/db"
)

func TestClassifySessionFiles(t *testing.T) {
	t.Run("returns nil when no files", func(t *testing.T) {
		result := classifySessionFiles(nil)
		if result != nil {
			t.Error("expected nil for empty input")
		}
	})

	t.Run("returns nil when no transcript file", func(t *testing.T) {
		files := []db.SyncFileDetail{
			{FileName: "agent-abc.jsonl", FileType: "agent", LastSyncedLine: 10},
			{FileName: "agent-def.jsonl", FileType: "agent", LastSyncedLine: 20},
		}
		result := classifySessionFiles(files)
		if result != nil {
			t.Error("expected nil when no transcript file")
		}
	})

	t.Run("transcript only", func(t *testing.T) {
		files := []db.SyncFileDetail{
			{FileName: "transcript.jsonl", FileType: "transcript", LastSyncedLine: 42},
		}
		result := classifySessionFiles(files)
		if result == nil {
			t.Fatal("expected non-nil result")
		}
		if result.transcript == nil {
			t.Fatal("expected transcript to be set")
		}
		if result.transcript.FileName != "transcript.jsonl" {
			t.Errorf("transcript file name = %q, want %q", result.transcript.FileName, "transcript.jsonl")
		}
		if len(result.agents) != 0 {
			t.Errorf("expected 0 agents, got %d", len(result.agents))
		}
		if result.lineCount != 42 {
			t.Errorf("lineCount = %d, want 42", result.lineCount)
		}
	})

	t.Run("transcript plus agents sums line counts", func(t *testing.T) {
		files := []db.SyncFileDetail{
			{FileName: "transcript.jsonl", FileType: "transcript", LastSyncedLine: 100},
			{FileName: "agent-abc.jsonl", FileType: "agent", LastSyncedLine: 30},
			{FileName: "agent-def.jsonl", FileType: "agent", LastSyncedLine: 20},
		}
		result := classifySessionFiles(files)
		if result == nil {
			t.Fatal("expected non-nil result")
		}
		if result.transcript == nil {
			t.Fatal("expected transcript to be set")
		}
		if len(result.agents) != 2 {
			t.Errorf("expected 2 agents, got %d", len(result.agents))
		}
		if result.lineCount != 150 {
			t.Errorf("lineCount = %d, want 150 (100+30+20)", result.lineCount)
		}
	})

	t.Run("ignores unknown file types", func(t *testing.T) {
		files := []db.SyncFileDetail{
			{FileName: "transcript.jsonl", FileType: "transcript", LastSyncedLine: 10},
			{FileName: "unknown.jsonl", FileType: "other", LastSyncedLine: 999},
		}
		result := classifySessionFiles(files)
		if result == nil {
			t.Fatal("expected non-nil result")
		}
		if len(result.agents) != 0 {
			t.Errorf("expected 0 agents, got %d", len(result.agents))
		}
		if result.lineCount != 10 {
			t.Errorf("lineCount = %d, want 10 (unknown type should be excluded)", result.lineCount)
		}
	})

	t.Run("transcript pointer references original slice element", func(t *testing.T) {
		files := []db.SyncFileDetail{
			{FileName: "transcript.jsonl", FileType: "transcript", LastSyncedLine: 5},
		}
		result := classifySessionFiles(files)
		if result == nil {
			t.Fatal("expected non-nil result")
		}
		// Verify the pointer references the original slice element (not a copy)
		if result.transcript != &files[0] {
			t.Error("transcript should point to the original slice element")
		}
	})
}

func TestTotalTranscriptAndAgentLines(t *testing.T) {
	files := []db.SyncFileDetail{
		{FileName: "transcript.jsonl", FileType: "transcript", LastSyncedLine: 40},
		{FileName: "agent-a.jsonl", FileType: "agent", LastSyncedLine: 7},
		{FileName: "agent-b.jsonl", FileType: "agent", LastSyncedLine: 3},
		// Other file types do not count toward the cache-validation line count.
		{FileName: "journal.jsonl", FileType: "workflow_journal", LastSyncedLine: 100},
	}
	if got := totalTranscriptAndAgentLines(files); got != 50 {
		t.Errorf("totalTranscriptAndAgentLines = %d, want 50", got)
	}
	if got := totalTranscriptAndAgentLines(nil); got != 0 {
		t.Errorf("totalTranscriptAndAgentLines(nil) = %d, want 0", got)
	}
}

func TestAgentInfosFromFiles(t *testing.T) {
	files := &classifiedFiles{agents: []db.SyncFileDetail{
		{FileName: "agent-abc.jsonl", FileType: "agent"},
		{FileName: "subagents/workflows/run1/agent-def.jsonl", FileType: "agent"},
		{FileName: "not-an-agent.jsonl", FileType: "agent"}, // no agent id: dropped
	}}
	want := []analytics.AgentFileInfo{
		{FileName: "agent-abc.jsonl", AgentID: "abc"},
		{FileName: "subagents/workflows/run1/agent-def.jsonl", AgentID: "def"},
	}
	if got := agentInfosFromFiles(files); !slices.Equal(got, want) {
		t.Errorf("agentInfosFromFiles = %+v, want %+v", got, want)
	}
}

func TestSmartRecapConfigQuotaEnabled(t *testing.T) {
	for _, tt := range []struct {
		limit int
		want  bool
	}{{0, false}, {1, true}, {50, true}} {
		if got := quotaEnabled(analytics.SmartRecapConfig{QuotaLimit: tt.limit}); got != tt.want {
			t.Errorf("quotaEnabled with QuotaLimit=%d = %v, want %v", tt.limit, got, tt.want)
		}
	}
}
