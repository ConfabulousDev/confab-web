package analytics

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/ConfabulousDev/confab-web/internal/codex"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/storage"
)

type codexProvider struct{}

// codexRollout holds the main rollout (parsed eagerly during Parse) and the
// subagent file names, which are downloaded on the first traversal and cached
// on cachedAgents so subsequent methods reuse the parsed result instead of
// re-downloading (unlike claudeRollout, which streams agents on every
// traversal). Single-goroutine per the Rollout contract.
type codexRollout struct {
	main           *codex.ParsedRollout
	agentFileNames []string
	downloader     AgentDownloader
	cachedAgents   []*codex.ParsedRollout
}

func init() {
	RegisterProvider(&codexProvider{}, models.ProviderCodex)
}

func (p *codexProvider) Parse(ctx context.Context, input ParseInput) (Rollout, error) {
	main, agentFileNames, err := loadCodexMainAndListAgents(ctx, input)
	if err != nil {
		return nil, err
	}
	if main == nil {
		return nil, nil
	}
	return &codexRollout{
		main:           main,
		agentFileNames: agentFileNames,
		downloader:     input.download,
	}, nil
}

func (p *codexProvider) ComputeCards(ctx context.Context, rollout Rollout) *ComputeResult {
	r := rollout.(*codexRollout)
	return ComputeFromCodexRollout(ctx, r.materialize(ctx))
}

func (p *codexProvider) SearchText(ctx context.Context, rollout Rollout) string {
	r := rollout.(*codexRollout)
	return ExtractCodexUserMessagesText(r.materialize(ctx))
}

func (p *codexProvider) PrepareTranscript(ctx context.Context, rollout Rollout) (string, map[int]string, error) {
	r := rollout.(*codexRollout)
	transcript, idMap := PrepareCodexTranscript(r.materialize(ctx))
	return transcript, idMap, nil
}

func (p *codexProvider) ClearMessageIDs() bool { return true }
func (p *codexProvider) DisplayName() string   { return "Codex" }

// Intake: Codex rollout lines carry a top-level ISO-8601 timestamp. Codex
// sessions never carry a summary, so their list visibility rests entirely on
// first_user_message: a NULL column drops the session out of the session list
// and Trends (db.ListableSessionPredicate). Deriving it from chunk 1 keeps
// visibility independent of CLI parser correctness (tgxn). Rollout files
// register in the codex_rollouts sidecar.
func (p *codexProvider) Intake() IntakeSpec {
	return IntakeSpec{
		LineTimestamp:       isoLineTimestamp,
		FirstUserMessage:    codex.UserMessageFromLine,
		AcceptsCodexRollout: true,
	}
}

// materialize returns [main, ...subagents] in sync_files insertion order.
// First call downloads + parses each subagent (logging + recording any
// per-file failure as a synthetic ValidationError on main); subsequent calls
// replay the cached slice without further S3 traffic.
func (r *codexRollout) materialize(ctx context.Context) []*codex.ParsedRollout {
	if r.cachedAgents == nil {
		limit := len(r.agentFileNames)
		if limit > storage.MaxAgentFiles {
			slog.WarnContext(ctx, "codex subagent file count exceeds cap; dropping overflow",
				"cap", storage.MaxAgentFiles, "count", limit)
			limit = storage.MaxAgentFiles
		}
		r.cachedAgents = make([]*codex.ParsedRollout, 0, limit)
		for _, fileName := range r.agentFileNames[:limit] {
			parsed, err := r.loadSubagent(ctx, fileName)
			if err != nil {
				r.main.ValidationErrors = append(r.main.ValidationErrors, codex.ValidationError{
					Reason: fmt.Sprintf("subagent %q: %v", fileName, err),
				})
				continue
			}
			r.cachedAgents = append(r.cachedAgents, parsed)
		}
	}
	out := make([]*codex.ParsedRollout, 0, 1+len(r.cachedAgents))
	out = append(out, r.main)
	out = append(out, r.cachedAgents...)
	return out
}

// loadSubagent downloads and parses one subagent file. On success it also
// prefixes each ValidationError with the file name so operators can correlate
// anomalies back to the source file.
func (r *codexRollout) loadSubagent(ctx context.Context, fileName string) (*codex.ParsedRollout, error) {
	raw, err := r.downloader(ctx, fileName)
	if err != nil {
		slog.WarnContext(ctx, "codex subagent download failed", "file", fileName, "error", err)
		return nil, fmt.Errorf("download failed: %w", err)
	}
	parsed, err := codex.ParseRollout(raw)
	if err != nil {
		slog.WarnContext(ctx, "codex subagent parse failed", "file", fileName, "error", err)
		return nil, fmt.Errorf("parse failed: %w", err)
	}
	for j := range parsed.ValidationErrors {
		parsed.ValidationErrors[j].Reason = fmt.Sprintf("subagent %q: %s", fileName, parsed.ValidationErrors[j].Reason)
	}
	return parsed, nil
}

// loadCodexMainAndListAgents downloads + parses the main transcript and
// lists subagent rollout file names. Returns (nil, nil, nil) when the session
// has no transcript row yet.
func loadCodexMainAndListAgents(ctx context.Context, input ParseInput) (*codex.ParsedRollout, []string, error) {
	mainFileName, agentFileNames, err := listMainAndAgentSyncFiles(ctx, input.DB, input.SessionID)
	if err != nil {
		return nil, nil, err
	}
	if mainFileName == "" {
		return nil, nil, nil
	}

	raw, err := input.download(ctx, mainFileName)
	if err != nil || raw == nil {
		return nil, nil, err
	}
	main, err := codex.ParseRollout(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("parse codex rollout: %w", err)
	}
	if len(main.ValidationErrors) > 0 {
		slog.WarnContext(ctx, "codex rollout parse warnings",
			"session_id", input.SessionID,
			"validation_errors", len(main.ValidationErrors),
		)
	}
	return main, agentFileNames, nil
}
