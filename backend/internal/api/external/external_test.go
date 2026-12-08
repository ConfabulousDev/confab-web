package external_test

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/api"
	"github.com/ConfabulousDev/confab-web/internal/api/apitest"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// =============================================================================
// Condensed Transcript API — HTTP Integration Tests
//
// Tests the external condensed transcript endpoint through the full HTTP stack
// including authentication (API key), the canonical access model, and
// transcript download from S3.
// =============================================================================

func TestCondensedTranscript_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}
	env := testutil.SetupTestEnvironment(t)

	t.Run("owner can fetch own session transcript by UUID", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-123", testutil.TestSessionFullOpts{
			Summary:          "Test session summary",
			FirstUserMessage: "Hello",
			RepoURL:          "https://github.com/org/repo.git",
			Branch:           "main",
		})

		// Upload a valid transcript to S3
		transcript := validTestTranscript()
		testutil.UploadTestTranscript(t, env, user.ID, models.ProviderClaudeCode, "ext-123", "transcript.jsonl", transcript)

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/condensed-transcript")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.CondensedTranscriptResponse
		testutil.ParseJSON(t, resp, &result)

		// Verify metadata
		if result.Metadata.SessionID != sessionID {
			t.Errorf("expected session_id %q, got %q", sessionID, result.Metadata.SessionID)
		}
		if result.Metadata.ExternalID != "ext-123" {
			t.Errorf("expected external_id %q, got %q", "ext-123", result.Metadata.ExternalID)
		}
		if result.Metadata.Title != "Test session summary" {
			t.Errorf("expected title %q, got %q", "Test session summary", result.Metadata.Title)
		}
		if result.Metadata.Repo == nil || *result.Metadata.Repo != "org/repo" {
			t.Errorf("expected repo %q, got %v", "org/repo", result.Metadata.Repo)
		}
		if result.Metadata.Branch == nil || *result.Metadata.Branch != "main" {
			t.Errorf("expected branch %q, got %v", "main", result.Metadata.Branch)
		}

		// Verify transcript is non-empty XML
		if result.Transcript == "" {
			t.Error("expected non-empty transcript")
		}
		if !strings.Contains(result.Transcript, "<transcript>") {
			t.Error("expected transcript to contain <transcript> tag")
		}
	})

	// estimated_cost_usd comes from the cached tokens_v2 card's total_cost_usd
	// and is emitted only when tokens_v2 carries per-provider data; analytics is
	// the cards map, which no longer carries a flat "tokens" card.
	t.Run("estimated_cost_usd comes from tokens_v2 total_cost_usd", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-123", testutil.TestSessionFullOpts{
			Summary: "Cost test",
		})
		testutil.UploadTestTranscript(t, env, user.ID, models.ProviderClaudeCode, "ext-123", "transcript.jsonl", validTestTranscript())
		testutil.SeedTokensV2Card(t, env, sessionID, analytics.TokensV2Data{
			TotalCostUSD: "1.25",
			TotalInput:   1000,
			TotalOutput:  500,
			ByProvider: map[string]analytics.TokensV2Provider{
				"anthropic": {CostUSD: "1.25", Models: map[string]analytics.TokensV2Model{
					"claude-opus-4": {Input: 1000, Output: 500, CostUSD: "1.25"},
				}},
			},
		})

		result := fetchCondensedTranscript(t, env, apiKey.RawToken, sessionID)

		if result.Metadata.EstimatedCostUSD == nil || *result.Metadata.EstimatedCostUSD != 1.25 {
			t.Errorf("estimated_cost_usd = %v, want 1.25 (tokens_v2 total_cost_usd)", result.Metadata.EstimatedCostUSD)
		}
		if _, ok := result.Metadata.Analytics["tokens_v2"]; !ok {
			t.Errorf("analytics must carry the tokens_v2 card, got %v", result.Metadata.Analytics)
		}
		if _, ok := result.Metadata.Analytics["tokens"]; ok {
			t.Error("analytics must not carry the removed flat tokens card")
		}
	})

	t.Run("estimated_cost_usd omitted when tokens_v2 has no provider data", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-123", testutil.TestSessionFullOpts{
			Summary: "Token-less test",
		})
		testutil.UploadTestTranscript(t, env, user.ID, models.ProviderClaudeCode, "ext-123", "transcript.jsonl", validTestTranscript())
		testutil.SeedTokensV2Card(t, env, sessionID, analytics.TokensV2Data{
			TotalCostUSD: "0",
			ByProvider:   map[string]analytics.TokensV2Provider{},
		})

		result := fetchCondensedTranscript(t, env, apiKey.RawToken, sessionID)

		if result.Metadata.EstimatedCostUSD != nil {
			t.Errorf("estimated_cost_usd = %v, want omitted for a token-less session", *result.Metadata.EstimatedCostUSD)
		}
		if _, ok := result.Metadata.Analytics["tokens_v2"]; ok {
			t.Error("analytics must not carry an empty tokens_v2 card")
		}
	})

	t.Run("no API key returns 401", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-123", testutil.TestSessionFullOpts{
			Summary: "Test session",
		})

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts) // no API key

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/condensed-transcript")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusUnauthorized)
	})

	t.Run("non-owner without share gets 404", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		other := testutil.CreateTestUser(t, env, "other@example.com", "Other")
		otherKey := testutil.CreateTestAPIKeyWithToken(t, env, other.ID, "Other Key")

		sessionID := testutil.CreateTestSessionFull(t, env, owner.ID, "ext-123", testutil.TestSessionFullOpts{
			Summary: "Owner's session",
		})

		transcript := validTestTranscript()
		testutil.UploadTestTranscript(t, env, owner.ID, models.ProviderClaudeCode, "ext-123", "transcript.jsonl", transcript)

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(otherKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/condensed-transcript")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("recipient share grants access", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
		recipientKey := testutil.CreateTestAPIKeyWithToken(t, env, recipient.ID, "Recipient Key")

		sessionID := testutil.CreateTestSessionFull(t, env, owner.ID, "ext-123", testutil.TestSessionFullOpts{
			Summary: "Shared session",
		})

		transcript := validTestTranscript()
		testutil.UploadTestTranscript(t, env, owner.ID, models.ProviderClaudeCode, "ext-123", "transcript.jsonl", transcript)

		// Share with recipient
		testutil.CreateTestShare(t, env, sessionID, false, nil, []string{"recipient@example.com"})

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(recipientKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/condensed-transcript")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.CondensedTranscriptResponse
		testutil.ParseJSON(t, resp, &result)

		if result.Transcript == "" {
			t.Error("expected non-empty transcript for shared session")
		}
	})

	t.Run("max_chars truncates transcript from beginning", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-123", testutil.TestSessionFullOpts{
			Summary: "Truncation test",
		})

		testutil.UploadTestTranscript(t, env, user.ID, models.ProviderClaudeCode, "ext-123", "transcript.jsonl", longTestTranscript())

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// First get full transcript to know its length
		fullResp, err := client.Get("/api/v1/sessions/" + sessionID + "/condensed-transcript")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		var fullResult api.CondensedTranscriptResponse
		testutil.ParseJSON(t, fullResp, &fullResult)

		fullLen := len(fullResult.Transcript)
		if fullLen < 100 {
			t.Fatalf("transcript too short to test truncation: %d chars", fullLen)
		}

		// Now request with max_chars smaller than full
		maxChars := fullLen / 2
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/condensed-transcript?max_chars=" + strconv.Itoa(maxChars))
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}

		testutil.RequireStatus(t, resp, http.StatusOK)

		var truncResult api.CondensedTranscriptResponse
		testutil.ParseJSON(t, resp, &truncResult)

		if len(truncResult.Transcript) >= fullLen {
			t.Errorf("expected truncated transcript to be shorter than %d, got %d", fullLen, len(truncResult.Transcript))
		}
		if !strings.Contains(truncResult.Transcript, "[Transcript truncated") {
			t.Error("expected truncation header in transcript")
		}
	})

	t.Run("max_chars invalid value returns 400", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-123", testutil.TestSessionFullOpts{
			Summary: "Test session",
		})

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		// Non-numeric
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/condensed-transcript?max_chars=abc")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		resp.Body.Close()

		// Zero
		resp, err = client.Get("/api/v1/sessions/" + sessionID + "/condensed-transcript?max_chars=0")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		resp.Body.Close()

		// Negative
		resp, err = client.Get("/api/v1/sessions/" + sessionID + "/condensed-transcript?max_chars=-1")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		resp.Body.Close()
	})

	t.Run("session with no transcript returns 404", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		// CreateTestSession creates no sync file
		sessionID := testutil.CreateTestSession(t, env, user.ID, "ext-no-transcript")

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/condensed-transcript")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		// Session exists but has no sync files / transcript → 404
		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("nonexistent session UUID returns 404", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/00000000-0000-0000-0000-000000000000/condensed-transcript")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})
}

// =============================================================================
// Session Files API — HTTP Integration Tests
//
// Tests the file list and download endpoints through the full HTTP stack
// including API key authentication, canonical access model, and S3 download.
// =============================================================================

func TestSessionFiles_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}
	env := testutil.SetupTestEnvironment(t)

	t.Run("list files by UUID returns transcript and agent files", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-files-1", testutil.TestSessionFullOpts{
			Summary: "Files test session",
		})

		// Add agent sync files (transcript already created by CreateTestSessionFull)
		testutil.CreateTestSyncFile(t, env, sessionID, "agent-abc.jsonl", "agent", 50)
		testutil.CreateTestSyncFile(t, env, sessionID, "agent-def.jsonl", "agent", 30)

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/files")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SessionFilesResponse
		testutil.ParseJSON(t, resp, &result)

		if len(result.Files) != 3 {
			t.Fatalf("expected 3 files, got %d", len(result.Files))
		}

		// Verify file types present
		fileTypes := map[string]int{}
		for _, f := range result.Files {
			fileTypes[f.FileType]++
		}
		if fileTypes["transcript"] != 1 {
			t.Errorf("expected 1 transcript file, got %d", fileTypes["transcript"])
		}
		if fileTypes["agent"] != 2 {
			t.Errorf("expected 2 agent files, got %d", fileTypes["agent"])
		}
	})

	t.Run("list files returns empty array for session with no sync files", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		// SyncLines: -1 means no sync file created
		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-no-files", testutil.TestSessionFullOpts{
			Summary:   "No files session",
			SyncLines: -1,
		})

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/files")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SessionFilesResponse
		testutil.ParseJSON(t, resp, &result)

		if len(result.Files) != 0 {
			t.Errorf("expected 0 files, got %d", len(result.Files))
		}
	})

	t.Run("non-owner without share gets 404", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		other := testutil.CreateTestUser(t, env, "other@example.com", "Other")
		otherKey := testutil.CreateTestAPIKeyWithToken(t, env, other.ID, "Other Key")

		sessionID := testutil.CreateTestSessionFull(t, env, owner.ID, "ext-private", testutil.TestSessionFullOpts{
			Summary: "Private session",
		})

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(otherKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/files")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("recipient share grants file list access", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
		recipientKey := testutil.CreateTestAPIKeyWithToken(t, env, recipient.ID, "Recipient Key")

		sessionID := testutil.CreateTestSessionFull(t, env, owner.ID, "ext-shared", testutil.TestSessionFullOpts{
			Summary: "Shared session",
		})

		testutil.CreateTestShare(t, env, sessionID, false, nil, []string{"recipient@example.com"})

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(recipientKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/files")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SessionFilesResponse
		testutil.ParseJSON(t, resp, &result)

		if len(result.Files) != 1 {
			t.Errorf("expected 1 file, got %d", len(result.Files))
		}
	})

	t.Run("no API key returns 401", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-noauth", testutil.TestSessionFullOpts{
			Summary: "Test session",
		})

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts) // no API key

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/files")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusUnauthorized)
	})

	t.Run("nonexistent session UUID returns 404", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/00000000-0000-0000-0000-000000000000/files")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})
}

func TestSessionFileDownload_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}
	env := testutil.SetupTestEnvironment(t)

	t.Run("download file by UUID returns raw JSONL content", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-dl-1", testutil.TestSessionFullOpts{
			Summary: "Download test",
		})

		transcript := validTestTranscript()
		testutil.UploadTestTranscript(t, env, user.ID, models.ProviderClaudeCode, "ext-dl-1", "transcript.jsonl", transcript)

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/files/download?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		if ct := resp.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
			t.Errorf("expected Content-Type text/plain; charset=utf-8, got %q", ct)
		}

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("failed to read response body: %v", err)
		}

		if len(body) == 0 {
			t.Error("expected non-empty response body")
		}
		// Verify it contains JSONL content
		if !strings.Contains(string(body), `"type"`) {
			t.Error("expected JSONL content with type field")
		}
	})

	t.Run("download unknown file returns 404", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-dl-3", testutil.TestSessionFullOpts{
			Summary: "Unknown file test",
		})

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/files/download?file_name=nonexistent.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("download missing file_name param returns 400", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-dl-4", testutil.TestSessionFullOpts{
			Summary: "Missing param test",
		})

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/files/download")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("recipient share downloads the owner's file", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		recipient := testutil.CreateTestUser(t, env, "recipient@example.com", "Recipient")
		recipientKey := testutil.CreateTestAPIKeyWithToken(t, env, recipient.ID, "Recipient Key")

		sessionID := testutil.CreateTestSessionFull(t, env, owner.ID, "ext-dl-shared", testutil.TestSessionFullOpts{
			Summary: "Shared download",
		})
		transcript := validTestTranscript()
		testutil.UploadTestTranscript(t, env, owner.ID, models.ProviderClaudeCode, "ext-dl-shared", "transcript.jsonl", transcript)
		testutil.CreateTestShare(t, env, sessionID, false, nil, []string{"recipient@example.com"})

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(recipientKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/files/download?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("failed to read response body: %v", err)
		}
		if string(body) != string(transcript) {
			t.Errorf("recipient must download the owner's file bytes: got %d bytes, want %d", len(body), len(transcript))
		}
	})

	t.Run("non-owner without share cannot download", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		other := testutil.CreateTestUser(t, env, "other@example.com", "Other")
		otherKey := testutil.CreateTestAPIKeyWithToken(t, env, other.ID, "Other Key")

		sessionID := testutil.CreateTestSessionFull(t, env, owner.ID, "ext-dl-5", testutil.TestSessionFullOpts{
			Summary: "Private download",
		})

		transcript := validTestTranscript()
		testutil.UploadTestTranscript(t, env, owner.ID, models.ProviderClaudeCode, "ext-dl-5", "transcript.jsonl", transcript)

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(otherKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/files/download?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("no API key returns 401", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-dl-6", testutil.TestSessionFullOpts{
			Summary: "No auth download",
		})

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts) // no API key

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/files/download?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusUnauthorized)
	})

	t.Run("multi-chunk download streams the merged bytes and keeps Content-Disposition", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-dl-7", testutil.TestSessionFullOpts{
			Summary: "Streamed download",
		})

		// ~2.4MB over overlapping chunks: spans more than one 1MB flush interval.
		var lines []string
		for i := range 800 {
			n := strconv.Itoa(i)
			lines = append(lines, `{"type":"user","n":`+strconv.Itoa(i+1)+`,"pad":"`+strings.Repeat(n, 3000/len(n))+`"}`)
		}
		joined := func(ls []string) []byte { return []byte(strings.Join(ls, "\n") + "\n") }
		testutil.UploadTestChunk(t, env, user.ID, models.ProviderClaudeCode, "ext-dl-7", "transcript.jsonl", 1, 500, joined(lines[:500]))
		testutil.UploadTestChunk(t, env, user.ID, models.ProviderClaudeCode, "ext-dl-7", "transcript.jsonl", 401, 800, joined(lines[400:]))
		want := string(joined(lines))

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.RequestWithHeaders(http.MethodGet, "/api/v1/sessions/"+sessionID+"/files/download?file_name=transcript.jsonl", nil,
			map[string]string{"Accept-Encoding": "br"})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)
		if cd := resp.Header.Get("Content-Disposition"); cd != `attachment; filename="transcript.jsonl"` {
			t.Errorf("Content-Disposition = %q, want attachment; filename=\"transcript.jsonl\"", cd)
		}
		if ce := resp.Header.Get("Content-Encoding"); ce != "br" {
			t.Fatalf("Content-Encoding = %q, want br", ce)
		}
		body, err := io.ReadAll(brotli.NewReader(resp.Body))
		if err != nil {
			t.Fatalf("decoding br body: %v", err)
		}
		if string(body) != want {
			t.Errorf("download body: got %d bytes, want %d identical bytes", len(body), len(want))
		}
	})

	t.Run("download of a file with no chunks returns an empty 200", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSessionFull(t, env, user.ID, "ext-dl-8", testutil.TestSessionFullOpts{
			Summary: "No chunks yet",
		})

		ts := apitest.NewServer(t, env, apitest.Options{})
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/files/download?file_name=transcript.jsonl")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)
		if cd := resp.Header.Get("Content-Disposition"); cd != `attachment; filename="transcript.jsonl"` {
			t.Errorf("Content-Disposition = %q, want attachment; filename=\"transcript.jsonl\"", cd)
		}
		body, _ := io.ReadAll(resp.Body)
		if len(body) != 0 {
			t.Errorf("expected an empty body, got %d bytes", len(body))
		}
	})
}

// =============================================================================
// Test transcript helpers
// =============================================================================

// fetchCondensedTranscript GETs a session's condensed transcript with an API
// key and decodes the 200 response.
func fetchCondensedTranscript(t *testing.T, env *testutil.TestEnvironment, rawKey, sessionID string) api.CondensedTranscriptResponse {
	t.Helper()
	ts := apitest.NewServer(t, env, apitest.Options{})
	client := testutil.NewTestClient(t, ts).WithAPIKey(rawKey)
	resp, err := client.Get("/api/v1/sessions/" + sessionID + "/condensed-transcript")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	testutil.RequireStatus(t, resp, http.StatusOK)
	var result api.CondensedTranscriptResponse
	testutil.ParseJSON(t, resp, &result)
	return result
}

// validTestTranscript returns a minimal valid JSONL transcript that passes full validation.
// Includes all required fields: parentUuid, isSidechain, userType, cwd, sessionId, version,
// and for assistant messages: message.model, message.id, message.type, message.stop_sequence.
func validTestTranscript() []byte {
	return []byte(`{"type":"user","message":{"role":"user","content":"Hello"},"uuid":"u1","timestamp":"2025-01-01T00:00:00Z","parentUuid":null,"isSidechain":false,"userType":"external","cwd":"/test","sessionId":"test","version":"1.0"}
{"type":"assistant","message":{"id":"msg_01","type":"message","role":"assistant","model":"claude-sonnet-4-20250514","content":[{"type":"text","text":"Hi there! How can I help you today?"}],"usage":{"input_tokens":10,"output_tokens":8},"stop_reason":"end_turn","stop_sequence":null},"uuid":"a1","timestamp":"2025-01-01T00:00:01Z","parentUuid":"u1","isSidechain":false}
`)
}

// longTestTranscript returns a multi-exchange transcript for truncation testing.
func longTestTranscript() []byte {
	return []byte(`{"type":"user","message":{"role":"user","content":"First question: what is the meaning of life, the universe, and everything?"},"uuid":"u1","timestamp":"2025-01-01T00:00:00Z","parentUuid":null,"isSidechain":false,"userType":"external","cwd":"/test","sessionId":"test","version":"1.0"}
{"type":"assistant","message":{"id":"msg_01","type":"message","role":"assistant","model":"claude-sonnet-4-20250514","content":[{"type":"text","text":"The answer to the ultimate question of life, the universe, and everything is 42. This comes from Douglas Adams' Hitchhiker's Guide to the Galaxy."}],"usage":{"input_tokens":20,"output_tokens":30},"stop_reason":"end_turn","stop_sequence":null},"uuid":"a1","timestamp":"2025-01-01T00:00:01Z","parentUuid":"u1","isSidechain":false}
{"type":"user","message":{"role":"user","content":"Second question: can you explain quantum mechanics in simple terms for a beginner who has never studied physics?"},"uuid":"u2","timestamp":"2025-01-01T00:00:02Z","parentUuid":"a1","isSidechain":false,"userType":"external","cwd":"/test","sessionId":"test","version":"1.0"}
{"type":"assistant","message":{"id":"msg_02","type":"message","role":"assistant","model":"claude-sonnet-4-20250514","content":[{"type":"text","text":"Quantum mechanics describes the behavior of particles at the smallest scales. Unlike classical physics, particles can exist in multiple states simultaneously until observed. This is called superposition."}],"usage":{"input_tokens":30,"output_tokens":40},"stop_reason":"end_turn","stop_sequence":null},"uuid":"a2","timestamp":"2025-01-01T00:00:03Z","parentUuid":"u2","isSidechain":false}
{"type":"user","message":{"role":"user","content":"Third question: what are the best practices for writing clean, maintainable code in Go?"},"uuid":"u3","timestamp":"2025-01-01T00:00:04Z","parentUuid":"a2","isSidechain":false,"userType":"external","cwd":"/test","sessionId":"test","version":"1.0"}
{"type":"assistant","message":{"id":"msg_03","type":"message","role":"assistant","model":"claude-sonnet-4-20250514","content":[{"type":"text","text":"Key Go best practices include: use short variable names in small scopes, handle errors explicitly, prefer composition over inheritance, write table-driven tests, and keep interfaces small."}],"usage":{"input_tokens":25,"output_tokens":35},"stop_reason":"end_turn","stop_sequence":null},"uuid":"a3","timestamp":"2025-01-01T00:00:05Z","parentUuid":"u3","isSidechain":false}
`)
}
