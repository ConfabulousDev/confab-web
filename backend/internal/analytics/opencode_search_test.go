package analytics

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func toolOutputRollout(output string) [][]*OpenCodeMessage {
	return [][]*OpenCodeMessage{{{
		Parts: []OpenCodePart{{Type: "tool", Tool: "read", State: &OpenCodeToolState{Output: output}}},
	}}}
}

func TestExtractOpenCodeSearchText_ToolOutputCutIsValidUTF8(t *testing.T) {
	// The 4-byte "🔥" occupies bytes 499-502, so a byte cut at 500 would split it.
	output := strings.Repeat("a", opencodeToolOutputPreviewBytes-1) + "🔥"

	got := extractOpenCodeSearchText(toolOutputRollout(output))

	if !utf8.ValidString(got) {
		t.Fatal("tool-output preview cut must stay valid UTF-8")
	}
	want := "read\n" + strings.Repeat("a", opencodeToolOutputPreviewBytes-1)
	if got != want {
		t.Errorf("tool-output preview must back up to the rune start: got %d bytes, want %d", len(got), len(want))
	}
}

func TestExtractOpenCodeSearchText_ToolOutputUnderLimitKeptWhole(t *testing.T) {
	output := strings.Repeat("a", opencodeToolOutputPreviewBytes-4) + "🔥" // exactly the limit
	if got := extractOpenCodeSearchText(toolOutputRollout(output)); got != "read\n"+output {
		t.Errorf("an output of exactly the preview limit must be kept whole, got %d bytes", len(got))
	}
}
