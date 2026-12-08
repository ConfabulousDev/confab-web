package analytics

import (
	"sort"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/codex"
)

// computeCodexConversation fills the Conversation card for Codex sessions.
//
// Counts (preserved from the original Codex adapter):
//   - UserTurns = sum of user messages across turns.
//   - AssistantTurns = user-prompt-triggered sequences that received ≥1
//     assistant message before the next user prompt. Mirrors Claude's
//     deduped per-prompt count, not Codex's raw task cycle count.
//
// Timing (CF-441 addition — the shared turnTimer walk, as Claude's analyzer):
//   - Walk all message events from all turns flat, sorted by timestamp,
//     through turnTimer (conversation_timing.go): per user-prompt window,
//     assistant turn duration = lastAsstTs - userTs and user thinking time =
//     thisUserTs - prevAsstTs, aggregated into avg/total and utilization.
//
// Reasoning-as-active-time (Codex-specific divergence from Claude):
// Encrypted reasoning items have no per-event timestamp but represent real
// assistant activity. For a turn with ReasoningCount > 0 and CompletedAt
// non-nil, we synthesize an assistant event at Turn.CompletedAt so the
// assistant window extends to task_complete. When CompletedAt is nil (open
// turn at end of session), we skip — no anchor to attach reasoning to.
func computeCodexConversation(out *ComputeResult, r *codex.ParsedRollout) {
	// AssistantTurns: window each user prompt against the next prompt within
	// the same turn (mid-stream user input). Rationale in the func docstring.
	for _, turn := range r.Turns {
		out.UserTurns += len(turn.UserMessages)
		for i, prompt := range turn.UserMessages {
			hasNext := i+1 < len(turn.UserMessages)
			for _, asst := range turn.AssistantMessages {
				if asst.Timestamp.Before(prompt.Timestamp) {
					continue
				}
				if hasNext && !asst.Timestamp.Before(turn.UserMessages[i+1].Timestamp) {
					continue
				}
				out.AssistantTurns++
				break
			}
		}
	}

	// Timing: flatten and sort.
	type event struct {
		ts   time.Time
		role string // "user" | "assistant"
	}
	var events []event
	for _, turn := range r.Turns {
		for _, m := range turn.UserMessages {
			events = append(events, event{m.Timestamp, "user"})
		}
		for _, m := range turn.AssistantMessages {
			events = append(events, event{m.Timestamp, "assistant"})
		}
		// Synthetic reasoning anchor: see docstring above.
		if turn.ReasoningCount > 0 && turn.CompletedAt != nil {
			events = append(events, event{*turn.CompletedAt, "assistant"})
		}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].ts.Before(events[j].ts) })

	var timer turnTimer
	for _, e := range events {
		if e.ts.IsZero() {
			// Zero-ts events are skipped entirely. Claude's analyzer instead
			// resets the open window on a user message with no usable
			// timestamp, but that relies on JSONL stream position, which
			// doesn't translate to Codex's parse-and-sort model (zero-ts events
			// sort to the front, before any real data, so a positional reset
			// would be a no-op). Skipping achieves the same intent (no
			// misleading data from corrupted timestamps).
			continue
		}
		if e.role == "user" {
			timer.userPrompt(e.ts)
			continue
		}
		timer.assistantAt(e.ts)
		timer.markResponded()
	}
	out.ConversationTiming = timer.finish()
}
