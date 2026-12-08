package analytics

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/ConfabulousDev/confab-web/internal/storage"
)

// SessionProvider is the per-provider analytics contract. Implementations
// register at init time via RegisterProvider; callers dispatch through
// ProviderFor.
type SessionProvider interface {
	// Parse loads session data into a provider-specific Rollout, or returns
	// (nil, nil) when the session has no transcript yet.
	Parse(ctx context.Context, input ParseInput) (Rollout, error)
	// ComputeCards, SearchText and PrepareTranscript take the non-nil Rollout
	// this provider's Parse returned: callers check for a nil rollout first,
	// and implementations type-assert it without a guard, so a nil or foreign
	// rollout panics rather than silently producing empty output.
	ComputeCards(ctx context.Context, rollout Rollout) *ComputeResult
	SearchText(ctx context.Context, rollout Rollout) string
	PrepareTranscript(ctx context.Context, rollout Rollout) (xml string, idMap map[int]string, err error)
	// ClearMessageIDs reports whether smart-recap items should drop message
	// IDs (providers without stable frontend anchors).
	ClearMessageIDs() bool
	// DisplayName returns the human-facing label (e.g. "Claude Code",
	// "Codex"); concatenated with " session" / " transcript" by callers.
	DisplayName() string
	// Intake declares how the sync chunk endpoint reads this provider's
	// transcript lines (see IntakeSpec). Required, so a new provider must
	// decide rather than inherit another provider's parsers.
	Intake() IntakeSpec
}

// ParseInput carries the dependencies a provider needs to load raw transcript
// data. Stateless providers can register once at init time.
type ParseInput struct {
	DB         *sql.DB
	Store      *storage.S3Storage
	SessionID  string
	UserID     int64
	Provider   string
	ExternalID string
}

// download fetches one of the session's sync files, merging its stored chunks.
// Its method value is the AgentDownloader every provider's rollout keeps for
// lazily loading subagent files.
func (in ParseInput) download(ctx context.Context, fileName string) ([]byte, error) {
	return in.Store.DownloadAndMergeChunks(ctx, in.UserID, in.Provider, in.ExternalID, fileName)
}

// listMainAndAgentSyncFiles resolves a session's main transcript file name (the
// first 'transcript' sync_files row by id) and its subagent file names
// (file_type='agent', in insertion order). mainFileName is "" when the session
// has no transcript row yet. Shared by the Codex, OpenCode and Cursor parse
// paths and the session title recompute; Claude lists its own files because it
// also needs workflow journals.
func listMainAndAgentSyncFiles(ctx context.Context, conn *sql.DB, sessionID string) (mainFileName string, agentFileNames []string, err error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT file_name, file_type
		FROM sync_files
		WHERE session_id = $1 AND file_type IN ('transcript', 'agent')
		ORDER BY id ASC
	`, sessionID)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var fileName, fileType string
		if err := rows.Scan(&fileName, &fileType); err != nil {
			return "", nil, err
		}
		switch fileType {
		case "transcript":
			if mainFileName == "" {
				mainFileName = fileName
			}
		case "agent":
			agentFileNames = append(agentFileNames, fileName)
		}
	}
	return mainFileName, agentFileNames, rows.Err()
}

// Rollout is a provider-specific parsed session representation.
type Rollout any

var providerRegistry = map[string]SessionProvider{}

// RegisterProvider registers p under a canonical name plus optional aliases.
// Nil providers, empty names, and duplicate names all panic — registrations
// happen at init time.
func RegisterProvider(p SessionProvider, canonical string, aliases ...string) {
	if p == nil {
		panic("analytics: cannot register nil SessionProvider")
	}
	for _, name := range append([]string{canonical}, aliases...) {
		if name == "" {
			panic("analytics: cannot register empty provider name")
		}
		if _, exists := providerRegistry[name]; exists {
			panic(fmt.Sprintf("analytics: provider %q already registered", name))
		}
		providerRegistry[name] = p
	}
}

// ProviderFor returns the provider registered for name (canonical or alias).
func ProviderFor(name string) (SessionProvider, error) {
	p, ok := providerRegistry[name]
	if !ok {
		return nil, fmt.Errorf("unsupported provider for analytics: %q", name)
	}
	return p, nil
}
