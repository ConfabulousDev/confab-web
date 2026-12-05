package analytics

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/models"
)

// IntakeSpec is a provider's declaration of how the sync chunk endpoint reads
// its transcript lines (mnmb). Every provider must return one from
// SessionProvider.Intake(), so a new provider cannot silently inherit another
// provider's parsers: a nil hook or a false flag is a decision, "none".
//
// The hooks are pure parsers. The api layer owns the protocol gates
// (transcript chunks only, first chunk only, a client-sent first message
// wins), the far-future timestamp clamp and the first-message truncation.
type IntakeSpec struct {
	// LineTimestamp returns the time one transcript line carries, which feeds
	// sessions.last_message_at. nil: the lines carry no time (the CLI sends
	// metadata.latest_message_at instead).
	LineTimestamp func(line string) *time.Time
	// FirstUserMessage derives the human-typed first message from one line of
	// the first chunk, when the CLI sent none. "" means the line has none. nil:
	// no server-side derivation.
	FirstUserMessage func(line string) string
	// NormalizeFirstUserMessage cleans a client-sent first_user_message (for
	// example by unwrapping an envelope); "" drops it. nil: stored verbatim.
	NormalizeFirstUserMessage func(string) string
	// PRLink extracts a GitHub PR link from one line. nil: none.
	PRLink func(line string) *models.GitHubLink
	// AcceptsCodexRollout allows chunk metadata.codex_rollout (the
	// codex_rollouts sidecar); other sessions get a 400.
	AcceptsCodexRollout bool
	// PersistsModelSidecar stores a transcript chunk's metadata.model in the
	// cursor_session_meta sidecar.
	PersistsModelSidecar bool
}

// isoLineTimestamp reads the top-level ISO-8601 "timestamp" field that both
// Claude Code transcript lines and Codex rollout lines carry. Returns nil if
// the line has none or it does not parse.
func isoLineTimestamp(line string) *time.Time {
	// Quick check to avoid parsing lines without timestamp
	if !strings.Contains(line, `"timestamp"`) {
		return nil
	}

	// Parse just enough to get the timestamp
	var entry struct {
		Timestamp string `json:"timestamp"`
	}
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		return nil
	}

	if entry.Timestamp == "" {
		return nil
	}

	// Parse ISO 8601 timestamp
	ts, err := time.Parse(time.RFC3339Nano, entry.Timestamp)
	if err != nil {
		// Try alternative formats
		ts, err = time.Parse(time.RFC3339, entry.Timestamp)
		if err != nil {
			return nil
		}
	}

	return &ts
}
