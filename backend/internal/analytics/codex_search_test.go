package analytics

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ConfabulousDev/confab-web/internal/codex"
)

func TestExtractCodexUserMessagesText_ToolArgCutIsValidUTF8(t *testing.T) {
	// "é" occupies bytes 199-200, so a byte cut at 200 would split it.
	args := strings.Repeat("a", codexToolArgPreviewBytes-1) + "é"
	rollouts := []*codex.ParsedRollout{{
		Turns: []codex.Turn{{ToolCalls: []codex.ToolCall{{Name: "exec_command", Arguments: args}}}},
	}}

	got := extractCodexUserMessagesText(rollouts)

	if !utf8.ValidString(got) {
		t.Fatalf("tool-argument preview cut must stay valid UTF-8, got %q", got[len(got)-4:])
	}
	want := "exec_command " + strings.Repeat("a", codexToolArgPreviewBytes-1)
	if got != want {
		t.Errorf("tool-argument preview must back up to the rune start: got %d bytes, want %d", len(got), len(want))
	}
}

func TestExtractCodexUserMessagesText_ToolArgUnderLimitKeptWhole(t *testing.T) {
	args := strings.Repeat("a", codexToolArgPreviewBytes-2) + "é" // exactly the limit
	rollouts := []*codex.ParsedRollout{{
		Turns: []codex.Turn{{ToolCalls: []codex.ToolCall{{Name: "shell", Arguments: args}}}},
	}}
	if got := extractCodexUserMessagesText(rollouts); got != "shell "+args {
		t.Errorf("an argument of exactly the preview limit must be kept whole, got %q", got)
	}
}
