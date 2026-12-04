package api

import (
	"testing"
	"time"
)

// TestExtractTimestampFromLine pins the helper's schema-agnostic behavior.
// Both Claude Code transcript lines and Codex rollout lines carry a top-level
// ISO-8601 "timestamp" field; the helper must parse either without provider
// knowledge. CF-355: regression guard so a future "tighten with a type check"
// refactor cannot silently break Codex last-message-at tracking.
func TestExtractTimestampFromLine(t *testing.T) {
	// want is RFC3339Nano; empty string means "expect nil".
	tests := []struct {
		name string
		line string
		want string
	}{
		{
			name: "claude code transcript line",
			line: `{"type":"assistant","timestamp":"2025-01-15T11:30:00.000Z","message":{"role":"assistant","content":"hi"}}`,
			want: "2025-01-15T11:30:00.000Z",
		},
		{
			name: "codex session_meta line",
			line: `{"timestamp":"2026-05-13T01:00:00.000Z","type":"session_meta","payload":{"id":"abc","cwd":"/p"}}`,
			want: "2026-05-13T01:00:00.000Z",
		},
		{
			name: "codex response_item line",
			line: `{"timestamp":"2026-05-13T01:00:00.300Z","type":"response_item","payload":{"type":"message","role":"developer","content":[]}}`,
			want: "2026-05-13T01:00:00.300Z",
		},
		{
			name: "missing timestamp field",
			line: `{"type":"summary","summary":"hello"}`,
		},
		{
			name: "empty timestamp value",
			line: `{"type":"user","timestamp":""}`,
		},
		{
			name: "malformed timestamp value",
			line: `{"type":"user","timestamp":"not-a-date"}`,
		},
		{
			name: "malformed json",
			line: `{"timestamp":"2026-05-13T01:00:00.000Z","type":`,
		},
		{
			// A valid ISO-8601 timestamp far in the future must be dropped: an
			// out-of-range value would otherwise sort the session to the top of
			// every most-recent ordering (sessions.last_message_at abuse).
			name: "absurd future timestamp rejected",
			line: `{"type":"assistant","timestamp":"9999-01-01T00:00:00.000Z"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractTimestampFromLine(tt.line)
			if tt.want == "" {
				if got != nil {
					t.Errorf("extractTimestampFromLine() = %v, want nil", got)
				}
				return
			}
			want, err := time.Parse(time.RFC3339Nano, tt.want)
			if err != nil {
				t.Fatalf("test fixture: bad RFC3339Nano %q: %v", tt.want, err)
			}
			if got == nil {
				t.Fatalf("extractTimestampFromLine() = nil, want %v", want)
			}
			if !got.Equal(want) {
				t.Errorf("extractTimestampFromLine() = %v, want %v", got, want)
			}
		})
	}
}

func TestExtractOpenCodeTimestampFromLine(t *testing.T) {
	// wantMs is the expected epoch-millisecond value; 0 means "expect nil".
	tests := []struct {
		name   string
		line   string
		wantMs int64
	}{
		{
			name:   "opencode assistant message",
			line:   `{"info":{"id":"msg_01","role":"assistant","time":{"created":1717689600000,"completed":1717689605000}},"parts":[]}`,
			wantMs: 1717689600000,
		},
		{
			name:   "opencode user message (created only)",
			line:   `{"info":{"id":"msg_00","role":"user","time":{"created":1717689500000}},"parts":[]}`,
			wantMs: 1717689500000,
		},
		{
			name: "no created field",
			line: `{"info":{"id":"msg_01","role":"assistant","time":{}},"parts":[]}`,
		},
		{
			name: "zero created value",
			line: `{"info":{"time":{"created":0}}}`,
		},
		{
			name: "absurd future epoch rejected",
			line: `{"info":{"time":{"created":999999999999999999}}}`,
		},
		{
			name: "claude-shaped line has no info.time.created",
			line: `{"type":"assistant","timestamp":"2025-01-15T11:30:00.000Z"}`,
		},
		{
			name: "malformed json",
			line: `{"info":{"time":{"created":1717689600000`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractOpenCodeTimestampFromLine(tt.line)
			if tt.wantMs == 0 {
				if got != nil {
					t.Errorf("extractOpenCodeTimestampFromLine() = %v, want nil", got)
				}
				return
			}
			want := time.UnixMilli(tt.wantMs).UTC()
			if got == nil {
				t.Fatalf("extractOpenCodeTimestampFromLine() = nil, want %v", want)
			}
			if !got.Equal(want) {
				t.Errorf("extractOpenCodeTimestampFromLine() = %v, want %v", got, want)
			}
		})
	}
}

// TestScaledDownloadTimeout pins the per-chunk storage download budget shared
// by sync/file and files/download: StorageTimeout plus 500ms per chunk, capped
// at 5 minutes (#103, krhy).
func TestScaledDownloadTimeout(t *testing.T) {
	tests := []struct {
		name    string
		nChunks int
		want    time.Duration
	}{
		{"zero chunks gets the base storage timeout", 0, StorageTimeout},
		{"one chunk adds 500ms", 1, StorageTimeout + 500*time.Millisecond},
		{"ten chunks add 5s", 10, StorageTimeout + 5*time.Second},
		{"just under the cap", 539, StorageTimeout + 539*500*time.Millisecond},
		{"exactly at the cap", 540, 5 * time.Minute},
		{"thousands of chunks are capped at 5 minutes", 1000, 5 * time.Minute},
		{"huge chunk counts stay capped", 1 << 30, 5 * time.Minute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scaledDownloadTimeout(tt.nChunks); got != tt.want {
				t.Errorf("scaledDownloadTimeout(%d) = %v, want %v", tt.nChunks, got, tt.want)
			}
		})
	}
}
