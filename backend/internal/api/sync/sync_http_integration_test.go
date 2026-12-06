package sync_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ConfabulousDev/confab-web/internal/api"
	"github.com/ConfabulousDev/confab-web/internal/api/apitest"
	dbgithub "github.com/ConfabulousDev/confab-web/internal/db/github"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/storage"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
	"github.com/ConfabulousDev/confab-web/internal/validation"
)

// =============================================================================
// HTTP Integration Tests
//
// These tests run against a real HTTP server with the production router.
// They exercise the full middleware chain, including authentication
// (API key / session cookie).
// =============================================================================

// setupTestServerWithEnv brings up the standard sync test server via apitest.
func setupTestServerWithEnv(t *testing.T, env *testutil.TestEnvironment) *testutil.TestServer {
	t.Helper()
	return apitest.NewServer(t, env, apitest.Options{})
}

// =============================================================================
// POST /api/v1/sync/init - Initialize or resume sync session
// =============================================================================

func TestSyncInit_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("creates new session with valid API key", func(t *testing.T) {
		env.CleanDB(t)

		// Setup
		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Execute
		reqBody := api.SyncInitRequest{
			ExternalID:     "new-session-123",
			TranscriptPath: "/home/user/project/transcript.jsonl",
			Metadata:       &api.SyncInitMetadata{CWD: "/home/user/project"},
		}

		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		// Assert
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncInitResponse
		testutil.ParseJSON(t, resp, &result)

		if result.SessionID == "" {
			t.Error("expected non-empty session_id")
		}
		if result.Files == nil {
			t.Error("expected files map to be initialized")
		}
		if len(result.Files) != 0 {
			t.Errorf("expected 0 files for new session, got %d", len(result.Files))
		}

		// Verify database state
		var sessionCount int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM sessions WHERE external_id = $1 AND user_id = $2",
			"new-session-123", user.ID)
		if err := row.Scan(&sessionCount); err != nil {
			t.Fatalf("failed to query sessions: %v", err)
		}
		if sessionCount != 1 {
			t.Errorf("expected 1 session in database, got %d", sessionCount)
		}
	})

	t.Run("returns 401 without API key", func(t *testing.T) {
		env.CleanDB(t)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts) // No API key

		reqBody := api.SyncInitRequest{
			ExternalID:     "test-session",
			TranscriptPath: "/home/user/project/transcript.jsonl",
			Metadata:       &api.SyncInitMetadata{CWD: "/home/user/project"},
		}

		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusUnauthorized)
	})

	t.Run("returns 401 with invalid API key", func(t *testing.T) {
		env.CleanDB(t)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey("cfb_invalid_api_key_that_does_not_exist_1234")

		reqBody := api.SyncInitRequest{
			ExternalID:     "test-session",
			TranscriptPath: "/home/user/project/transcript.jsonl",
			Metadata:       &api.SyncInitMetadata{CWD: "/home/user/project"},
		}

		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusUnauthorized)
	})

	t.Run("returns 400 for missing external_id", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncInitRequest{
			ExternalID:     "", // Missing
			TranscriptPath: "/home/user/project/transcript.jsonl",
			Metadata:       &api.SyncInitMetadata{CWD: "/home/user/project"},
		}

		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusBadRequest)

		var result map[string]string
		testutil.ParseJSON(t, resp, &result)

		if !strings.Contains(result["error"], "external_id") {
			t.Errorf("expected error about external_id, got: %s", result["error"])
		}
	})

	t.Run("returns 400 for missing transcript_path", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncInitRequest{
			ExternalID:     "test-session",
			TranscriptPath: "", // Missing
			Metadata:       &api.SyncInitMetadata{CWD: "/home/user/project"},
		}

		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusBadRequest)

		var result map[string]string
		testutil.ParseJSON(t, resp, &result)

		if !strings.Contains(result["error"], "transcript_path") {
			t.Errorf("expected error about transcript_path, got: %s", result["error"])
		}
	})

	t.Run("resumes existing session", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		// Create existing session with synced files
		sessionID := testutil.CreateTestSession(t, env, user.ID, "existing-session-456")
		testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 150)
		testutil.CreateTestSyncFile(t, env, sessionID, "agent-abc123.jsonl", "agent", 50)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncInitRequest{
			ExternalID:     "existing-session-456",
			TranscriptPath: "/home/user/project/transcript.jsonl",
			Metadata:       &api.SyncInitMetadata{CWD: "/home/user/project"},
		}

		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncInitResponse
		testutil.ParseJSON(t, resp, &result)

		// Verify session ID is returned
		if result.SessionID != sessionID {
			t.Errorf("expected session_id %s, got %s", sessionID, result.SessionID)
		}

		// Verify sync state for both files
		if len(result.Files) != 2 {
			t.Errorf("expected 2 files in sync state, got %d", len(result.Files))
		}

		transcriptState, ok := result.Files["transcript.jsonl"]
		if !ok {
			t.Error("expected transcript.jsonl in files map")
		} else if transcriptState.LastSyncedLine != 150 {
			t.Errorf("expected last_synced_line 150 for transcript, got %d", transcriptState.LastSyncedLine)
		}
	})

	t.Run("isolates sessions between users", func(t *testing.T) {
		env.CleanDB(t)

		user1 := testutil.CreateTestUser(t, env, "user1@example.com", "User 1")
		user2 := testutil.CreateTestUser(t, env, "user2@example.com", "User 2")
		apiKey1 := testutil.CreateTestAPIKeyWithToken(t, env, user1.ID, "User1 Key")
		apiKey2 := testutil.CreateTestAPIKeyWithToken(t, env, user2.ID, "User2 Key")

		ts := setupTestServerWithEnv(t, env)

		reqBody := api.SyncInitRequest{
			ExternalID:     "shared-external-id",
			TranscriptPath: "/home/user/project/transcript.jsonl",
			Metadata:       &api.SyncInitMetadata{CWD: "/home/user/project"},
		}

		// User1 creates a session
		client1 := testutil.NewTestClient(t, ts).WithAPIKey(apiKey1.RawToken)
		resp1, err := client1.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp1, http.StatusOK)

		var result1 api.SyncInitResponse
		testutil.ParseJSON(t, resp1, &result1)

		// User2 creates a session with same external_id (should be different session)
		client2 := testutil.NewTestClient(t, ts).WithAPIKey(apiKey2.RawToken)
		resp2, err := client2.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp2, http.StatusOK)

		var result2 api.SyncInitResponse
		testutil.ParseJSON(t, resp2, &result2)

		// Session IDs should be different
		if result1.SessionID == result2.SessionID {
			t.Error("expected different session IDs for different users with same external_id")
		}
	})
}

// =============================================================================
// POST /api/v1/sync/chunk - Upload a chunk of lines
// =============================================================================

func TestSyncChunk_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("uploads first chunk successfully", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-session-chunk")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		lines := []string{
			`{"type":"user","message":"Hello"}`,
			`{"type":"assistant","message":"Hi there!"}`,
			`{"type":"user","message":"How are you?"}`,
		}

		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     lines,
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncChunkResponse
		testutil.ParseJSON(t, resp, &result)

		// Verify high-water mark updated
		if result.LastSyncedLine != 3 {
			t.Errorf("expected last_synced_line 3, got %d", result.LastSyncedLine)
		}

		// Verify sync_files table updated
		var lastSyncedLine int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT last_synced_line FROM sync_files WHERE session_id = $1 AND file_name = $2",
			sessionID, "transcript.jsonl")
		if err := row.Scan(&lastSyncedLine); err != nil {
			t.Fatalf("failed to query sync_files: %v", err)
		}
		if lastSyncedLine != 3 {
			t.Errorf("expected last_synced_line 3 in DB, got %d", lastSyncedLine)
		}
	})

	t.Run("returns 401 without API key", func(t *testing.T) {
		env.CleanDB(t)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts) // No API key

		reqBody := api.SyncChunkRequest{
			SessionID: "some-session-id",
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user"}`},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusUnauthorized)
	})

	t.Run("returns 403 for session owned by another user", func(t *testing.T) {
		env.CleanDB(t)

		user1 := testutil.CreateTestUser(t, env, "user1@example.com", "User 1")
		user2 := testutil.CreateTestUser(t, env, "user2@example.com", "User 2")
		apiKey2 := testutil.CreateTestAPIKeyWithToken(t, env, user2.ID, "User2 Key")

		// Session owned by user1
		sessionID := testutil.CreateTestSession(t, env, user1.ID, "user1-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey2.RawToken)

		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user"}`},
		}

		// User2 tries to upload to user1's session
		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusForbidden)
	})

	t.Run("rejects overlapping chunk", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-session-overlap")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user","message":"Hello"}`},
		}

		// First upload
		resp1, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp1.Body.Close()
		testutil.RequireStatus(t, resp1, http.StatusOK)

		// Try to re-upload same range - should be rejected as overlap
		resp2, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp2.Body.Close()

		testutil.RequireStatus(t, resp2, http.StatusBadRequest)

		var result map[string]string
		testutil.ParseJSON(t, resp2, &result)

		if !strings.Contains(result["error"], "first_line must be 2") {
			t.Errorf("expected error about first_line must be 2, got: %s", result["error"])
		}
	})

	t.Run("updates git_info from chunk metadata", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-session-gitinfo")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		gitInfo := json.RawMessage(`{"repo_url":"https://github.com/test/repo.git","branch":"feature-branch"}`)
		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user","message":"Hello"}`},
			Metadata: &api.SyncChunkMetadata{
				GitInfo: gitInfo,
			},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify git_info was stored in the session
		var storedGitInfo json.RawMessage
		row := env.DB.QueryRow(env.Ctx,
			"SELECT git_info FROM sessions WHERE id = $1",
			sessionID)
		if err := row.Scan(&storedGitInfo); err != nil {
			t.Fatalf("failed to query session git_info: %v", err)
		}

		var gitData map[string]string
		if err := json.Unmarshal(storedGitInfo, &gitData); err != nil {
			t.Fatalf("failed to parse stored git_info: %v", err)
		}

		if gitData["repo_url"] != "https://github.com/test/repo.git" {
			t.Errorf("expected repo_url 'https://github.com/test/repo.git', got %q", gitData["repo_url"])
		}
		if gitData["branch"] != "feature-branch" {
			t.Errorf("expected branch 'feature-branch', got %q", gitData["branch"])
		}
	})

	t.Run("updates git_info on subsequent chunks", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-session-gitinfo-update")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// First chunk with initial git_info
		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user","message":"Hello"}`},
			Metadata: &api.SyncChunkMetadata{
				GitInfo: json.RawMessage(`{"repo_url":"https://github.com/test/repo.git","branch":"main"}`),
			},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		// Second chunk with updated branch (simulating branch switch)
		reqBody = api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 2,
			Lines:     []string{`{"type":"assistant","message":"Hi!"}`},
			Metadata: &api.SyncChunkMetadata{
				GitInfo: json.RawMessage(`{"repo_url":"https://github.com/test/repo.git","branch":"feature-new"}`),
			},
		}

		resp, err = client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify git_info reflects the latest update
		var storedGitInfo json.RawMessage
		row := env.DB.QueryRow(env.Ctx,
			"SELECT git_info FROM sessions WHERE id = $1",
			sessionID)
		if err := row.Scan(&storedGitInfo); err != nil {
			t.Fatalf("failed to query session git_info: %v", err)
		}

		var gitData map[string]string
		if err := json.Unmarshal(storedGitInfo, &gitData); err != nil {
			t.Fatalf("failed to parse stored git_info: %v", err)
		}

		if gitData["branch"] != "feature-new" {
			t.Errorf("expected branch 'feature-new' after update, got %q", gitData["branch"])
		}
	})

	t.Run("does not update git_info for agent files", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-session-agent-no-git")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// First set git_info via transcript
		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user","message":"Hello"}`},
			Metadata: &api.SyncChunkMetadata{
				GitInfo: json.RawMessage(`{"repo_url":"https://github.com/test/repo.git","branch":"main"}`),
			},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		// Upload agent file chunk with different git_info (should be ignored)
		agentReq := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "agent-abc123.jsonl",
			FileType:  "agent",
			FirstLine: 1,
			Lines:     []string{`{"type":"tool_use"}`},
			Metadata: &api.SyncChunkMetadata{
				GitInfo: json.RawMessage(`{"repo_url":"https://github.com/test/repo.git","branch":"should-be-ignored"}`),
			},
		}

		resp, err = client.Post("/api/v1/sync/chunk", agentReq)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify git_info still has original branch (agent metadata was ignored)
		var storedGitInfo json.RawMessage
		row := env.DB.QueryRow(env.Ctx,
			"SELECT git_info FROM sessions WHERE id = $1",
			sessionID)
		if err := row.Scan(&storedGitInfo); err != nil {
			t.Fatalf("failed to query session git_info: %v", err)
		}

		var gitData map[string]string
		if err := json.Unmarshal(storedGitInfo, &gitData); err != nil {
			t.Fatalf("failed to parse stored git_info: %v", err)
		}

		if gitData["branch"] != "main" {
			t.Errorf("expected branch 'main' (agent metadata should be ignored), got %q", gitData["branch"])
		}
	})
}

// =============================================================================
// Health check endpoint
// =============================================================================

func TestHealth_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	ts := setupTestServerWithEnv(t, env)
	client := testutil.NewTestClient(t, ts)

	resp, err := client.Get("/health")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()

	testutil.RequireStatus(t, resp, http.StatusOK)

	var result map[string]string
	testutil.ParseJSON(t, resp, &result)

	if result["status"] != "ok" {
		t.Errorf("expected status 'ok', got %q", result["status"])
	}
}

// =============================================================================
// POST /api/v1/sync/init - Metadata Nesting Tests (backward compatibility)
// =============================================================================

func TestSyncInit_MetadataNesting_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("new format: reads cwd and git_info from metadata", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Use map to send new nested format
		reqBody := map[string]any{
			"external_id":     "new-format-session",
			"transcript_path": "/home/user/project/transcript.jsonl",
			"metadata": map[string]any{
				"cwd":      "/home/user/new-format-project",
				"git_info": map[string]string{"branch": "main", "repo_url": "https://github.com/test/repo.git"},
			},
		}

		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncInitResponse
		testutil.ParseJSON(t, resp, &result)

		if result.SessionID == "" {
			t.Error("expected non-empty session_id")
		}

		// Verify cwd and git_info were stored correctly
		var storedCWD string
		var storedGitInfo json.RawMessage
		row := env.DB.QueryRow(env.Ctx,
			"SELECT cwd, git_info FROM sessions WHERE id = $1",
			result.SessionID)
		if err := row.Scan(&storedCWD, &storedGitInfo); err != nil {
			t.Fatalf("failed to query session: %v", err)
		}

		if storedCWD != "/home/user/new-format-project" {
			t.Errorf("expected cwd '/home/user/new-format-project', got %q", storedCWD)
		}

		var gitData map[string]string
		if err := json.Unmarshal(storedGitInfo, &gitData); err != nil {
			t.Fatalf("failed to parse stored git_info: %v", err)
		}
		if gitData["branch"] != "main" {
			t.Errorf("expected branch 'main', got %q", gitData["branch"])
		}
	})

	t.Run("old format: reads cwd and git_info from top-level (backward compat)", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Use the old struct format (top-level cwd and git_info)
		reqBody := api.SyncInitRequest{
			ExternalID:     "old-format-session",
			TranscriptPath: "/home/user/project/transcript.jsonl",
			//lint:ignore SA1019 deliberately exercises the deprecated top-level fields
			CWD: "/home/user/old-format-project",
			//lint:ignore SA1019 deliberately exercises the deprecated top-level fields
			GitInfo: json.RawMessage(`{"branch":"feature","repo_url":"https://github.com/test/old.git"}`),
		}

		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncInitResponse
		testutil.ParseJSON(t, resp, &result)

		// Verify cwd and git_info were stored correctly from top-level fields
		var storedCWD string
		var storedGitInfo json.RawMessage
		row := env.DB.QueryRow(env.Ctx,
			"SELECT cwd, git_info FROM sessions WHERE id = $1",
			result.SessionID)
		if err := row.Scan(&storedCWD, &storedGitInfo); err != nil {
			t.Fatalf("failed to query session: %v", err)
		}

		if storedCWD != "/home/user/old-format-project" {
			t.Errorf("expected cwd '/home/user/old-format-project', got %q", storedCWD)
		}

		var gitData map[string]string
		if err := json.Unmarshal(storedGitInfo, &gitData); err != nil {
			t.Fatalf("failed to parse stored git_info: %v", err)
		}
		if gitData["branch"] != "feature" {
			t.Errorf("expected branch 'feature', got %q", gitData["branch"])
		}
	})

	t.Run("mixed format: metadata takes precedence over top-level", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Send both top-level AND metadata - metadata should win
		reqBody := map[string]any{
			"external_id":     "mixed-format-session",
			"transcript_path": "/home/user/project/transcript.jsonl",
			"cwd":             "/home/user/top-level-cwd",         // Should be ignored
			"git_info":        map[string]string{"branch": "old"}, // Should be ignored
			"metadata": map[string]any{
				"cwd":      "/home/user/metadata-cwd",
				"git_info": map[string]string{"branch": "new"},
			},
		}

		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncInitResponse
		testutil.ParseJSON(t, resp, &result)

		// Verify metadata values took precedence
		var storedCWD string
		var storedGitInfo json.RawMessage
		row := env.DB.QueryRow(env.Ctx,
			"SELECT cwd, git_info FROM sessions WHERE id = $1",
			result.SessionID)
		if err := row.Scan(&storedCWD, &storedGitInfo); err != nil {
			t.Fatalf("failed to query session: %v", err)
		}

		if storedCWD != "/home/user/metadata-cwd" {
			t.Errorf("expected metadata cwd '/home/user/metadata-cwd', got %q", storedCWD)
		}

		var gitData map[string]string
		if err := json.Unmarshal(storedGitInfo, &gitData); err != nil {
			t.Fatalf("failed to parse stored git_info: %v", err)
		}
		if gitData["branch"] != "new" {
			t.Errorf("expected metadata branch 'new', got %q", gitData["branch"])
		}
	})

	t.Run("empty metadata object falls back to top-level", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Send top-level with empty metadata - should use top-level
		reqBody := map[string]any{
			"external_id":     "empty-metadata-session",
			"transcript_path": "/home/user/project/transcript.jsonl",
			"cwd":             "/home/user/fallback-cwd",
			"git_info":        map[string]string{"branch": "fallback"},
			"metadata":        map[string]any{}, // Empty metadata
		}

		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncInitResponse
		testutil.ParseJSON(t, resp, &result)

		// Verify top-level values were used as fallback
		var storedCWD string
		var storedGitInfo json.RawMessage
		row := env.DB.QueryRow(env.Ctx,
			"SELECT cwd, git_info FROM sessions WHERE id = $1",
			result.SessionID)
		if err := row.Scan(&storedCWD, &storedGitInfo); err != nil {
			t.Fatalf("failed to query session: %v", err)
		}

		if storedCWD != "/home/user/fallback-cwd" {
			t.Errorf("expected fallback cwd '/home/user/fallback-cwd', got %q", storedCWD)
		}

		var gitData map[string]string
		if err := json.Unmarshal(storedGitInfo, &gitData); err != nil {
			t.Fatalf("failed to parse stored git_info: %v", err)
		}
		if gitData["branch"] != "fallback" {
			t.Errorf("expected fallback branch 'fallback', got %q", gitData["branch"])
		}
	})

	t.Run("null metadata falls back to top-level", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Send top-level with null metadata
		reqBody := map[string]any{
			"external_id":     "null-metadata-session",
			"transcript_path": "/home/user/project/transcript.jsonl",
			"cwd":             "/home/user/null-fallback-cwd",
			"git_info":        map[string]string{"branch": "null-fallback"},
			"metadata":        nil,
		}

		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncInitResponse
		testutil.ParseJSON(t, resp, &result)

		// Verify top-level values were used as fallback
		var storedCWD string
		row := env.DB.QueryRow(env.Ctx,
			"SELECT cwd FROM sessions WHERE id = $1",
			result.SessionID)
		if err := row.Scan(&storedCWD); err != nil {
			t.Fatalf("failed to query session: %v", err)
		}

		if storedCWD != "/home/user/null-fallback-cwd" {
			t.Errorf("expected fallback cwd '/home/user/null-fallback-cwd', got %q", storedCWD)
		}
	})

	t.Run("cwd validation applies regardless of field location", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Create an extremely long cwd to trigger validation error
		longCWD := "/" + strings.Repeat("a", 9000) // Exceeds 8192 limit

		// Test with metadata.cwd
		reqBody := map[string]any{
			"external_id":     "cwd-validation-test",
			"transcript_path": "/home/user/project/transcript.jsonl",
			"metadata": map[string]any{
				"cwd": longCWD,
			},
		}

		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusBadRequest)

		var result map[string]string
		testutil.ParseJSON(t, resp, &result)

		if !strings.Contains(result["error"], "cwd") {
			t.Errorf("expected error about cwd, got: %s", result["error"])
		}
	})
}

// =============================================================================
// POST /api/v1/sync/chunk - Additional Edge Cases
// =============================================================================

func TestSyncChunk_EdgeCases_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("uploads subsequent chunk successfully", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-session-subsequent")

		// Simulate existing sync state (first 100 lines already synced)
		_, err := env.DB.Exec(env.Ctx,
			`INSERT INTO sync_files (session_id, file_name, file_type, last_synced_line)
			 VALUES ($1, 'transcript.jsonl', 'transcript', 100)`,
			sessionID)
		if err != nil {
			t.Fatalf("failed to insert sync file: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		lines := []string{
			`{"type":"user","message":"Line 101"}`,
			`{"type":"assistant","message":"Line 102"}`,
		}

		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 101,
			Lines:     lines,
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncChunkResponse
		testutil.ParseJSON(t, resp, &result)

		if result.LastSyncedLine != 102 {
			t.Errorf("expected last_synced_line 102, got %d", result.LastSyncedLine)
		}
	})

	t.Run("rejects chunk with gap (skipped lines)", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-session-gap")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload first chunk (lines 1-2)
		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines: []string{
				`{"type":"user","message":"Line 1"}`,
				`{"type":"assistant","message":"Line 2"}`,
			},
		}

		resp1, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp1.Body.Close()
		testutil.RequireStatus(t, resp1, http.StatusOK)

		// Try to upload chunk starting at line 5 (gap - should start at 3)
		reqBody.FirstLine = 5
		reqBody.Lines = []string{`{"type":"user","message":"Line 5"}`}

		resp2, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp2.Body.Close()

		testutil.RequireStatus(t, resp2, http.StatusBadRequest)

		var result map[string]string
		testutil.ParseJSON(t, resp2, &result)

		if !strings.Contains(result["error"], "first_line must be 3") {
			t.Errorf("expected error about first_line must be 3, got: %s", result["error"])
		}
	})

	t.Run("returns 400 for invalid first_line (must be >= 1)", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 0, // Invalid - must be >= 1
			Lines:     []string{`{"type":"user"}`},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusBadRequest)

		var result map[string]string
		testutil.ParseJSON(t, resp, &result)

		if !strings.Contains(result["error"], "first_line") {
			t.Errorf("expected error about first_line, got: %s", result["error"])
		}
	})

	t.Run("returns 400 for empty lines array", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{}, // Empty
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusBadRequest)

		var result map[string]string
		testutil.ParseJSON(t, resp, &result)

		if !strings.Contains(result["error"], "lines") {
			t.Errorf("expected error about lines, got: %s", result["error"])
		}
	})

	t.Run("returns 400 for missing session_id", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncChunkRequest{
			SessionID: "", // Missing
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user"}`},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusBadRequest)

		var result map[string]string
		testutil.ParseJSON(t, resp, &result)

		if !strings.Contains(result["error"], "session_id") {
			t.Errorf("expected error about session_id, got: %s", result["error"])
		}
	})

	t.Run("returns 404 for non-existent session", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncChunkRequest{
			SessionID: "00000000-0000-0000-0000-000000000000", // Non-existent
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user"}`},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("handles multiple files for same session", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "multi-file-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload transcript chunk
		transcriptReq := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user","message":"Hello"}`},
		}

		resp1, err := client.Post("/api/v1/sync/chunk", transcriptReq)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp1.Body.Close()
		testutil.RequireStatus(t, resp1, http.StatusOK)

		// Upload agent chunk (different file)
		agentReq := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "agent-123.jsonl",
			FileType:  "agent",
			FirstLine: 1,
			Lines:     []string{`{"agent":"task1"}`},
		}

		resp2, err := client.Post("/api/v1/sync/chunk", agentReq)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp2.Body.Close()

		testutil.RequireStatus(t, resp2, http.StatusOK)

		// Verify both files in sync_files table
		var fileCount int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM sync_files WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&fileCount); err != nil {
			t.Fatalf("failed to count sync files: %v", err)
		}
		if fileCount != 2 {
			t.Errorf("expected 2 sync files, got %d", fileCount)
		}
	})
}

// =============================================================================
// GET /api/v1/sessions/{id}/sync/file - Read synced file
// =============================================================================

func TestSyncFileRead_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("reads and concatenates multiple chunks in order", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "read-test-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload three chunks via HTTP
		chunks := []struct {
			firstLine int
			lines     []string
		}{
			{1, []string{`{"line":1}`, `{"line":2}`}},
			{3, []string{`{"line":3}`, `{"line":4}`, `{"line":5}`}},
			{6, []string{`{"line":6}`}},
		}

		for _, chunk := range chunks {
			reqBody := api.SyncChunkRequest{
				SessionID: sessionID,
				FileName:  "transcript.jsonl",
				FileType:  "transcript",
				FirstLine: chunk.firstLine,
				Lines:     chunk.lines,
			}

			resp, err := client.Post("/api/v1/sync/chunk", reqBody)
			if err != nil {
				t.Fatalf("request failed: %v", err)
			}
			resp.Body.Close()
		}

		// Read merged file via canonical endpoint
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Read body
		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		bodyStr := string(body[:n])

		// Verify all 6 lines are present
		expectedLines := []string{
			`{"line":1}`,
			`{"line":2}`,
			`{"line":3}`,
			`{"line":4}`,
			`{"line":5}`,
			`{"line":6}`,
		}

		for _, line := range expectedLines {
			if !strings.Contains(bodyStr, line) {
				t.Errorf("expected line %s in response", line)
			}
		}

		// Verify correct number of lines
		lines := strings.Split(strings.TrimSpace(bodyStr), "\n")
		if len(lines) != 6 {
			t.Errorf("expected 6 lines, got %d", len(lines))
		}
	})

	t.Run("public share viewer reads the owner's file without auth", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		sessionID := testutil.CreateTestSession(t, env, owner.ID, "shared-read-session")
		testutil.CreateTestShare(t, env, sessionID, true, nil, nil)
		testutil.UploadTestChunk(t, env, owner.ID, models.ProviderClaudeCode, "shared-read-session", "transcript.jsonl", 1, 2, []byte("{\"line\":1}\n{\"line\":2}\n"))
		testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 2)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts) // No auth

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("failed to read body: %v", err)
		}
		if got, want := string(body), "{\"line\":1}\n{\"line\":2}\n"; got != want {
			t.Errorf("public viewer must read the owner's chunks: body = %q, want %q", got, want)
		}
	})

	t.Run("returns 404 for non-existent file", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "no-file-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=nonexistent.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("returns 404 for session owned by another user", func(t *testing.T) {
		env.CleanDB(t)

		user1 := testutil.CreateTestUser(t, env, "user1@example.com", "User 1")
		user2 := testutil.CreateTestUser(t, env, "user2@example.com", "User 2")
		apiKey2 := testutil.CreateTestAPIKeyWithToken(t, env, user2.ID, "User2 Key")

		sessionID := testutil.CreateTestSession(t, env, user1.ID, "user1-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey2.RawToken)

		// User2 tries to read user1's file
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("returns 400 for missing file_name", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("merges overlapping chunks correctly", func(t *testing.T) {
		// This test simulates the scenario where:
		// 1. Client uploads chunk 1-5
		// 2. S3 write succeeds but DB update fails
		// 3. Client retries and uploads chunk 1-10
		// 4. Now S3 has two overlapping chunks
		// 5. Read should merge them, preferring the more complete chunk
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		externalID := "overlap-test-session"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		// Directly upload overlapping chunks to S3 (bypassing API validation)
		// This simulates the partial failure scenario
		// First chunk: lines 1-5 (the "failed" upload that wrote to S3 but didn't update DB)
		chunk1Data := []byte(`{"line":1,"chunk":"old"}
{"line":2,"chunk":"old"}
{"line":3,"chunk":"old"}
{"line":4,"chunk":"old"}
{"line":5,"chunk":"old"}
`)
		_, err := env.Storage.UploadChunk(env.Ctx, user.ID, models.ProviderClaudeCode, externalID, "transcript.jsonl", 1, 5, chunk1Data)
		if err != nil {
			t.Fatalf("failed to upload chunk 1: %v", err)
		}

		// Second chunk: lines 1-10 (the retry that succeeded)
		chunk2Data := []byte(`{"line":1,"chunk":"new"}
{"line":2,"chunk":"new"}
{"line":3,"chunk":"new"}
{"line":4,"chunk":"new"}
{"line":5,"chunk":"new"}
{"line":6,"chunk":"new"}
{"line":7,"chunk":"new"}
{"line":8,"chunk":"new"}
{"line":9,"chunk":"new"}
{"line":10,"chunk":"new"}
`)
		_, err = env.Storage.UploadChunk(env.Ctx, user.ID, models.ProviderClaudeCode, externalID, "transcript.jsonl", 1, 10, chunk2Data)
		if err != nil {
			t.Fatalf("failed to upload chunk 2: %v", err)
		}

		// Update sync state in DB (as if the second upload succeeded)
		_, err = env.DB.Exec(env.Ctx,
			`INSERT INTO sync_files (session_id, file_name, file_type, last_synced_line)
			 VALUES ($1, 'transcript.jsonl', 'transcript', 10)`,
			sessionID)
		if err != nil {
			t.Fatalf("failed to insert sync file: %v", err)
		}

		// Read merged file via HTTP
		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Read body
		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		bodyStr := strings.TrimSpace(string(body[:n]))
		lines := strings.Split(bodyStr, "\n")

		if len(lines) != 10 {
			t.Errorf("expected 10 lines, got %d: %v", len(lines), lines)
		}

		// All lines should come from the "new" chunk (extends further)
		for i, line := range lines {
			if !strings.Contains(line, `"chunk":"new"`) {
				t.Errorf("line %d should be from 'new' chunk, got: %s", i+1, line)
			}
		}
	})

	t.Run("merges partially overlapping chunks correctly", func(t *testing.T) {
		// Scenario: chunk 1-5, then chunk 3-10 (partial overlap on 3-5)
		// Should take lines 1-2 from first, lines 3-10 from second
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		externalID := "partial-overlap-session"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		// First chunk: lines 1-5
		chunk1Data := []byte(`{"line":1,"source":"A"}
{"line":2,"source":"A"}
{"line":3,"source":"A"}
{"line":4,"source":"A"}
{"line":5,"source":"A"}
`)
		_, err := env.Storage.UploadChunk(env.Ctx, user.ID, models.ProviderClaudeCode, externalID, "transcript.jsonl", 1, 5, chunk1Data)
		if err != nil {
			t.Fatalf("failed to upload chunk 1: %v", err)
		}

		// Second chunk: lines 3-10 (overlaps on 3-5, extends to 10)
		chunk2Data := []byte(`{"line":3,"source":"B"}
{"line":4,"source":"B"}
{"line":5,"source":"B"}
{"line":6,"source":"B"}
{"line":7,"source":"B"}
{"line":8,"source":"B"}
{"line":9,"source":"B"}
{"line":10,"source":"B"}
`)
		_, err = env.Storage.UploadChunk(env.Ctx, user.ID, models.ProviderClaudeCode, externalID, "transcript.jsonl", 3, 10, chunk2Data)
		if err != nil {
			t.Fatalf("failed to upload chunk 2: %v", err)
		}

		// Update sync state
		_, err = env.DB.Exec(env.Ctx,
			`INSERT INTO sync_files (session_id, file_name, file_type, last_synced_line)
			 VALUES ($1, 'transcript.jsonl', 'transcript', 10)`,
			sessionID)
		if err != nil {
			t.Fatalf("failed to insert sync file: %v", err)
		}

		// Read merged file via HTTP
		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		bodyStr := strings.TrimSpace(string(body[:n]))
		lines := strings.Split(bodyStr, "\n")

		if len(lines) != 10 {
			t.Errorf("expected 10 lines, got %d", len(lines))
		}

		// Lines 1-2 should come from "A" (only chunk covering them)
		// Lines 3-10 should come from "B" (extends further than A)
		expectedSources := []string{"A", "A", "B", "B", "B", "B", "B", "B", "B", "B"}
		for i, line := range lines {
			expectedSource := `"source":"` + expectedSources[i] + `"`
			if !strings.Contains(line, expectedSource) {
				t.Errorf("line %d: expected source %s, got: %s", i+1, expectedSources[i], line)
			}
		}
	})
}

// =============================================================================
// POST /api/v1/sync/chunk - Summary Field Handling
// =============================================================================

func TestSyncChunk_Summary_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("summary last write wins - chunk overwrites previous summary", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "summary-chunk-test")

		// Set initial summary directly in DB
		_, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET summary = $1 WHERE id = $2",
			"Initial Summary", sessionID)
		if err != nil {
			t.Fatalf("failed to set initial summary: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload chunk with new summary (via metadata)
		reqBody := map[string]any{
			"session_id": sessionID,
			"file_name":  "transcript.jsonl",
			"file_type":  "transcript",
			"first_line": 1,
			"lines":      []string{`{"type":"user","message":"Hello"}`},
			"metadata": map[string]any{
				"summary": "Updated Summary",
			},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify summary was updated in database
		var summary *string
		row := env.DB.QueryRow(env.Ctx,
			"SELECT summary FROM sessions WHERE id = $1",
			sessionID)
		if err := row.Scan(&summary); err != nil {
			t.Fatalf("failed to query session summary: %v", err)
		}

		if summary == nil || *summary != "Updated Summary" {
			t.Errorf("expected summary 'Updated Summary', got %v", summary)
		}
	})

	t.Run("empty summary clears existing summary", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "summary-clear-test")

		// Set initial summary directly in DB
		_, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET summary = $1 WHERE id = $2",
			"Existing Summary", sessionID)
		if err != nil {
			t.Fatalf("failed to set initial summary: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload chunk with empty summary via metadata (should clear summary)
		reqBody := map[string]any{
			"session_id": sessionID,
			"file_name":  "transcript.jsonl",
			"file_type":  "transcript",
			"first_line": 1,
			"lines":      []string{`{"type":"user","message":"Hello"}`},
			"metadata": map[string]any{
				"summary": "", // Empty string - should clear summary
			},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify summary was cleared (empty string or null)
		var summary *string
		row := env.DB.QueryRow(env.Ctx,
			"SELECT summary FROM sessions WHERE id = $1",
			sessionID)
		if err := row.Scan(&summary); err != nil {
			t.Fatalf("failed to query session summary: %v", err)
		}

		// Empty string means cleared - should be "" not nil, but nil is also acceptable
		if summary != nil && *summary != "" {
			t.Errorf("expected summary to be cleared (empty or null), got %q", *summary)
		}
	})

	t.Run("absent summary field preserves existing summary", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "summary-preserve-test")

		// Set initial summary directly in DB
		_, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET summary = $1 WHERE id = $2",
			"Preserved Summary", sessionID)
		if err != nil {
			t.Fatalf("failed to set initial summary: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload chunk WITHOUT summary field (using api.SyncChunkRequest struct, not map)
		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user","message":"Hello"}`},
			// No summary field - should preserve existing
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify summary was NOT changed
		var summary *string
		row := env.DB.QueryRow(env.Ctx,
			"SELECT summary FROM sessions WHERE id = $1",
			sessionID)
		if err := row.Scan(&summary); err != nil {
			t.Fatalf("failed to query session summary: %v", err)
		}

		if summary == nil || *summary != "Preserved Summary" {
			t.Errorf("expected summary 'Preserved Summary' to be preserved, got %v", summary)
		}
	})
}

// =============================================================================
// POST /api/v1/sync/chunk - First User Message Field Handling
// =============================================================================

func TestSyncChunk_FirstUserMessage_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("first_user_message first write wins - subsequent chunks do not overwrite", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "first-msg-test")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload first chunk with first_user_message (via metadata)
		reqBody := map[string]any{
			"session_id": sessionID,
			"file_name":  "transcript.jsonl",
			"file_type":  "transcript",
			"first_line": 1,
			"lines":      []string{`{"type":"user","message":"Hello"}`},
			"metadata": map[string]any{
				"first_user_message": "First message A",
			},
		}

		resp1, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp1.Body.Close()
		testutil.RequireStatus(t, resp1, http.StatusOK)

		// Upload second chunk trying to overwrite first_user_message (via metadata)
		reqBody2 := map[string]any{
			"session_id": sessionID,
			"file_name":  "transcript.jsonl",
			"file_type":  "transcript",
			"first_line": 2,
			"lines":      []string{`{"type":"assistant","message":"Hi"}`},
			"metadata": map[string]any{
				"first_user_message": "First message B - should be ignored",
			},
		}

		resp2, err := client.Post("/api/v1/sync/chunk", reqBody2)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp2.Body.Close()

		testutil.RequireStatus(t, resp2, http.StatusOK)

		// Verify first_user_message is still A (not B)
		var firstUserMessage *string
		row := env.DB.QueryRow(env.Ctx,
			"SELECT first_user_message FROM sessions WHERE id = $1",
			sessionID)
		if err := row.Scan(&firstUserMessage); err != nil {
			t.Fatalf("failed to query session first_user_message: %v", err)
		}

		if firstUserMessage == nil || *firstUserMessage != "First message A" {
			t.Errorf("expected first_user_message 'First message A', got %v", firstUserMessage)
		}
	})

	t.Run("first_user_message once set cannot be overwritten by chunk", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "first-msg-immutable-test")

		// Set initial first_user_message directly in DB
		_, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET first_user_message = $1 WHERE id = $2",
			"Original message", sessionID)
		if err != nil {
			t.Fatalf("failed to set initial first_user_message: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload chunk trying to overwrite first_user_message (via metadata)
		chunkBody := map[string]any{
			"session_id": sessionID,
			"file_name":  "transcript.jsonl",
			"file_type":  "transcript",
			"first_line": 1,
			"lines":      []string{`{"type":"user","message":"Hello"}`},
			"metadata": map[string]any{
				"first_user_message": "Message from chunk - should be ignored",
			},
		}

		resp, err := client.Post("/api/v1/sync/chunk", chunkBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify first_user_message is still original (first write wins)
		var firstUserMessage *string
		row := env.DB.QueryRow(env.Ctx,
			"SELECT first_user_message FROM sessions WHERE id = $1",
			sessionID)
		if err := row.Scan(&firstUserMessage); err != nil {
			t.Fatalf("failed to query session first_user_message: %v", err)
		}

		if firstUserMessage == nil || *firstUserMessage != "Original message" {
			t.Errorf("expected first_user_message 'Original message', got %v", firstUserMessage)
		}
	})

	t.Run("absent first_user_message field preserves existing value", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "first-msg-preserve-test")

		// Set initial first_user_message directly in DB
		_, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET first_user_message = $1 WHERE id = $2",
			"Preserved Message", sessionID)
		if err != nil {
			t.Fatalf("failed to set initial first_user_message: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload chunk WITHOUT first_user_message field
		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user","message":"Hello"}`},
			// No first_user_message field - should preserve existing
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify first_user_message was NOT changed
		var firstUserMessage *string
		row := env.DB.QueryRow(env.Ctx,
			"SELECT first_user_message FROM sessions WHERE id = $1",
			sessionID)
		if err := row.Scan(&firstUserMessage); err != nil {
			t.Fatalf("failed to query session first_user_message: %v", err)
		}

		if firstUserMessage == nil || *firstUserMessage != "Preserved Message" {
			t.Errorf("expected first_user_message 'Preserved Message' to be preserved, got %v", firstUserMessage)
		}
	})
}

// =============================================================================
// POST /api/v1/sync/chunk - Chunk Count Tracking
// =============================================================================

func TestSyncChunk_ChunkCountTracking_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("increments chunk_count on each upload", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-chunk-count")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload first chunk
		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user","message":"Line 1"}`},
		}

		resp1, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp1.Body.Close()
		testutil.RequireStatus(t, resp1, http.StatusOK)

		// Verify chunk_count is 1
		var chunkCount *int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT chunk_count FROM sync_files WHERE session_id = $1 AND file_name = $2",
			sessionID, "transcript.jsonl")
		if err := row.Scan(&chunkCount); err != nil {
			t.Fatalf("failed to query chunk_count: %v", err)
		}
		if chunkCount == nil || *chunkCount != 1 {
			t.Errorf("expected chunk_count 1 after first upload, got %v", chunkCount)
		}

		// Upload second chunk
		reqBody.FirstLine = 2
		reqBody.Lines = []string{`{"type":"assistant","message":"Line 2"}`}

		resp2, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp2.Body.Close()
		testutil.RequireStatus(t, resp2, http.StatusOK)

		// Verify chunk_count is 2
		row = env.DB.QueryRow(env.Ctx,
			"SELECT chunk_count FROM sync_files WHERE session_id = $1 AND file_name = $2",
			sessionID, "transcript.jsonl")
		if err := row.Scan(&chunkCount); err != nil {
			t.Fatalf("failed to query chunk_count: %v", err)
		}
		if chunkCount == nil || *chunkCount != 2 {
			t.Errorf("expected chunk_count 2 after second upload, got %v", chunkCount)
		}
	})

	t.Run("allows upload when chunk_count is NULL (legacy file)", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-legacy-null")

		// Insert sync_files record with NULL chunk_count (legacy)
		_, err := env.DB.Exec(env.Ctx,
			`INSERT INTO sync_files (session_id, file_name, file_type, last_synced_line, chunk_count)
			 VALUES ($1, 'transcript.jsonl', 'transcript', 100, NULL)`,
			sessionID)
		if err != nil {
			t.Fatalf("failed to insert sync file: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 101,
			Lines:     []string{`{"type":"user","message":"Should be allowed"}`},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify chunk_count is now 1 (COALESCE(NULL, 0) + 1)
		var chunkCount *int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT chunk_count FROM sync_files WHERE session_id = $1 AND file_name = $2",
			sessionID, "transcript.jsonl")
		if err := row.Scan(&chunkCount); err != nil {
			t.Fatalf("failed to query chunk_count: %v", err)
		}
		if chunkCount == nil || *chunkCount != 1 {
			t.Errorf("expected chunk_count 1 after upload to legacy file, got %v", chunkCount)
		}
	})

	t.Run("rejects upload when chunk limit exceeded", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-chunk-limit")

		// Insert sync_files record with chunk_count at limit
		_, err := env.DB.Exec(env.Ctx,
			`INSERT INTO sync_files (session_id, file_name, file_type, last_synced_line, chunk_count)
			 VALUES ($1, 'transcript.jsonl', 'transcript', 100, $2)`,
			sessionID, storage.MaxChunksPerFile)
		if err != nil {
			t.Fatalf("failed to insert sync file: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 101,
			Lines:     []string{`{"type":"user","message":"Should be rejected"}`},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusBadRequest)

		var result map[string]string
		testutil.ParseJSON(t, resp, &result)

		if !strings.Contains(result["error"], "too many chunks") {
			t.Errorf("expected error about too many chunks, got: %s", result["error"])
		}
	})
}

// =============================================================================
// GET /api/v1/sessions/{id}/sync/file - line_offset for incremental fetching
// =============================================================================

func TestSyncFileRead_LineOffset_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("returns all lines when line_offset is not specified (backward compatible)", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "offset-test-1")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload chunks with 6 lines total
		chunks := []api.SyncChunkRequest{
			{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 1, Lines: []string{`{"line":1}`, `{"line":2}`, `{"line":3}`}},
			{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 4, Lines: []string{`{"line":4}`, `{"line":5}`, `{"line":6}`}},
		}
		for _, chunk := range chunks {
			resp, _ := client.Post("/api/v1/sync/chunk", chunk)
			resp.Body.Close()
		}

		// Read without line_offset
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		lines := strings.Split(strings.TrimSpace(string(body[:n])), "\n")
		if len(lines) != 6 {
			t.Errorf("expected 6 lines, got %d: %v", len(lines), lines)
		}
	})

	t.Run("returns only lines after line_offset", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "offset-test-3")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload chunks
		chunks := []api.SyncChunkRequest{
			{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 1, Lines: []string{`{"line":1}`, `{"line":2}`, `{"line":3}`}},
			{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 4, Lines: []string{`{"line":4}`, `{"line":5}`, `{"line":6}`}},
		}
		for _, chunk := range chunks {
			resp, _ := client.Post("/api/v1/sync/chunk", chunk)
			resp.Body.Close()
		}

		// Request lines after line 3 (should return lines 4, 5, 6)
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl&line_offset=3")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		bodyStr := string(body[:n])
		lines := strings.Split(strings.TrimSpace(bodyStr), "\n")

		if len(lines) != 3 {
			t.Errorf("expected 3 lines, got %d: %v", len(lines), lines)
		}

		// Verify line 3 is NOT in output
		if strings.Contains(bodyStr, `"line":3`) {
			t.Error("response should not contain line 3")
		}
	})

	t.Run("returns empty response when line_offset equals total lines", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "offset-test-4")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload chunk
		chunk := api.SyncChunkRequest{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 1, Lines: []string{`{"line":1}`, `{"line":2}`, `{"line":3}`}}
		resp1, _ := client.Post("/api/v1/sync/chunk", chunk)
		resp1.Body.Close()

		// Request lines after line 3 (none exist)
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl&line_offset=3")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		bodyStr := strings.TrimSpace(string(body[:n]))
		if bodyStr != "" {
			t.Errorf("expected empty response, got: %s", bodyStr)
		}
	})

	t.Run("returns all lines when line_offset=0", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "offset-test-zero")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload chunks with 6 lines total
		chunks := []api.SyncChunkRequest{
			{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 1, Lines: []string{`{"line":1}`, `{"line":2}`, `{"line":3}`}},
			{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 4, Lines: []string{`{"line":4}`, `{"line":5}`, `{"line":6}`}},
		}
		for _, chunk := range chunks {
			resp, _ := client.Post("/api/v1/sync/chunk", chunk)
			resp.Body.Close()
		}

		// Read with line_offset=0 (should return all lines)
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl&line_offset=0")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		lines := strings.Split(strings.TrimSpace(string(body[:n])), "\n")
		if len(lines) != 6 {
			t.Errorf("expected 6 lines, got %d: %v", len(lines), lines)
		}
	})

	t.Run("returns empty response when line_offset exceeds total lines", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "offset-test-exceed")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload chunk with 3 lines
		chunk := api.SyncChunkRequest{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 1, Lines: []string{`{"line":1}`, `{"line":2}`, `{"line":3}`}}
		resp1, _ := client.Post("/api/v1/sync/chunk", chunk)
		resp1.Body.Close()

		// Request lines after line 100 (none exist)
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl&line_offset=100")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		bodyStr := strings.TrimSpace(string(body[:n]))
		if bodyStr != "" {
			t.Errorf("expected empty response, got: %s", bodyStr)
		}
	})

	t.Run("returns 400 for negative line_offset", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "offset-test-6")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload chunk to create the file
		chunk := api.SyncChunkRequest{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 1, Lines: []string{`{"line":1}`}}
		resp1, _ := client.Post("/api/v1/sync/chunk", chunk)
		resp1.Body.Close()

		// Request with negative offset
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl&line_offset=-1")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("returns 400 for invalid line_offset", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "offset-test-invalid")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Request with invalid (non-numeric) offset
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl&line_offset=invalid")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("filters output to lines within a single chunk", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "offset-test-single-chunk")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload one chunk with 5 lines
		chunk := api.SyncChunkRequest{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 1, Lines: []string{`{"line":1}`, `{"line":2}`, `{"line":3}`, `{"line":4}`, `{"line":5}`}}
		resp1, _ := client.Post("/api/v1/sync/chunk", chunk)
		resp1.Body.Close()

		// Request lines after line 2 (should return lines 3, 4, 5)
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl&line_offset=2")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		lines := strings.Split(strings.TrimSpace(string(body[:n])), "\n")
		expected := []string{`{"line":3}`, `{"line":4}`, `{"line":5}`}
		if len(lines) != len(expected) {
			t.Fatalf("expected %d lines, got %d: %v", len(expected), len(lines), lines)
		}

		// Verify content
		for i, line := range lines {
			if line != expected[i] {
				t.Errorf("line %d: expected %s, got %s", i, expected[i], line)
			}
		}
	})

	t.Run("works correctly across chunk boundaries", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "offset-test-9")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload 3 chunks with 3 lines each (total 9 lines)
		chunks := []api.SyncChunkRequest{
			{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 1, Lines: []string{`{"line":1}`, `{"line":2}`, `{"line":3}`}},
			{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 4, Lines: []string{`{"line":4}`, `{"line":5}`, `{"line":6}`}},
			{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 7, Lines: []string{`{"line":7}`, `{"line":8}`, `{"line":9}`}},
		}
		for _, chunk := range chunks {
			resp, _ := client.Post("/api/v1/sync/chunk", chunk)
			resp.Body.Close()
		}

		// Request lines after line 5 (should return lines 6, 7, 8, 9)
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl&line_offset=5")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		lines := strings.Split(strings.TrimSpace(string(body[:n])), "\n")
		if len(lines) != 4 {
			t.Errorf("expected 4 lines, got %d: %v", len(lines), lines)
		}

		// Verify content
		expected := []string{`{"line":6}`, `{"line":7}`, `{"line":8}`, `{"line":9}`}
		for i, line := range lines {
			if line != expected[i] {
				t.Errorf("line %d: expected %s, got %s", i, expected[i], line)
			}
		}
	})
}

// =============================================================================
// DELETE /api/v1/sessions/{id} - Delete session with chunks (cascade delete)
// =============================================================================

func TestDeleteSession_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("deletes all chunks when session is deleted", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "delete-test-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload multiple chunks
		chunks := []api.SyncChunkRequest{
			{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 1, Lines: []string{`{"line":1}`}},
			{SessionID: sessionID, FileName: "transcript.jsonl", FileType: "transcript", FirstLine: 2, Lines: []string{`{"line":2}`}},
			{SessionID: sessionID, FileName: "agent-123.jsonl", FileType: "agent", FirstLine: 1, Lines: []string{`{"agent":1}`}},
		}

		for _, chunk := range chunks {
			resp, err := client.Post("/api/v1/sync/chunk", chunk)
			if err != nil {
				t.Fatalf("chunk upload failed: %v", err)
			}
			testutil.RequireStatus(t, resp, http.StatusOK)
			resp.Body.Close()
		}

		// Verify chunks exist in S3 before deletion. The provider-scoped path
		// is what handleSyncChunk just wrote for a default (claude-code) session.
		s3Key := fmt.Sprintf("%d/%s/delete-test-session/chunks/transcript.jsonl/chunk_%08d_%08d.jsonl",
			user.ID, models.ProviderClaudeCode, 1, 1)
		testutil.VerifyFileInS3(t, env, s3Key)

		// Need session auth for delete endpoint (web dashboard endpoint)
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		sessionClient := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		// Delete session
		resp, err := sessionClient.Delete("/api/v1/sessions/" + sessionID)
		if err != nil {
			t.Fatalf("delete request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify session deleted from DB
		var sessionCount int
		row := env.DB.QueryRow(env.Ctx, "SELECT COUNT(*) FROM sessions WHERE id = $1", sessionID)
		if err := row.Scan(&sessionCount); err != nil {
			t.Fatalf("failed to query sessions: %v", err)
		}
		if sessionCount != 0 {
			t.Error("expected session to be deleted from DB")
		}

		// Verify sync_files deleted from DB
		var syncFileCount int
		row = env.DB.QueryRow(env.Ctx, "SELECT COUNT(*) FROM sync_files WHERE session_id = $1", sessionID)
		if err := row.Scan(&syncFileCount); err != nil {
			t.Fatalf("failed to query sync_files: %v", err)
		}
		if syncFileCount != 0 {
			t.Error("expected sync_files to be deleted from DB")
		}

		// Verify chunks deleted from S3 (download should fail)
		_, err = env.Storage.Download(env.Ctx, s3Key)
		if err == nil {
			t.Error("expected S3 chunk to be deleted")
		}
	})
}

// =============================================================================
// Race condition test for sync/init
// =============================================================================

func TestSyncInit_RaceCondition_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("concurrent init requests for same session all succeed", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)

		const numGoroutines = 10
		externalID := "race-test-session"

		// Channel to collect results
		type result struct {
			sessionID string
			err       error
		}
		results := make(chan result, numGoroutines)

		// Start barrier to ensure all goroutines start simultaneously
		start := make(chan struct{})

		// Spawn concurrent requests
		for range numGoroutines {
			go func() {
				// Wait for start signal
				<-start

				client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

				reqBody := api.SyncInitRequest{
					ExternalID:     externalID,
					TranscriptPath: "/home/user/project/transcript.jsonl",
					Metadata:       &api.SyncInitMetadata{CWD: "/home/user/project"},
				}

				resp, err := client.Post("/api/v1/sync/init", reqBody)
				if err != nil {
					results <- result{err: err}
					return
				}
				defer resp.Body.Close()

				if resp.StatusCode != http.StatusOK {
					results <- result{err: nil} // Will be caught by session ID check
					return
				}

				var initResp api.SyncInitResponse
				if err := json.NewDecoder(resp.Body).Decode(&initResp); err != nil {
					results <- result{err: err}
					return
				}

				results <- result{sessionID: initResp.SessionID}
			}()
		}

		// Release all goroutines at once
		close(start)

		// Collect results
		var sessionIDs []string
		var errors []error
		for range numGoroutines {
			r := <-results
			if r.err != nil {
				errors = append(errors, r.err)
			} else if r.sessionID != "" {
				sessionIDs = append(sessionIDs, r.sessionID)
			}
		}

		// All requests should succeed
		if len(errors) > 0 {
			t.Errorf("expected all requests to succeed, got %d errors: %v", len(errors), errors)
		}

		// All requests should return the same session ID
		if len(sessionIDs) != numGoroutines {
			t.Errorf("expected %d session IDs, got %d", numGoroutines, len(sessionIDs))
		}

		if len(sessionIDs) > 0 {
			firstID := sessionIDs[0]
			for i, id := range sessionIDs {
				if id != firstID {
					t.Errorf("session ID mismatch: goroutine 0 got %s, goroutine %d got %s", firstID, i, id)
				}
			}
		}

		// Verify only one session exists in database
		var sessionCount int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM sessions WHERE external_id = $1 AND user_id = $2",
			externalID, user.ID)
		if err := row.Scan(&sessionCount); err != nil {
			t.Fatalf("failed to query sessions: %v", err)
		}
		if sessionCount != 1 {
			t.Errorf("expected exactly 1 session in database, got %d", sessionCount)
		}
	})
}

// =============================================================================
// GET /api/v1/sessions/{id}/sync/file - Self-healing for chunk_count
// =============================================================================

func TestSyncFileRead_SelfHealing_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("self-heals chunk_count from NULL to actual count", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		externalID := "test-selfheal-null"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload 3 chunks directly to S3 (bypassing the API to simulate legacy data)
		for i := 1; i <= 3; i++ {
			firstLine := (i-1)*10 + 1
			lastLine := i * 10
			data := []byte(`{"chunk":` + string(rune('0'+i)) + `}` + "\n")
			_, err := env.Storage.UploadChunk(env.Ctx, user.ID, models.ProviderClaudeCode, externalID, "transcript.jsonl", firstLine, lastLine, data)
			if err != nil {
				t.Fatalf("failed to upload chunk %d: %v", i, err)
			}
		}

		// Insert sync_files record with NULL chunk_count (simulating legacy or drift)
		_, err := env.DB.Exec(env.Ctx,
			`INSERT INTO sync_files (session_id, file_name, file_type, last_synced_line, chunk_count)
			 VALUES ($1, 'transcript.jsonl', 'transcript', 30, NULL)`,
			sessionID)
		if err != nil {
			t.Fatalf("failed to insert sync file: %v", err)
		}

		// Read the file via canonical endpoint
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify chunk_count was self-healed to 3
		var chunkCount *int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT chunk_count FROM sync_files WHERE session_id = $1 AND file_name = $2",
			sessionID, "transcript.jsonl")
		if err := row.Scan(&chunkCount); err != nil {
			t.Fatalf("failed to query chunk_count: %v", err)
		}
		if chunkCount == nil || *chunkCount != 3 {
			t.Errorf("expected chunk_count to be self-healed to 3, got %v", chunkCount)
		}
	})

	t.Run("self-heals chunk_count from incorrect value to actual count", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		externalID := "test-selfheal-wrong"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload 2 chunks directly to S3
		for i := 1; i <= 2; i++ {
			firstLine := (i-1)*10 + 1
			lastLine := i * 10
			data := []byte(`{"chunk":` + string(rune('0'+i)) + `}` + "\n")
			_, err := env.Storage.UploadChunk(env.Ctx, user.ID, models.ProviderClaudeCode, externalID, "transcript.jsonl", firstLine, lastLine, data)
			if err != nil {
				t.Fatalf("failed to upload chunk %d: %v", i, err)
			}
		}

		// Insert sync_files record with incorrect chunk_count (simulating drift)
		_, err := env.DB.Exec(env.Ctx,
			`INSERT INTO sync_files (session_id, file_name, file_type, last_synced_line, chunk_count)
			 VALUES ($1, 'transcript.jsonl', 'transcript', 20, 5)`,
			sessionID)
		if err != nil {
			t.Fatalf("failed to insert sync file: %v", err)
		}

		// Read the file via canonical endpoint
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify chunk_count was self-healed to 2 (actual count)
		var chunkCount *int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT chunk_count FROM sync_files WHERE session_id = $1 AND file_name = $2",
			sessionID, "transcript.jsonl")
		if err := row.Scan(&chunkCount); err != nil {
			t.Fatalf("failed to query chunk_count: %v", err)
		}
		if chunkCount == nil || *chunkCount != 2 {
			t.Errorf("expected chunk_count to be self-healed to 2, got %v", chunkCount)
		}
	})

	t.Run("does not update chunk_count if already correct", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		externalID := "test-selfheal-correct"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload 2 chunks directly to S3
		for i := 1; i <= 2; i++ {
			firstLine := (i-1)*10 + 1
			lastLine := i * 10
			data := []byte(`{"chunk":` + string(rune('0'+i)) + `}` + "\n")
			_, err := env.Storage.UploadChunk(env.Ctx, user.ID, models.ProviderClaudeCode, externalID, "transcript.jsonl", firstLine, lastLine, data)
			if err != nil {
				t.Fatalf("failed to upload chunk %d: %v", i, err)
			}
		}

		// Insert sync_files record with correct chunk_count
		_, err := env.DB.Exec(env.Ctx,
			`INSERT INTO sync_files (session_id, file_name, file_type, last_synced_line, chunk_count, updated_at)
			 VALUES ($1, 'transcript.jsonl', 'transcript', 20, 2, '2020-01-01 00:00:00')`,
			sessionID)
		if err != nil {
			t.Fatalf("failed to insert sync file: %v", err)
		}

		// Read the file via canonical endpoint
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify chunk_count is still 2 and updated_at was NOT changed
		var chunkCount *int
		var updatedAt string
		row := env.DB.QueryRow(env.Ctx,
			"SELECT chunk_count, updated_at::text FROM sync_files WHERE session_id = $1 AND file_name = $2",
			sessionID, "transcript.jsonl")
		if err := row.Scan(&chunkCount, &updatedAt); err != nil {
			t.Fatalf("failed to query chunk_count: %v", err)
		}
		if chunkCount == nil || *chunkCount != 2 {
			t.Errorf("expected chunk_count to remain 2, got %v", chunkCount)
		}
		// Check updated_at wasn't touched (still the old value)
		if !strings.HasPrefix(updatedAt, "2020-01-01") {
			t.Errorf("expected updated_at to remain unchanged, got %s", updatedAt)
		}
	})
}

// =============================================================================
// GET /api/v1/sessions/{id}/sync/file - DB short-circuit for line_offset
// =============================================================================

func TestSyncFileRead_LineOffset_DBShortCircuit_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("verifies last_synced_line is correctly tracked", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "shortcircuit-test-1")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload a chunk with 3 lines
		chunk := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"line":1}`, `{"line":2}`, `{"line":3}`},
		}
		resp, err := client.Post("/api/v1/sync/chunk", chunk)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)
		resp.Body.Close()

		// Verify last_synced_line is 3
		var lastSyncedLine int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT last_synced_line FROM sync_files WHERE session_id = $1 AND file_name = $2",
			sessionID, "transcript.jsonl")
		if err := row.Scan(&lastSyncedLine); err != nil {
			t.Fatalf("failed to get last_synced_line: %v", err)
		}
		if lastSyncedLine != 3 {
			t.Errorf("expected last_synced_line=3, got %d", lastSyncedLine)
		}

		// Request with line_offset=3 should return empty (no lines after 3)
		resp, err = client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl&line_offset=3")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)
		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		if strings.TrimSpace(string(body[:n])) != "" {
			t.Errorf("expected empty response for line_offset=last_synced_line, got: %s", string(body[:n]))
		}
	})

	t.Run("returns new lines after incremental sync", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "shortcircuit-test-2")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Upload first chunk (lines 1-3)
		chunk1 := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"line":1}`, `{"line":2}`, `{"line":3}`},
		}
		resp, _ := client.Post("/api/v1/sync/chunk", chunk1)
		resp.Body.Close()

		// Client knows it has 3 lines, polls with line_offset=3
		resp, _ = client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl&line_offset=3")
		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		resp.Body.Close()
		if strings.TrimSpace(string(body[:n])) != "" {
			t.Errorf("expected empty before new sync, got: %s", string(body[:n]))
		}

		// New data arrives - upload second chunk (lines 4-6)
		chunk2 := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 4,
			Lines:     []string{`{"line":4}`, `{"line":5}`, `{"line":6}`},
		}
		resp, _ = client.Post("/api/v1/sync/chunk", chunk2)
		resp.Body.Close()

		// Client polls again with same line_offset=3, now gets new lines
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl&line_offset=3")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		body = make([]byte, 4096)
		n, _ = resp.Body.Read(body)
		lines := strings.Split(strings.TrimSpace(string(body[:n])), "\n")
		if len(lines) != 3 {
			t.Errorf("expected 3 new lines, got %d: %v", len(lines), lines)
		}

		expected := []string{`{"line":4}`, `{"line":5}`, `{"line":6}`}
		for i, line := range lines {
			if line != expected[i] {
				t.Errorf("line %d: expected %s, got %s", i, expected[i], line)
			}
		}
	})

	t.Run("returns 404 when file has no DB record", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "shortcircuit-test-3")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// No chunks uploaded, so no sync_files record
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/sync/file?file_name=transcript.jsonl&line_offset=0")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})
}

// =============================================================================
// PR-link extraction from transcript chunks
// =============================================================================

func TestSyncChunk_PRLinkExtraction_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("extracts pr-link from transcript chunk and creates github link", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-prlink-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		lines := []string{
			`{"type":"user","message":"Create a PR"}`,
			`{"type":"pr-link","prNumber":44,"prUrl":"https://github.com/ConfabulousDev/confab-web/pull/44","prRepository":"ConfabulousDev/confab-web","sessionId":"abc","timestamp":"2025-01-01T00:00:00Z"}`,
			`{"type":"assistant","message":"PR created!"}`,
		}

		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     lines,
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify github link was created
		var link struct {
			ID       int64   `db:"id"`
			Owner    string  `db:"owner"`
			Repo     string  `db:"repo"`
			Ref      string  `db:"ref"`
			Source   string  `db:"source"`
			LinkType string  `db:"link_type"`
			Title    *string `db:"title"`
		}
		row := env.DB.QueryRow(env.Ctx,
			"SELECT id, owner, repo, ref, source, link_type, title FROM session_github_links WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&link.ID, &link.Owner, &link.Repo, &link.Ref, &link.Source, &link.LinkType, &link.Title); err != nil {
			t.Fatalf("expected github link in DB, got error: %v", err)
		}

		if link.Owner != "ConfabulousDev" {
			t.Errorf("expected owner 'ConfabulousDev', got %s", link.Owner)
		}
		if link.Repo != "confab-web" {
			t.Errorf("expected repo 'confab-web', got %s", link.Repo)
		}
		if link.Ref != "44" {
			t.Errorf("expected ref '44', got %s", link.Ref)
		}
		if link.Source != "transcript" {
			t.Errorf("expected source 'transcript', got %s", link.Source)
		}
		if link.LinkType != "pull_request" {
			t.Errorf("expected link_type 'pull_request', got %s", link.LinkType)
		}
		expectedTitle := "ConfabulousDev/confab-web#44"
		if link.Title == nil || *link.Title != expectedTitle {
			t.Errorf("expected title %q, got %v", expectedTitle, link.Title)
		}
	})

	t.Run("deduplicates pr-links within same chunk", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-prlink-dedup")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Same PR link appears twice in one chunk
		prLine := `{"type":"pr-link","prNumber":10,"prUrl":"https://github.com/owner/repo/pull/10","prRepository":"owner/repo","sessionId":"abc","timestamp":"2025-01-01T00:00:00Z"}`
		lines := []string{prLine, prLine}

		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     lines,
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// Should only have 1 link (deduped in-memory)
		var count int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM session_github_links WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&count); err != nil {
			t.Fatalf("failed to query: %v", err)
		}
		if count != 1 {
			t.Errorf("expected 1 github link, got %d", count)
		}
	})

	t.Run("re-uploading same chunk does not fail", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-prlink-reupl")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		prLine := `{"type":"pr-link","prNumber":5,"prUrl":"https://github.com/owner/repo/pull/5","prRepository":"owner/repo","sessionId":"abc","timestamp":"2025-01-01T00:00:00Z"}`

		// Upload first chunk
		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{prLine},
		}

		resp1, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("first request failed: %v", err)
		}
		resp1.Body.Close()
		testutil.RequireStatus(t, resp1, http.StatusOK)

		// Upload second chunk with same PR link (different lines, next chunk)
		reqBody2 := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 2,
			Lines:     []string{prLine},
		}

		resp2, err := client.Post("/api/v1/sync/chunk", reqBody2)
		if err != nil {
			t.Fatalf("second request failed: %v", err)
		}
		defer resp2.Body.Close()

		testutil.RequireStatus(t, resp2, http.StatusOK)

		// Still only 1 link in DB (DB upsert handles cross-chunk dedup)
		var count int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM session_github_links WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&count); err != nil {
			t.Fatalf("failed to query: %v", err)
		}
		if count != 1 {
			t.Errorf("expected 1 github link, got %d", count)
		}
	})

	t.Run("invalid pr-link does not fail chunk upload", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-prlink-invalid")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Invalid: prUrl is not a GitHub URL
		lines := []string{
			`{"type":"pr-link","prNumber":1,"prUrl":"https://gitlab.com/owner/repo/pull/1","prRepository":"owner/repo","sessionId":"abc","timestamp":"2025-01-01T00:00:00Z"}`,
		}

		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     lines,
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		// Chunk upload should still succeed
		testutil.RequireStatus(t, resp, http.StatusOK)

		// No link should be created
		var count int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM session_github_links WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&count); err != nil {
			t.Fatalf("failed to query: %v", err)
		}
		if count != 0 {
			t.Errorf("expected 0 github links, got %d", count)
		}
	})

	t.Run("does not extract pr-links from non-transcript file types", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-prlink-agent")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		prLine := `{"type":"pr-link","prNumber":99,"prUrl":"https://github.com/owner/repo/pull/99","prRepository":"owner/repo","sessionId":"abc","timestamp":"2025-01-01T00:00:00Z"}`

		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "agent.jsonl",
			FileType:  "agent",
			FirstLine: 1,
			Lines:     []string{prLine},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		// No link should be created for non-transcript files
		var count int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM session_github_links WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&count); err != nil {
			t.Fatalf("failed to query: %v", err)
		}
		if count != 0 {
			t.Errorf("expected 0 github links, got %d", count)
		}
	})

	t.Run("upsert title priority: transcript fills null, cli_hook overwrites", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-prlink-title")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Step 1: Upload transcript chunk with pr-link → creates link with constructed title
		prLine := `{"type":"pr-link","prNumber":7,"prUrl":"https://github.com/owner/repo/pull/7","prRepository":"owner/repo","sessionId":"abc","timestamp":"2025-01-01T00:00:00Z"}`
		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{prLine},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("chunk request failed: %v", err)
		}
		resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		// Verify transcript-sourced title
		var title1 string
		row := env.DB.QueryRow(env.Ctx,
			"SELECT title FROM session_github_links WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&title1); err != nil {
			t.Fatalf("expected link, got error: %v", err)
		}
		if title1 != "owner/repo#7" {
			t.Errorf("expected title 'owner/repo#7', got %s", title1)
		}

		// Step 2: cli_hook creates same link with real title → should overwrite
		githubStore := &dbgithub.Store{DB: env.DB}
		realTitle := "Fix critical login bug"
		cliLink := &models.GitHubLink{
			SessionID: sessionID,
			LinkType:  models.GitHubLinkTypePullRequest,
			URL:       "https://github.com/owner/repo/pull/7",
			Owner:     "owner",
			Repo:      "repo",
			Ref:       "7",
			Title:     &realTitle,
			Source:    models.GitHubLinkSourceCLIHook,
		}
		_, err = githubStore.CreateGitHubLink(env.Ctx, cliLink, true)
		if err != nil {
			t.Fatalf("failed to upsert cli_hook link: %v", err)
		}

		// Verify title was overwritten by cli_hook
		var title2 string
		row = env.DB.QueryRow(env.Ctx,
			"SELECT title FROM session_github_links WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&title2); err != nil {
			t.Fatalf("query failed: %v", err)
		}
		if title2 != "Fix critical login bug" {
			t.Errorf("expected cli_hook title to overwrite, got %s", title2)
		}

		// Step 3: Upload another transcript chunk with same pr-link → should NOT overwrite the cli_hook title
		reqBody2 := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 2,
			Lines:     []string{prLine},
		}

		resp2, err := client.Post("/api/v1/sync/chunk", reqBody2)
		if err != nil {
			t.Fatalf("second chunk request failed: %v", err)
		}
		resp2.Body.Close()
		testutil.RequireStatus(t, resp2, http.StatusOK)

		// Verify title is still the cli_hook title (transcript didn't overwrite)
		var title3 string
		row = env.DB.QueryRow(env.Ctx,
			"SELECT title FROM session_github_links WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&title3); err != nil {
			t.Fatalf("query failed: %v", err)
		}
		if title3 != "Fix critical login bug" {
			t.Errorf("expected cli_hook title preserved, got %s", title3)
		}

		// Verify source was updated to transcript (last writer wins for source)
		var source string
		row = env.DB.QueryRow(env.Ctx,
			"SELECT source FROM session_github_links WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&source); err != nil {
			t.Fatalf("query failed: %v", err)
		}
		if source != "transcript" {
			t.Errorf("expected source 'transcript' (last writer wins), got %s", source)
		}
	})

	t.Run("multiple pr-links in one chunk", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-prlink-multi")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		lines := []string{
			`{"type":"pr-link","prNumber":1,"prUrl":"https://github.com/owner/repo-a/pull/1","prRepository":"owner/repo-a","sessionId":"abc","timestamp":"2025-01-01T00:00:00Z"}`,
			`{"type":"pr-link","prNumber":2,"prUrl":"https://github.com/owner/repo-b/pull/2","prRepository":"owner/repo-b","sessionId":"abc","timestamp":"2025-01-01T00:00:00Z"}`,
		}

		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     lines,
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var count int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM session_github_links WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&count); err != nil {
			t.Fatalf("failed to query: %v", err)
		}
		if count != 2 {
			t.Errorf("expected 2 github links, got %d", count)
		}
	})
}

// =============================================================================
// CF-347: Provider-aware sync init and chunk
// =============================================================================

// TestSyncInit_Provider_HTTP_Integration locks the wire-level contract for the
// optional `provider` field on POST /api/v1/sync/init. Each subtest is a
// row from the spec table in the CF-347 plan.
func TestSyncInit_Provider_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("defaults missing provider to claude-code", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "missing-provider@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncInitRequest{
			ExternalID:     "missing-provider-ext",
			TranscriptPath: "/p/transcript.jsonl",
			// Provider intentionally nil
		}
		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncInitResponse
		testutil.ParseJSON(t, resp, &result)

		if result.Provider != "claude-code" {
			t.Errorf("response provider = %q, want %q (missing field must default)", result.Provider, "claude-code")
		}

		var stored string
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT session_type FROM sessions WHERE id = $1", result.SessionID).Scan(&stored); err != nil {
			t.Fatalf("query session_type: %v", err)
		}
		if stored != "claude-code" {
			t.Errorf("DB session_type = %q, want %q", stored, "claude-code")
		}
	})

	t.Run("rejects explicit empty provider", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "empty-provider@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncInitRequest{
			ExternalID:     "empty-provider-ext",
			TranscriptPath: "/p/transcript.jsonl",
			Provider:       new(""),
		}
		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)

		var result map[string]string
		testutil.ParseJSON(t, resp, &result)
		if !strings.Contains(strings.ToLower(result["error"]), "provider") {
			t.Errorf("expected error mentioning 'provider', got: %s", result["error"])
		}
	})

	t.Run("accepts codex provider", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "codex@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncInitRequest{
			ExternalID:     "codex-ext",
			TranscriptPath: "/p/rollout.jsonl",
			Provider:       new("codex"),
		}
		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncInitResponse
		testutil.ParseJSON(t, resp, &result)
		if result.Provider != "codex" {
			t.Errorf("response provider = %q, want %q", result.Provider, "codex")
		}

		var stored string
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT session_type FROM sessions WHERE id = $1", result.SessionID).Scan(&stored); err != nil {
			t.Fatalf("query session_type: %v", err)
		}
		if stored != "codex" {
			t.Errorf("DB session_type = %q, want %q", stored, "codex")
		}
	})

	t.Run("rejects unknown provider", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "gemini@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncInitRequest{
			ExternalID:     "gemini-ext",
			TranscriptPath: "/p.jsonl",
			Provider:       new("gemini"),
		}
		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)

		var result map[string]string
		testutil.ParseJSON(t, resp, &result)
		if !strings.Contains(strings.ToLower(result["error"]), "provider") {
			t.Errorf("expected error mentioning 'provider', got: %s", result["error"])
		}
	})

	t.Run("rejects uppercase Codex (no case folding)", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "uppercase@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncInitRequest{
			ExternalID:     "uppercase-ext",
			TranscriptPath: "/p.jsonl",
			Provider:       new("Codex"),
		}
		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("dedupes per provider — same user+external_id splits into two sessions", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "dedupe@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		shared := "shared-id-cf347"

		cc, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     shared,
			TranscriptPath: "/p/cc.jsonl",
			Provider:       new("claude-code"),
		})
		if err != nil {
			t.Fatalf("claude-code request: %v", err)
		}
		defer cc.Body.Close()
		testutil.RequireStatus(t, cc, http.StatusOK)
		var ccResp api.SyncInitResponse
		testutil.ParseJSON(t, cc, &ccResp)

		cx, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     shared,
			TranscriptPath: "/p/codex.jsonl",
			Provider:       new("codex"),
		})
		if err != nil {
			t.Fatalf("codex request: %v", err)
		}
		defer cx.Body.Close()
		testutil.RequireStatus(t, cx, http.StatusOK)
		var cxResp api.SyncInitResponse
		testutil.ParseJSON(t, cx, &cxResp)

		if ccResp.SessionID == cxResp.SessionID {
			t.Errorf("provider isolation broken: claude-code and codex returned same session_id %s", ccResp.SessionID)
		}
		if ccResp.Provider != "claude-code" {
			t.Errorf("ccResp.Provider = %q, want claude-code", ccResp.Provider)
		}
		if cxResp.Provider != "codex" {
			t.Errorf("cxResp.Provider = %q, want codex", cxResp.Provider)
		}
	})

	t.Run("returns canonical provider for legacy 'Claude Code' DB row", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "legacy-row@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")

		// Pre-seed a row written by an older binary with session_type = 'Claude Code'.
		preexisting := testutil.CreateTestSessionLegacyClaudeCode(t, env, user.ID, "legacy-row-ext")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// New client omits provider → defaulted to claude-code → must find the legacy row.
		resp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "legacy-row-ext",
			TranscriptPath: "/p.jsonl",
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncInitResponse
		testutil.ParseJSON(t, resp, &result)

		if result.SessionID != preexisting {
			t.Errorf("expected session_id %s (legacy row), got %s — duplicate row created", preexisting, result.SessionID)
		}
		if result.Provider != "claude-code" {
			t.Errorf("response provider = %q, want canonical %q (read-side normalize must hide legacy form)", result.Provider, "claude-code")
		}
	})
}

// TestSyncChunk_Provider_HTTP_Integration covers the chunk endpoint's
// provider-awareness: codex sessions accept transcript chunks and file_type=agent
// subagent rollouts (CF-389), and last_message_at is populated from codex
// transcript timestamps.
func TestSyncChunk_Provider_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("accepts transcript chunk for codex session", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "codex-chunk@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "codex-chunk-ext", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Realistic Codex rollout JSONL lines — note these are NOT Claude Code
		// transcript JSON; the backend must store them raw without parsing.
		rolloutLines := []string{
			`{"timestamp":"2026-01-01T00:00:00Z","type":"session_meta","payload":{"id":"019e..."}}`,
			`{"timestamp":"2026-01-01T00:00:01Z","type":"turn_context","payload":{"cwd":"/repo"}}`,
		}

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout-2026-01-01-019e....jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     rolloutLines,
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		// sync_files row should record the chunk's last line.
		var lastSyncedLine int
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT last_synced_line FROM sync_files WHERE session_id = $1 AND file_name = $2",
			sessionID, "rollout-2026-01-01-019e....jsonl").Scan(&lastSyncedLine); err != nil {
			t.Fatalf("query sync_files: %v", err)
		}
		if lastSyncedLine != 2 {
			t.Errorf("last_synced_line = %d, want 2", lastSyncedLine)
		}

		// Codex sessions must NOT have github_links auto-extracted from
		// transcript content (Claude-Code-specific parsing must be skipped).
		var ghCount int
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM session_github_links WHERE session_id = $1",
			sessionID).Scan(&ghCount); err != nil {
			t.Fatalf("count github_links: %v", err)
		}
		if ghCount != 0 {
			t.Errorf("codex session has %d github_links, want 0 (Claude-Code parsing must be skipped)", ghCount)
		}
	})

	// CF-355: timestamp extraction must run for any transcript chunk,
	// regardless of provider. Pre-CF-355 the parse gate lumped timestamp and
	// PR-link extraction together under a Claude-Code-only flag, so codex
	// chunks never wrote sessions.last_message_at and the ACTIVITY column
	// rendered "-". This subtest pins the post-fix contract.
	t.Run("populates last_message_at from codex transcript timestamps", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "codex-ts@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "codex-ts-ext", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Lines with monotonically increasing top-level timestamps. The latest
		// (third) line's timestamp must propagate to sessions.last_message_at.
		// One line is deliberately shaped like a Claude-Code pr-link event;
		// the gate split must NOT auto-extract it for codex sessions.
		const latest = "2026-05-13T01:00:00.300Z"
		rolloutLines := []string{
			`{"timestamp":"2026-05-13T01:00:00.000Z","type":"session_meta","payload":{"id":"019e-fixture"}}`,
			`{"timestamp":"2026-05-13T01:00:00.100Z","type":"turn_context","payload":{"cwd":"/repo"}}`,
			`{"timestamp":"` + latest + `","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}}`,
			// PR-link-shaped line — must be ignored for codex provider.
			`{"timestamp":"2026-05-13T01:00:00.250Z","type":"pr-link","prNumber":7,"prUrl":"https://github.com/owner/repo/pull/7","prRepository":"owner/repo","sessionId":"019e"}`,
		}

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout-codex-ts.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     rolloutLines,
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		// last_message_at must equal the latest line's timestamp.
		var stored *time.Time
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT last_message_at FROM sessions WHERE id = $1", sessionID).Scan(&stored); err != nil {
			t.Fatalf("query last_message_at: %v", err)
		}
		if stored == nil {
			t.Fatal("last_message_at is NULL; codex timestamp extraction did not run")
		}
		want, err := time.Parse(time.RFC3339Nano, latest)
		if err != nil {
			t.Fatalf("parse latest fixture timestamp: %v", err)
		}
		if !stored.Equal(want) {
			t.Errorf("last_message_at = %v, want %v", stored, want)
		}

		// last_sync_at must also be set (sanity — chunk upload always touches it).
		var syncAt *time.Time
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT last_sync_at FROM sessions WHERE id = $1", sessionID).Scan(&syncAt); err != nil {
			t.Fatalf("query last_sync_at: %v", err)
		}
		if syncAt == nil {
			t.Error("last_sync_at is NULL after chunk upload")
		}

		// Negative: no github_links — the pr-link-shaped line must not have
		// been extracted, because PR-link parsing stays Claude-Code-only.
		var ghCount int
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM session_github_links WHERE session_id = $1",
			sessionID).Scan(&ghCount); err != nil {
			t.Fatalf("count github_links: %v", err)
		}
		if ghCount != 0 {
			t.Errorf("codex session has %d github_links, want 0 (PR-link parsing must stay gated to claude-code)", ghCount)
		}
	})

	// OpenCode lines carry their time as info.time.created (epoch ms), not a
	// top-level ISO "timestamp". The decoy line has a LATER top-level timestamp
	// and no info.time.created: if opencode chunks were dispatched to the
	// Claude/Codex extractor, last_message_at would pick up the decoy (or stay
	// NULL) instead of the latest created time.
	t.Run("populates last_message_at from opencode info.time.created", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "opencode-ts@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "opencode-ts-ext", "opencode")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		const latestMs = int64(1717689600000)
		lines := []string{
			`{"info":{"id":"msg_00","role":"user","time":{"created":1717689500000}},"parts":[]}`,
			`{"info":{"id":"msg_01","role":"assistant","time":{"created":1717689600000,"completed":1717689605000}},"parts":[]}`,
			`{"timestamp":"2026-05-13T01:00:00.000Z","info":{"id":"msg_decoy","role":"assistant"},"parts":[]}`,
		}

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "opencode-ts.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     lines,
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var stored *time.Time
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT last_message_at FROM sessions WHERE id = $1", sessionID).Scan(&stored); err != nil {
			t.Fatalf("query last_message_at: %v", err)
		}
		if stored == nil {
			t.Fatal("last_message_at is NULL; opencode timestamp extraction did not run")
		}
		want := time.UnixMilli(latestMs).UTC()
		if !stored.Equal(want) {
			t.Errorf("last_message_at = %v, want %v (the latest info.time.created, not the decoy top-level timestamp)", stored.UTC(), want)
		}
	})

	// CF-389: codex sessions accept `file_type=agent` for subagent rollout
	// sidechain files uploaded under the root's hosted session. The CLI
	// (CF-387) uploads these alongside the root's transcript. This subtest
	// previously asserted a 400 rejection (CF-385); it now pins the post-
	// CF-389 contract that the upload succeeds and that the subagent's
	// activity does NOT bleed into the root session's last_message_at.
	t.Run("accepts file_type=agent for codex session (subagent rollout)", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "codex-agent@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "codex-agent-ext", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Subagent rollout fixture. Timestamp is present but file_type=agent
		// must NOT trigger last_message_at extraction — that gate keys on
		// file_type=="transcript" so subagent activity stays out of the
		// root session's last-activity field.
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout-019e2ce8-subagent.jsonl",
			FileType:  "agent",
			FirstLine: 1,
			Lines: []string{
				`{"timestamp":"2026-05-15T10:00:00Z","type":"session_meta","payload":{"id":"019e2ce8"}}`,
			},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		// sync_files row records file_type='agent' and the chunk's last line.
		var storedFileType string
		var lastSyncedLine int
		if err := env.DB.QueryRow(env.Ctx,
			`SELECT file_type, last_synced_line FROM sync_files
			 WHERE session_id = $1 AND file_name = $2`,
			sessionID, "rollout-019e2ce8-subagent.jsonl").
			Scan(&storedFileType, &lastSyncedLine); err != nil {
			t.Fatalf("query sync_files: %v", err)
		}
		if storedFileType != "agent" {
			t.Errorf("sync_files.file_type = %q, want %q", storedFileType, "agent")
		}
		if lastSyncedLine != 1 {
			t.Errorf("sync_files.last_synced_line = %d, want 1", lastSyncedLine)
		}

		// Subagent activity must NOT advance the root session's last_message_at.
		var lastMessageAt *time.Time
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT last_message_at FROM sessions WHERE id = $1", sessionID).
			Scan(&lastMessageAt); err != nil {
			t.Fatalf("query last_message_at: %v", err)
		}
		if lastMessageAt != nil {
			t.Errorf("last_message_at = %v, want NULL (subagent agent-file upload must not advance root activity)", lastMessageAt)
		}

		// last_sync_at must be set — chunk uploads always touch it.
		var lastSyncAt *time.Time
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT last_sync_at FROM sessions WHERE id = $1", sessionID).
			Scan(&lastSyncAt); err != nil {
			t.Fatalf("query last_sync_at: %v", err)
		}
		if lastSyncAt == nil {
			t.Error("last_sync_at is NULL after chunk upload")
		}
	})
}

// =============================================================================
// POST /api/v1/sync/chunk - Codex rollout sidecar (CF-385)
// =============================================================================

// TestSyncChunk_CodexRollout_HTTP_Integration locks the wire contract for the
// `metadata.codex_rollout` sub-block on POST /api/v1/sync/chunk. Covers:
//
//   - Happy paths: root rollout (parent nil) + child rollout (parent set)
//   - Validation 400s: missing/invalid thread_uuid, malformed parent, self-link,
//     empty rollout_path, length overflow, provider mismatch
//   - Idempotency: same metadata on chunks 1 and 2 yields exactly one row
//   - Cross-user isolation: user B cannot read user A's row
//   - Cascade: deleting hosted session removes the rollout
//   - Forward-compat: unknown fields in the JSON body are ignored
func TestSyncChunk_CodexRollout_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	const rootUUID = "11111111-1111-4111-8111-111111111111"
	const childUUID = "22222222-2222-4222-8222-222222222222"

	ptr := func(s string) *string { return &s }

	t.Run("accepts root rollout on codex session", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-root@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cr-root", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout-root.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"timestamp":"2026-05-15T10:00:00Z"}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					ThreadUUID:  rootUUID,
					RolloutPath: "/home/u/.codex/sessions/rollout-root.jsonl",
					Model:       "gpt-5",
				},
			},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var parent *string
		var model string
		row := env.DB.QueryRow(env.Ctx,
			`SELECT parent_thread_uuid, COALESCE(model, '')
			 FROM codex_rollouts WHERE user_id = $1 AND thread_uuid = $2`,
			user.ID, rootUUID)
		if err := row.Scan(&parent, &model); err != nil {
			t.Fatalf("scan rollout row: %v", err)
		}
		if parent != nil {
			t.Errorf("parent_thread_uuid = %v, want NULL", parent)
		}
		if model != "gpt-5" {
			t.Errorf("model = %q, want %q", model, "gpt-5")
		}
	})

	t.Run("accepts child rollout with parent", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-child@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cr-child", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "child.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"timestamp":"2026-05-15T10:00:00Z"}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					ThreadUUID:       childUUID,
					ParentThreadUUID: ptr(rootUUID),
					RolloutPath:      "/home/u/.codex/sessions/child.jsonl",
				},
			},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var parent *string
		row := env.DB.QueryRow(env.Ctx,
			`SELECT parent_thread_uuid FROM codex_rollouts WHERE user_id = $1 AND thread_uuid = $2`,
			user.ID, childUUID)
		if err := row.Scan(&parent); err != nil {
			t.Fatalf("scan child row: %v", err)
		}
		if parent == nil || *parent != rootUUID {
			t.Errorf("parent_thread_uuid = %v, want %q", parent, rootUUID)
		}
	})

	// CF-389: end-to-end happy path for the CLI's CF-387 sidechain model.
	// Uploads the root transcript first, then the subagent rollout as
	// file_type=agent under the SAME hosted session. Pins:
	//   - Both rollouts land as sync_files rows with the right file_type.
	//   - codex_rollouts captures both threads with correct parent linkage.
	t.Run("links subagent rollout to root via parent_thread_uuid", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-pair@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cr-pair", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// 1. Root transcript chunk with codex_rollout metadata.
		rootResp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout-root.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"timestamp":"2026-05-15T10:00:00Z"}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					ThreadUUID:  rootUUID,
					RolloutPath: "/home/u/.codex/sessions/rollout-root.jsonl",
					Model:       "gpt-5",
				},
			},
		})
		if err != nil {
			t.Fatalf("root request: %v", err)
		}
		defer rootResp.Body.Close()
		testutil.RequireStatus(t, rootResp, http.StatusOK)

		// 2. Subagent rollout chunk as file_type=agent under the same session,
		//    declaring parent_thread_uuid = rootUUID.
		childResp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout-child.jsonl",
			FileType:  "agent",
			FirstLine: 1,
			Lines:     []string{`{"timestamp":"2026-05-15T10:00:05Z"}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					ThreadUUID:       childUUID,
					ParentThreadUUID: ptr(rootUUID),
					RolloutPath:      "/home/u/.codex/sessions/rollout-child.jsonl",
				},
			},
		})
		if err != nil {
			t.Fatalf("child request: %v", err)
		}
		defer childResp.Body.Close()
		testutil.RequireStatus(t, childResp, http.StatusOK)

		// Two sync_files rows: one transcript, one agent.
		var transcriptCount, agentCount int
		if err := env.DB.QueryRow(env.Ctx,
			`SELECT
				COUNT(*) FILTER (WHERE file_type = 'transcript'),
				COUNT(*) FILTER (WHERE file_type = 'agent')
			 FROM sync_files WHERE session_id = $1`,
			sessionID).Scan(&transcriptCount, &agentCount); err != nil {
			t.Fatalf("count sync_files: %v", err)
		}
		if transcriptCount != 1 {
			t.Errorf("transcript sync_files count = %d, want 1", transcriptCount)
		}
		if agentCount != 1 {
			t.Errorf("agent sync_files count = %d, want 1", agentCount)
		}

		// codex_rollouts: root row has NULL parent.
		var rootParent *string
		if err := env.DB.QueryRow(env.Ctx,
			`SELECT parent_thread_uuid FROM codex_rollouts
			 WHERE user_id = $1 AND thread_uuid = $2`,
			user.ID, rootUUID).Scan(&rootParent); err != nil {
			t.Fatalf("scan root rollout: %v", err)
		}
		if rootParent != nil {
			t.Errorf("root parent_thread_uuid = %v, want NULL", *rootParent)
		}

		// codex_rollouts: child row points at root.
		var childParent *string
		if err := env.DB.QueryRow(env.Ctx,
			`SELECT parent_thread_uuid FROM codex_rollouts
			 WHERE user_id = $1 AND thread_uuid = $2`,
			user.ID, childUUID).Scan(&childParent); err != nil {
			t.Fatalf("scan child rollout: %v", err)
		}
		if childParent == nil || *childParent != rootUUID {
			t.Errorf("child parent_thread_uuid = %v, want %q", childParent, rootUUID)
		}
	})

	t.Run("rejects codex_rollout on claude-code session", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-cc@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "ext-cr-cc") // claude-code (default)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user"}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					ThreadUUID:  rootUUID,
					RolloutPath: "/x.jsonl",
				},
			},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)

		var result map[string]string
		testutil.ParseJSON(t, resp, &result)
		if !strings.Contains(strings.ToLower(result["error"]), "codex") {
			t.Errorf("expected error mentioning 'codex', got: %s", result["error"])
		}
	})

	// The codex_rollout provider check runs after VerifySessionOwnership, so
	// another user's claude-code session yields 403 — not the 400 that would
	// confirm the session exists and is not a codex session.
	t.Run("codex_rollout on another user's session returns 403, not 400", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "cr-own@example.com", "Owner")
		other := testutil.CreateTestUser(t, env, "cr-oth@example.com", "Other")
		otherKey := testutil.CreateTestAPIKeyWithToken(t, env, other.ID, "K")
		sessionID := testutil.CreateTestSession(t, env, owner.ID, "ext-cr-own") // claude-code (default)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(otherKey.RawToken)

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user"}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					ThreadUUID:  rootUUID,
					RolloutPath: "/x.jsonl",
				},
			},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusForbidden)
	})

	t.Run("400 on missing thread_uuid", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-mtid@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cr-mtid", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "x.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"x":1}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					RolloutPath: "/x.jsonl",
				},
			},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("400 on invalid thread_uuid", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-itid@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cr-itid", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "x.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"x":1}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					ThreadUUID:  "not-a-uuid",
					RolloutPath: "/x.jsonl",
				},
			},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("400 on parent_thread_uuid empty string", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-pe@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cr-pe", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		empty := ""
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "x.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"x":1}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					ThreadUUID:       rootUUID,
					ParentThreadUUID: &empty,
					RolloutPath:      "/x.jsonl",
				},
			},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("400 on self-link parent_thread_uuid == thread_uuid", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-self@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cr-self", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "x.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"x":1}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					ThreadUUID:       rootUUID,
					ParentThreadUUID: ptr(rootUUID),
					RolloutPath:      "/x.jsonl",
				},
			},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	// wmet: the self-link check compares parsed UUIDs, so an upper-case parent
	// spelling of the lower-case thread UUID is the same Postgres UUID and must
	// be rejected before any codex_rollouts row is written.
	t.Run("400 on self-link with differently-cased parent_thread_uuid", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-self-case@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cr-self-case", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		const threadUUID = "abcdefab-cdef-4abc-8def-abcdefabcdef"
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "x.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"x":1}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					ThreadUUID:       threadUUID,
					ParentThreadUUID: ptr(strings.ToUpper(threadUUID)),
					RolloutPath:      "/x.jsonl",
				},
			},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)

		var result map[string]string
		testutil.ParseJSON(t, resp, &result)
		if want := "parent_thread_uuid must not equal thread_uuid"; result["error"] != want {
			t.Errorf("error = %q, want %q", result["error"], want)
		}

		var count int
		if err := env.DB.QueryRow(env.Ctx,
			`SELECT COUNT(*) FROM codex_rollouts WHERE user_id = $1`, user.ID,
		).Scan(&count); err != nil {
			t.Fatalf("count: %v", err)
		}
		if count != 0 {
			t.Errorf("codex_rollouts rows after rejected self-link = %d, want 0", count)
		}
	})

	t.Run("400 on empty rollout_path", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-rp@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cr-rp", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "x.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"x":1}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					ThreadUUID:  rootUUID,
					RolloutPath: "",
				},
			},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("400 on length overflow (model)", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-len@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cr-len", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "x.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"x":1}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					ThreadUUID:  rootUUID,
					RolloutPath: "/x.jsonl",
					Model:       strings.Repeat("a", validation.MaxCodexModelLength+1),
				},
			},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("idempotent: same metadata on chunks 1 and 2 = one row", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-idem@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cr-idem", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		mk := func(firstLine int) api.SyncChunkRequest {
			return api.SyncChunkRequest{
				SessionID: sessionID,
				FileName:  "rollout.jsonl",
				FileType:  "transcript",
				FirstLine: firstLine,
				Lines:     []string{`{"timestamp":"2026-05-15T10:00:00Z"}`},
				Metadata: &api.SyncChunkMetadata{
					CodexRollout: &api.SyncCodexRolloutMetadata{
						ThreadUUID:  rootUUID,
						RolloutPath: "/r.jsonl",
						Model:       "gpt-5",
					},
				},
			}
		}

		resp1, err := client.Post("/api/v1/sync/chunk", mk(1))
		if err != nil {
			t.Fatalf("chunk 1: %v", err)
		}
		resp1.Body.Close()
		testutil.RequireStatus(t, resp1, http.StatusOK)

		resp2, err := client.Post("/api/v1/sync/chunk", mk(2))
		if err != nil {
			t.Fatalf("chunk 2: %v", err)
		}
		resp2.Body.Close()
		testutil.RequireStatus(t, resp2, http.StatusOK)

		var count int
		row := env.DB.QueryRow(env.Ctx,
			`SELECT COUNT(*) FROM codex_rollouts WHERE user_id = $1 AND thread_uuid = $2`,
			user.ID, rootUUID)
		if err := row.Scan(&count); err != nil {
			t.Fatalf("count: %v", err)
		}
		if count != 1 {
			t.Errorf("row count after idempotent upserts = %d, want 1", count)
		}
	})

	t.Run("cross-user isolation: same thread_uuid from user B does not touch user A's row", func(t *testing.T) {
		env.CleanDB(t)

		userA := testutil.CreateTestUser(t, env, "cr-a@example.com", "A")
		userB := testutil.CreateTestUser(t, env, "cr-b@example.com", "B")
		apiKeyA := testutil.CreateTestAPIKeyWithToken(t, env, userA.ID, "A-Key")
		apiKeyB := testutil.CreateTestAPIKeyWithToken(t, env, userB.ID, "B-Key")
		sessA := testutil.CreateTestSessionWithProvider(t, env, userA.ID, "ext-a", "codex")
		sessB := testutil.CreateTestSessionWithProvider(t, env, userB.ID, "ext-b", "codex")

		ts := setupTestServerWithEnv(t, env)

		// Both users upload a rollout claiming the same thread_uuid, each to
		// their own session. Rows are keyed by (user_id, thread_uuid), so B's
		// upsert must create B's own row rather than re-point A's.
		for _, u := range []struct {
			name, token, sessionID string
		}{
			{"A", apiKeyA.RawToken, sessA},
			{"B", apiKeyB.RawToken, sessB},
		} {
			client := testutil.NewTestClient(t, ts).WithAPIKey(u.token)
			resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
				SessionID: u.sessionID,
				FileName:  "r.jsonl",
				FileType:  "transcript",
				FirstLine: 1,
				Lines:     []string{`{"x":1}`},
				Metadata: &api.SyncChunkMetadata{
					CodexRollout: &api.SyncCodexRolloutMetadata{
						ThreadUUID:  rootUUID,
						RolloutPath: "/r.jsonl",
					},
				},
			})
			if err != nil {
				t.Fatalf("%s upload: %v", u.name, err)
			}
			resp.Body.Close()
			testutil.RequireStatus(t, resp, http.StatusOK)
		}

		for _, want := range []struct {
			name      string
			userID    int64
			sessionID string
		}{
			{"A", userA.ID, sessA},
			{"B", userB.ID, sessB},
		} {
			var hosted string
			row := env.DB.QueryRow(env.Ctx,
				`SELECT hosted_session_id::text FROM codex_rollouts WHERE user_id = $1 AND thread_uuid = $2`,
				want.userID, rootUUID)
			if err := row.Scan(&hosted); err != nil {
				t.Fatalf("user %s rollout row: %v", want.name, err)
			}
			if hosted != want.sessionID {
				t.Errorf("user %s rollout hosted_session_id = %s, want %s", want.name, hosted, want.sessionID)
			}
		}
	})

	t.Run("cascade: deleting hosted session removes rollout", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-cas@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cr-cas", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "r.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"x":1}`},
			Metadata: &api.SyncChunkMetadata{
				CodexRollout: &api.SyncCodexRolloutMetadata{
					ThreadUUID:  rootUUID,
					RolloutPath: "/r.jsonl",
				},
			},
		})
		if err != nil {
			t.Fatalf("upload: %v", err)
		}
		resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		if _, err := env.DB.Exec(env.Ctx, "DELETE FROM sessions WHERE id = $1", sessionID); err != nil {
			t.Fatalf("delete session: %v", err)
		}

		var count int
		row := env.DB.QueryRow(env.Ctx,
			`SELECT COUNT(*) FROM codex_rollouts WHERE user_id = $1 AND thread_uuid = $2`,
			user.ID, rootUUID)
		if err := row.Scan(&count); err != nil {
			t.Fatalf("count: %v", err)
		}
		if count != 0 {
			t.Errorf("rollouts after session delete = %d, want 0", count)
		}
	})

	t.Run("forward-compat: unknown field in codex_rollout JSON is ignored", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cr-fwd@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-cr-fwd", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Send a raw JSON body so we can include a field the Go struct doesn't know about.
		rawBody := fmt.Sprintf(`{
			"session_id": %q,
			"file_name": "r.jsonl",
			"file_type": "transcript",
			"first_line": 1,
			"lines": ["{\"x\":1}"],
			"metadata": {
				"codex_rollout": {
					"thread_uuid": %q,
					"rollout_path": "/r.jsonl",
					"future_field_that_does_not_exist_yet": "ignore me"
				}
			}
		}`, sessionID, rootUUID)

		resp, err := client.Post("/api/v1/sync/chunk", []byte(rawBody))
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)
	})
}

// =============================================================================
// Cursor provider (4r41) — sync intake accepts provider: "cursor"
//
// Cursor agent-transcript JSONL carries NO per-line timestamps, so the chunk
// handler must NOT attempt per-line extraction for cursor. The only timing
// signal is metadata.latest_message_at, supplied by the CLI from meta.json's
// updatedAtMs. These tests pin that contract end-to-end.
// =============================================================================

func TestSyncCursor_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	cursor := models.ProviderCursor

	t.Run("init creates a cursor session and echoes the provider", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		reqBody := api.SyncInitRequest{
			ExternalID:     "cursor-session-1",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-1.jsonl",
			Metadata:       &api.SyncInitMetadata{CWD: "/home/user/project"},
			Provider:       &cursor,
		}

		resp, err := client.Post("/api/v1/sync/init", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncInitResponse
		testutil.ParseJSON(t, resp, &result)
		if result.Provider != cursor {
			t.Errorf("response provider = %q, want %q", result.Provider, cursor)
		}

		var sessionType string
		row := env.DB.QueryRow(env.Ctx,
			"SELECT session_type FROM sessions WHERE external_id = $1 AND user_id = $2",
			"cursor-session-1", user.ID)
		if err := row.Scan(&sessionType); err != nil {
			t.Fatalf("failed to query session_type: %v", err)
		}
		if sessionType != cursor {
			t.Errorf("session_type = %q, want %q", sessionType, cursor)
		}
	})

	t.Run("chunk with latest_message_at metadata sets session last_message_at", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-ts",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-ts.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		want := time.Date(2026, 6, 15, 12, 30, 0, 0, time.UTC)
		reqBody := api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-ts.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			// Cursor lines carry no timestamps at all.
			Lines: []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
			Metadata: &api.SyncChunkMetadata{
				LatestMessageAt: &want,
			},
		}

		resp, err := client.Post("/api/v1/sync/chunk", reqBody)
		if err != nil {
			t.Fatalf("chunk failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var lastMessageAt *time.Time
		row := env.DB.QueryRow(env.Ctx,
			"SELECT last_message_at FROM sessions WHERE id = $1", sessionID)
		if err := row.Scan(&lastMessageAt); err != nil {
			t.Fatalf("query last_message_at: %v", err)
		}
		if lastMessageAt == nil {
			t.Fatal("last_message_at is NULL; metadata.latest_message_at was not applied")
		}
		if !lastMessageAt.UTC().Equal(want) {
			t.Errorf("last_message_at = %v, want %v", lastMessageAt.UTC(), want)
		}
	})

	t.Run("chunk with far-future latest_message_at leaves last_message_at NULL", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-future-ts",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-future-ts.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		// Year-9999 is unambiguously >48h in the future regardless of the test
		// host's clock. A hostile/buggy client supplies it to pin the session to
		// the top of every recency-sorted listing; the intake must drop it.
		future := time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-future-ts.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
			Metadata: &api.SyncChunkMetadata{
				LatestMessageAt: &future,
			},
		})
		if err != nil {
			t.Fatalf("chunk failed: %v", err)
		}
		defer resp.Body.Close()
		// The transcript content is still persisted (200); only the bad timestamp is dropped.
		testutil.RequireStatus(t, resp, http.StatusOK)

		var lastMessageAt *time.Time
		row := env.DB.QueryRow(env.Ctx,
			"SELECT last_message_at FROM sessions WHERE id = $1", sessionID)
		if err := row.Scan(&lastMessageAt); err != nil {
			t.Fatalf("query last_message_at: %v", err)
		}
		if lastMessageAt != nil {
			t.Errorf("last_message_at = %v, want NULL (far-future metadata must be clamped/dropped)", lastMessageAt)
		}
	})

	t.Run("chunk without latest_message_at leaves last_message_at NULL", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-no-ts",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-no-ts.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-no-ts.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
		})
		if err != nil {
			t.Fatalf("chunk failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var lastMessageAt *time.Time
		row := env.DB.QueryRow(env.Ctx,
			"SELECT last_message_at FROM sessions WHERE id = $1", sessionID)
		if err := row.Scan(&lastMessageAt); err != nil {
			t.Fatalf("query last_message_at: %v", err)
		}
		if lastMessageAt != nil {
			t.Errorf("last_message_at = %v, want NULL (no timestamp source for cursor without metadata)", lastMessageAt)
		}
	})

	t.Run("chunk with earlier created_at lowers first_seen", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-created",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-created.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		// first_seen is set at init (≈now). A created_at well in the past must
		// lower it to refine the interpolation start anchor.
		var firstSeenBefore time.Time
		if err := env.DB.QueryRow(env.Ctx, "SELECT first_seen FROM sessions WHERE id = $1", sessionID).Scan(&firstSeenBefore); err != nil {
			t.Fatalf("query first_seen: %v", err)
		}

		created := time.Date(2026, 6, 15, 9, 0, 0, 0, time.UTC)
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-created.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
			Metadata: &api.SyncChunkMetadata{
				CreatedAt: &created,
			},
		})
		if err != nil {
			t.Fatalf("chunk failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var firstSeenAfter time.Time
		if err := env.DB.QueryRow(env.Ctx, "SELECT first_seen FROM sessions WHERE id = $1", sessionID).Scan(&firstSeenAfter); err != nil {
			t.Fatalf("query first_seen after: %v", err)
		}
		if !firstSeenAfter.UTC().Equal(created) {
			t.Errorf("first_seen = %v, want lowered to created_at %v", firstSeenAfter.UTC(), created)
		}
		if !firstSeenAfter.Before(firstSeenBefore) {
			t.Errorf("first_seen was not lowered: before=%v after=%v", firstSeenBefore, firstSeenAfter)
		}
	})

	t.Run("chunk with later created_at does not raise first_seen", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-created-late",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-created-late.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		var firstSeenBefore time.Time
		if err := env.DB.QueryRow(env.Ctx, "SELECT first_seen FROM sessions WHERE id = $1", sessionID).Scan(&firstSeenBefore); err != nil {
			t.Fatalf("query first_seen: %v", err)
		}

		// A created_at AFTER the current first_seen must not push first_seen
		// forward — first_seen is a high-water-mark floor, only lowered.
		later := firstSeenBefore.Add(time.Hour)
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-created-late.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
			Metadata: &api.SyncChunkMetadata{
				CreatedAt: &later,
			},
		})
		if err != nil {
			t.Fatalf("chunk failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var firstSeenAfter time.Time
		if err := env.DB.QueryRow(env.Ctx, "SELECT first_seen FROM sessions WHERE id = $1", sessionID).Scan(&firstSeenAfter); err != nil {
			t.Fatalf("query first_seen after: %v", err)
		}
		if !firstSeenAfter.UTC().Equal(firstSeenBefore.UTC()) {
			t.Errorf("first_seen changed from %v to %v; a later created_at must not raise it", firstSeenBefore, firstSeenAfter)
		}
	})

	t.Run("chunk with far-future created_at leaves first_seen unchanged", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-created-future",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-created-future.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		var firstSeenBefore time.Time
		if err := env.DB.QueryRow(env.Ctx, "SELECT first_seen FROM sessions WHERE id = $1", sessionID).Scan(&firstSeenBefore); err != nil {
			t.Fatalf("query first_seen: %v", err)
		}

		// Year-9999 created_at is dropped by the same future-clamp the other
		// metadata timestamps use; first_seen stays put.
		future := time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-created-future.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
			Metadata: &api.SyncChunkMetadata{
				CreatedAt: &future,
			},
		})
		if err != nil {
			t.Fatalf("chunk failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var firstSeenAfter time.Time
		if err := env.DB.QueryRow(env.Ctx, "SELECT first_seen FROM sessions WHERE id = $1", sessionID).Scan(&firstSeenAfter); err != nil {
			t.Fatalf("query first_seen after: %v", err)
		}
		if !firstSeenAfter.UTC().Equal(firstSeenBefore.UTC()) {
			t.Errorf("first_seen changed from %v to %v; far-future created_at must be clamped/ignored", firstSeenBefore, firstSeenAfter)
		}
	})

	// nfbe: Cursor's CLI-supplied first_user_message arrives wrapped in the same
	// <user_query> envelope as the transcript. The session-list title must show
	// the human prompt, not the raw tags — so intake extracts <user_query> for
	// cursor sessions before validating/storing first_user_message.
	t.Run("chunk extracts <user_query> from a cursor first_user_message", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-fum",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-fum.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		wrapped := "<user_query>\ndoes gh repo have any outstanding dependabot alerts?\n</user_query>"
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-fum.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
			Metadata: &api.SyncChunkMetadata{
				FirstUserMessage: &wrapped,
			},
		})
		if err != nil {
			t.Fatalf("chunk failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var firstUserMessage *string
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT first_user_message FROM sessions WHERE id = $1", sessionID).Scan(&firstUserMessage); err != nil {
			t.Fatalf("query first_user_message: %v", err)
		}
		if firstUserMessage == nil {
			t.Fatal("first_user_message is NULL; the cleaned prompt was not stored")
		}
		if *firstUserMessage != "does gh repo have any outstanding dependabot alerts?" {
			t.Errorf("first_user_message = %q, want the extracted prompt", *firstUserMessage)
		}
	})

	// A cursor first_user_message that carries NO envelope is stored verbatim
	// (never dropped) — the extraction falls back to the raw text.
	t.Run("chunk stores a cursor first_user_message without an envelope verbatim", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-fum-plain",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-fum-plain.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		plain := "plain prompt with no envelope"
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-fum-plain.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
			Metadata: &api.SyncChunkMetadata{
				FirstUserMessage: &plain,
			},
		})
		if err != nil {
			t.Fatalf("chunk failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var firstUserMessage *string
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT first_user_message FROM sessions WHERE id = $1", sessionID).Scan(&firstUserMessage); err != nil {
			t.Fatalf("query first_user_message: %v", err)
		}
		if firstUserMessage == nil || *firstUserMessage != plain {
			t.Errorf("first_user_message = %v, want %q stored verbatim", firstUserMessage, plain)
		}
	})

	// An empty <user_query> envelope must not overwrite the title with "" — the
	// field is dropped so the existing value (here: none) is preserved.
	t.Run("chunk drops an empty-query cursor first_user_message", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-empty-q",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-empty-q.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		emptyQuery := "<user_query>   </user_query>"
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-empty-q.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
			Metadata: &api.SyncChunkMetadata{
				FirstUserMessage: &emptyQuery,
			},
		})
		if err != nil {
			t.Fatalf("chunk failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var firstUserMessage *string
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT first_user_message FROM sessions WHERE id = $1", sessionID).Scan(&firstUserMessage); err != nil {
			t.Fatalf("query first_user_message: %v", err)
		}
		if firstUserMessage != nil {
			t.Errorf("first_user_message = %q, want NULL (empty query must not write a blank title)", *firstUserMessage)
		}
	})

	// A non-cursor provider's first_user_message is NOT run through the cursor
	// envelope extractor — its raw value (envelope-shaped or not) is stored as-is.
	t.Run("non-cursor first_user_message is not envelope-stripped", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "claude-fum")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Same envelope-shaped text, but a default (claude-code) session: stored verbatim.
		wrapped := "<user_query>not cursor, keep verbatim</user_query>"
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"type":"user","message":"hi"}`},
			Metadata: &api.SyncChunkMetadata{
				FirstUserMessage: &wrapped,
			},
		})
		if err != nil {
			t.Fatalf("chunk failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var firstUserMessage *string
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT first_user_message FROM sessions WHERE id = $1", sessionID).Scan(&firstUserMessage); err != nil {
			t.Fatalf("query first_user_message: %v", err)
		}
		if firstUserMessage == nil || *firstUserMessage != wrapped {
			t.Errorf("first_user_message = %v, want %q stored verbatim for a non-cursor provider", firstUserMessage, wrapped)
		}
	})

	// zsr6: a cursor chunk carrying metadata.model persists the model into the
	// cursor_session_meta sidecar (the analytics step reads it back for
	// models_used).
	t.Run("chunk with metadata.model persists into cursor_session_meta", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-model",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-model.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		model := "composer-2.5"
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-model.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
			Metadata: &api.SyncChunkMetadata{
				Model: &model,
			},
		})
		if err != nil {
			t.Fatalf("chunk failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var stored string
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT model FROM cursor_session_meta WHERE session_id = $1", sessionID).Scan(&stored); err != nil {
			t.Fatalf("query cursor_session_meta.model: %v", err)
		}
		if stored != model {
			t.Errorf("cursor_session_meta.model = %q, want %q", stored, model)
		}
	})

	// zsr6 regression: a cursor chunk with no metadata.model writes no sidecar
	// row (analytics then leaves models_used empty, never invents a model).
	t.Run("chunk without metadata.model writes no cursor_session_meta row", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-no-model",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-no-model.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-no-model.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
		})
		if err != nil {
			t.Fatalf("chunk failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var count int
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM cursor_session_meta WHERE session_id = $1", sessionID).Scan(&count); err != nil {
			t.Fatalf("count cursor_session_meta rows: %v", err)
		}
		if count != 0 {
			t.Errorf("cursor_session_meta row count = %d, want 0 (no model → no row)", count)
		}
	})

	// zsr6: first-non-empty-wins — a second chunk with a different model must not
	// clobber the first recovered model.
	t.Run("second chunk model does not clobber the first", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-model-fww",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-model-fww.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		first := "composer-2.5"
		firstResp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-model-fww.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
			Metadata:  &api.SyncChunkMetadata{Model: &first},
		})
		if err != nil {
			t.Fatalf("first chunk failed: %v", err)
		}
		firstResp.Body.Close()

		second := "gpt-5"
		secondResp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-model-fww.jsonl",
			FileType:  "transcript",
			FirstLine: 2,
			Lines:     []string{`{"role":"assistant","message":{"content":[{"type":"text","text":"ok"}]}}`},
			Metadata:  &api.SyncChunkMetadata{Model: &second},
		})
		if err != nil {
			t.Fatalf("second chunk failed: %v", err)
		}
		defer secondResp.Body.Close()
		testutil.RequireStatus(t, secondResp, http.StatusOK)

		var stored string
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT model FROM cursor_session_meta WHERE session_id = $1", sessionID).Scan(&stored); err != nil {
			t.Fatalf("query cursor_session_meta.model: %v", err)
		}
		if stored != first {
			t.Errorf("cursor_session_meta.model = %q, want %q (first non-empty model wins)", stored, first)
		}
	})

	// zsr6: an over-length model is rejected at the wire (400), no row written.
	t.Run("over-length metadata.model is rejected", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-model-long",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-model-long.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		long := strings.Repeat("x", validation.MaxCursorModelLength+1)
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "cursor-session-model-long.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
			Metadata:  &api.SyncChunkMetadata{Model: &long},
		})
		if err != nil {
			t.Fatalf("chunk failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	// wc9t: cursor sessions accept `file_type=agent` for subagent transcript
	// files (agent-transcripts/<root>/subagents/<uuid>.jsonl), uploaded under the
	// root's hosted session. The subagent uses the identical line envelope as the
	// main thread. The upload must succeed, record file_type='agent', and — like
	// the codex subagent path — NOT advance the root session's last_message_at
	// (Cursor has no per-line timestamps anyway; the extraction gate keys on
	// file_type=='transcript').
	t.Run("accepts file_type=agent for cursor session (subagent transcript)", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "cursor-agent@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		initResp, err := client.Post("/api/v1/sync/init", api.SyncInitRequest{
			ExternalID:     "cursor-session-agent",
			TranscriptPath: "/home/user/.cursor/projects/p/agent-transcripts/cursor-session-agent.jsonl",
			Provider:       &cursor,
		})
		if err != nil {
			t.Fatalf("init failed: %v", err)
		}
		var initResult api.SyncInitResponse
		testutil.ParseJSON(t, initResp, &initResult)
		initResp.Body.Close()
		sessionID := initResult.SessionID

		// Subagent file under the same session, uploaded as file_type=agent.
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "subagents/9c4d4938-subagent.jsonl",
			FileType:  "agent",
			FirstLine: 1,
			Lines: []string{
				`{"role":"user","message":{"content":[{"type":"text","text":"<user_query>\nAudit callers.\n</user_query>"}]}}`,
				`{"role":"assistant","message":{"content":[{"type":"text","text":"Done."},{"type":"tool_use","name":"UpdateCurrentStep","input":{"current_step":"Summarizing","final_summary":"done","completed_subtitle":"done"}},{"type":"tool_use","name":"Grep","input":{"pattern":"handleSession","path":"internal"}}]}}`,
				`{"type":"turn_ended","status":"success"}`,
			},
		})
		if err != nil {
			t.Fatalf("agent chunk failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		// sync_files row records file_type='agent'.
		var storedFileType string
		var lastSyncedLine int
		if err := env.DB.QueryRow(env.Ctx,
			`SELECT file_type, last_synced_line FROM sync_files
			 WHERE session_id = $1 AND file_name = $2`,
			sessionID, "subagents/9c4d4938-subagent.jsonl").
			Scan(&storedFileType, &lastSyncedLine); err != nil {
			t.Fatalf("query sync_files: %v", err)
		}
		if storedFileType != "agent" {
			t.Errorf("sync_files.file_type = %q, want %q", storedFileType, "agent")
		}
		if lastSyncedLine != 3 {
			t.Errorf("sync_files.last_synced_line = %d, want 3", lastSyncedLine)
		}

		// Subagent activity must NOT advance the root session's last_message_at.
		var lastMessageAt *time.Time
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT last_message_at FROM sessions WHERE id = $1", sessionID).
			Scan(&lastMessageAt); err != nil {
			t.Fatalf("query last_message_at: %v", err)
		}
		if lastMessageAt != nil {
			t.Errorf("last_message_at = %v, want NULL (cursor subagent agent-file upload must not advance root activity)", lastMessageAt)
		}
	})
}

// =============================================================================
// POST /api/v1/sync/chunk - Codex first_user_message derivation (tgxn)
//
// Codex sessions never carry a summary, so list visibility rests entirely on
// first_user_message. When the CLI omits that metadata field the backend
// derives it from the chunk's own event_msg lines. Line shapes below are the
// ones captured from real rollouts (see internal/codex/firstuser_test.go).
// =============================================================================

// codexModernUserMessageLine builds a >=0.149.1 event_msg → item_completed →
// UserMessage line carrying text.
func codexModernUserMessageLine(t *testing.T, text string) string {
	t.Helper()
	line, err := json.Marshal(map[string]any{
		"timestamp": "2026-09-10T21:44:11.768Z",
		"ordinal":   9,
		"type":      "event_msg",
		"payload": map[string]any{
			"type":      "item_completed",
			"thread_id": "01a08d46-8735-7c00-b558-f23eb1ce6cbc",
			"item": map[string]any{
				"type":    "UserMessage",
				"id":      "01a08d47-3ef8-75a0-9e73-cb16a9ec747d",
				"content": []any{map[string]any{"type": "text", "text": text, "text_elements": []any{}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal codex line: %v", err)
	}
	return string(line)
}

// codexOldEraUserMessageLine builds a <=0.130.0 event_msg → user_message line.
func codexOldEraUserMessageLine(t *testing.T, text string) string {
	t.Helper()
	line, err := json.Marshal(map[string]any{
		"timestamp": "2026-05-18T15:26:28.570Z",
		"type":      "event_msg",
		"payload": map[string]any{
			"type":          "user_message",
			"message":       text,
			"images":        []any{},
			"local_images":  []any{},
			"text_elements": []any{},
		},
	})
	if err != nil {
		t.Fatalf("marshal codex line: %v", err)
	}
	return string(line)
}

// codexPreambleLines are the lines that precede the first human prompt in every
// real rollout: session meta, task_started, and the injected-context
// response_items the derivation must never read.
func codexPreambleLines() []string {
	return []string{
		`{"timestamp":"2026-09-10T21:44:00.000Z","type":"session_meta","payload":{"id":"01a08d46","cwd":"/home/u/dev/example","cli_version":"0.154.0"}}`,
		`{"timestamp":"2026-09-10T21:44:10.000Z","type":"event_msg","payload":{"type":"task_started","turn_id":"01a08d47","started_at":1789076650}}`,
		`{"timestamp":"2026-09-10T21:44:10.500Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>\n  <cwd>/home/u/dev/example</cwd>\n</environment_context>"}]}}`,
		`{"timestamp":"2026-09-10T21:44:10.900Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"# AGENTS.md instructions for /home/u/dev/example\n\n<INSTRUCTIONS>\nUse pnpm.\n</INSTRUCTIONS>"}]}}`,
	}
}

func queryFirstUserMessage(t *testing.T, env *testutil.TestEnvironment, sessionID string) *string {
	t.Helper()
	var firstUserMessage *string
	row := env.DB.QueryRow(env.Ctx, "SELECT first_user_message FROM sessions WHERE id = $1", sessionID)
	if err := row.Scan(&firstUserMessage); err != nil {
		t.Fatalf("query first_user_message: %v", err)
	}
	return firstUserMessage
}

func TestSyncChunk_CodexFirstUserMessageDerivation_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("derives first_user_message from a modern rollout chunk when the client omits it", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "codex-modern@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		webToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-codex-modern", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		const prompt = "explore this project and review my draft post"
		lines := append(codexPreambleLines(), codexModernUserMessageLine(t, prompt))

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     lines,
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		got := queryFirstUserMessage(t, env, sessionID)
		if got == nil || *got != prompt {
			t.Fatalf("first_user_message = %v, want %q", got, prompt)
		}

		// The whole point of the derivation: the session becomes listable.
		listClient := testutil.NewTestClient(t, ts).WithSession(webToken)
		listResp, err := listClient.Get("/api/v1/sessions")
		if err != nil {
			t.Fatalf("list request: %v", err)
		}
		defer listResp.Body.Close()
		testutil.RequireStatus(t, listResp, http.StatusOK)

		var result struct {
			Sessions []struct {
				ID               string  `json:"id"`
				FirstUserMessage *string `json:"first_user_message"`
			} `json:"sessions"`
		}
		testutil.ParseJSON(t, listResp, &result)
		if len(result.Sessions) != 1 || result.Sessions[0].ID != sessionID {
			t.Fatalf("expected the derived codex session to be listable, got %+v", result.Sessions)
		}
	})

	t.Run("derives first_user_message from an old-era rollout chunk", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "codex-old@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-codex-old", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		const prompt = "add a retry to the uploader"
		lines := append(codexPreambleLines(), codexOldEraUserMessageLine(t, prompt))

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     lines,
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		got := queryFirstUserMessage(t, env, sessionID)
		if got == nil || *got != prompt {
			t.Errorf("first_user_message = %v, want %q", got, prompt)
		}
	})

	t.Run("derives the first user message, not a later one", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "codex-first@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-codex-first", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		const prompt = "the first thing I typed"
		lines := append(codexPreambleLines(),
			codexModernUserMessageLine(t, prompt),
			codexModernUserMessageLine(t, "a follow-up prompt"),
		)

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     lines,
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		got := queryFirstUserMessage(t, env, sessionID)
		if got == nil || *got != prompt {
			t.Errorf("first_user_message = %v, want %q", got, prompt)
		}
	})

	t.Run("client-supplied first_user_message wins verbatim", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "codex-client-wins@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-codex-client", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		lines := append(codexPreambleLines(), codexModernUserMessageLine(t, "derived value"))

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     lines,
			Metadata:  &api.SyncChunkMetadata{FirstUserMessage: new("client supplied value")},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		got := queryFirstUserMessage(t, env, sessionID)
		if got == nil || *got != "client supplied value" {
			t.Errorf("first_user_message = %v, want %q", got, "client supplied value")
		}
	})

	t.Run("no derivation for chunks after the first", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "codex-latechunk@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-codex-late", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Chunk 1 carries only injected context, so nothing is derivable from it.
		preamble := codexPreambleLines()
		resp1, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     preamble,
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		resp1.Body.Close()
		testutil.RequireStatus(t, resp1, http.StatusOK)

		// Chunk 2 does carry a human prompt, but derivation is first-chunk-only:
		// self-healing a session whose chunk 1 predates this fix is nbrd's job.
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout.jsonl",
			FileType:  "transcript",
			FirstLine: len(preamble) + 1,
			Lines:     []string{codexModernUserMessageLine(t, "not the first chunk")},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		if got := queryFirstUserMessage(t, env, sessionID); got != nil {
			t.Errorf("first_user_message = %q, want NULL for a non-first chunk", *got)
		}
	})

	t.Run("underivable chunk leaves the column NULL", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "codex-null@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-codex-null", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Preamble only: injected context response_items and no event_msg user
		// message. An empty derivation must never become an empty-string title.
		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     codexPreambleLines(),
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		if got := queryFirstUserMessage(t, env, sessionID); got != nil {
			t.Errorf("first_user_message = %q, want NULL", *got)
		}
	})

	t.Run("oversized derived value is truncated on a rune boundary, not rejected", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "codex-long@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-codex-long", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// 2-byte runes so a naive byte slice would split one mid-rune.
		longPrompt := strings.Repeat("é", validation.MaxFirstUserMessageLength)
		lines := append(codexPreambleLines(), codexModernUserMessageLine(t, longPrompt))

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "rollout.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     lines,
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		got := queryFirstUserMessage(t, env, sessionID)
		if got == nil {
			t.Fatal("first_user_message = NULL, want a truncated value")
		}
		if len(*got) > validation.MaxFirstUserMessageLength {
			t.Errorf("first_user_message is %d bytes, want <= %d", len(*got), validation.MaxFirstUserMessageLength)
		}
		if !utf8.ValidString(*got) {
			t.Error("first_user_message is not valid UTF-8 — truncation split a rune")
		}
		if !strings.HasPrefix(longPrompt, *got) {
			t.Error("first_user_message is not a prefix of the derived value")
		}
		// A truncation that threw away nearly everything would defeat the point.
		if len(*got) < validation.MaxFirstUserMessageLength-4 {
			t.Errorf("first_user_message is %d bytes, want close to the %d-byte limit",
				len(*got), validation.MaxFirstUserMessageLength)
		}
	})

	t.Run("no derivation for non-codex providers", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "codex-other-provider@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-claude-shaped", string(models.ProviderClaudeCode))

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "transcript.jsonl",
			FileType:  "transcript",
			FirstLine: 1,
			Lines:     []string{codexModernUserMessageLine(t, "codex-shaped line on a claude session")},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		if got := queryFirstUserMessage(t, env, sessionID); got != nil {
			t.Errorf("first_user_message = %q, want NULL for a non-codex provider", *got)
		}
	})

	t.Run("no derivation for non-transcript file types", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "codex-agentfile@example.com", "User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "K")
		sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "ext-codex-agent", "codex")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
			SessionID: sessionID,
			FileName:  "agent-rollout.jsonl",
			FileType:  "agent",
			FirstLine: 1,
			Lines:     []string{codexModernUserMessageLine(t, "subagent prompt")},
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		if got := queryFirstUserMessage(t, env, sessionID); got != nil {
			t.Errorf("first_user_message = %q, want NULL for an agent file", *got)
		}
	})
}
