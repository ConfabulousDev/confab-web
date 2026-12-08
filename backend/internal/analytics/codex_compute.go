package analytics

import (
	"context"

	"github.com/ConfabulousDev/confab-web/internal/codex"
	"github.com/ConfabulousDev/confab-web/internal/logger"
)

// ComputeFromCodexRollout maps a parsed Codex rollout slice (main +
// subagents, CF-403) onto the canonical ComputeResult shape. Per-card compute
// logic lives in analyzer_<card>_codex.go; this orchestrator dispatches each
// card with the appropriate aggregation rule. The Claude side mirrors with
// analyzer_<card>_claude.go. See internal/analytics/README.md for the
// (card, provider) matrix.
//
// Per-card aggregation rules:
//   - Tokens: sum across rollouts (cached and cache-write are both subsets of
//     input under OpenAI semantics — subtract both before applying the
//     uncached rate; cache writes bill at the cacheWrite rate; reasoning
//     tokens fold into output).
//   - Session: per-turn counts sum; ModelsUsed unions; DurationMs spans
//     earliest start to latest completion; compactions sum (all "auto").
//   - Conversation: rollouts[0] only — turn counts + timing reflect
//     user-perceived structure, not subagent reasoning overlapping with the
//     main thread.
//   - Tools: per-rollout dispatch. Orphan "<unknown>" tools are dropped from
//     per-tool stats and excluded from TotalToolCalls / ToolErrorCount (CF-438).
//     spawn_agent / wait_agent function_calls are routed out of Turn.ToolCalls
//     by the parser (CF-443) so they only surface in the Agents & Skills card.
//   - Code activity: every rollout feeds one session codeActivityAcc (h207),
//     so FilesRead / FilesModified / LanguageBreakdown count distinct files
//     across main + subagents. Each rollout is read in whichever shape its
//     CLI era emitted (m2ky). <=0.130.0 apply_patch envelopes and
//     >=0.149.1 item_completed FileChange items both drive FilesModified /
//     LinesAdded / Removed and LanguageBreakdown. FilesRead and SearchCount
//     are era-dependent: >=0.149.1 populates them from Codex's own
//     item.parsed_cmd classification ("read" paths / "search" calls), while
//     <=0.130.0 keeps zeros because exec_command records the command but
//     nothing about its purpose. Web searches are excluded from SearchCount in both eras —
//     that is web search, not file search, and it counts as a tool instead
//     (CF-439).
//   - Agents/skills: per-rollout dispatch (CF-443). SubagentSpawns bucket by
//     agent_role (success = wait_agent "completed", error = any other status
//     or orphan). SkillInvocations bucket by skill name, always success
//     (Codex emits no per-skill error signal in rollout JSONL).
//   - Redactions: per-rollout dispatch over parser-surfaced strings.
//   - ValidationErrorCount: sums across rollouts so the frontend counter
//     reflects the union of main + subagent parse anomalies.
func ComputeFromCodexRollout(ctx context.Context, rollouts []*codex.ParsedRollout) *ComputeResult {
	result := newComputeResult()
	if len(rollouts) == 0 || rollouts[0] == nil {
		return result
	}

	// Tokens and Session aggregate across all rollouts internally.
	computeCodexTokens(logger.Ctx(ctx), result, rollouts)
	computeCodexSession(result, rollouts)

	// Conversation stays main-only: turn counts + timing reflect user-perceived
	// structure, not subagent reasoning overlapping invisibly with the main thread.
	computeCodexConversation(result, rollouts[0])

	// Remaining analyzers accumulate via += on result fields, so per-rollout
	// dispatch produces the cross-rollout total. Code activity instead feeds
	// one session accumulator, so a file counts once across rollouts (h207).
	codeActivity := newCodeActivityAcc()
	for _, r := range rollouts {
		if r == nil {
			continue
		}
		computeCodexTools(result, r)
		computeCodexCodeActivity(codeActivity, r)
		computeCodexAgentsAndSkills(result, r)
		computeCodexRedactions(result, r)
		result.ValidationErrorCount += len(r.ValidationErrors)
	}
	codeActivity.ApplyTo(result)

	return result
}
