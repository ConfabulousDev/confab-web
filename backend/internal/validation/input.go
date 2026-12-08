package validation

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ConfabulousDev/confab-web/internal/models"
)

// Field size limits (must match DB VARCHAR constraints in migration 000010, 000011)
const (
	MaxExternalIDLength       = 512  // sessions.external_id
	MaxSummaryLength          = 2048 // sessions.summary
	MaxFirstUserMessageLength = 8192 // sessions.first_user_message
	MaxCWDLength              = 8192 // sessions.cwd, runs.cwd
	MaxTranscriptPathLength   = 8192 // sessions.transcript_path, runs.transcript_path
	MaxSyncFileNameLength     = 512  // sync_files.file_name
	MaxHostnameLength         = 255  // sessions.hostname
	MaxUsernameLength         = 255  // sessions.username
	MaxAPIKeyNameLength       = 255  // api_keys.name

	// Filter parameter limits to prevent memory exhaustion from oversized query strings.
	MaxFilterCount    = 50   // max number of values per filter param
	FilterMaxLen      = 512  // maxLen of a single filter value
	MaxSearchQueryLen = 1024 // max length of the search query
)

// errMaxLength builds the standard "<field> exceeds maximum length" error used
// by the single-field length validators below (and the codex metadata loop).
// Centralizing the format keeps the wire-facing message identical across fields.
// Every limit here is counted with len(), so the message says bytes.
func errMaxLength(field string, max int) error {
	return fmt.Errorf("%s exceeds maximum length of %d bytes", field, max)
}

// ValidateFilterValues validates a filter parameter's value count and individual lengths.
func ValidateFilterValues(name string, values []string) error {
	if len(values) > MaxFilterCount {
		return fmt.Errorf("%s filter exceeds maximum of %d values", name, MaxFilterCount)
	}
	for _, v := range values {
		if len(v) > FilterMaxLen {
			return fmt.Errorf("%s filter value exceeds maximum length of %d", name, FilterMaxLen)
		}
	}
	return nil
}

// ValidateSearchQuery validates a search query string.
func ValidateSearchQuery(q string) error {
	if len(q) > MaxSearchQueryLen {
		return fmt.Errorf("search query exceeds maximum length of %d", MaxSearchQueryLen)
	}
	return nil
}

// ValidateExternalID validates an external ID from URL parameters
// Returns error if external ID is invalid
func ValidateExternalID(externalID string) error {
	if externalID == "" {
		return fmt.Errorf("external_id is required")
	}
	if len(externalID) > MaxExternalIDLength {
		return errMaxLength("external_id", MaxExternalIDLength)
	}
	if !utf8.ValidString(externalID) {
		return fmt.Errorf("external_id must be valid UTF-8")
	}
	return nil
}

// ValidateCWD validates a working directory path
func ValidateCWD(cwd string) error {
	if len(cwd) > MaxCWDLength {
		return errMaxLength("cwd", MaxCWDLength)
	}
	return nil
}

// ValidateTranscriptPath validates a transcript file path
func ValidateTranscriptPath(path string) error {
	if len(path) > MaxTranscriptPathLength {
		return errMaxLength("transcript_path", MaxTranscriptPathLength)
	}
	return nil
}

// ValidateSyncFileName validates a sync file name
func ValidateSyncFileName(fileName string) error {
	if len(fileName) > MaxSyncFileNameLength {
		return errMaxLength("file_name", MaxSyncFileNameLength)
	}
	return nil
}

// ValidateSummary validates a session summary
func ValidateSummary(summary string) error {
	if len(summary) > MaxSummaryLength {
		return errMaxLength("summary", MaxSummaryLength)
	}
	return nil
}

// ValidateFirstUserMessage validates a first user message
func ValidateFirstUserMessage(msg string) error {
	if len(msg) > MaxFirstUserMessageLength {
		return errMaxLength("first_user_message", MaxFirstUserMessageLength)
	}
	return nil
}

// TruncateToByteLimit clips s to at most limit bytes, cutting on a rune
// boundary so the result stays valid UTF-8. Values already within the limit —
// and any limit <= 0 — are returned unchanged.
//
// This is for values the server derives itself and must fit into a column
// rather than reject: rejecting a server-derived value would drop data the
// client never had a chance to shorten. Client-supplied input is still
// validated and refused by the Validate* functions above.
func TruncateToByteLimit(s string, limit int) string {
	if limit <= 0 || len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// ValidateAPIKeyName validates an API key name
func ValidateAPIKeyName(name string) error {
	if len(name) > MaxAPIKeyNameLength {
		return errMaxLength("key name", MaxAPIKeyNameLength)
	}
	return nil
}

// ValidateHostname validates a client hostname
func ValidateHostname(hostname string) error {
	if len(hostname) > MaxHostnameLength {
		return errMaxLength("hostname", MaxHostnameLength)
	}
	return nil
}

// ValidateUsername validates a client username
func ValidateUsername(username string) error {
	if len(username) > MaxUsernameLength {
		return errMaxLength("username", MaxUsernameLength)
	}
	return nil
}

// ValidateProvider returns an error unless p exactly equals one of the
// canonical provider values in models.CanonicalProviders. The handler is
// responsible for defaulting a missing API field to
// models.ProviderClaudeCode before calling this — an explicit empty
// string is not accepted here. No trimming or case folding. Legacy DB
// values like "Claude Code" are NOT accepted on the wire; they exist
// only at the persistence layer via models.LegacyAliases.
func ValidateProvider(p string) error {
	if slices.Contains(models.CanonicalProviders, p) {
		return nil
	}
	return fmt.Errorf("unknown provider %q: must be one of %s",
		p, strings.Join(models.CanonicalProviders, ", "))
}

// CF-494 — git_info wire-layer caps for the `remotes` and `tracking_remote`
// fields. The validator only fires when these fields are present in the
// payload; old-shape git_info (just `repo_url`, `branch`, …) passes through
// untouched. Per-entry strictness and the 50-cap are 4xx-throwing; the
// read-time resolver (db.RepoRootExpr) silently falls back to the fork on
// semantic noise (e.g., tracking_remote referencing an unknown remote).
const (
	MaxGitRemotesCount      = 50
	MaxRemoteNameLength     = 256
	MaxRemoteURLLength      = 2048
	MaxTrackingRemoteLength = 256
)

// ValidateGitInfo enforces the wire-layer contract for git_info JSON when
// it contains the CF-494 fields. nil/empty/malformed bytes return nil
// (tolerant — old CLIs and JSONB pass-through are preserved). Errors are
// returned only when the JSON parses AND the new fields exceed their
// caps or violate strict per-entry rules.
func ValidateGitInfo(gitInfo []byte) error {
	if len(gitInfo) == 0 {
		return nil
	}
	var parsed struct {
		Remotes []struct {
			Name     string `json:"name"`
			FetchURL string `json:"fetch_url"`
			PushURL  string `json:"push_url"`
		} `json:"remotes"`
		TrackingRemote string `json:"tracking_remote"`
	}
	if err := json.Unmarshal(gitInfo, &parsed); err != nil {
		return nil
	}
	if len(parsed.Remotes) > MaxGitRemotesCount {
		return fmt.Errorf("git_info.remotes exceeds maximum of %d entries", MaxGitRemotesCount)
	}
	for i, r := range parsed.Remotes {
		if r.Name == "" {
			return fmt.Errorf("git_info.remotes[%d].name is required", i)
		}
		if r.FetchURL == "" && r.PushURL == "" {
			return fmt.Errorf("git_info.remotes[%d] requires fetch_url or push_url", i)
		}
		if len(r.Name) > MaxRemoteNameLength {
			return fmt.Errorf("git_info.remotes[%d].name exceeds maximum length of %d", i, MaxRemoteNameLength)
		}
		if len(r.FetchURL) > MaxRemoteURLLength {
			return fmt.Errorf("git_info.remotes[%d].fetch_url exceeds maximum length of %d", i, MaxRemoteURLLength)
		}
		if len(r.PushURL) > MaxRemoteURLLength {
			return fmt.Errorf("git_info.remotes[%d].push_url exceeds maximum length of %d", i, MaxRemoteURLLength)
		}
	}
	if len(parsed.TrackingRemote) > MaxTrackingRemoteLength {
		return fmt.Errorf("git_info.tracking_remote exceeds maximum length of %d", MaxTrackingRemoteLength)
	}
	return nil
}

// Codex rollout metadata length limits. Match codex_rollouts column widths
// in migration 000044.
const (
	MaxCodexSourceLength        = 64
	MaxCodexModelLength         = 255
	MaxCodexThreadSourceLength  = 255
	MaxCodexAgentRoleLength     = 255
	MaxCodexAgentNicknameLength = 255
	MaxCodexRolloutPathLength   = 8192
	MaxCodexCWDLength           = 8192
	MaxCodexAgentPathLength     = 8192
)

// MaxCursorModelLength matches the cursor_session_meta.model column width in
// migration 000055.
const MaxCursorModelLength = 255

// ValidateCursorModel enforces the length limit on the Cursor sync chunk's
// metadata.model field (zsr6). An empty/absent model is valid — the handler
// simply skips persistence — so only an over-length value is rejected here.
func ValidateCursorModel(model string) error {
	if len(model) > MaxCursorModelLength {
		return errMaxLength("model", MaxCursorModelLength)
	}
	return nil
}

// CodexRolloutMetadata is the codex_rollout sub-block of POST
// /api/v1/sync/chunk, as validated here. Its fields match
// api.SyncCodexRolloutMetadata name for name and type for type, so the handler
// passes validation.CodexRolloutMetadata(*req) and any drift between the two
// structs is a compile error.
//
// ParentThreadUUID is a pointer: nil means "field omitted" (root rollout);
// a pointer to an empty string is treated as a client bug and rejected.
type CodexRolloutMetadata struct {
	ThreadUUID       string
	ParentThreadUUID *string
	RolloutPath      string
	CWD              string
	Model            string
	Source           string
	ThreadSource     string
	AgentPath        string
	AgentRole        string
	AgentNickname    string
}

// ValidateCodexRolloutMetadata enforces the codex_rollout sub-block contract
// from POST /api/v1/sync/chunk. The handler calls this only when the request
// carries the block; the provider-mismatch check (codex sessions only) is
// handled separately in the handler after session ownership is verified.
func ValidateCodexRolloutMetadata(m CodexRolloutMetadata) error {
	if m.ThreadUUID == "" {
		return fmt.Errorf("thread_uuid is required")
	}
	tid, err := uuid.Parse(m.ThreadUUID)
	if err != nil {
		return fmt.Errorf("thread_uuid must be a valid UUID")
	}
	if m.ParentThreadUUID != nil {
		if *m.ParentThreadUUID == "" {
			return fmt.Errorf("parent_thread_uuid must not be empty when provided (omit the field for root rollouts)")
		}
		pid, err := uuid.Parse(*m.ParentThreadUUID)
		if err != nil {
			return fmt.Errorf("parent_thread_uuid must be a valid UUID")
		}
		// Compare parsed values, not strings: every spelling uuid.Parse accepts
		// (case, raw hex, URN, braces) names one UUID, and the UUID columns
		// store the spellings Postgres accepts as that same value (wmet).
		if pid == tid {
			return fmt.Errorf("parent_thread_uuid must not equal thread_uuid")
		}
	}
	if m.RolloutPath == "" {
		return fmt.Errorf("rollout_path is required")
	}
	// Length checks ordered to match the wire field order. Each entry is
	// (field-name-in-error, value, max).
	maxChecks := []struct {
		name  string
		value string
		max   int
	}{
		{"rollout_path", m.RolloutPath, MaxCodexRolloutPathLength},
		{"cwd", m.CWD, MaxCodexCWDLength},
		{"model", m.Model, MaxCodexModelLength},
		{"source", m.Source, MaxCodexSourceLength},
		{"thread_source", m.ThreadSource, MaxCodexThreadSourceLength},
		{"agent_path", m.AgentPath, MaxCodexAgentPathLength},
		{"agent_role", m.AgentRole, MaxCodexAgentRoleLength},
		{"agent_nickname", m.AgentNickname, MaxCodexAgentNicknameLength},
	}
	for _, c := range maxChecks {
		if len(c.value) > c.max {
			return errMaxLength(c.name, c.max)
		}
	}
	return nil
}
