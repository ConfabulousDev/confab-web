package analytics

import (
	"context"
	"io"
	"log/slog"

	"github.com/ConfabulousDev/confab-web/internal/logger"
)

// AgentProvider yields the next parsed agent file, or io.EOF when done.
// Each call downloads and parses one agent file. The returned TranscriptFile
// may be discarded after all FileProcessors have seen it.
type AgentProvider func(ctx context.Context) (*TranscriptFile, error)

// WorkflowInputs carries the side data the WorkflowsAnalyzer needs that the
// generic streaming loop doesn't model: the runId for each agent file (resolved
// from file names by the caller, keyed by agent id) and each run's journal
// content. Nil when the session has no workflow files (e.g. Codex, or tests).
type WorkflowInputs struct {
	RunIDByAgentID map[string]string
	Journals       map[string][]byte // runId -> journal.jsonl content
}

// computeStreaming computes analytics by streaming agent files one at a time through all analyzers.
// The main file is processed first, then each agent file from the provider is processed and discarded.
// Peak memory: O(main) + O(largest single agent) instead of O(all agents).
//
// wf is optional: when non-nil, the WorkflowsAnalyzer is driven explicitly
// alongside the generic processors (it is not a FileProcessor — see
// analyzer_workflows.go).
func computeStreaming(ctx context.Context, main *TranscriptFile, agentProvider AgentProvider, wf *WorkflowInputs) *ComputeResult {
	// Session-scoped logger (upstream enriches it with session_id + provider) so
	// any unknown-model pricing warning is traceable.
	log := logger.Ctx(ctx)

	// Initialize all analyzers
	tokensAnalyzer := &TokensAnalyzer{log: log}
	sessionAnalyzer := &SessionAnalyzer{}
	toolsAnalyzer := &ToolsAnalyzer{}
	codeActivityAnalyzer := &CodeActivityAnalyzer{}
	conversationAnalyzer := &ConversationAnalyzer{}
	agentsAnalyzer := &AgentsAnalyzer{}
	skillsAnalyzer := &SkillsAnalyzer{}
	redactionsAnalyzer := &RedactionsAnalyzer{}

	processors := []FileProcessor{
		tokensAnalyzer,
		sessionAnalyzer,
		toolsAnalyzer,
		codeActivityAnalyzer,
		conversationAnalyzer,
		agentsAnalyzer,
		skillsAnalyzer,
		redactionsAnalyzer,
	}

	// Phase 1: Process main file through all analyzers
	for _, p := range processors {
		p.ProcessFile(main, true)
	}

	// WorkflowsAnalyzer is driven explicitly (not a FileProcessor): it needs a
	// runId per agent + the run journals, neither of which the generic loop models.
	var workflowsAnalyzer *WorkflowsAnalyzer
	if wf != nil {
		workflowsAnalyzer = &WorkflowsAnalyzer{log: log}
	}

	// Phase 2: Stream agent files one at a time
	agentFilesSeen := make(map[string]bool)
	validationErrorCount := len(main.ValidationErrors)

	for {
		agent, err := agentProvider(ctx)
		if err == io.EOF {
			break
		}
		if err != nil {
			slog.Warn("agent provider error, skipping agent", "error", err)
			continue
		}

		validationErrorCount += len(agent.ValidationErrors)
		if agent.AgentID != "" {
			agentFilesSeen[agent.AgentID] = true
		}

		for _, p := range processors {
			p.ProcessFile(agent, false)
		}
		if workflowsAnalyzer != nil {
			workflowsAnalyzer.ProcessAgent(agent, wf.RunIDByAgentID[agent.AgentID])
		}
	}

	// Phase 3: Finalize all analyzers
	for _, p := range processors {
		p.Finalize(func(agentID string) bool { return agentFilesSeen[agentID] })
	}

	// Phase 3b: fold in per-run journal status, then collect workflow runs.
	var workflowRuns []WorkflowRun
	if workflowsAnalyzer != nil {
		for runID, content := range wf.Journals {
			workflowsAnalyzer.ProcessJournal(runID, content)
		}
		workflowRuns = workflowsAnalyzer.Result()
	}

	// Build result from analyzer outputs. Each 1:1 analyzer already yields its
	// card's Data; Agents and Skills are two analyzers feeding one card.
	agents := agentsAnalyzer.Result()
	skills := skillsAnalyzer.Result()

	return &ComputeResult{
		TokensV2:              tokensAnalyzer.Result().TokensV2,
		SessionCardData:       *sessionAnalyzer.Result(),
		ToolsCardData:         *toolsAnalyzer.Result(),
		CodeActivityCardData:  *codeActivityAnalyzer.Result(),
		ConversationCardData:  *conversationAnalyzer.Result(),
		TotalAgentInvocations: agents.TotalInvocations,
		AgentStats:            agents.AgentStats,
		TotalSkillInvocations: skills.TotalInvocations,
		SkillStats:            skills.SkillStats,
		RedactionsCardData:    *redactionsAnalyzer.Result(),
		Runs:                  workflowRuns,
		ValidationErrorCount:  validationErrorCount,
	}
}
