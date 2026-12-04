package analytics

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// extractUserMessagesText runs every file of fc (main first, then agents)
// through userMessagesBuilder — the same per-file streaming that
// claudeProvider.SearchText does — and returns the Weight C text.
func extractUserMessagesText(fc *FileCollection) string {
	if fc == nil {
		return ""
	}
	var umb userMessagesBuilder
	for _, tf := range fc.AllFiles() {
		umb.ProcessFile(tf)
	}
	return umb.Finish()
}

func TestExtractUserMessagesText_NilFileCollection(t *testing.T) {
	result := extractUserMessagesText(nil)
	if result != "" {
		t.Errorf("expected empty string for nil FileCollection, got %q", result)
	}
}

func TestExtractUserMessagesText_EmptyFileCollection(t *testing.T) {
	fc := &FileCollection{
		Main: &TranscriptFile{Lines: []*TranscriptLine{}},
	}
	result := extractUserMessagesText(fc)
	if result != "" {
		t.Errorf("expected empty string for empty FileCollection, got %q", result)
	}
}

func TestExtractUserMessagesText_IncludesHumanMessages(t *testing.T) {
	fc := &FileCollection{
		Main: &TranscriptFile{
			Lines: []*TranscriptLine{
				{Type: "user", Message: &MessageContent{Content: "Hello world"}},
				{Type: "assistant", Message: &MessageContent{Content: "Hi there"}},
				{Type: "user", Message: &MessageContent{Content: "How are you?"}},
			},
		},
	}
	result := extractUserMessagesText(fc)
	if !strings.Contains(result, "Hello world") {
		t.Error("expected result to contain 'Hello world'")
	}
	if !strings.Contains(result, "How are you?") {
		t.Error("expected result to contain 'How are you?'")
	}
	if strings.Contains(result, "Hi there") {
		t.Error("expected result to NOT contain assistant message 'Hi there'")
	}
}

func TestExtractUserMessagesText_ExcludesToolResults(t *testing.T) {
	// Tool results have content as an array, not a string
	fc := &FileCollection{
		Main: &TranscriptFile{
			Lines: []*TranscriptLine{
				{Type: "user", Message: &MessageContent{Content: "Hello"}},
				{Type: "user", Message: &MessageContent{Content: []any{map[string]any{"type": "tool_result"}}}},
			},
		},
	}
	result := extractUserMessagesText(fc)
	if result != "Hello" {
		t.Errorf("expected 'Hello', got %q", result)
	}
}

func TestExtractUserMessagesText_ExcludesSkillExpansion(t *testing.T) {
	fc := &FileCollection{
		Main: &TranscriptFile{
			Lines: []*TranscriptLine{
				{Type: "user", Message: &MessageContent{Content: "Normal message"}},
				{Type: "user", IsMeta: true, SourceToolUseID: "tool-123", Message: &MessageContent{Content: "Skill expansion content"}},
			},
		},
	}
	result := extractUserMessagesText(fc)
	if result != "Normal message" {
		t.Errorf("expected 'Normal message', got %q", result)
	}
}

func TestExtractUserMessagesText_ExcludesCommandExpansion(t *testing.T) {
	fc := &FileCollection{
		Main: &TranscriptFile{
			Lines: []*TranscriptLine{
				{Type: "user", Message: &MessageContent{Content: "Normal message"}},
				{Type: "user", Message: &MessageContent{Content: "<command-name>commit</command-name> Do the commit"}},
			},
		},
	}
	result := extractUserMessagesText(fc)
	if result != "Normal message" {
		t.Errorf("expected 'Normal message', got %q", result)
	}
}

func TestExtractUserMessagesText_TruncatesAt500KB(t *testing.T) {
	// Create a FileCollection with messages totaling well over 500KB
	var lines []*TranscriptLine
	// Each message is 10KB, need 60 to exceed 500KB
	bigMsg := strings.Repeat("x", 10*1024)
	for range 60 {
		lines = append(lines, &TranscriptLine{
			Type:    "user",
			Message: &MessageContent{Content: bigMsg},
		})
	}
	fc := &FileCollection{
		Main: &TranscriptFile{Lines: lines},
	}
	result := extractUserMessagesText(fc)
	if len(result) > maxUserMessagesBytes {
		t.Errorf("expected result to be <= %d bytes, got %d", maxUserMessagesBytes, len(result))
	}
}

// humanMessages builds a single-file collection of human messages.
func humanMessages(texts ...string) *FileCollection {
	lines := make([]*TranscriptLine, 0, len(texts))
	for _, text := range texts {
		lines = append(lines, &TranscriptLine{Type: "user", Message: &MessageContent{Content: text}})
	}
	return &FileCollection{Main: &TranscriptFile{Lines: lines}}
}

// assertWithinCap checks the Weight C invariants: at most
// maxUserMessagesBytes bytes and valid UTF-8.
func assertWithinCap(t *testing.T, got string) {
	t.Helper()
	if len(got) > maxUserMessagesBytes {
		t.Errorf("len = %d exceeds cap %d", len(got), maxUserMessagesBytes)
	}
	if !utf8.ValidString(got) {
		t.Error("result is not valid UTF-8")
	}
}

func TestUserMessagesBuilder_FirstMessageExactlyCap_NoPanic(t *testing.T) {
	msg := strings.Repeat("x", maxUserMessagesBytes)
	got := extractUserMessagesText(humanMessages(msg))
	if got != msg {
		t.Errorf("a first message of exactly the cap must be kept whole: got %d bytes, want %d", len(got), len(msg))
	}
}

func TestUserMessagesBuilder_CapMinusOne(t *testing.T) {
	msg := strings.Repeat("x", maxUserMessagesBytes-1)
	got := extractUserMessagesText(humanMessages(msg))
	if got != msg {
		t.Errorf("a first message one byte under the cap must be kept whole: got %d bytes", len(got))
	}
}

func TestUserMessagesBuilder_CapPlusOne(t *testing.T) {
	got := extractUserMessagesText(humanMessages(strings.Repeat("x", maxUserMessagesBytes+1)))
	assertWithinCap(t, got)
	if len(got) != maxUserMessagesBytes {
		t.Errorf("a first message one byte over the cap must be cut to the cap: got %d bytes", len(got))
	}
}

func TestUserMessagesBuilder_OneByteLeftThenOneByteMessage_NoPanic(t *testing.T) {
	first := strings.Repeat("x", maxUserMessagesBytes-1)
	got := extractUserMessagesText(humanMessages(first, "y", "z"))
	assertWithinCap(t, got)
	if got != first {
		t.Errorf("with one byte left only the separator fits, so nothing more may be written (no glue): got %d bytes ending %q",
			len(got), got[max(0, len(got)-3):])
	}
}

func TestUserMessagesBuilder_OneByteLeftThenTwoByteMessage_NoGlue(t *testing.T) {
	first := strings.Repeat("x", maxUserMessagesBytes-1)
	got := extractUserMessagesText(humanMessages(first, "yz"))
	assertWithinCap(t, got)
	if strings.HasSuffix(got, "y") {
		t.Error("a byte of the next message must not be glued onto the previous one without a separator")
	}
}

func TestUserMessagesBuilder_FourByteRuneStraddlesCap(t *testing.T) {
	// 2 bytes before the cap, so the 4-byte rune straddles it.
	got := extractUserMessagesText(humanMessages(strings.Repeat("x", maxUserMessagesBytes-2) + "🔥"))
	assertWithinCap(t, got)
	if len(got) != maxUserMessagesBytes-2 {
		t.Errorf("the straddling rune must be dropped whole: got %d bytes, want %d", len(got), maxUserMessagesBytes-2)
	}
}

func TestUserMessagesBuilder_StopsAcrossFilesOnceFull(t *testing.T) {
	var umb userMessagesBuilder
	umb.ProcessFile(humanMessages(strings.Repeat("x", maxUserMessagesBytes+10)).Main)
	umb.ProcessFile(humanMessages("later").Main)
	got := umb.Finish()
	assertWithinCap(t, got)
	if strings.Contains(got, "later") {
		t.Error("files processed after the builder is full must be dropped")
	}
}

func TestSanitizeSearchText(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "valid text unchanged", in: "héllo 🔥 world", want: "héllo 🔥 world"},
		{name: "empty", in: "", want: ""},
		{name: "NUL bytes removed", in: "a\x00b\x00", want: "ab"},
		{name: "invalid byte replaced", in: "a\xffb", want: "a\uFFFDb"},
		{name: "split rune replaced", in: "a\xc3", want: "a\uFFFD"},
		{name: "NUL and invalid together", in: "\x00\xfe\x00z", want: "\uFFFDz"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sanitizeSearchText(tt.in)
			if got != tt.want {
				t.Errorf("sanitizeSearchText(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if !utf8.ValidString(got) || strings.ContainsRune(got, 0) {
				t.Errorf("sanitized text must be valid UTF-8 without NUL: %q", got)
			}
		})
	}
}

func TestExtractUserMessagesText_TruncationPreservesUTF8(t *testing.T) {
	// Create messages with multi-byte UTF-8 characters near the truncation boundary.
	// Each emoji is 4 bytes; we want the truncation point to land mid-character.
	var lines []*TranscriptLine
	emoji := "🔥"                            // 4-byte UTF-8
	bigMsg := strings.Repeat(emoji, 3*1024) // 12KB per message
	for range 50 {
		lines = append(lines, &TranscriptLine{
			Type:    "user",
			Message: &MessageContent{Content: bigMsg},
		})
	}
	fc := &FileCollection{
		Main: &TranscriptFile{Lines: lines},
	}
	result := extractUserMessagesText(fc)
	if !utf8.ValidString(result) {
		t.Error("truncated result contains invalid UTF-8")
	}
}

func TestExtractUserMessagesText_IncludesAgentFiles(t *testing.T) {
	fc := &FileCollection{
		Main: &TranscriptFile{
			Lines: []*TranscriptLine{
				{Type: "user", Message: &MessageContent{Content: "Main message"}},
			},
		},
		Agents: []*TranscriptFile{
			{
				AgentID: "agent-1",
				Lines: []*TranscriptLine{
					{Type: "user", Message: &MessageContent{Content: "Agent message"}},
				},
			},
		},
	}
	result := extractUserMessagesText(fc)
	if !strings.Contains(result, "Main message") {
		t.Error("expected result to contain 'Main message'")
	}
	if !strings.Contains(result, "Agent message") {
		t.Error("expected result to contain 'Agent message'")
	}
}

func TestSearchIndexContentCombinedText(t *testing.T) {
	tests := []struct {
		name     string
		content  SearchIndexContent
		expected string
	}{
		{
			name:     "all parts present",
			content:  SearchIndexContent{MetadataText: "title", RecapText: "recap", UserMessagesText: "msgs"},
			expected: "title\nrecap\nmsgs",
		},
		{
			name:     "metadata only",
			content:  SearchIndexContent{MetadataText: "title"},
			expected: "title",
		},
		{
			name:     "empty content",
			content:  SearchIndexContent{},
			expected: "",
		},
		{
			name:     "recap and messages only",
			content:  SearchIndexContent{RecapText: "recap", UserMessagesText: "msgs"},
			expected: "recap\nmsgs",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.content.CombinedText()
			if result != tt.expected {
				t.Errorf("CombinedText() = %q, want %q", result, tt.expected)
			}
		})
	}
}

func TestSmartRecapSearchText(t *testing.T) {
	tests := []struct {
		name   string
		record *SmartRecapCardRecord
		want   string
	}{
		{"nil receiver yields empty text", nil, ""},
		{
			"object items with and without message id index only their text",
			&SmartRecapCardRecord{
				Recap:    "Fixed the login redirect",
				WentWell: []AnnotatedItem{{Text: "Found the root cause", MessageID: "12"}, {Text: "Codex item"}},
				WentBad:  []AnnotatedItem{{Text: "Slow start", MessageID: "3"}},
			},
			"Fixed the login redirect\nFound the root cause\nCodex item\nSlow start",
		},
		{
			"items follow recap in field order across all five lists",
			&SmartRecapCardRecord{
				Recap:                     "R",
				WentWell:                  []AnnotatedItem{{Text: "ww"}},
				WentBad:                   []AnnotatedItem{{Text: "wb"}},
				HumanSuggestions:          []AnnotatedItem{{Text: "hs"}},
				EnvironmentSuggestions:    []AnnotatedItem{{Text: "es"}},
				DefaultContextSuggestions: []AnnotatedItem{{Text: "dcs"}},
			},
			"R\nww\nwb\nhs\nes\ndcs",
		},
		{
			"empty item text is dropped",
			&SmartRecapCardRecord{Recap: "R", WentWell: []AnnotatedItem{{Text: ""}, {Text: "kept"}, {Text: "", MessageID: "9"}}},
			"R\nkept",
		},
		{
			"commas braces and quotes survive intact",
			&SmartRecapCardRecord{WentWell: []AnnotatedItem{{Text: `Fixed {"auth"}, quickly, said "done"`}}},
			`Fixed {"auth"}, quickly, said "done"`,
		},
		{
			"all lists empty yields recap only",
			&SmartRecapCardRecord{Recap: "Only the recap", WentWell: []AnnotatedItem{}},
			"Only the recap",
		},
		{"empty recap and no items yields empty text", &SmartRecapCardRecord{}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.record.SearchText(); got != tt.want {
				t.Errorf("SearchText() = %q, want %q", got, tt.want)
			}
		})
	}
}

// searchTextExcludedFields lists the string / []AnnotatedItem fields of
// SmartRecapCardRecord that are deliberately NOT search content. Every other
// such field must be consumed by SearchText.
var searchTextExcludedFields = map[string]bool{
	"SessionID":   true,
	"ModelUsed":   true,
	"LLMProvider": true,
}

// TestSmartRecapSearchTextCoversAllFields fails when a new recap text field is
// added to SmartRecapCardRecord without being indexed by SearchText or listed
// in searchTextExcludedFields.
func TestSmartRecapSearchTextCoversAllFields(t *testing.T) {
	annotatedSliceType := reflect.TypeOf([]AnnotatedItem(nil))
	recordType := reflect.TypeOf(SmartRecapCardRecord{})

	for name := range searchTextExcludedFields {
		if _, ok := recordType.FieldByName(name); !ok {
			t.Errorf("searchTextExcludedFields lists %q, which is not a SmartRecapCardRecord field", name)
		}
	}

	var record SmartRecapCardRecord
	v := reflect.ValueOf(&record).Elem()
	sentinels := map[string]string{}
	for i := 0; i < recordType.NumField(); i++ {
		f := recordType.Field(i)
		sentinel := "sentinel" + f.Name + "zz"
		switch {
		case f.Type.Kind() == reflect.String:
			v.Field(i).SetString(sentinel)
		case f.Type == annotatedSliceType:
			v.Field(i).Set(reflect.ValueOf([]AnnotatedItem{{Text: sentinel, MessageID: "msg" + f.Name}}))
		default:
			continue
		}
		sentinels[f.Name] = sentinel
	}

	got := record.SearchText()
	for name, sentinel := range sentinels {
		indexed := strings.Contains(got, sentinel)
		switch {
		case searchTextExcludedFields[name] && indexed:
			t.Errorf("excluded field %s must not be indexed, but SearchText() contains it: %q", name, got)
		case !searchTextExcludedFields[name] && !indexed:
			t.Errorf("field %s must be consumed by SearchText or listed in searchTextExcludedFields; SearchText() = %q", name, got)
		}
		if strings.Contains(got, "msg"+name) {
			t.Errorf("field %s: message id must not be indexed; SearchText() = %q", name, got)
		}
	}
}
