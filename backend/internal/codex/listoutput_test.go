package codex

import (
	"strings"
	"testing"
)

// Codex CLI >=0.149.1 ("code mode") writes the `output` of exec / wait / js
// tool calls as a list of content blocks instead of a string (zt7k).

// callByID returns the tool call with the given call_id across every turn.
func callByID(t *testing.T, r *ParsedRollout, callID string) ToolCall {
	t.Helper()
	for _, turn := range r.Turns {
		for _, tc := range turn.ToolCalls {
			if tc.CallID == callID {
				return tc
			}
		}
	}
	t.Fatalf("no tool call with call_id %q", callID)
	return ToolCall{}
}

func TestParseRollout_CodeModeFixture_ListOutputsAreJoined(t *testing.T) {
	r := mustParse(t, loadFixtureNamed(t, "sample_rollout_code_mode.jsonl"))

	for _, tt := range []struct {
		callID     string
		wantOutput string
		wantStatus string
	}{
		{"call_exec_ok", "Script completed\nWall time 0.1 seconds\nOutput:\n\nAPI_KEY=[REDACTED:API_KEY]\nPORT=8080", "completed"},
		{"call_exec_fail", "Script failed\nWall time 0.0 seconds\nOutput:\n\nError: cat: missing.txt: No such file or directory", "failed"},
		// Empty text blocks are skipped; the image keeps its place in the order.
		{"call_exec_img", "Script completed\nWall time 0.4 seconds\nOutput:\n\n[image]\nsaved screenshot", "completed"},
		// String outputs are unchanged.
		{"call_exec_yield", "Script running with cell ID 7\nWall time 10.0 seconds\nOutput:\n", "completed"},
		// wait/js are function_calls with no inline status: they were left
		// "pending" when the list failed to decode.
		{"call_wait", "Script failed\nWall time 12.0 seconds\nOutput:\n\n1 test failed", "failed"},
		{"call_js", "Wall time: 2 seconds\nOutput:\nExample Domain", "completed"},
	} {
		t.Run(tt.callID, func(t *testing.T) {
			tc := callByID(t, r, tt.callID)
			if tc.Output != tt.wantOutput {
				t.Errorf("Output = %q, want %q", tc.Output, tt.wantOutput)
			}
			if tc.Status != tt.wantStatus {
				t.Errorf("Status = %q, want %q", tc.Status, tt.wantStatus)
			}
		})
	}
}

func TestParseRollout_CodeModeFixture_ImageDataIsNeverKept(t *testing.T) {
	r := mustParse(t, loadFixtureNamed(t, "sample_rollout_code_mode.jsonl"))
	for _, turn := range r.Turns {
		for _, tc := range turn.ToolCalls {
			if strings.Contains(tc.Output, "base64") {
				t.Errorf("call %s Output holds image data: %q", tc.CallID, tc.Output)
			}
		}
	}
}

// A failed script is reported once: the yielded exec stays completed and only
// the wait that carries the "Script failed" verdict counts as failed.
func TestParseRollout_CodeModeFixture_FailedWaitIsNotDoubleCounted(t *testing.T) {
	r := mustParse(t, loadFixtureNamed(t, "sample_rollout_code_mode.jsonl"))
	var failed []string
	for _, turn := range r.Turns {
		for _, tc := range turn.ToolCalls {
			if tc.Status == "failed" {
				failed = append(failed, tc.CallID)
			}
		}
	}
	if strings.Join(failed, ",") != "call_exec_fail,call_wait" {
		t.Errorf("failed calls = %v, want [call_exec_fail call_wait]", failed)
	}
}

func TestParseRollout_CodeModeFixture_OrphanListOutputKeepsItsTypeAndLine(t *testing.T) {
	r := mustParse(t, loadFixtureNamed(t, "sample_rollout_code_mode.jsonl"))

	orphan := callByID(t, r, "call_orphan")
	if orphan.Name != "<unknown>" || orphan.Output != "Script completed\nWall time 0.1 seconds\nOutput:\n\norphan list output" {
		t.Errorf("orphan = {Name:%q Output:%q}, want <unknown> with the joined list", orphan.Name, orphan.Output)
	}
	if len(r.ValidationErrors) != 1 {
		t.Fatalf("ValidationErrors = %+v, want exactly the orphan", r.ValidationErrors)
	}
	ve := r.ValidationErrors[0]
	if ve.Line != 17 || ve.Type != "custom_tool_call_output" || !strings.Contains(ve.Reason, "call_orphan") {
		t.Errorf("orphan error = %+v, want Line 17 Type custom_tool_call_output naming call_orphan", ve)
	}
}

// execOutputRollout is one exec custom_tool_call followed by its output line.
func execOutputRollout(output string) []byte {
	return []byte(strings.Join([]string{
		`{"timestamp":"2026-11-25T19:48:00.000Z","type":"response_item","payload":{"type":"custom_tool_call","status":"completed","call_id":"c1","name":"exec","input":"text(1)"}}`,
		`{"timestamp":"2026-11-25T19:48:01.000Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c1","output":` + output + `}}`,
	}, "\n"))
}

func TestParseRollout_ListOutputShapes(t *testing.T) {
	const img = `{"type":"input_image","image_url":"data:image/png;base64,AAAA","detail":"high"}`
	for _, tt := range []struct {
		name   string
		output string
		want   string
	}{
		{"plain string", `"hello"`, "hello"},
		{"two text blocks", `[{"type":"input_text","text":"a"},{"type":"input_text","text":"b"}]`, "a\nb"},
		{"output_text blocks count as text", `[{"type":"output_text","text":"a"}]`, "a"},
		{"text then image keeps order", `[{"type":"input_text","text":"a"},` + img + `,{"type":"input_text","text":"b"}]`, "a\n[image]\nb"},
		{"image only", `[` + img + `]`, "[image]"},
		{"output_image counts as image", `[{"type":"output_image","image_url":"x"}]`, "[image]"},
		{"empty text block skipped", `[{"type":"input_text","text":""},{"type":"input_text","text":"a"}]`, "a"},
		{"unknown block type skipped", `[{"type":"input_file","file_id":"f"},{"type":"input_text","text":"a"}]`, "a"},
		{"empty list", `[]`, ""},
		{"null", `null`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := mustParse(t, execOutputRollout(tt.output))
			if len(r.ValidationErrors) != 0 {
				t.Fatalf("ValidationErrors = %+v, want none", r.ValidationErrors)
			}
			tc := callByID(t, r, "c1")
			if tc.Output != tt.want {
				t.Errorf("Output = %q, want %q", tc.Output, tt.want)
			}
			if tc.Status != "completed" {
				t.Errorf("Status = %q, want completed", tc.Status)
			}
		})
	}
}

// An output that is neither a string nor a list is recorded, and the call is
// left exactly as its tool-call line made it.
func TestParseRollout_UnknownOutputShapeIsRecordedAndCallUnchanged(t *testing.T) {
	for _, tt := range []struct{ name, output string }{
		{"object", `{"content":"x","success":true}`},
		{"number", `42`},
		{"list of non-objects", `["a"]`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := mustParse(t, execOutputRollout(tt.output))
			if len(r.ValidationErrors) != 1 {
				t.Fatalf("ValidationErrors = %+v, want 1", r.ValidationErrors)
			}
			ve := r.ValidationErrors[0]
			if ve.Line != 2 || ve.Type != "response_item" || !strings.HasPrefix(ve.Reason, "custom_tool_call_output decode: ") {
				t.Errorf("error = %+v, want Line 2 Type response_item custom_tool_call_output decode", ve)
			}
			tc := callByID(t, r, "c1")
			if tc.Output != "" || tc.Status != "completed" {
				t.Errorf("call = {Output:%q Status:%q}, want the untouched {\"\" completed}", tc.Output, tc.Status)
			}
		})
	}
}

// The "Script failed" verdict applies only to the code-mode tools that print it.
func TestParseRollout_ScriptFailedOnlyFailsExecAndWait(t *testing.T) {
	failed := `[{"type":"input_text","text":"Script failed\nWall time 0.0 seconds\nOutput:\n"}]`
	for _, tt := range []struct {
		name, callLine, outType, want string
	}{
		{"exec", `{"type":"custom_tool_call","status":"completed","call_id":"c1","name":"exec","input":"x"}`, "custom_tool_call_output", "failed"},
		{"wait", `{"type":"function_call","name":"wait","arguments":"{}","call_id":"c1"}`, "function_call_output", "failed"},
		{"other custom tool", `{"type":"custom_tool_call","status":"completed","call_id":"c1","name":"apply_patch","input":"x"}`, "custom_tool_call_output", "completed"},
		{"other function", `{"type":"function_call","name":"js","arguments":"{}","call_id":"c1"}`, "function_call_output", "completed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := mustParse(t, []byte(strings.Join([]string{
				`{"timestamp":"2026-11-25T19:48:00.000Z","type":"response_item","payload":` + tt.callLine + `}`,
				`{"timestamp":"2026-11-25T19:48:01.000Z","type":"response_item","payload":{"type":"` + tt.outType + `","call_id":"c1","output":` + failed + `}}`,
			}, "\n")))
			if got := callByID(t, r, "c1").Status; got != tt.want {
				t.Errorf("Status = %q, want %q", got, tt.want)
			}
		})
	}
}

// A header Codex doesn't print as a failure leaves the inline status alone.
func TestParseRollout_ExecWithoutFailedHeaderKeepsInlineStatus(t *testing.T) {
	for _, output := range []string{
		`[{"type":"input_text","text":"Script completed\nOutput:\n"}]`,
		`"aborted by user after 3s"`,
		`[{"type":"input_text","text":"output mentioning Script failed later"}]`,
	} {
		r := mustParse(t, execOutputRollout(output))
		if got := callByID(t, r, "c1").Status; got != "completed" {
			t.Errorf("output %s: Status = %q, want completed", output, got)
		}
	}
}

func TestParseRollout_OrphanStringOutputCarriesLineNumber(t *testing.T) {
	r := mustParse(t, []byte(strings.Join([]string{
		`{"timestamp":"2026-11-25T19:48:00.000Z","type":"response_item","payload":{"type":"reasoning"}}`,
		`{"timestamp":"2026-11-25T19:48:01.000Z","type":"response_item","payload":{"type":"function_call_output","call_id":"ghost","output":"late"}}`,
	}, "\n")))
	if len(r.ValidationErrors) != 1 {
		t.Fatalf("ValidationErrors = %+v, want 1", r.ValidationErrors)
	}
	ve := r.ValidationErrors[0]
	if ve.Line != 2 || ve.Type != "function_call_output" {
		t.Errorf("orphan error = %+v, want Line 2 Type function_call_output", ve)
	}
}

// Every typed payload that fails to decode is recorded with its line, its
// top-level type and the payload kind, and parsing continues (zt7k D3).
func TestParseRollout_TypedPayloadDecodeFailuresAreRecorded(t *testing.T) {
	for _, tt := range []struct {
		kind    string // the Reason prefix
		topType string
		payload string
	}{
		{"session_meta", "session_meta", `{"model":5}`},
		{"turn_context", "turn_context", `{"model":5}`},
		{"message", "response_item", `{"type":"message","role":5}`},
		{"function_call", "response_item", `{"type":"function_call","name":5}`},
		{"function_call_output", "response_item", `{"type":"function_call_output","call_id":5}`},
		{"custom_tool_call", "response_item", `{"type":"custom_tool_call","name":5}`},
		{"custom_tool_call_output", "response_item", `{"type":"custom_tool_call_output","call_id":5}`},
		{"web_search_call", "response_item", `{"type":"web_search_call","status":5}`},
		{"task_started", "event_msg", `{"type":"task_started","turn_id":5}`},
		{"task_complete", "event_msg", `{"type":"task_complete","turn_id":5}`},
		{"token_count", "event_msg", `{"type":"token_count","info":5}`},
		{"patch_apply_end", "event_msg", `{"type":"patch_apply_end","call_id":5}`},
		{"item_completed", "event_msg", `{"type":"item_completed","item":"nope"}`},
		{"compacted", "compacted", `{"replacement_history":5}`},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			r := mustParse(t, []byte(strings.Join([]string{
				`{"timestamp":"2026-11-25T19:48:00.000Z","type":"response_item","payload":{"type":"reasoning"}}`,
				`{"timestamp":"2026-11-25T19:48:01.000Z","type":"` + tt.topType + `","payload":` + tt.payload + `}`,
				`{"timestamp":"2026-11-25T19:48:02.000Z","type":"response_item","payload":{"type":"reasoning"}}`,
			}, "\n")))
			if len(r.ValidationErrors) != 1 {
				t.Fatalf("ValidationErrors = %+v, want 1", r.ValidationErrors)
			}
			ve := r.ValidationErrors[0]
			if ve.Line != 2 || ve.Type != tt.topType || !strings.HasPrefix(ve.Reason, tt.kind+" decode: ") {
				t.Errorf("error = %+v, want Line 2 Type %q Reason %q…", ve, tt.topType, tt.kind+" decode: ")
			}
			var reasoning int
			for _, turn := range r.Turns {
				reasoning += turn.ReasoningCount
			}
			if reasoning != 2 {
				t.Errorf("ReasoningCount = %d, want 2 (lines around the bad one still parse)", reasoning)
			}
		})
	}
}

// A compacted line that fails to decode still marks the compaction.
func TestParseRollout_MalformedCompactedStillCountsTheCompaction(t *testing.T) {
	r := mustParse(t, []byte(`{"timestamp":"2026-11-25T19:48:00.000Z","type":"compacted","payload":{"replacement_history":5}}`))
	if len(r.Compactions) != 1 || r.Compactions[0].ReplacementCount != 0 {
		t.Errorf("Compactions = %+v, want one with ReplacementCount 0", r.Compactions)
	}
}

// Shapes that decode fine but carry nothing usable stay silent: a missing
// item, and tool-specific strings inside outputs (spawn_agent arguments,
// spawn/wait_agent results), which are not rollout schema.
func TestParseRollout_ContentDecodeFailuresStaySilent(t *testing.T) {
	r := mustParse(t, []byte(strings.Join([]string{
		`{"timestamp":"2026-11-25T19:48:00.000Z","type":"event_msg","payload":{"type":"item_completed","item":null}}`,
		`{"timestamp":"2026-11-25T19:48:01.000Z","type":"response_item","payload":{"type":"function_call","name":"spawn_agent","arguments":"not json","call_id":"s1"}}`,
		`{"timestamp":"2026-11-25T19:48:02.000Z","type":"response_item","payload":{"type":"function_call_output","call_id":"s1","output":"not json"}}`,
		`{"timestamp":"2026-11-25T19:48:03.000Z","type":"response_item","payload":{"type":"function_call","name":"wait_agent","arguments":"{}","call_id":"w1"}}`,
		`{"timestamp":"2026-11-25T19:48:04.000Z","type":"response_item","payload":{"type":"function_call_output","call_id":"w1","output":"not json"}}`,
	}, "\n")))
	if len(r.ValidationErrors) != 0 {
		t.Errorf("ValidationErrors = %+v, want none", r.ValidationErrors)
	}
}

// A spawn/wait_agent output in list shape decodes to its text, so the existing
// JSON-in-string handling still applies.
func TestParseRollout_ListShapedSpawnOutputIsRouted(t *testing.T) {
	r := mustParse(t, []byte(strings.Join([]string{
		`{"timestamp":"2026-11-25T19:48:00.000Z","type":"response_item","payload":{"type":"function_call","name":"spawn_agent","arguments":"{}","call_id":"s1"}}`,
		`{"timestamp":"2026-11-25T19:48:01.000Z","type":"response_item","payload":{"type":"function_call_output","call_id":"s1","output":[{"type":"input_text","text":"{\"agent_id\":\"a1\",\"nickname\":\"Ada\"}"}]}}`,
	}, "\n")))
	if len(r.SubagentSpawns) != 1 || r.SubagentSpawns[0].ResultAgentID != "a1" {
		t.Errorf("SubagentSpawns = %+v, want agent a1", r.SubagentSpawns)
	}
}
