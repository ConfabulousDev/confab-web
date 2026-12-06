package analytics

import (
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/db"
)

func TestExtractAgentID(t *testing.T) {
	tests := []struct {
		name     string
		fileName string
		want     string
	}{
		{
			name:     "valid agent file",
			fileName: "agent-abc123.jsonl",
			want:     "abc123",
		},
		{
			name:     "valid agent file with long id",
			fileName: "agent-abc123-def456-ghi789.jsonl",
			want:     "abc123-def456-ghi789",
		},
		{
			name:     "transcript file returns empty",
			fileName: "transcript.jsonl",
			want:     "",
		},
		{
			name:     "wrong prefix returns empty",
			fileName: "foo-abc123.jsonl",
			want:     "",
		},
		{
			name:     "wrong suffix returns empty",
			fileName: "agent-abc123.txt",
			want:     "",
		},
		{
			name:     "missing suffix returns empty",
			fileName: "agent-abc123",
			want:     "",
		},
		{
			name:     "missing prefix returns empty",
			fileName: "abc123.jsonl",
			want:     "",
		},
		{
			name:     "nested workflow agent path resolves to id (CF-532)",
			fileName: "subagents/workflows/run-123/agent-abc123.jsonl",
			want:     "abc123",
		},
		{
			name:     "nested workflow agent path with long id (CF-532)",
			fileName: "subagents/workflows/wf_abc/agent-abc123-def456.jsonl",
			want:     "abc123-def456",
		},
		{
			name:     "flat nested agent path resolves to id (CF-532)",
			fileName: "subagents/agent-xyz.jsonl",
			want:     "xyz",
		},
		{
			name:     "nested workflow journal is not an agent file (CF-532)",
			fileName: "subagents/workflows/run-123/journal.jsonl",
			want:     "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExtractAgentID(tt.fileName)
			if got != tt.want {
				t.Errorf("ExtractAgentID(%q) = %q, want %q", tt.fileName, got, tt.want)
			}
		})
	}
}

func TestNewPrecomputerBuildsSmartRecapGeneratorWhenRecapEnabled(t *testing.T) {
	p := NewPrecomputer(&db.DB{}, nil, nil, PrecomputeConfig{SmartRecap: SmartRecapConfig{
		Enabled: true,
		APIKey:  "test-key",
		Model:   "test-model",
	}})
	if p.smartRecapGenerator == nil {
		t.Fatal("a precomputer built with smart recap enabled must have a smart recap generator")
	}
}

// The worker's generator must be built from the same SmartRecapConfig →
// GeneratorConfig mapping as the API's (so no field, e.g. BaseURL, drifts),
// with only the worker's longer 60s generation timeout on top.
func TestNewPrecomputerGeneratorUsesSharedSmartRecapGeneratorConfig(t *testing.T) {
	recap := SmartRecapConfig{
		Enabled:             true,
		Provider:            LLMProviderOpenAI,
		APIKey:              "test-key",
		Model:               "test-model",
		QuotaLimit:          7,
		LockTimeoutSeconds:  SmartRecapLockTimeoutSecs,
		MaxOutputTokens:     123,
		MaxTranscriptTokens: 456,
		BaseURL:             "http://mock-llm.invalid",
	}
	p := NewPrecomputer(&db.DB{}, nil, nil, PrecomputeConfig{SmartRecap: recap})
	if p.smartRecapGenerator == nil {
		t.Fatal("a precomputer built with smart recap enabled must have a smart recap generator")
	}

	want := recap.GeneratorConfig()
	want.GenerationTimeout = 60 * time.Second
	if got := p.smartRecapGenerator.config; got != want {
		t.Errorf("precomputer's smart recap generator config = %+v, want SmartRecap.GeneratorConfig() with a 60s timeout: %+v", got, want)
	}
}

func TestNewPrecomputerSkipsSmartRecapGeneratorWhenRecapDisabled(t *testing.T) {
	p := NewPrecomputer(&db.DB{}, nil, nil, PrecomputeConfig{})
	if p.smartRecapGenerator != nil {
		t.Error("a precomputer built with smart recap disabled must not have a smart recap generator")
	}
}
