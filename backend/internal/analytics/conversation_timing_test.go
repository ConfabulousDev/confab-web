package analytics

import (
	"testing"
	"time"
)

// Spec for the shared conversation-timing walk (axgz): one user-prompt window
// per prompt, closed at the last assistant activity before the next prompt;
// user thinking time from the last assistant activity to the next prompt;
// negative deltas dropped; a trailing window closed at finish.

var timingT0 = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

func at(sec int) time.Time { return timingT0.Add(time.Duration(sec) * time.Second) }

func requireInt64Ptr(t *testing.T, name string, got *int64, want int64) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s = nil, want %d", name, want)
	}
	if *got != want {
		t.Errorf("%s = %d, want %d", name, *got, want)
	}
}

func TestTurnTimerWithNoEventsLeavesAllTimingNil(t *testing.T) {
	var tt turnTimer
	got := tt.finish()
	if got.AvgAssistantTurnMs != nil || got.TotalAssistantDurationMs != nil ||
		got.AvgUserThinkingMs != nil || got.TotalUserDurationMs != nil ||
		got.AssistantUtilizationPct != nil {
		t.Errorf("empty walk must leave every timing field nil, got %+v", got)
	}
}

func TestTurnTimerRecordsAssistantWindowsAndUserThinking(t *testing.T) {
	var tt turnTimer
	tt.userPrompt(at(0))
	tt.assistantAt(at(1))
	tt.markResponded()
	tt.assistantAt(at(3)) // window 1 closes at the LAST assistant activity: 3s
	tt.userPrompt(at(5))  // user thinking 5-3 = 2s
	tt.assistantAt(at(6))
	tt.markResponded()
	got := tt.finish() // trailing window 6-5 = 1s

	requireInt64Ptr(t, "AvgAssistantTurnMs", got.AvgAssistantTurnMs, 2000)
	requireInt64Ptr(t, "TotalAssistantDurationMs", got.TotalAssistantDurationMs, 4000)
	requireInt64Ptr(t, "AvgUserThinkingMs", got.AvgUserThinkingMs, 2000)
	requireInt64Ptr(t, "TotalUserDurationMs", got.TotalUserDurationMs, 2000)
	if got.AssistantUtilizationPct == nil {
		t.Fatal("AssistantUtilizationPct = nil, want 4000/6000*100")
	}
	if want := float64(4000) / float64(6000) * 100; *got.AssistantUtilizationPct != want {
		t.Errorf("AssistantUtilizationPct = %v, want %v", *got.AssistantUtilizationPct, want)
	}
}

func TestTurnTimerDropsNegativeDeltas(t *testing.T) {
	var tt turnTimer
	tt.userPrompt(at(10))
	tt.assistantAt(at(5)) // before its prompt: window 5-10 < 0 must be dropped
	tt.markResponded()
	tt.userPrompt(at(3)) // before the last assistant: thinking 3-5 < 0 must be dropped
	got := tt.finish()

	if got.TotalAssistantDurationMs != nil {
		t.Errorf("negative assistant window must be dropped, got total %d", *got.TotalAssistantDurationMs)
	}
	if got.TotalUserDurationMs != nil {
		t.Errorf("negative user thinking must be dropped, got total %d", *got.TotalUserDurationMs)
	}
	if got.AssistantUtilizationPct != nil {
		t.Errorf("utilization needs both totals, got %v", *got.AssistantUtilizationPct)
	}
}

func TestTurnTimerPromptWithoutResponseOpensNoWindow(t *testing.T) {
	var tt turnTimer
	tt.userPrompt(at(0))
	tt.userPrompt(at(5))
	got := tt.finish()
	if got.TotalAssistantDurationMs != nil || got.TotalUserDurationMs != nil {
		t.Errorf("prompts with no assistant activity must record nothing, got %+v", got)
	}
}

func TestTurnTimerAssistantTimeWithoutResponseClosesNoWindow(t *testing.T) {
	// Claude: a replayed (already-seen) message id moves the assistant clock
	// but does not count as a response, so no assistant window closes.
	var tt turnTimer
	tt.userPrompt(at(0))
	tt.assistantAt(at(2))
	got := tt.finish()
	if got.TotalAssistantDurationMs != nil {
		t.Errorf("window without markResponded must not be recorded, got %d", *got.TotalAssistantDurationMs)
	}
}

func TestTurnTimerResetForgetsTheOpenWindow(t *testing.T) {
	var tt turnTimer
	tt.userPrompt(at(0))
	tt.assistantAt(at(2))
	tt.markResponded()
	tt.reset()
	if tt.responded() {
		t.Error("reset must clear the responded flag")
	}
	tt.userPrompt(at(10))
	got := tt.finish()
	if got.TotalAssistantDurationMs != nil {
		t.Errorf("reset must discard the open assistant window, got %d", *got.TotalAssistantDurationMs)
	}
	if got.TotalUserDurationMs != nil {
		t.Errorf("reset must forget the last assistant time, got thinking %d", *got.TotalUserDurationMs)
	}
}

func TestTurnTimerUtilizationNilWhenTotalIsZero(t *testing.T) {
	var tt turnTimer
	tt.userPrompt(at(0))
	tt.assistantAt(at(0))
	tt.markResponded()
	tt.userPrompt(at(0))
	got := tt.finish()
	requireInt64Ptr(t, "TotalAssistantDurationMs", got.TotalAssistantDurationMs, 0)
	requireInt64Ptr(t, "TotalUserDurationMs", got.TotalUserDurationMs, 0)
	if got.AssistantUtilizationPct != nil {
		t.Errorf("zero total time must leave utilization nil, got %v", *got.AssistantUtilizationPct)
	}
}

func TestTurnTimerRespondedTracksTheOpenWindow(t *testing.T) {
	var tt turnTimer
	if tt.responded() {
		t.Error("zero-value timer must not report a response")
	}
	tt.userPrompt(at(0))
	tt.markResponded()
	if !tt.responded() {
		t.Error("markResponded must set responded")
	}
	tt.userPrompt(at(1))
	if tt.responded() {
		t.Error("a new prompt must clear responded")
	}
}

// TestConversationAnalyzerPromptWithUnparseableTimestampResetsTheWindow pins
// Claude's stream-positional reset: a human prompt whose timestamp does not
// parse still counts as a turn, but discards the open assistant window and
// opens none of its own.
func TestConversationAnalyzerPromptWithUnparseableTimestampResetsTheWindow(t *testing.T) {
	block := []map[string]any{makeTextBlock("ok")}
	jsonl := makeUserMessage("u1", "2025-01-01T00:00:00Z", "first") + "\n" +
		makeAssistantMessage("a1", "2025-01-01T00:00:02Z", "claude-sonnet-4", 1, 1, block) + "\n" +
		makeUserMessage("u2", "not-a-time", "second") + "\n" +
		makeAssistantMessage("a2", "2025-01-01T00:00:05Z", "claude-sonnet-4", 1, 1, block) + "\n" +
		makeUserMessage("u3", "2025-01-01T00:00:10Z", "third") + "\n"

	var a ConversationAnalyzer
	a.ProcessFile(parseTranscriptFile([]byte(jsonl), ""), true)
	got := a.Result()

	if got.UserTurns != 3 || got.AssistantTurns != 2 {
		t.Errorf("turns = user %d assistant %d, want 3/2", got.UserTurns, got.AssistantTurns)
	}
	if got.TotalAssistantDurationMs != nil {
		t.Errorf("the reset must discard the open window and u2 opens none, got assistant total %d", *got.TotalAssistantDurationMs)
	}
	requireInt64Ptr(t, "TotalUserDurationMs", got.TotalUserDurationMs, 5000) // u3 - a2
	if got.AssistantUtilizationPct != nil {
		t.Errorf("utilization needs an assistant total, got %v", *got.AssistantUtilizationPct)
	}
}
