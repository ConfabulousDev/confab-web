package analytics_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// opencodeJSONL marshals messages into OpenCode's one-message-per-line JSONL.
func opencodeJSONL(t *testing.T, msgs ...analytics.OpenCodeMessage) []byte {
	t.Helper()
	var b strings.Builder
	for _, m := range msgs {
		line, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("marshal opencode message: %v", err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func opencodeTextMsg(id, role, text string, createdMs int64) analytics.OpenCodeMessage {
	m := analytics.OpenCodeMessage{
		Info: analytics.OpenCodeMessageInfo{
			ID: id, SessionID: "ses_1", Role: role,
			Time: analytics.OpenCodeTime{Created: createdMs},
		},
		Parts: []analytics.OpenCodePart{{ID: id + "-p", Type: "text", Text: text}},
	}
	if role == "assistant" {
		finish := "stop"
		m.Info.Finish = &finish
		m.Info.ProviderID = "anthropic"
		m.Info.ModelID = "claude-sonnet-4-20250514"
	}
	return m
}

// TestOpenCodeProviderParse_MainAndSubagent drives the production OpenCode
// Parse path end to end against Postgres + MinIO: the sync_files listing
// (first transcript row is main, agent rows are subagents), the main download,
// and lazy subagent materialization. Tokens and search text merge across both
// files; the conversation card stays main-only; a malformed subagent line is
// counted, not fatal.
func TestOpenCodeProviderParse_MainAndSubagent(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "opencode-parse@test.com", "OpenCode User")
	const externalID = "ext-opencode-parse"
	sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, externalID, models.ProviderOpencode)

	userMsg := opencodeTextMsg("m1", "user", "hello from main", 1000)
	mainAsst := opencodeTextMsg("m2", "assistant", "main answer", 2000)
	mainAsst.Info.Tokens = analytics.OpenCodeTokens{Input: 1000, Output: 500}
	subAsst := opencodeTextMsg("s1", "assistant", "zebra subagent finding", 1500)
	subAsst.Info.Tokens = analytics.OpenCodeTokens{Input: 200, Output: 100}

	mainRaw := opencodeJSONL(t, userMsg, mainAsst)
	subRaw := append(opencodeJSONL(t, subAsst), []byte("not json\n")...)

	testutil.UploadTestTranscript(t, env, user.ID, models.ProviderOpencode, externalID, "main.jsonl", mainRaw)
	testutil.UploadTestTranscript(t, env, user.ID, models.ProviderOpencode, externalID, "sub.jsonl", subRaw)
	testutil.CreateTestSyncFile(t, env, sessionID, "main.jsonl", "transcript", 2)
	testutil.CreateTestSyncFile(t, env, sessionID, "sub.jsonl", "agent", 2)

	p, err := analytics.ProviderFor(models.ProviderOpencode)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rollout, err := p.Parse(ctx, analytics.ParseInput{
		DB:         env.DB.Conn(),
		Store:      env.Storage,
		SessionID:  sessionID,
		UserID:     user.ID,
		Provider:   models.ProviderOpencode,
		ExternalID: externalID,
	})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if rollout == nil {
		t.Fatal("Parse returned nil rollout for a session with a transcript")
	}

	result := p.ComputeCards(ctx, rollout)
	if result.InputTokens != 1200 || result.OutputTokens != 600 {
		t.Errorf("tokens = %d in / %d out, want 1200 / 600 (main + subagent)", result.InputTokens, result.OutputTokens)
	}
	if result.AssistantMessages != 2 {
		t.Errorf("AssistantMessages = %d, want 2 (main + subagent)", result.AssistantMessages)
	}
	if result.UserTurns != 1 || result.AssistantTurns != 1 {
		t.Errorf("turns = %d user / %d assistant, want 1 / 1 (main only)", result.UserTurns, result.AssistantTurns)
	}
	if result.ValidationErrorCount != 1 {
		t.Errorf("ValidationErrorCount = %d, want 1 (the malformed subagent line)", result.ValidationErrorCount)
	}

	text := p.SearchText(ctx, rollout)
	if !strings.Contains(text, "hello from main") || !strings.Contains(text, "zebra subagent finding") {
		t.Errorf("search text missing main or subagent content:\n%s", text)
	}
}

// TestOpenCodeProviderParse_NoTranscriptRow: a session whose only sync file is
// an agent file has no main thread yet, so Parse returns a nil rollout.
func TestOpenCodeProviderParse_NoTranscriptRow(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "opencode-empty@test.com", "OpenCode User")
	const externalID = "ext-opencode-empty"
	sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, externalID, models.ProviderOpencode)
	testutil.CreateTestSyncFile(t, env, sessionID, "sub.jsonl", "agent", 1)

	p, err := analytics.ProviderFor(models.ProviderOpencode)
	if err != nil {
		t.Fatal(err)
	}
	rollout, err := p.Parse(context.Background(), analytics.ParseInput{
		DB:         env.DB.Conn(),
		Store:      env.Storage,
		SessionID:  sessionID,
		UserID:     user.ID,
		Provider:   models.ProviderOpencode,
		ExternalID: externalID,
	})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if rollout != nil {
		t.Errorf("Parse = %#v, want nil rollout when no transcript row exists", rollout)
	}
}
