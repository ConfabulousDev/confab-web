package analytics

import (
	"encoding/json"
	"testing"
)

// TestValidateCursorLine covers each schema rule of validateCursorLine: valid
// conversation rows and turn_ended markers pass; missing/invalid role, a
// missing message, a typeless block, and a nameless tool_use are reported by
// path; unknown marker and block types pass (forward-compat).
func TestValidateCursorLine(t *testing.T) {
	cases := []struct {
		name      string
		line      string
		wantPaths []string
	}{
		{"valid user text", `{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`, nil},
		{"valid assistant tool_use", `{"role":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"path":"a.go"}}]}}`, nil},
		{"turn_ended success", `{"type":"turn_ended","status":"success"}`, nil},
		{"turn_ended error", `{"type":"turn_ended","status":"error","error":"boom"}`, nil},
		{"turn_ended missing status", `{"type":"turn_ended"}`, []string{"status"}},
		{"turn_ended unknown status", `{"type":"turn_ended","status":"aborted"}`, []string{"status"}},
		{"unknown marker type accepted", `{"type":"future_marker"}`, nil},
		{"not an object", `[1,2]`, []string{""}},
		{"typed decode failure", `{"role":5,"message":{"content":[]}}`, []string{""}},
		{"missing role", `{"message":{"content":[]}}`, []string{"role"}},
		{"invalid role", `{"role":"system","message":{"content":[]}}`, []string{"role"}},
		{"missing message", `{"role":"user"}`, []string{"message"}},
		{"missing role and message", `{}`, []string{"role", "message"}},
		{"block missing type", `{"role":"assistant","message":{"content":[{"text":"x"}]}}`, []string{"message.content[0].type"}},
		{"tool_use missing name", `{"role":"assistant","message":{"content":[{"type":"text","text":"x"},{"type":"tool_use"}]}}`, []string{"message.content[1].name"}},
		{"unknown block type accepted", `{"role":"assistant","message":{"content":[{"type":"image"}]}}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := validateCursorLine(json.RawMessage(tc.line))
			if len(errs) != len(tc.wantPaths) {
				t.Fatalf("got %d errors %+v, want paths %q", len(errs), errs, tc.wantPaths)
			}
			for i, want := range tc.wantPaths {
				if errs[i].Path != want {
					t.Errorf("error[%d].Path = %q, want %q (%+v)", i, errs[i].Path, want, errs[i])
				}
			}
		})
	}
}
