package analytics

import "time"

// ConversationTiming holds the Conversation card's five timing fields. It is
// embedded in ConversationCardData (and so promoted into ComputeResult), which
// makes it part of the card's wire shape: the field order below is the JSON
// key order, and every field is omitted when nil.
type ConversationTiming struct {
	AvgAssistantTurnMs       *int64   `json:"avg_assistant_turn_ms,omitempty"`       // Average assistant turn duration
	AvgUserThinkingMs        *int64   `json:"avg_user_thinking_ms,omitempty"`        // Average user thinking time
	TotalAssistantDurationMs *int64   `json:"total_assistant_duration_ms,omitempty"` // Total assistant turn duration
	TotalUserDurationMs      *int64   `json:"total_user_duration_ms,omitempty"`      // Total user thinking time
	AssistantUtilizationPct  *float64 `json:"assistant_utilization_pct,omitempty"`   // % of time the assistant was working (0-100)
}

// turnTimer is the shared conversation-timing walk for Claude and Codex. Feed
// it events in conversation order:
//   - userPrompt opens a window. It first closes the previous window (assistant
//     turn duration = last assistant activity - prompt, if a response was
//     marked) and records user thinking time (this prompt - last assistant
//     activity).
//   - assistantAt moves the window's last-activity clock; markResponded marks
//     the window as answered. They are separate because Claude counts a
//     replayed message id as activity but not as a new response.
//   - reset forgets the open window (Claude: a prompt with no usable timestamp).
//   - finish closes the trailing window and summarizes.
//
// Negative deltas (out-of-order timestamps) are dropped. Utilization is
// assistant time / (assistant + user time) * 100, nil when either total is
// missing or the sum is zero. Averages use int64 division.
//
// OpenCode runs the same walk over int64 milliseconds in opencode_compute.go,
// left as is under the OpenCode freeze (zk9n); Cursor has no timestamps.
type turnTimer struct {
	lastUser, lastAsst *time.Time
	answered           bool
	asstDurs, userDurs []int64
}

func (t *turnTimer) userPrompt(ts time.Time) {
	t.closeWindow()
	if t.lastAsst != nil {
		if d := ts.Sub(*t.lastAsst).Milliseconds(); d >= 0 {
			t.userDurs = append(t.userDurs, d)
		}
	}
	t.lastUser, t.lastAsst, t.answered = &ts, nil, false
}

func (t *turnTimer) assistantAt(ts time.Time) { t.lastAsst = &ts }

func (t *turnTimer) markResponded() { t.answered = true }

// responded reports whether the open window has received a response.
func (t *turnTimer) responded() bool { return t.answered }

func (t *turnTimer) reset() { t.lastUser, t.lastAsst, t.answered = nil, nil, false }

func (t *turnTimer) closeWindow() {
	if t.lastUser != nil && t.lastAsst != nil && t.answered {
		if d := t.lastAsst.Sub(*t.lastUser).Milliseconds(); d >= 0 {
			t.asstDurs = append(t.asstDurs, d)
		}
	}
}

func (t *turnTimer) finish() ConversationTiming {
	t.closeWindow()
	var out ConversationTiming
	out.AvgAssistantTurnMs, out.TotalAssistantDurationMs = avgAndTotal(t.asstDurs)
	out.AvgUserThinkingMs, out.TotalUserDurationMs = avgAndTotal(t.userDurs)
	if out.TotalAssistantDurationMs != nil && out.TotalUserDurationMs != nil {
		if total := *out.TotalAssistantDurationMs + *out.TotalUserDurationMs; total > 0 {
			pct := float64(*out.TotalAssistantDurationMs) / float64(total) * 100
			out.AssistantUtilizationPct = &pct
		}
	}
	return out
}
