package analytics

import (
	"strings"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/codex"
)

// Codex CLI >=0.149.1 ("code mode") writes exec / wait / js outputs as lists of
// content blocks; every card that reads tool output must see them (zt7k). The
// fixture holds six real calls (4 exec, wait, js) plus one orphan output.

func TestCodexSession_CodeModeListOutputsCountAsToolResults(t *testing.T) {
	out := computeCodex(t, loadCodexRollout(t, "sample_rollout_code_mode.jsonl"))

	// The orphan output surfaces as a synthetic call, so 7 calls, all with output.
	if out.ToolCalls != 7 {
		t.Errorf("ToolCalls = %d, want 7", out.ToolCalls)
	}
	if out.ToolResults != 7 {
		t.Errorf("ToolResults = %d, want 7 (every list output is a result)", out.ToolResults)
	}
}

func TestCodexTools_ScriptFailedCountsAsAnError(t *testing.T) {
	out := computeCodex(t, loadCodexRollout(t, "sample_rollout_code_mode.jsonl"))

	if out.TotalToolCalls != 6 {
		t.Errorf("TotalToolCalls = %d, want 6 (orphan dropped)", out.TotalToolCalls)
	}
	// The failed exec and the wait that reported the yielded script's failure;
	// the yielded exec itself is not counted a second time.
	if out.ToolErrorCount != 2 {
		t.Errorf("ToolErrorCount = %d, want 2", out.ToolErrorCount)
	}
	for name, want := range map[string]ToolStats{
		"exec": {Success: 3, Errors: 1},
		"wait": {Success: 0, Errors: 1},
		"js":   {Success: 1, Errors: 0},
	} {
		got := out.ToolStats[name]
		if got == nil || *got != want {
			t.Errorf("ToolStats[%s] = %+v, want %+v", name, got, want)
		}
	}
}

func TestCodexRedactions_CountsMarkersInListOutputs(t *testing.T) {
	out := computeCodex(t, loadCodexRollout(t, "sample_rollout_code_mode.jsonl"))

	if out.TotalRedactions != 1 || out.RedactionCounts["API_KEY"] != 1 {
		t.Errorf("redactions = %d %v, want the one API_KEY inside the exec output",
			out.TotalRedactions, out.RedactionCounts)
	}
}

func TestCodexSmartRecap_TranscriptIncludesListOutputs(t *testing.T) {
	transcript, _ := prepareCodexTranscript([]*codex.ParsedRollout{loadCodexRollout(t, "sample_rollout_code_mode.jsonl")})

	for _, want := range []string{"PORT=8080", "[image]\nsaved screenshot", "1 test failed", "Example Domain"} {
		if !strings.Contains(transcript, want) {
			t.Errorf("recap transcript is missing tool output %q", want)
		}
	}
	if strings.Contains(transcript, "base64") {
		t.Error("recap transcript must not carry image data")
	}
}
