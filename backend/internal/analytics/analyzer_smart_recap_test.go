package analytics

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestParseSmartRecapResponse_WithSuggestedTitle(t *testing.T) {
	input := `{
		"suggested_session_title": "Implement dark mode feature",
		"recap": "User implemented dark mode with Claude's help.",
		"went_well": ["Clear requirements"],
		"went_bad": [],
		"human_suggestions": [],
		"environment_suggestions": [],
		"default_context_suggestions": []
	}`

	result, err := parseSmartRecapResponse(input)
	if err != nil {
		t.Fatalf("parseSmartRecapResponse failed: %v", err)
	}

	if result.SuggestedSessionTitle != "Implement dark mode feature" {
		t.Errorf("SuggestedSessionTitle = %q, want %q", result.SuggestedSessionTitle, "Implement dark mode feature")
	}
	if result.Recap != "User implemented dark mode with Claude's help." {
		t.Errorf("Recap = %q, want %q", result.Recap, "User implemented dark mode with Claude's help.")
	}
}

func TestParseSmartRecapResponse_TruncatesLongTitle(t *testing.T) {
	// Create a title that's over 100 characters
	longTitle := "This is a very long session title that exceeds the maximum allowed length of one hundred characters by quite a bit"
	input := `{
		"suggested_session_title": "` + longTitle + `",
		"recap": "Test recap",
		"went_well": [],
		"went_bad": [],
		"human_suggestions": [],
		"environment_suggestions": [],
		"default_context_suggestions": []
	}`

	result, err := parseSmartRecapResponse(input)
	if err != nil {
		t.Fatalf("parseSmartRecapResponse failed: %v", err)
	}

	if len(result.SuggestedSessionTitle) > 100 {
		t.Errorf("SuggestedSessionTitle length = %d, want <= 100", len(result.SuggestedSessionTitle))
	}
	if result.SuggestedSessionTitle != longTitle[:100] {
		t.Errorf("SuggestedSessionTitle = %q, want %q", result.SuggestedSessionTitle, longTitle[:100])
	}
}

// TestParseSmartRecapResponse_LongMultiByteTitle pins that the 100-byte title
// cap cuts on a rune boundary. A mid-rune cut stored invalid UTF-8, which
// Postgres rejects (SQLSTATE 22021) on UPDATE sessions.suggested_session_title.
func TestParseSmartRecapResponse_LongMultiByteTitle(t *testing.T) {
	// 3-byte runes: byte 100 falls inside the 34th rune.
	longTitle := strings.Repeat("退", 40)
	input := `{"suggested_session_title": "` + longTitle + `", "recap": "r"}`

	result, err := parseSmartRecapResponse(input)
	if err != nil {
		t.Fatalf("parseSmartRecapResponse failed: %v", err)
	}

	if !utf8.ValidString(result.SuggestedSessionTitle) {
		t.Fatalf("SuggestedSessionTitle is not valid UTF-8: %q", result.SuggestedSessionTitle)
	}
	// Largest rune-aligned prefix within 100 bytes: 33 runes = 99 bytes.
	if want := strings.Repeat("退", 33); result.SuggestedSessionTitle != want {
		t.Errorf("SuggestedSessionTitle = %q, want %q", result.SuggestedSessionTitle, want)
	}
}

func TestParseSmartRecapResponse_EmptyTitle(t *testing.T) {
	input := `{
		"suggested_session_title": "",
		"recap": "Test recap",
		"went_well": [],
		"went_bad": [],
		"human_suggestions": [],
		"environment_suggestions": [],
		"default_context_suggestions": []
	}`

	result, err := parseSmartRecapResponse(input)
	if err != nil {
		t.Fatalf("parseSmartRecapResponse failed: %v", err)
	}

	if result.SuggestedSessionTitle != "" {
		t.Errorf("SuggestedSessionTitle = %q, want empty string", result.SuggestedSessionTitle)
	}
}

func TestParseSmartRecapResponse_MissingTitle(t *testing.T) {
	// Title field completely missing from JSON
	input := `{
		"recap": "Test recap",
		"went_well": [],
		"went_bad": [],
		"human_suggestions": [],
		"environment_suggestions": [],
		"default_context_suggestions": []
	}`

	result, err := parseSmartRecapResponse(input)
	if err != nil {
		t.Fatalf("parseSmartRecapResponse failed: %v", err)
	}

	// Should be empty string (zero value)
	if result.SuggestedSessionTitle != "" {
		t.Errorf("SuggestedSessionTitle = %q, want empty string", result.SuggestedSessionTitle)
	}
}

func TestParseSmartRecapResponse_ExtractsJSONFromText(t *testing.T) {
	// Sometimes LLMs add text around the JSON
	input := `Here is the analysis:
	{
		"suggested_session_title": "Debug authentication flow",
		"recap": "Fixed auth bug",
		"went_well": [],
		"went_bad": [],
		"human_suggestions": [],
		"environment_suggestions": [],
		"default_context_suggestions": []
	}
	That's my analysis.`

	result, err := parseSmartRecapResponse(input)
	if err != nil {
		t.Fatalf("parseSmartRecapResponse failed: %v", err)
	}

	if result.SuggestedSessionTitle != "Debug authentication flow" {
		t.Errorf("SuggestedSessionTitle = %q, want %q", result.SuggestedSessionTitle, "Debug authentication flow")
	}
}

// =============================================================================
// AnnotatedItem UnmarshalJSON tests
// =============================================================================

func TestAnnotatedItem_UnmarshalJSON_String(t *testing.T) {
	var item AnnotatedItem
	if err := json.Unmarshal([]byte(`"plain text"`), &item); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if item.Text != "plain text" {
		t.Errorf("Text = %q, want %q", item.Text, "plain text")
	}
	if item.MessageID != "" {
		t.Errorf("MessageID = %q, want empty", item.MessageID)
	}
}

func TestAnnotatedItem_UnmarshalJSON_Object(t *testing.T) {
	var item AnnotatedItem
	if err := json.Unmarshal([]byte(`{"text":"item text","message_id":"uuid-123"}`), &item); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if item.Text != "item text" {
		t.Errorf("Text = %q, want %q", item.Text, "item text")
	}
	if item.MessageID != "uuid-123" {
		t.Errorf("MessageID = %q, want %q", item.MessageID, "uuid-123")
	}
}

func TestAnnotatedItem_UnmarshalJSON_ObjectWithIntegerID(t *testing.T) {
	var item AnnotatedItem
	if err := json.Unmarshal([]byte(`{"text":"item text","message_id":42}`), &item); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if item.Text != "item text" {
		t.Errorf("Text = %q, want %q", item.Text, "item text")
	}
	if item.MessageID != "42" {
		t.Errorf("MessageID = %q, want %q", item.MessageID, "42")
	}
}

func TestAnnotatedItem_UnmarshalJSON_ObjectWithoutMessageID(t *testing.T) {
	var item AnnotatedItem
	if err := json.Unmarshal([]byte(`{"text":"no ref"}`), &item); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if item.Text != "no ref" {
		t.Errorf("Text = %q, want %q", item.Text, "no ref")
	}
	if item.MessageID != "" {
		t.Errorf("MessageID = %q, want empty", item.MessageID)
	}
}

func TestAnnotatedItem_MixedArrayUnmarshal(t *testing.T) {
	// Test that a JSON array with mixed string and object items unmarshals correctly
	input := `[
		"plain string",
		{"text": "object item", "message_id": 5},
		{"text": "no ref item"}
	]`
	var items []AnnotatedItem
	if err := json.Unmarshal([]byte(input), &items); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("got %d items, want 3", len(items))
	}
	if items[0].Text != "plain string" || items[0].MessageID != "" {
		t.Errorf("item[0] = %+v, want {Text:plain string, MessageID:}", items[0])
	}
	if items[1].Text != "object item" || items[1].MessageID != "5" {
		t.Errorf("item[1] = %+v, want {Text:object item, MessageID:5}", items[1])
	}
	if items[2].Text != "no ref item" || items[2].MessageID != "" {
		t.Errorf("item[2] = %+v, want {Text:no ref item, MessageID:}", items[2])
	}
}

// =============================================================================
// truncateAnnotatedSlice tests
// =============================================================================

func TestTruncateAnnotatedSlice(t *testing.T) {
	tests := []struct {
		name   string
		input  []AnnotatedItem
		maxLen int
		want   int
	}{
		{"nil returns empty", nil, 3, 0},
		{"empty returns empty", []AnnotatedItem{}, 3, 0},
		{"under limit unchanged", []AnnotatedItem{{Text: "a"}, {Text: "b"}}, 3, 2},
		{"at limit unchanged", []AnnotatedItem{{Text: "a"}, {Text: "b"}, {Text: "c"}}, 3, 3},
		{"over limit truncated", []AnnotatedItem{{Text: "a"}, {Text: "b"}, {Text: "c"}, {Text: "d"}}, 3, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := truncateAnnotatedSlice(tt.input, tt.maxLen)
			if got == nil {
				t.Fatal("result should never be nil")
			}
			if len(got) != tt.want {
				t.Errorf("len = %d, want %d", len(got), tt.want)
			}
		})
	}
}

// =============================================================================
// resolveMessageIDs tests
// =============================================================================

func TestResolveMessageIDs_ValidMapping(t *testing.T) {
	result := &SmartRecapResult{
		WentWell:                  []AnnotatedItem{{Text: "good", MessageID: "1"}, {Text: "also good", MessageID: "3"}},
		WentBad:                   []AnnotatedItem{{Text: "bad", MessageID: "2"}},
		HumanSuggestions:          []AnnotatedItem{},
		EnvironmentSuggestions:    []AnnotatedItem{},
		DefaultContextSuggestions: []AnnotatedItem{},
	}
	idMap := map[int]string{1: "uuid-aaa", 2: "uuid-bbb", 3: "uuid-ccc"}

	resolveMessageIDs(result, idMap)

	if result.WentWell[0].MessageID != "uuid-aaa" {
		t.Errorf("WentWell[0].MessageID = %q, want uuid-aaa", result.WentWell[0].MessageID)
	}
	if result.WentWell[1].MessageID != "uuid-ccc" {
		t.Errorf("WentWell[1].MessageID = %q, want uuid-ccc", result.WentWell[1].MessageID)
	}
	if result.WentBad[0].MessageID != "uuid-bbb" {
		t.Errorf("WentBad[0].MessageID = %q, want uuid-bbb", result.WentBad[0].MessageID)
	}
}

func TestResolveMessageIDs_InvalidID(t *testing.T) {
	result := &SmartRecapResult{
		WentWell:                  []AnnotatedItem{{Text: "good", MessageID: "999"}},
		WentBad:                   []AnnotatedItem{},
		HumanSuggestions:          []AnnotatedItem{},
		EnvironmentSuggestions:    []AnnotatedItem{},
		DefaultContextSuggestions: []AnnotatedItem{},
	}
	idMap := map[int]string{1: "uuid-aaa"}

	resolveMessageIDs(result, idMap)

	// 999 not in mapping — should be cleared
	if result.WentWell[0].MessageID != "" {
		t.Errorf("MessageID = %q, want empty (invalid ID should be cleared)", result.WentWell[0].MessageID)
	}
	// Text should be preserved
	if result.WentWell[0].Text != "good" {
		t.Errorf("Text = %q, want %q", result.WentWell[0].Text, "good")
	}
}

func TestResolveMessageIDs_NonIntegerID(t *testing.T) {
	result := &SmartRecapResult{
		WentWell:                  []AnnotatedItem{{Text: "good", MessageID: "not-a-number"}},
		WentBad:                   []AnnotatedItem{},
		HumanSuggestions:          []AnnotatedItem{},
		EnvironmentSuggestions:    []AnnotatedItem{},
		DefaultContextSuggestions: []AnnotatedItem{},
	}
	idMap := map[int]string{1: "uuid-aaa"}

	resolveMessageIDs(result, idMap)

	if result.WentWell[0].MessageID != "" {
		t.Errorf("MessageID = %q, want empty (non-integer should be cleared)", result.WentWell[0].MessageID)
	}
}

func TestResolveMessageIDs_EmptyID(t *testing.T) {
	result := &SmartRecapResult{
		WentWell:                  []AnnotatedItem{{Text: "good", MessageID: ""}},
		WentBad:                   []AnnotatedItem{},
		HumanSuggestions:          []AnnotatedItem{},
		EnvironmentSuggestions:    []AnnotatedItem{},
		DefaultContextSuggestions: []AnnotatedItem{},
	}
	idMap := map[int]string{1: "uuid-aaa"}

	resolveMessageIDs(result, idMap)

	// Empty should stay empty
	if result.WentWell[0].MessageID != "" {
		t.Errorf("MessageID = %q, want empty", result.WentWell[0].MessageID)
	}
}

// =============================================================================
// parseSmartRecapResponse with AnnotatedItem format tests
// =============================================================================

func TestParseSmartRecapResponse_AnnotatedItems(t *testing.T) {
	input := `{
		"suggested_session_title": "Test session",
		"recap": "Test recap.",
		"went_well": [{"text": "Good thing", "message_id": 1}, {"text": "Another good thing"}],
		"went_bad": [{"text": "Bad thing", "message_id": 3}],
		"human_suggestions": [],
		"environment_suggestions": [],
		"default_context_suggestions": [{"text": "Add docs"}]
	}`

	result, err := parseSmartRecapResponse(input)
	if err != nil {
		t.Fatalf("parseSmartRecapResponse failed: %v", err)
	}

	if len(result.WentWell) != 2 {
		t.Fatalf("WentWell length = %d, want 2", len(result.WentWell))
	}
	if result.WentWell[0].Text != "Good thing" {
		t.Errorf("WentWell[0].Text = %q, want %q", result.WentWell[0].Text, "Good thing")
	}
	if result.WentWell[0].MessageID != "1" {
		t.Errorf("WentWell[0].MessageID = %q, want %q", result.WentWell[0].MessageID, "1")
	}
	if result.WentWell[1].MessageID != "" {
		t.Errorf("WentWell[1].MessageID = %q, want empty", result.WentWell[1].MessageID)
	}
	if result.WentBad[0].MessageID != "3" {
		t.Errorf("WentBad[0].MessageID = %q, want %q", result.WentBad[0].MessageID, "3")
	}
}

func TestParseSmartRecapResponse_LegacyStringItems(t *testing.T) {
	// Verify backwards compat: old-style string arrays still parse
	input := `{
		"suggested_session_title": "Old session",
		"recap": "Old recap.",
		"went_well": ["Good thing 1", "Good thing 2"],
		"went_bad": ["Bad thing"],
		"human_suggestions": [],
		"environment_suggestions": [],
		"default_context_suggestions": []
	}`

	result, err := parseSmartRecapResponse(input)
	if err != nil {
		t.Fatalf("parseSmartRecapResponse failed: %v", err)
	}

	if len(result.WentWell) != 2 {
		t.Fatalf("WentWell length = %d, want 2", len(result.WentWell))
	}
	if result.WentWell[0].Text != "Good thing 1" {
		t.Errorf("WentWell[0].Text = %q, want %q", result.WentWell[0].Text, "Good thing 1")
	}
	if result.WentWell[0].MessageID != "" {
		t.Errorf("WentWell[0].MessageID = %q, want empty", result.WentWell[0].MessageID)
	}
}

func TestAnnotatedItem_UnmarshalJSON_NullMessageID(t *testing.T) {
	// LLM could theoretically send null for message_id
	var item AnnotatedItem
	if err := json.Unmarshal([]byte(`{"text":"item","message_id":null}`), &item); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if item.Text != "item" {
		t.Errorf("Text = %q, want %q", item.Text, "item")
	}
	if item.MessageID != "" {
		t.Errorf("MessageID = %q, want empty (null should be cleared)", item.MessageID)
	}
}

func TestAnnotatedItem_UnmarshalJSON_BoolMessageID(t *testing.T) {
	// Unexpected type — should be cleared gracefully
	var item AnnotatedItem
	if err := json.Unmarshal([]byte(`{"text":"item","message_id":true}`), &item); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if item.Text != "item" {
		t.Errorf("Text = %q, want %q", item.Text, "item")
	}
	if item.MessageID != "" {
		t.Errorf("MessageID = %q, want empty (bool should be cleared)", item.MessageID)
	}
}

// =============================================================================
// buildSmartRecapSystemPrompt tests
// =============================================================================

func TestBuildSmartRecapSystemPrompt_NilUsesDefault(t *testing.T) {
	prompt := buildSmartRecapSystemPrompt(nil)

	// Should contain the default instructions
	defaultInstructions := DefaultSmartRecapInstructions()
	if !strings.Contains(prompt, defaultInstructions) {
		t.Error("expected prompt to contain default instructions when instructions is nil")
	}

	// Should also contain fixed sections
	inputFormat, outputSchema, example := SmartRecapFixedSections()
	if !strings.Contains(prompt, inputFormat) {
		t.Error("expected prompt to contain input format")
	}
	if !strings.Contains(prompt, outputSchema) {
		t.Error("expected prompt to contain output schema")
	}
	if !strings.Contains(prompt, example) {
		t.Error("expected prompt to contain example")
	}
}

func TestBuildSmartRecapSystemPrompt_EmptyStringOmitsInstructions(t *testing.T) {
	prompt := buildSmartRecapSystemPrompt(new(""))

	// Should NOT contain default instructions
	defaultInstructions := DefaultSmartRecapInstructions()
	if strings.Contains(prompt, defaultInstructions) {
		t.Error("expected prompt to NOT contain default instructions when instructions is empty string")
	}

	// Should still contain the fixed sections
	inputFormat, outputSchema, example := SmartRecapFixedSections()
	if !strings.Contains(prompt, inputFormat) {
		t.Error("expected prompt to contain input format")
	}
	if !strings.Contains(prompt, outputSchema) {
		t.Error("expected prompt to contain output schema")
	}
	if !strings.Contains(prompt, example) {
		t.Error("expected prompt to contain example")
	}
}

func TestBuildSmartRecapSystemPrompt_CustomInstructions(t *testing.T) {
	custom := "You are a pirate analyst. Analyze sessions with nautical metaphors."
	prompt := buildSmartRecapSystemPrompt(new(custom))

	// Should contain custom instructions
	if !strings.Contains(prompt, custom) {
		t.Error("expected prompt to contain custom instructions")
	}

	// Should NOT contain default instructions
	defaultInstructions := DefaultSmartRecapInstructions()
	if strings.Contains(prompt, defaultInstructions) {
		t.Error("expected prompt to NOT contain default instructions when custom is provided")
	}

	// Should still contain fixed sections
	inputFormat, outputSchema, example := SmartRecapFixedSections()
	if !strings.Contains(prompt, inputFormat) {
		t.Error("expected prompt to contain input format")
	}
	if !strings.Contains(prompt, outputSchema) {
		t.Error("expected prompt to contain output schema")
	}
	if !strings.Contains(prompt, example) {
		t.Error("expected prompt to contain example")
	}
}

func TestDefaultSmartRecapInstructions_NonEmpty(t *testing.T) {
	instructions := DefaultSmartRecapInstructions()
	if instructions == "" {
		t.Error("DefaultSmartRecapInstructions() should return a non-empty string")
	}
	// Should contain some recognizable content from the default instructions
	if !strings.Contains(instructions, "software engineer") {
		t.Error("expected default instructions to mention 'software engineer'")
	}
}

func TestSmartRecapFixedSections_AllNonEmpty(t *testing.T) {
	inputFormat, outputSchema, example := SmartRecapFixedSections()

	if inputFormat == "" {
		t.Error("inputFormat should be non-empty")
	}
	if outputSchema == "" {
		t.Error("outputSchema should be non-empty")
	}
	if example == "" {
		t.Error("example should be non-empty")
	}

	// Verify each section contains expected content
	if !strings.Contains(inputFormat, "transcript") {
		t.Error("inputFormat should mention 'transcript'")
	}
	if !strings.Contains(outputSchema, "suggested_session_title") {
		t.Error("outputSchema should mention 'suggested_session_title'")
	}
	if !strings.Contains(example, "JSON") {
		t.Error("example should mention 'JSON'")
	}
}

// =============================================================================
// prepareStats tests
// =============================================================================

func TestPrepareStats_EmptyMap(t *testing.T) {
	if got := prepareStats(nil); got != "" {
		t.Errorf("prepareStats(nil) = %q, want empty", got)
	}
	if got := prepareStats(map[string]any{}); got != "" {
		t.Errorf("prepareStats({}) = %q, want empty", got)
	}
}

func TestPrepareStats_AllCards(t *testing.T) {
	duration := int64(90_000)        // 1.5 minutes
	avgThinking := int64(6 * 60_000) // 6 minutes, above the 5-minute floor
	utilization := 42.5
	stats := map[string]any{
		"tokens_v2": TokensV2Data{
			TotalInput: 100, TotalOutput: 50, TotalCacheRead: 300, TotalCacheCreation: 10, TotalCostUSD: "1.23",
		},
		"session": SessionCardData{DurationMs: &duration, CompactionAuto: 1, CompactionManual: 2},
		"conversation": ConversationCardData{
			UserTurns: 3, AssistantTurns: 4, AvgUserThinkingMs: &avgThinking, AssistantUtilizationPct: &utilization,
		},
		"code_activity":     CodeActivityCardData{FilesRead: 5, FilesModified: 2, LinesAdded: 10, LinesRemoved: 4},
		"tools":             ToolsCardData{TotalToolCalls: 8, ToolErrorCount: 2},
		"agents_and_skills": AgentsAndSkillsCardData{TotalAgentInvocations: 1, TotalSkillInvocations: 2},
		"redactions":        RedactionsCardData{TotalRedactions: 3},
	}

	want := `<session_stats>
  <tokens>
    <input>100</input>
    <output>50</output>
    <cost_usd>1.23</cost_usd>
    <cache_hit_rate_percent>75.0</cache_hit_rate_percent>
  </tokens>
  <session>
    <duration_minutes>1.5</duration_minutes>
    <compactions>3</compactions>
  </session>
  <conversation>
    <user_turns>3</user_turns>
    <assistant_turns>4</assistant_turns>
    <avg_user_response_minutes>6.0</avg_user_response_minutes>
    <assistant_utilization_percent>42.5</assistant_utilization_percent>
  </conversation>
  <code_activity>
    <files_read>5</files_read>
    <files_modified>2</files_modified>
    <lines_added>10</lines_added>
    <lines_removed>4</lines_removed>
  </code_activity>
  <tools>
    <total_calls>8</total_calls>
    <error_rate_percent>25.0</error_rate_percent>
  </tools>
  <agents_and_skills>
    <agent_invocations>1</agent_invocations>
    <skill_invocations>2</skill_invocations>
  </agents_and_skills>
  <redactions>
    <total>3</total>
  </redactions>
</session_stats>`
	if got := prepareStats(stats); got != want {
		t.Errorf("prepareStats mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// TestPrepareStats_OmitsUnremarkableValues pins the suppression rules: $0 cost,
// a >= 95% cache hit rate, zero duration/compactions, short user think time,
// and empty code/tools/agents/redactions sections are all left out.
func TestPrepareStats_OmitsUnremarkableValues(t *testing.T) {
	zero := int64(0)
	shortThinking := int64(60_000) // 1 minute, below the 5-minute floor
	stats := map[string]any{
		"tokens_v2":         TokensV2Data{TotalInput: 5, TotalOutput: 1, TotalCacheRead: 95, TotalCostUSD: "0"},
		"session":           SessionCardData{DurationMs: &zero},
		"conversation":      ConversationCardData{UserTurns: 1, AssistantTurns: 1, AvgUserThinkingMs: &shortThinking},
		"code_activity":     CodeActivityCardData{LinesAdded: 7}, // no files read/modified → whole section omitted
		"tools":             ToolsCardData{TotalToolCalls: 0, ToolErrorCount: 0},
		"agents_and_skills": AgentsAndSkillsCardData{},
		"redactions":        RedactionsCardData{},
		"unknown_card":      "ignored",
	}

	want := `<session_stats>
  <tokens>
    <input>5</input>
    <output>1</output>
  </tokens>
  <session>
  </session>
  <conversation>
    <user_turns>1</user_turns>
    <assistant_turns>1</assistant_turns>
  </conversation>
</session_stats>`
	if got := prepareStats(stats); got != want {
		t.Errorf("prepareStats mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// TestPrepareStats_IgnoresPointerCardValues documents that only the value
// types ToResponse().Cards produces are recognized.
func TestPrepareStats_IgnoresPointerCardValues(t *testing.T) {
	got := prepareStats(map[string]any{"tools": &ToolsCardData{TotalToolCalls: 3}})
	if got != "<session_stats>\n</session_stats>" {
		t.Errorf("prepareStats = %q, want an empty session_stats envelope", got)
	}
}
