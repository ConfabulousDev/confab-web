package analytics_test

import (
	"context"
	"slices"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// claudeUserLine is one valid Claude Code user line whose uuid identifies the
// transcript it came from.
func claudeUserLine(uuid string) []byte {
	return []byte(`{"type":"user","message":{"role":"user","content":"hello"},"uuid":"` + uuid +
		`","timestamp":"2024-01-01T00:00:01Z","parentUuid":null,"isSidechain":false,"userType":"external","cwd":"/test","sessionId":"test","version":"1.0"}` + "\n")
}

// TestDownloadClaudeMainAndListAgents_OrdersAgentsByID: the Claude sync_files
// listing is in insertion (id) order regardless of file names or of updates
// that move a row's tuple, and the first-inserted transcript row is the main
// file. Which agents fall inside the 500-agent cap depends on this order.
func TestDownloadClaudeMainAndListAgents_OrdersAgentsByID(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "claude-order@test.com", "Claude User")
	const externalID = "ext-claude-order"
	sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, externalID, models.ProviderClaudeCode)

	testutil.UploadTestTranscript(t, env, user.ID, models.ProviderClaudeCode, externalID, "main-0.jsonl", claudeUserLine("first-transcript"))
	testutil.UploadTestTranscript(t, env, user.ID, models.ProviderClaudeCode, externalID, "main-1.jsonl", claudeUserLine("second-transcript"))

	// Ids ascend in insertion order; agent names deliberately do not.
	testutil.CreateTestSyncFile(t, env, sessionID, "main-0.jsonl", "transcript", 1)
	testutil.CreateTestSyncFile(t, env, sessionID, "agent-c.jsonl", "agent", 1)
	testutil.CreateTestSyncFile(t, env, sessionID, "agent-a.jsonl", "agent", 1)
	testutil.CreateTestSyncFile(t, env, sessionID, "agent-b.jsonl", "agent", 1)
	testutil.CreateTestSyncFile(t, env, sessionID, "main-1.jsonl", "transcript", 1)
	// A later sync of the first agent writes a new tuple version, moving it to
	// the end of the heap; its id (and so its position) must not change.
	testutil.CreateTestSyncFile(t, env, sessionID, "agent-c.jsonl", "agent", 7)

	main, agents, err := analytics.ClaudeMainAndAgentFiles(context.Background(), analytics.ParseInput{
		DB:         env.DB.Conn(),
		Store:      env.Storage,
		SessionID:  sessionID,
		UserID:     user.ID,
		Provider:   models.ProviderClaudeCode,
		ExternalID: externalID,
	})
	if err != nil {
		t.Fatalf("ClaudeMainAndAgentFiles: %v", err)
	}

	wantAgents := []string{"agent-c.jsonl", "agent-a.jsonl", "agent-b.jsonl"}
	if !slices.Equal(agents, wantAgents) {
		t.Errorf("agent order = %v, want %v (insertion/id order)", agents, wantAgents)
	}

	if main == nil || len(main.Lines) == 0 {
		t.Fatalf("main transcript = %+v, want the parsed first transcript", main)
	}
	if got := main.Lines[0].UUID; got != "first-transcript" {
		t.Errorf("main transcript line uuid = %q, want %q (the first-inserted transcript row wins)", got, "first-transcript")
	}
}
