package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/validation"
)

// providerIntake returns the registered provider's intake declaration.
func providerIntake(t *testing.T, provider string) analytics.IntakeSpec {
	t.Helper()
	sp, err := analytics.ProviderFor(provider)
	if err != nil {
		t.Fatalf("ProviderFor(%q): %v", provider, err)
	}
	return sp.Intake()
}

func validChunkRequest() *SyncChunkRequest {
	return &SyncChunkRequest{
		SessionID: "sess-1",
		FileName:  "transcript.jsonl",
		FileType:  "transcript",
		FirstLine: 1,
		Lines:     []string{`{"type":"user"}`},
	}
}

// TestValidateSyncChunk pins the request-shape 400s the chunk handler returns
// before touching the DB. The error text is the response body, so it is part
// of the contract.
func TestValidateSyncChunk(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(r *SyncChunkRequest)
		wantErr string // "" = valid
	}{
		{name: "valid minimal request", mutate: func(*SyncChunkRequest) {}},
		{name: "missing session_id", mutate: func(r *SyncChunkRequest) { r.SessionID = "" }, wantErr: "session_id is required"},
		{name: "missing file_name", mutate: func(r *SyncChunkRequest) { r.FileName = "" }, wantErr: "file_name is required"},
		{name: "missing file_type", mutate: func(r *SyncChunkRequest) { r.FileType = "" }, wantErr: "file_type is required"},
		{name: "todo file type rejected", mutate: func(r *SyncChunkRequest) { r.FileType = "todo" }, wantErr: "todo file sync is no longer supported"},
		{name: "first_line zero", mutate: func(r *SyncChunkRequest) { r.FirstLine = 0 }, wantErr: "first_line must be >= 1"},
		{name: "first_line negative", mutate: func(r *SyncChunkRequest) { r.FirstLine = -3 }, wantErr: "first_line must be >= 1"},
		{name: "empty lines", mutate: func(r *SyncChunkRequest) { r.Lines = nil }, wantErr: "lines array cannot be empty"},
		{
			name:    "file_name over the limit",
			mutate:  func(r *SyncChunkRequest) { r.FileName = strings.Repeat("f", validation.MaxSyncFileNameLength+1) },
			wantErr: "file_name",
		},
		{
			name: "summary over the limit",
			mutate: func(r *SyncChunkRequest) {
				r.Metadata = &SyncChunkMetadata{Summary: new(strings.Repeat("s", validation.MaxSummaryLength+1))}
			},
			wantErr: "summary",
		},
		{
			name: "first_user_message over the limit",
			mutate: func(r *SyncChunkRequest) {
				r.Metadata = &SyncChunkMetadata{FirstUserMessage: new(strings.Repeat("m", validation.MaxFirstUserMessageLength+1))}
			},
			wantErr: "first_user_message",
		},
		{
			name: "codex_rollout missing thread_uuid",
			mutate: func(r *SyncChunkRequest) {
				r.Metadata = &SyncChunkMetadata{CodexRollout: &SyncCodexRolloutMetadata{RolloutPath: "/r.jsonl"}}
			},
			wantErr: "thread_uuid",
		},
		{
			// The request struct converts field-for-field into
			// validation.CodexRolloutMetadata; the last field and the
			// pointer field must both reach the validator.
			name: "codex_rollout agent_nickname over the byte limit",
			mutate: func(r *SyncChunkRequest) {
				r.Metadata = &SyncChunkMetadata{CodexRollout: &SyncCodexRolloutMetadata{
					ThreadUUID:    "11111111-1111-1111-1111-111111111111",
					RolloutPath:   "/r.jsonl",
					AgentNickname: strings.Repeat("n", validation.MaxCodexAgentNicknameLength+1),
				}}
			},
			wantErr: "agent_nickname exceeds maximum length of 255 bytes",
		},
		{
			name: "codex_rollout parent equal to thread",
			mutate: func(r *SyncChunkRequest) {
				id := "11111111-1111-1111-1111-111111111111"
				r.Metadata = &SyncChunkMetadata{CodexRollout: &SyncCodexRolloutMetadata{
					ThreadUUID: id, ParentThreadUUID: &id, RolloutPath: "/r.jsonl",
				}}
			},
			wantErr: "parent_thread_uuid must not equal thread_uuid",
		},
		{
			name:   "empty cursor model is valid",
			mutate: func(r *SyncChunkRequest) { r.Metadata = &SyncChunkMetadata{Model: new("")} },
		},
		{
			name: "git_info remote without a name on a transcript chunk",
			mutate: func(r *SyncChunkRequest) {
				r.Metadata = &SyncChunkMetadata{GitInfo: json.RawMessage(`{"remotes":[{"fetch_url":"x"}]}`)}
			},
			wantErr: "git_info",
		},
		{
			// git_info is only read from transcript chunks, so its shape is
			// only validated there.
			name: "git_info remote without a name on an agent chunk is ignored",
			mutate: func(r *SyncChunkRequest) {
				r.FileType = "agent"
				r.Metadata = &SyncChunkMetadata{GitInfo: json.RawMessage(`{"remotes":[{"fetch_url":"x"}]}`)}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validChunkRequest()
			tt.mutate(req)
			err := validateSyncChunk(req)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validateSyncChunk() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("validateSyncChunk() = nil, want error containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("validateSyncChunk() = %q, want it to contain %q", err.Error(), tt.wantErr)
			}
		})
	}
}

const (
	claudeTSLine   = `{"type":"assistant","timestamp":"2025-01-15T11:30:00.000Z"}`
	openCodeTSLine = `{"info":{"id":"msg_01","role":"assistant","time":{"created":1717689600000}},"parts":[]}`
	prLinkLine     = `{"type":"pr-link","prNumber":44,"prUrl":"https://github.com/owner/repo/pull/44","prRepository":"owner/repo","sessionId":"abc"}`
	codexUserLine  = `{"timestamp":"2026-05-13T01:00:00.000Z","type":"event_msg","payload":{"type":"user_message","message":"  fix the bug  "}}`
)

// TestIntakeFor pins which per-line and chunk-level hooks each provider gets,
// and that the protocol gates (transcript file, first chunk, client-sent
// first message) switch the line hooks off.
func TestIntakeFor(t *testing.T) {
	type want struct {
		lineTimestamp, firstUserMessage, prLink, normalize bool
		acceptsCodexRollout, persistsModelSidecar          bool
	}
	tests := []struct {
		name     string
		provider string
		mutate   func(r *SyncChunkRequest)
		want     want
	}{
		{name: "claude-code transcript", provider: models.ProviderClaudeCode, want: want{lineTimestamp: true, prLink: true}},
		{name: "codex transcript chunk 1", provider: models.ProviderCodex, want: want{lineTimestamp: true, firstUserMessage: true, acceptsCodexRollout: true}},
		{name: "opencode transcript", provider: models.ProviderOpencode, want: want{lineTimestamp: true}},
		{name: "cursor transcript", provider: models.ProviderCursor, want: want{normalize: true, persistsModelSidecar: true}},
		{
			name: "codex later chunk derives nothing", provider: models.ProviderCodex,
			mutate: func(r *SyncChunkRequest) { r.FirstLine = 11 },
			want:   want{lineTimestamp: true, acceptsCodexRollout: true},
		},
		{
			name: "codex client-sent first message wins", provider: models.ProviderCodex,
			mutate: func(r *SyncChunkRequest) { r.Metadata = &SyncChunkMetadata{FirstUserMessage: new("hi")} },
			want:   want{lineTimestamp: true, acceptsCodexRollout: true},
		},
		{
			name: "codex agent file gets no line hooks", provider: models.ProviderCodex,
			mutate: func(r *SyncChunkRequest) { r.FileType = "agent" },
			want:   want{acceptsCodexRollout: true},
		},
		{
			name: "claude-code agent file gets no line hooks", provider: models.ProviderClaudeCode,
			mutate: func(r *SyncChunkRequest) { r.FileType = "agent" },
		},
		{
			name: "cursor agent file persists no model", provider: models.ProviderCursor,
			mutate: func(r *SyncChunkRequest) { r.FileType = "agent" },
			want:   want{normalize: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validChunkRequest()
			if tt.mutate != nil {
				tt.mutate(req)
			}
			got := intakeFor(providerIntake(t, tt.provider), req)
			check := func(field string, gotSet, wantSet bool) {
				if gotSet != wantSet {
					t.Errorf("%s set = %v, want %v", field, gotSet, wantSet)
				}
			}
			check("lineTimestamp", got.lineTimestamp != nil, tt.want.lineTimestamp)
			check("firstUserMessage", got.firstUserMessage != nil, tt.want.firstUserMessage)
			check("prLink", got.prLink != nil, tt.want.prLink)
			check("normalizeFirstUserMessage", got.normalizeFirstUserMessage != nil, tt.want.normalize)
			check("acceptsCodexRollout", got.acceptsCodexRollout, tt.want.acceptsCodexRollout)
			check("persistsModelSidecar", got.persistsModelSidecar, tt.want.persistsModelSidecar)
		})
	}

	// The OpenCode extractor reads info.time.created; the Claude/Codex one
	// reads a top-level ISO timestamp. Each must get the right one.
	t.Run("opencode reads info.time.created", func(t *testing.T) {
		ts := intakeFor(providerIntake(t, models.ProviderOpencode), validChunkRequest()).lineTimestamp
		if got := ts(openCodeTSLine); got == nil || got.UnixMilli() != 1717689600000 {
			t.Errorf("opencode lineTimestamp(info.time.created line) = %v, want 1717689600000ms", got)
		}
		if got := ts(claudeTSLine); got != nil {
			t.Errorf("opencode lineTimestamp(top-level timestamp line) = %v, want nil", got)
		}
	})
	t.Run("claude-code reads the top-level timestamp", func(t *testing.T) {
		ts := intakeFor(providerIntake(t, models.ProviderClaudeCode), validChunkRequest()).lineTimestamp
		if got := ts(claudeTSLine); got == nil {
			t.Error("claude-code lineTimestamp(top-level timestamp line) = nil, want a time")
		}
		if got := ts(openCodeTSLine); got != nil {
			t.Errorf("claude-code lineTimestamp(info.time.created line) = %v, want nil", got)
		}
	})
}

// TestScanChunkLines pins the single pass over a chunk's lines: content is
// always rebuilt, and each hook runs only when set.
func TestScanChunkLines(t *testing.T) {
	t.Run("content is every line plus a trailing newline, even with no hooks", func(t *testing.T) {
		scan := scanChunkLines(chunkIntake{}, []string{"a", claudeTSLine, prLinkLine})
		want := "a\n" + claudeTSLine + "\n" + prLinkLine + "\n"
		if string(scan.content) != want {
			t.Errorf("content = %q, want %q", scan.content, want)
		}
		if scan.latestTimestamp != nil || scan.derivedFirstUserMessage != "" || len(scan.prLinks) != 0 {
			t.Errorf("hookless scan produced derived data: %+v", scan)
		}
	})

	t.Run("latest timestamp is the maximum, not the last line", func(t *testing.T) {
		intake := intakeFor(providerIntake(t, models.ProviderClaudeCode), validChunkRequest())
		scan := scanChunkLines(intake, []string{
			`{"timestamp":"2025-01-15T11:00:00Z"}`,
			`{"timestamp":"2025-01-15T12:00:00Z"}`,
			`{"timestamp":"2025-01-15T11:30:00Z"}`,
			`{"type":"no-timestamp"}`,
		})
		want := time.Date(2025, 1, 15, 12, 0, 0, 0, time.UTC)
		if scan.latestTimestamp == nil || !scan.latestTimestamp.Equal(want) {
			t.Errorf("latestTimestamp = %v, want %v", scan.latestTimestamp, want)
		}
	})

	// clampFutureTimestamp guards sessions.last_message_at at the trust
	// boundary, whichever provider parser produced the time.
	t.Run("far-future line timestamps are dropped", func(t *testing.T) {
		for provider, line := range map[string]string{
			models.ProviderClaudeCode: `{"type":"assistant","timestamp":"9999-01-01T00:00:00.000Z"}`,
			models.ProviderOpencode:   `{"info":{"time":{"created":999999999999999999}}}`,
		} {
			scan := scanChunkLines(intakeFor(providerIntake(t, provider), validChunkRequest()), []string{line})
			if scan.latestTimestamp != nil {
				t.Errorf("%s: latestTimestamp = %v, want nil (far-future clamp)", provider, scan.latestTimestamp)
			}
		}
	})

	t.Run("pr links are deduplicated by owner/repo/ref", func(t *testing.T) {
		intake := intakeFor(providerIntake(t, models.ProviderClaudeCode), validChunkRequest())
		other := strings.ReplaceAll(prLinkLine, "44", "45")
		scan := scanChunkLines(intake, []string{prLinkLine, prLinkLine, other})
		if len(scan.prLinks) != 2 {
			t.Fatalf("prLinks = %d, want 2 (duplicate dropped)", len(scan.prLinks))
		}
		if scan.prLinks[0].Ref != "44" || scan.prLinks[1].Ref != "45" {
			t.Errorf("prLinks refs = %s,%s, want 44,45 in line order", scan.prLinks[0].Ref, scan.prLinks[1].Ref)
		}
	})

	t.Run("codex derives the first non-empty user message only", func(t *testing.T) {
		intake := intakeFor(providerIntake(t, models.ProviderCodex), validChunkRequest())
		second := strings.Replace(codexUserLine, "fix the bug", "second prompt", 1)
		scan := scanChunkLines(intake, []string{`{"type":"session_meta"}`, codexUserLine, second})
		if scan.derivedFirstUserMessage != "fix the bug" {
			t.Errorf("derivedFirstUserMessage = %q, want %q", scan.derivedFirstUserMessage, "fix the bug")
		}
	})

	t.Run("non-claude providers extract no pr links", func(t *testing.T) {
		for _, p := range []string{models.ProviderCodex, models.ProviderOpencode, models.ProviderCursor} {
			if scan := scanChunkLines(intakeFor(providerIntake(t, p), validChunkRequest()), []string{prLinkLine}); len(scan.prLinks) != 0 {
				t.Errorf("%s: prLinks = %d, want 0", p, len(scan.prLinks))
			}
		}
	})
}

// TestChunkMetadataUpdate pins how client metadata and the scan combine into
// the sync-state write.
func TestChunkMetadataUpdate(t *testing.T) {
	early := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	late := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	farFuture := time.Now().Add(72 * time.Hour)

	t.Run("cursor unwraps the user_query envelope", func(t *testing.T) {
		req := validChunkRequest()
		req.Metadata = &SyncChunkMetadata{FirstUserMessage: new("<user_query>\nhello\n</user_query>")}
		u := chunkMetadataUpdate(intakeFor(providerIntake(t, models.ProviderCursor), req), req, chunkScan{})
		if u.firstUserMessage == nil || *u.firstUserMessage != "hello" {
			t.Errorf("firstUserMessage = %v, want %q", u.firstUserMessage, "hello")
		}
	})

	t.Run("cursor drops an empty envelope rather than writing an empty title", func(t *testing.T) {
		req := validChunkRequest()
		req.Metadata = &SyncChunkMetadata{FirstUserMessage: new("<user_query></user_query>")}
		u := chunkMetadataUpdate(intakeFor(providerIntake(t, models.ProviderCursor), req), req, chunkScan{})
		if u.firstUserMessage != nil {
			t.Errorf("firstUserMessage = %q, want nil", *u.firstUserMessage)
		}
	})

	t.Run("other providers keep the client message verbatim", func(t *testing.T) {
		req := validChunkRequest()
		req.Metadata = &SyncChunkMetadata{FirstUserMessage: new("<user_query>hello</user_query>")}
		u := chunkMetadataUpdate(intakeFor(providerIntake(t, models.ProviderClaudeCode), req), req, chunkScan{})
		if u.firstUserMessage == nil || *u.firstUserMessage != "<user_query>hello</user_query>" {
			t.Errorf("firstUserMessage = %v, want verbatim", u.firstUserMessage)
		}
	})

	t.Run("derived first message is truncated to the column limit", func(t *testing.T) {
		req := validChunkRequest()
		long := strings.Repeat("x", validation.MaxFirstUserMessageLength+50)
		u := chunkMetadataUpdate(intakeFor(providerIntake(t, models.ProviderCodex), req), req, chunkScan{derivedFirstUserMessage: long})
		if u.firstUserMessage == nil || len(*u.firstUserMessage) != validation.MaxFirstUserMessageLength {
			t.Errorf("derived firstUserMessage not truncated to %d bytes", validation.MaxFirstUserMessageLength)
		}
	})

	t.Run("metadata latest_message_at only advances the scan's timestamp", func(t *testing.T) {
		req := validChunkRequest()
		req.Metadata = &SyncChunkMetadata{LatestMessageAt: &early}
		u := chunkMetadataUpdate(chunkIntake{}, req, chunkScan{latestTimestamp: &late})
		if u.latestTimestamp == nil || !u.latestTimestamp.Equal(late) {
			t.Errorf("latestTimestamp = %v, want the later scan value %v", u.latestTimestamp, late)
		}
		req.Metadata.LatestMessageAt = &late
		u = chunkMetadataUpdate(chunkIntake{}, req, chunkScan{latestTimestamp: &early})
		if u.latestTimestamp == nil || !u.latestTimestamp.Equal(late) {
			t.Errorf("latestTimestamp = %v, want the later metadata value %v", u.latestTimestamp, late)
		}
	})

	t.Run("far-future metadata timestamps are dropped", func(t *testing.T) {
		req := validChunkRequest()
		req.Metadata = &SyncChunkMetadata{LatestMessageAt: &farFuture, CreatedAt: &farFuture}
		u := chunkMetadataUpdate(chunkIntake{}, req, chunkScan{})
		if u.latestTimestamp != nil || u.createdAt != nil {
			t.Errorf("latestTimestamp = %v, createdAt = %v, want both nil", u.latestTimestamp, u.createdAt)
		}
	})

	t.Run("non-transcript chunks ignore metadata but keep the scan timestamp", func(t *testing.T) {
		req := validChunkRequest()
		req.FileType = "agent"
		req.Metadata = &SyncChunkMetadata{
			Summary: new("s"), FirstUserMessage: new("m"), GitInfo: json.RawMessage(`{}`),
			LatestMessageAt: &late, CreatedAt: &early,
		}
		u := chunkMetadataUpdate(chunkIntake{}, req, chunkScan{latestTimestamp: &early})
		if u.summary != nil || u.firstUserMessage != nil || u.gitInfo != nil || u.createdAt != nil {
			t.Errorf("agent chunk adopted metadata: %+v", u)
		}
		if u.latestTimestamp == nil || !u.latestTimestamp.Equal(early) {
			t.Errorf("latestTimestamp = %v, want scan value %v", u.latestTimestamp, early)
		}
	})
}
