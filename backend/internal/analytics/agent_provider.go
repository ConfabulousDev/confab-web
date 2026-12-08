package analytics

import (
	"context"
	"io"
	"log/slog"
)

// AgentFileInfo describes an agent file to download.
type AgentFileInfo struct {
	FileName string
	AgentID  string
}

// MaxAgentFiles is the maximum number of agent files to download per session.
// For providers that materialize every agent in memory (Codex, OpenCode,
// Cursor — see 8gp1) it is an OOM guard; Claude streams one agent at a time,
// so for Claude it bounds compute time and S3 traffic instead. Agents past the
// cap are skipped: Claude falls back to toolUseResult.usage for their tokens,
// which background launches (status "async_launched") do not carry.
const MaxAgentFiles = 500

// AgentDownloader downloads raw JSONL content for an agent file.
// This interface decouples the analytics package from the storage package.
type AgentDownloader func(ctx context.Context, fileName string) ([]byte, error)

// NewAgentProvider creates an AgentProvider that downloads and parses agent files one at a time.
// Files are processed sequentially; each downloaded file is parsed into a TranscriptFile,
// then the raw bytes are discarded before the next download.
//
// maxAgents caps the number of agents processed (0 = unlimited).
// Files that fail to download are skipped with a warning log; a malformed line
// never fails a file (it becomes a LineValidationError).
func NewAgentProvider(agents []AgentFileInfo, download AgentDownloader, maxAgents int) AgentProvider {
	idx := 0
	processed := 0

	return func(ctx context.Context) (*TranscriptFile, error) {
		for idx < len(agents) {
			if maxAgents > 0 && processed >= maxAgents {
				slog.Warn("agent file cap reached, skipping remaining agents",
					"cap", maxAgents,
					"remaining", len(agents)-idx,
				)
				return nil, io.EOF
			}

			agent := agents[idx]
			idx++

			content, err := download(ctx, agent.FileName)
			if err != nil {
				slog.Warn("failed to download agent file, skipping",
					"file", agent.FileName,
					"error", err,
				)
				continue
			}
			if len(content) == 0 {
				continue
			}

			processed++
			return parseTranscriptFile(content, agent.AgentID), nil
		}

		return nil, io.EOF
	}
}
