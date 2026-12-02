package codex

import (
	"strings"
	"testing"
	"time"
)

// TestParseRollout_OutputAfterTurnClosed_AttachesToOriginalCall covers the
// callIndex contract: an output that arrives after its call's turn closed
// updates the ToolCall inside out.Turns rather than surfacing as an orphan.
func TestParseRollout_OutputAfterTurnClosed_AttachesToOriginalCall(t *testing.T) {
	rollout := mustParse(t, []byte(strings.Join([]string{
		`{"timestamp":"2026-05-13T01:00:00.000Z","type":"event_msg","payload":{"type":"task_started","turn_id":"t1","started_at":1}}`,
		`{"timestamp":"2026-05-13T01:00:00.100Z","type":"response_item","payload":{"type":"function_call","name":"exec_command","arguments":"{}","call_id":"c1"}}`,
		`{"timestamp":"2026-05-13T01:00:01.000Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","completed_at":2}}`,
		`{"timestamp":"2026-05-13T01:00:02.000Z","type":"event_msg","payload":{"type":"task_started","turn_id":"t2","started_at":3}}`,
		`{"timestamp":"2026-05-13T01:00:02.100Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"Wall time: 0.2 seconds\nProcess exited with code 2\nOutput:\nboom\n"}}`,
	}, "\n")))

	if len(rollout.Turns) != 2 {
		t.Fatalf("Turns = %d, want 2", len(rollout.Turns))
	}
	if n := len(rollout.Turns[1].ToolCalls); n != 0 {
		t.Errorf("Turns[1].ToolCalls = %d, want 0 (late output must not open a call in the new turn)", n)
	}
	if len(rollout.ValidationErrors) != 0 {
		t.Errorf("ValidationErrors = %+v, want none (output is not an orphan)", rollout.ValidationErrors)
	}
	tc := rollout.Turns[0].ToolCalls[0]
	if tc.Output != "boom" || tc.Status != "failed" {
		t.Errorf("Turns[0] call = {Output:%q Status:%q}, want {boom failed}", tc.Output, tc.Status)
	}
	if tc.ExitCode == nil || *tc.ExitCode != 2 || tc.WallTimeMs == nil || *tc.WallTimeMs != 200 {
		t.Errorf("ExitCode/WallTimeMs = %v/%v, want 2/200", tc.ExitCode, tc.WallTimeMs)
	}
}

// TestParseRollout_InlineStatusSurvivesLaterOutput: once a custom_tool_call
// reports a terminal status inline (CF-438), a later *_output fills Output but
// does not overwrite the status.
func TestParseRollout_InlineStatusSurvivesLaterOutput(t *testing.T) {
	rollout := mustParse(t, []byte(strings.Join([]string{
		`{"timestamp":"2026-05-13T01:00:00.100Z","type":"response_item","payload":{"type":"custom_tool_call","status":"failed","call_id":"c1","name":"apply_patch","input":"patch"}}`,
		`{"timestamp":"2026-05-13T01:00:00.200Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c1","output":"rejected"}}`,
	}, "\n")))

	tc := rollout.Turns[0].ToolCalls[0]
	if tc.Status != "failed" || tc.Output != "rejected" {
		t.Errorf("call = {Status:%q Output:%q}, want {failed rejected}", tc.Status, tc.Output)
	}
}

func TestParseExecOutput(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		wantBody string
		wantExit int
		wantWall int
	}{
		{"full preamble", "Chunk ID: 1\nWall time: 2.5 seconds\nProcess exited with code -1\nOutput:\nhi\n", "hi", -1, 2500},
		{"sentinel at start, no preamble", "Output:\nhi\n", "hi", 0, 0},
		{"no sentinel", "plain text\n", "plain text", 0, 0},
		{"sentinel not on its own line", "xOutput:\nhi", "xOutput:\nhi", 0, 0},
		{"preamble without exit or wall lines", "Chunk ID: 1\nOutput:\nhi", "hi", 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, exit, wall := parseExecOutput(tt.raw)
			if body != tt.wantBody || exit != tt.wantExit || wall != tt.wantWall {
				t.Errorf("parseExecOutput() = (%q, %d, %d), want (%q, %d, %d)",
					body, exit, wall, tt.wantBody, tt.wantExit, tt.wantWall)
			}
		})
	}
}

// TestParseRollout_PayloadTypeDecodeFailure: a line whose envelope decodes but
// whose payload is not an object is recorded with its line number and
// top-level type, and parsing continues.
func TestParseRollout_PayloadTypeDecodeFailure(t *testing.T) {
	rollout := mustParse(t, []byte(strings.Join([]string{
		`{"timestamp":"2026-05-13T01:00:00.000Z","type":"response_item","payload":"not an object"}`,
		`{"timestamp":"2026-05-13T01:00:00.100Z","type":"event_msg","payload":[1]}`,
		`{"timestamp":"2026-05-13T01:00:00.200Z","type":"response_item","payload":{"type":"reasoning"}}`,
	}, "\n")))

	if len(rollout.ValidationErrors) != 2 {
		t.Fatalf("ValidationErrors = %+v, want 2", rollout.ValidationErrors)
	}
	for i, want := range []struct {
		line int
		typ  string
	}{{1, "response_item"}, {2, "event_msg"}} {
		ve := rollout.ValidationErrors[i]
		if ve.Line != want.line || ve.Type != want.typ || !strings.HasPrefix(ve.Reason, "payload.type decode: ") {
			t.Errorf("ValidationErrors[%d] = %+v, want Line %d Type %q payload.type decode", i, ve, want.line, want.typ)
		}
	}
	if len(rollout.Turns) != 1 || rollout.Turns[0].ReasoningCount != 1 {
		t.Errorf("later lines must still parse: Turns = %+v", rollout.Turns)
	}
}

func TestParseRollout_WebSearchCallFailed(t *testing.T) {
	rollout := mustParse(t, []byte(
		`{"timestamp":"2026-05-13T01:00:00.000Z","type":"response_item","payload":{"type":"web_search_call","status":"failed","action":{"query":"go"}}}`))

	tc := rollout.Turns[0].ToolCalls[0]
	if tc.Name != "web_search_call" || tc.Status != "failed" || tc.Arguments != `{"query":"go"}` {
		t.Errorf("call = {Name:%q Status:%q Arguments:%q}, want {web_search_call failed {\"query\":\"go\"}}",
			tc.Name, tc.Status, tc.Arguments)
	}
}

// TestParseRollout_TaskCompleteWithoutTaskStarted: a task_complete with no
// open turn still captures its timing in an implicit turn.
func TestParseRollout_TaskCompleteWithoutTaskStarted(t *testing.T) {
	rollout := mustParse(t, []byte(
		`{"timestamp":"2026-05-13T01:00:00.000Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t9","completed_at":10,"duration_ms":500,"time_to_first_token_ms":40}}`))

	if len(rollout.Turns) != 1 {
		t.Fatalf("Turns = %d, want 1", len(rollout.Turns))
	}
	turn := rollout.Turns[0]
	if turn.TurnID != "t9" || turn.StartedAt != nil {
		t.Errorf("turn = {TurnID:%q StartedAt:%v}, want {t9 nil}", turn.TurnID, turn.StartedAt)
	}
	if turn.CompletedAt == nil || !turn.CompletedAt.Equal(time.Unix(10, 0)) {
		t.Errorf("CompletedAt = %v, want unix 10", turn.CompletedAt)
	}
	if turn.DurationMs == nil || *turn.DurationMs != 500 || turn.TimeToFirstTokenMs == nil || *turn.TimeToFirstTokenMs != 40 {
		t.Errorf("DurationMs/TimeToFirstTokenMs = %v/%v, want 500/40", turn.DurationMs, turn.TimeToFirstTokenMs)
	}
}

// TestParseRollout_UnixSecondsConversion: fractional seconds keep their
// sub-second part; a zero timestamp means "absent" and stays nil.
func TestParseRollout_UnixSecondsConversion(t *testing.T) {
	rollout := mustParse(t, []byte(strings.Join([]string{
		`{"timestamp":"2026-05-13T01:00:00.000Z","type":"event_msg","payload":{"type":"task_started","turn_id":"t1","started_at":1.5}}`,
		`{"timestamp":"2026-05-13T01:00:01.000Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","completed_at":0}}`,
	}, "\n")))

	turn := rollout.Turns[0]
	if turn.StartedAt == nil || !turn.StartedAt.Equal(time.Unix(1, 500_000_000)) || turn.StartedAt.Location() != time.UTC {
		t.Errorf("StartedAt = %v, want 1.5s after epoch in UTC", turn.StartedAt)
	}
	if turn.CompletedAt != nil {
		t.Errorf("CompletedAt = %v, want nil for completed_at 0", turn.CompletedAt)
	}
}

// TestParseRollout_SpawnWithoutAgentID_WaitCannotResolve: a spawn_agent output
// with no agent_id is not indexed, so a wait_agent for an unknown agent leaves
// the spawn an orphan instead of updating the wrong record.
func TestParseRollout_SpawnWithoutAgentID_WaitCannotResolve(t *testing.T) {
	rollout := mustParse(t, []byte(strings.Join([]string{
		`{"timestamp":"2026-05-13T01:00:00.000Z","type":"response_item","payload":{"type":"function_call","name":"spawn_agent","arguments":"{\"agent_type\":\"worker\"}","call_id":"s1"}}`,
		`{"timestamp":"2026-05-13T01:00:00.100Z","type":"response_item","payload":{"type":"function_call_output","call_id":"s1","output":"{\"nickname\":\"Ada\"}"}}`,
		`{"timestamp":"2026-05-13T01:00:00.200Z","type":"response_item","payload":{"type":"function_call","name":"wait_agent","arguments":"{}","call_id":"w1"}}`,
		`{"timestamp":"2026-05-13T01:00:00.300Z","type":"response_item","payload":{"type":"function_call_output","call_id":"w1","output":"{\"status\":{\"ghost\":{\"completed\":\"done\"}}}"}}`,
	}, "\n")))

	if len(rollout.SubagentSpawns) != 1 {
		t.Fatalf("SubagentSpawns = %d, want 1", len(rollout.SubagentSpawns))
	}
	s := rollout.SubagentSpawns[0]
	if s.ResultNickname != "Ada" || s.ResultAgentID != "" {
		t.Errorf("spawn result = {Nickname:%q AgentID:%q}, want {Ada \"\"}", s.ResultNickname, s.ResultAgentID)
	}
	if s.Completed || s.CompletionStatus != "" {
		t.Errorf("spawn = {Completed:%v CompletionStatus:%q}, want orphan", s.Completed, s.CompletionStatus)
	}
	if len(rollout.ValidationErrors) != 0 {
		t.Errorf("ValidationErrors = %+v, want none (spawn/wait outputs are routed, not orphans)", rollout.ValidationErrors)
	}
}
