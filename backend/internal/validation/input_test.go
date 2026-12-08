package validation

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestValidateExternalID(t *testing.T) {
	tests := []struct {
		name       string
		externalID string
		wantErr    bool
	}{
		{
			name:       "valid external ID",
			externalID: "session-123-abc",
			wantErr:    false,
		},
		{
			name:       "empty external ID",
			externalID: "",
			wantErr:    true,
		},
		{
			name:       "external ID too long",
			externalID: strings.Repeat("a", MaxExternalIDLength+1),
			wantErr:    true,
		},
		{
			name:       "external ID at max length",
			externalID: strings.Repeat("a", MaxExternalIDLength),
			wantErr:    false,
		},
		{
			name:       "external ID with spaces",
			externalID: "session 123",
			wantErr:    false, // Spaces are valid UTF-8
		},
		{
			name:       "external ID with special chars",
			externalID: "session-123_abc.xyz",
			wantErr:    false,
		},
		{
			name:       "invalid UTF-8",
			externalID: string([]byte{0xff, 0xfe, 0xfd}),
			wantErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateExternalID(tt.externalID)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateExternalID() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestValidateHostname(t *testing.T) {
	tests := []struct {
		name     string
		hostname string
		wantErr  bool
	}{
		{
			name:     "valid hostname",
			hostname: "macbook.local",
			wantErr:  false,
		},
		{
			name:     "empty hostname",
			hostname: "",
			wantErr:  false, // Empty is allowed (optional field)
		},
		{
			name:     "hostname at max length",
			hostname: strings.Repeat("a", MaxHostnameLength),
			wantErr:  false,
		},
		{
			name:     "hostname too long",
			hostname: strings.Repeat("a", MaxHostnameLength+1),
			wantErr:  true,
		},
		{
			name:     "hostname with special chars",
			hostname: "my-laptop.home.local",
			wantErr:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateHostname(tt.hostname)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateHostname() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestValidateUsername(t *testing.T) {
	tests := []struct {
		name     string
		username string
		wantErr  bool
	}{
		{
			name:     "valid username",
			username: "jackie",
			wantErr:  false,
		},
		{
			name:     "empty username",
			username: "",
			wantErr:  false, // Empty is allowed (optional field)
		},
		{
			name:     "username at max length",
			username: strings.Repeat("a", MaxUsernameLength),
			wantErr:  false,
		},
		{
			name:     "username too long",
			username: strings.Repeat("a", MaxUsernameLength+1),
			wantErr:  true,
		},
		{
			name:     "username with special chars",
			username: "user_name-123",
			wantErr:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateUsername(tt.username)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateUsername() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestValidateProvider locks the strict-exact-match contract for the
// `provider` field on POST /api/v1/sync/init. The HTTP handler is
// responsible for defaulting a missing (nil) field to ProviderClaudeCode
// before calling here. An explicit empty string is NOT accepted at this
// layer — only "claude-code" and "codex" pass.
func TestValidateProvider(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		wantErr  bool
	}{
		{name: "canonical claude-code is accepted", provider: "claude-code", wantErr: false},
		{name: "canonical codex is accepted", provider: "codex", wantErr: false},
		{name: "explicit empty string is rejected", provider: "", wantErr: true},
		{name: "uppercase Codex is rejected", provider: "Codex", wantErr: true},
		{name: "leading space is rejected", provider: " codex", wantErr: true},
		{name: "trailing space is rejected", provider: "claude-code ", wantErr: true},
		{name: "unknown provider gemini is rejected", provider: "gemini", wantErr: true},
		{name: "uppercase CLAUDE-CODE is rejected", provider: "CLAUDE-CODE", wantErr: true},
		{name: "legacy display form Claude Code is rejected", provider: "Claude Code", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateProvider(tt.provider)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateProvider(%q) error = %v, wantErr %v", tt.provider, err, tt.wantErr)
			}
		})
	}
}

// TestValidateCodexRolloutMetadata locks the field-level contract for the
// codex_rollout sub-block on POST /api/v1/sync/chunk. The provider-mismatch
// check (rejecting codex_rollout on a claude-code session) is enforced in
// the handler, not here.
func TestValidateCodexRolloutMetadata(t *testing.T) {
	const validUUID = "11111111-1111-1111-1111-111111111111"
	const otherUUID = "22222222-2222-2222-2222-222222222222"
	ptr := func(s string) *string { return &s }

	tests := []struct {
		name             string
		threadUUID       string
		parentThreadUUID *string
		rolloutPath      string
		cwd              string
		model            string
		source           string
		threadSource     string
		agentPath        string
		agentRole        string
		agentNickname    string
		wantErr          bool
	}{
		{
			name:        "happy path root rollout (nil parent)",
			threadUUID:  validUUID,
			rolloutPath: "/home/user/.codex/sessions/rollout-2026-05-15-abc.jsonl",
			cwd:         "/home/user/project",
			model:       "gpt-5",
			source:      "codex-cli",
		},
		{
			name:             "happy path child rollout (parent set)",
			threadUUID:       validUUID,
			parentThreadUUID: ptr(otherUUID),
			rolloutPath:      "/home/user/.codex/sessions/rollout-child.jsonl",
		},
		{
			name:        "missing thread_uuid",
			threadUUID:  "",
			rolloutPath: "/path",
			wantErr:     true,
		},
		{
			name:        "thread_uuid not a valid UUID",
			threadUUID:  "not-a-uuid",
			rolloutPath: "/path",
			wantErr:     true,
		},
		{
			name:             "parent_thread_uuid explicit empty string is rejected",
			threadUUID:       validUUID,
			parentThreadUUID: ptr(""),
			rolloutPath:      "/path",
			wantErr:          true,
		},
		{
			name:             "parent_thread_uuid invalid UUID",
			threadUUID:       validUUID,
			parentThreadUUID: ptr("not-a-uuid"),
			rolloutPath:      "/path",
			wantErr:          true,
		},
		{
			name:             "parent_thread_uuid equals thread_uuid (self-link)",
			threadUUID:       validUUID,
			parentThreadUUID: ptr(validUUID),
			rolloutPath:      "/path",
			wantErr:          true,
		},
		{
			name:        "rollout_path empty",
			threadUUID:  validUUID,
			rolloutPath: "",
			wantErr:     true,
		},
		{
			name:        "rollout_path too long",
			threadUUID:  validUUID,
			rolloutPath: strings.Repeat("a", MaxCodexRolloutPathLength+1),
			wantErr:     true,
		},
		{
			name:        "cwd too long",
			threadUUID:  validUUID,
			rolloutPath: "/path",
			cwd:         strings.Repeat("a", MaxCodexCWDLength+1),
			wantErr:     true,
		},
		{
			name:        "model too long",
			threadUUID:  validUUID,
			rolloutPath: "/path",
			model:       strings.Repeat("a", MaxCodexModelLength+1),
			wantErr:     true,
		},
		{
			name:        "source too long",
			threadUUID:  validUUID,
			rolloutPath: "/path",
			source:      strings.Repeat("a", MaxCodexSourceLength+1),
			wantErr:     true,
		},
		{
			name:         "thread_source too long",
			threadUUID:   validUUID,
			rolloutPath:  "/path",
			threadSource: strings.Repeat("a", MaxCodexThreadSourceLength+1),
			wantErr:      true,
		},
		{
			name:        "agent_path too long",
			threadUUID:  validUUID,
			rolloutPath: "/path",
			agentPath:   strings.Repeat("a", MaxCodexAgentPathLength+1),
			wantErr:     true,
		},
		{
			name:        "agent_role too long",
			threadUUID:  validUUID,
			rolloutPath: "/path",
			agentRole:   strings.Repeat("a", MaxCodexAgentRoleLength+1),
			wantErr:     true,
		},
		{
			name:          "agent_nickname too long",
			threadUUID:    validUUID,
			rolloutPath:   "/path",
			agentNickname: strings.Repeat("a", MaxCodexAgentNicknameLength+1),
			wantErr:       true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateCodexRolloutMetadata(CodexRolloutMetadata{
				ThreadUUID:       tt.threadUUID,
				ParentThreadUUID: tt.parentThreadUUID,
				RolloutPath:      tt.rolloutPath,
				CWD:              tt.cwd,
				Model:            tt.model,
				Source:           tt.source,
				ThreadSource:     tt.threadSource,
				AgentPath:        tt.agentPath,
				AgentRole:        tt.agentRole,
				AgentNickname:    tt.agentNickname,
			})
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateCodexRolloutMetadata() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestValidateCodexRolloutMetadataSelfParentComparesParsedUUIDs locks wmet:
// the self-parent check compares parsed UUID values, not raw strings, so every
// spelling uuid.Parse accepts for the same UUID (case, raw hex, URN, braces) is
// rejected as a self-link. codex_rollouts stores both columns as Postgres UUID,
// so these spellings would otherwise persist as a genuine self-edge.
func TestValidateCodexRolloutMetadataSelfParentComparesParsedUUIDs(t *testing.T) {
	const lower = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const selfLinkErr = "parent_thread_uuid must not equal thread_uuid"

	tests := []struct {
		name       string
		threadUUID string
		parentUUID string
		wantErr    string // empty means accepted
	}{
		{"identical spelling is rejected", lower, lower, selfLinkErr},
		{"upper-case parent is rejected", lower, strings.ToUpper(lower), selfLinkErr},
		{"upper-case thread is rejected", strings.ToUpper(lower), lower, selfLinkErr},
		{"mixed-case parent is rejected", lower, "AaAaAaAa-aAaA-4AaA-8aAa-aAaAaAaAaAaA", selfLinkErr},
		{"raw 32-hex parent is rejected", lower, strings.ReplaceAll(lower, "-", ""), selfLinkErr},
		{"urn:uuid parent is rejected", lower, "urn:uuid:" + lower, selfLinkErr},
		{"braced parent is rejected", lower, "{" + lower + "}", selfLinkErr},
		{"braced upper-case thread vs urn parent is rejected", "{" + strings.ToUpper(lower) + "}", "urn:uuid:" + lower, selfLinkErr},
		{"distinct UUIDs are accepted", lower, "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", ""},
		{"distinct UUIDs differing in one nibble are accepted", lower, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaab", ""},
		{"distinct UUIDs in different spellings are accepted", lower, "URN:UUID:BBBBBBBB-BBBB-4BBB-8BBB-BBBBBBBBBBBB", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parent := tt.parentUUID
			err := ValidateCodexRolloutMetadata(CodexRolloutMetadata{
				ThreadUUID:       tt.threadUUID,
				ParentThreadUUID: &parent,
				RolloutPath:      "/path",
			})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("distinct thread/parent UUIDs must be accepted, got error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("thread_uuid %q and parent_thread_uuid %q are the same UUID and must be rejected as a self-link", tt.threadUUID, tt.parentUUID)
			}
			if err.Error() != tt.wantErr {
				t.Errorf("self-link error = %q, want %q", err.Error(), tt.wantErr)
			}
		})
	}
}

// TestValidateGitInfo covers CF-494's wire-layer validation of the new
// `remotes` and `tracking_remote` fields. Old-shape payloads pass through
// untouched; the validator only enforces caps and per-entry shape when the
// new fields are present.
func TestValidateGitInfo(t *testing.T) {
	// manyRemotes builds a valid remotes-only payload with n entries, each with
	// a unique name so the cap check (not duplicate-name behavior) is exercised.
	manyRemotes := func(n int) string {
		var sb strings.Builder
		sb.WriteString(`{"remotes":[`)
		for i := range n {
			if i > 0 {
				sb.WriteString(",")
			}
			fmt.Fprintf(&sb, `{"name":"r%d","fetch_url":"https://x/y.git"}`, i)
		}
		sb.WriteString(`]}`)
		return sb.String()
	}

	// nil and []byte{} are equivalent under len()==0 short-circuit; we exercise
	// the nil branch only and trust the implementation to behave the same on
	// an empty slice.
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"nil/empty bytes", "", false},
		{"malformed JSON tolerated", "not-json", false},
		{"old shape, no remotes", `{"repo_url":"https://github.com/me/repo.git"}`, false},
		{"valid full payload", `{
			"repo_url":"https://github.com/me/repo.git",
			"remotes":[{"name":"origin","fetch_url":"https://github.com/me/repo.git","push_url":"https://github.com/me/repo.git"}],
			"tracking_remote":"origin"
		}`, false},
		{"empty name in entry", `{"remotes":[{"name":"","fetch_url":"https://x.git"}]}`, true},
		{"both URLs empty in entry", `{"remotes":[{"name":"origin","fetch_url":"","push_url":""}]}`, true},
		{"name too long", `{"remotes":[{"name":"` + strings.Repeat("a", MaxRemoteNameLength+1) + `","fetch_url":"x"}]}`, true},
		{"fetch_url too long", `{"remotes":[{"name":"origin","fetch_url":"` + strings.Repeat("a", MaxRemoteURLLength+1) + `"}]}`, true},
		{"push_url too long", `{"remotes":[{"name":"origin","push_url":"` + strings.Repeat("a", MaxRemoteURLLength+1) + `"}]}`, true},
		{"tracking_remote too long", `{"tracking_remote":"` + strings.Repeat("a", MaxTrackingRemoteLength+1) + `"}`, true},
		{"too many remotes", manyRemotes(MaxGitRemotesCount + 1), true},
		{"exactly at cap", manyRemotes(MaxGitRemotesCount), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var in []byte
			if tt.input != "" {
				in = []byte(tt.input)
			}
			if err := ValidateGitInfo(in); (err != nil) != tt.wantErr {
				t.Errorf("ValidateGitInfo() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestTruncateToByteLimit(t *testing.T) {
	tests := []struct {
		name  string
		input string
		limit int
		want  string
	}{
		{"under the limit is unchanged", "hello", 10, "hello"},
		{"exactly at the limit is unchanged", "hello", 5, "hello"},
		{"ascii over the limit is clipped", "hello world", 5, "hello"},
		{"empty string", "", 5, ""},
		{"zero limit returns input unchanged", "hello", 0, "hello"},
		{"negative limit returns input unchanged", "hello", -1, "hello"},
		// "é" is 2 bytes: a byte-exact cut at 3 would split the second rune.
		{"multibyte cut backs off to a rune boundary", "ééé", 3, "é"},
		{"multibyte cut on a boundary keeps the rune", "ééé", 4, "éé"},
		// A 4-byte rune must not be sliced through either.
		{"four-byte rune is dropped rather than split", "a😀", 3, "a"},
		{"four-byte rune kept when it fits", "a😀", 5, "a😀"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TruncateToByteLimit(tt.input, tt.limit)
			if got != tt.want {
				t.Errorf("TruncateToByteLimit(%q, %d) = %q, want %q", tt.input, tt.limit, got, tt.want)
			}
			if !utf8.ValidString(got) {
				t.Errorf("TruncateToByteLimit(%q, %d) = %q, which is not valid UTF-8", tt.input, tt.limit, got)
			}
		})
	}
}

// TestSingleFieldLengthValidators covers the max-length validators that share
// errMaxLength: the value at the limit passes, one byte over fails with the
// exact wire-facing message, and the empty string passes (none are required).
func TestSingleFieldLengthValidators(t *testing.T) {
	tests := []struct {
		name     string
		validate func(string) error
		field    string
		max      int
	}{
		{"ValidateCWD", ValidateCWD, "cwd", MaxCWDLength},
		{"ValidateTranscriptPath", ValidateTranscriptPath, "transcript_path", MaxTranscriptPathLength},
		{"ValidateSyncFileName", ValidateSyncFileName, "file_name", MaxSyncFileNameLength},
		{"ValidateSummary", ValidateSummary, "summary", MaxSummaryLength},
		{"ValidateFirstUserMessage", ValidateFirstUserMessage, "first_user_message", MaxFirstUserMessageLength},
		{"ValidateAPIKeyName", ValidateAPIKeyName, "key name", MaxAPIKeyNameLength},
		{"ValidateHostname", ValidateHostname, "hostname", MaxHostnameLength},
		{"ValidateUsername", ValidateUsername, "username", MaxUsernameLength},
		{"ValidateCursorModel", ValidateCursorModel, "model", MaxCursorModelLength},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.validate(""); err != nil {
				t.Errorf("empty value: unexpected error %v", err)
			}
			if err := tt.validate(strings.Repeat("a", tt.max)); err != nil {
				t.Errorf("value at max length: unexpected error %v", err)
			}
			err := tt.validate(strings.Repeat("a", tt.max+1))
			if err == nil {
				t.Fatal("value over max length: expected error")
			}
			want := fmt.Sprintf("%s exceeds maximum length of %d bytes", tt.field, tt.max)
			if err.Error() != want {
				t.Errorf("error = %q, want %q", err.Error(), want)
			}
		})
	}
}

func TestValidateFilterValues(t *testing.T) {
	tooMany := make([]string, MaxFilterCount+1)
	atCount := make([]string, MaxFilterCount)

	tests := []struct {
		name    string
		values  []string
		wantErr string
	}{
		{"nil", nil, ""},
		{"at max count", atCount, ""},
		{"value at max length", []string{strings.Repeat("a", FilterMaxLen)}, ""},
		{"too many values", tooMany, fmt.Sprintf("repo filter exceeds maximum of %d values", MaxFilterCount)},
		{"value too long", []string{"ok", strings.Repeat("a", FilterMaxLen+1)}, fmt.Sprintf("repo filter value exceeds maximum length of %d", FilterMaxLen)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateFilterValues("repo", tt.values)
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("unexpected error %v", err)
				}
				return
			}
			if err == nil || err.Error() != tt.wantErr {
				t.Errorf("error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateSearchQuery(t *testing.T) {
	if err := ValidateSearchQuery(""); err != nil {
		t.Errorf("empty query: unexpected error %v", err)
	}
	if err := ValidateSearchQuery(strings.Repeat("q", MaxSearchQueryLen)); err != nil {
		t.Errorf("query at max length: unexpected error %v", err)
	}
	err := ValidateSearchQuery(strings.Repeat("q", MaxSearchQueryLen+1))
	want := fmt.Sprintf("search query exceeds maximum length of %d", MaxSearchQueryLen)
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

// Each codex_rollout length check names its wire field and its byte limit,
// accepts a value at exactly the limit and rejects one byte more.
func TestValidateCodexRolloutMetadataLengthErrorsNameFieldAndBytes(t *testing.T) {
	const validUUID = "11111111-1111-1111-1111-111111111111"
	cases := []struct {
		field string
		max   int
		set   func(m *CodexRolloutMetadata, v string)
	}{
		{"rollout_path", MaxCodexRolloutPathLength, func(m *CodexRolloutMetadata, v string) { m.RolloutPath = v }},
		{"cwd", MaxCodexCWDLength, func(m *CodexRolloutMetadata, v string) { m.CWD = v }},
		{"model", MaxCodexModelLength, func(m *CodexRolloutMetadata, v string) { m.Model = v }},
		{"source", MaxCodexSourceLength, func(m *CodexRolloutMetadata, v string) { m.Source = v }},
		{"thread_source", MaxCodexThreadSourceLength, func(m *CodexRolloutMetadata, v string) { m.ThreadSource = v }},
		{"agent_path", MaxCodexAgentPathLength, func(m *CodexRolloutMetadata, v string) { m.AgentPath = v }},
		{"agent_role", MaxCodexAgentRoleLength, func(m *CodexRolloutMetadata, v string) { m.AgentRole = v }},
		{"agent_nickname", MaxCodexAgentNicknameLength, func(m *CodexRolloutMetadata, v string) { m.AgentNickname = v }},
	}
	for _, c := range cases {
		t.Run(c.field, func(t *testing.T) {
			m := CodexRolloutMetadata{ThreadUUID: validUUID, RolloutPath: "/path"}
			c.set(&m, strings.Repeat("a", c.max))
			if err := ValidateCodexRolloutMetadata(m); err != nil {
				t.Errorf("value at max length: unexpected error %v", err)
			}
			// A multi-byte rune pushes the byte count over the limit with
			// fewer than max+1 characters: the limit is bytes, not runes.
			c.set(&m, strings.Repeat("a", c.max-1)+"é")
			err := ValidateCodexRolloutMetadata(m)
			want := fmt.Sprintf("%s exceeds maximum length of %d bytes", c.field, c.max)
			if err == nil || err.Error() != want {
				t.Errorf("error = %v, want %q", err, want)
			}
		})
	}
}
