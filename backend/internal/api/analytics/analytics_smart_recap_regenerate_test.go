package analytics_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/anthropic"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/recapquota"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// Characterization tests for POST /api/v1/sessions/{id}/analytics/smart-recap/regenerate
// (k6fk): they pin the endpoint's status codes and response shape so the
// shared attach/regenerate core can be refactored underneath them.

// regenLLMRecap is the fake LLM's recap. Both annotated items reference
// transcript id 1, so without message-ID clearing they resolve to a real
// message id.
const regenLLMRecap = `{"suggested_session_title": "Regenerated Title", "recap": "Regenerated recap.", "went_well": [{"text": "good", "message_id": 1}], "went_bad": [{"text": "bad", "message_id": 1}], "human_suggestions": [], "environment_suggestions": [], "default_context_suggestions": []}`

// newRegenLLM starts a fake Anthropic server that answers every request with
// regenLLMRecap.
func newRegenLLM(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(anthropic.MessagesResponse{
			ID: "msg_regen", Type: "message", Role: "assistant", StopReason: "end_turn",
			Content: []anthropic.ContentBlock{{Type: "text", Text: regenLLMRecap}},
			Usage:   anthropic.Usage{InputTokens: 10, OutputTokens: 5},
		})
	}))
	t.Cleanup(server.Close)
	return server
}

// setRegenEnv enables smart recap against the fake LLM with the given quota limit.
func setRegenEnv(t *testing.T, llmURL string, quotaLimit int) {
	t.Helper()
	t.Setenv("SMART_RECAP_ENABLED", "true")
	t.Setenv("SMART_RECAP_LLM_PROVIDER", "")
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("SMART_RECAP_MODEL", "test-model")
	t.Setenv("SMART_RECAP_QUOTA_LIMIT", fmt.Sprint(quotaLimit))
	t.Setenv("TEST_SMART_RECAP_BASE_URL", llmURL)
}

// seedRegenClaudeSession creates a Claude Code session with a one-line
// transcript owned by a new user, and returns the owner and the session id.
func seedRegenClaudeSession(t *testing.T, env *testutil.TestEnvironment, ext string) (*models.User, string) {
	t.Helper()
	user := testutil.CreateTestUser(t, env, ext+"@test.com", "Regen User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, ext)
	testutil.UploadTestChunk(t, env, user.ID, models.ProviderClaudeCode, ext, "transcript.jsonl", 1, 1, []byte(releaseTestTranscript))
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 1)
	return user, sessionID
}

// setQuotaCount bumps userID's smart recap compute count for this month to n.
func setQuotaCount(t *testing.T, env *testutil.TestEnvironment, userID int64, n int) {
	t.Helper()
	for range n {
		if err := recapquota.Increment(context.Background(), env.DB.Conn(), userID); err != nil {
			t.Fatalf("recapquota.Increment: %v", err)
		}
	}
}

// postRegenerate calls the regenerate endpoint as the given web session.
func postRegenerate(t *testing.T, env *testutil.TestEnvironment, token, sessionID string) *http.Response {
	t.Helper()
	ts := setupTestServerWithEnv(t, env)
	client := testutil.NewTestClient(t, ts).WithSession(token)
	resp, err := client.Post(fmt.Sprintf("/api/v1/sessions/%s/analytics/smart-recap/regenerate", sessionID), struct{}{})
	if err != nil {
		t.Fatalf("regenerate request failed: %v", err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// requireErrorMessage asserts the JSON error body names want.
func requireErrorMessage(t *testing.T, resp *http.Response, want string) {
	t.Helper()
	var body map[string]any
	testutil.ParseJSON(t, resp, &body)
	if got, _ := body["error"].(string); !strings.Contains(got, want) {
		t.Errorf("error body = %v, want an error containing %q", body, want)
	}
}

type regenResponse struct {
	Cards struct {
		SmartRecap *analytics.SmartRecapCardData `json:"smart_recap"`
	} `json:"cards"`
	SmartRecapQuota       *analytics.SmartRecapQuotaInfo `json:"smart_recap_quota"`
	SuggestedSessionTitle *string                        `json:"suggested_session_title"`
}

func TestRegenerateSmartRecap_Characterization(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}
	llm := newRegenLLM(t)
	env := testutil.SetupTestEnvironment(t)

	t.Run("returns 404 when smart recap is disabled", func(t *testing.T) {
		setRegenEnv(t, llm.URL, 20)
		t.Setenv("SMART_RECAP_ENABLED", "false")
		env.CleanDB(t)
		user, sessionID := seedRegenClaudeSession(t, env, "regen-disabled")
		token := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		resp := postRegenerate(t, env, token, sessionID)
		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("returns 403 for a non-owner", func(t *testing.T) {
		setRegenEnv(t, llm.URL, 20)
		env.CleanDB(t)
		_, sessionID := seedRegenClaudeSession(t, env, "regen-not-owner")
		other := testutil.CreateTestUser(t, env, "regen-other@test.com", "Other User")
		testutil.CreateTestShare(t, env, sessionID, true, nil, nil)
		token := testutil.CreateTestWebSessionWithToken(t, env, other.ID)

		resp := postRegenerate(t, env, token, sessionID)
		// Status only: 3489 may reword the body.
		testutil.RequireStatus(t, resp, http.StatusForbidden)
		if card, _ := analytics.NewStore(env.DB.Conn()).GetSmartRecapCard(context.Background(), sessionID); card != nil {
			t.Error("a non-owner regenerate must not generate a recap")
		}
	})

	t.Run("returns 404 for a missing session", func(t *testing.T) {
		setRegenEnv(t, llm.URL, 20)
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "regen-missing@test.com", "Regen User")
		token := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		resp := postRegenerate(t, env, token, "00000000-0000-0000-0000-000000000000")
		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("returns 404 for a malformed session id", func(t *testing.T) {
		setRegenEnv(t, llm.URL, 20)
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "regen-malformed@test.com", "Regen User")
		token := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		resp := postRegenerate(t, env, token, "not-a-uuid")
		testutil.RequireStatus(t, resp, http.StatusNotFound)
		requireErrorMessage(t, resp, "Session not found")
	})

	t.Run("returns 400 when the session has no transcript lines", func(t *testing.T) {
		setRegenEnv(t, llm.URL, 20)
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "regen-empty@test.com", "Regen User")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "regen-empty")
		token := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		resp := postRegenerate(t, env, token, sessionID)
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		requireErrorMessage(t, resp, "No transcript available")
	})

	t.Run("returns 403 when the owner is at the quota limit", func(t *testing.T) {
		setRegenEnv(t, llm.URL, 2)
		env.CleanDB(t)
		user, sessionID := seedRegenClaudeSession(t, env, "regen-quota")
		setQuotaCount(t, env, user.ID, 2)
		token := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		resp := postRegenerate(t, env, token, sessionID)
		testutil.RequireStatus(t, resp, http.StatusForbidden)
		requireErrorMessage(t, resp, "Recap generation limit reached")
		quota, err := recapquota.GetOrCreate(context.Background(), env.DB.Conn(), user.ID)
		if err != nil {
			t.Fatalf("GetOrCreate: %v", err)
		}
		if quota.ComputeCount != 2 {
			t.Errorf("quota count = %d, want 2 (a refused regenerate must not spend quota)", quota.ComputeCount)
		}
	})

	t.Run("returns 409 when the generation lock is held", func(t *testing.T) {
		setRegenEnv(t, llm.URL, 20)
		env.CleanDB(t)
		user, sessionID := seedRegenClaudeSession(t, env, "regen-locked")
		acquired, err := analytics.NewStore(env.DB.Conn()).AcquireSmartRecapLock(context.Background(), sessionID, analytics.SmartRecapLockTimeoutSecs)
		if err != nil || !acquired {
			t.Fatalf("AcquireSmartRecapLock = %v, %v; want true, nil", acquired, err)
		}
		token := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		resp := postRegenerate(t, env, token, sessionID)
		testutil.RequireStatus(t, resp, http.StatusConflict)
		requireErrorMessage(t, resp, "Generation already in progress")
	})

	for _, tc := range []struct {
		name         string
		limit        int
		prior        int
		wantExceeded bool
	}{
		{name: "below the limit after this generation", limit: 20, prior: 3, wantExceeded: false},
		{name: "reaching the limit with this generation", limit: 4, prior: 3, wantExceeded: true},
	} {
		t.Run("returns 200 with the new recap and quota "+tc.name, func(t *testing.T) {
			setRegenEnv(t, llm.URL, tc.limit)
			env.CleanDB(t)
			user, sessionID := seedRegenClaudeSession(t, env, "regen-ok")
			setQuotaCount(t, env, user.ID, tc.prior)
			token := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

			resp := postRegenerate(t, env, token, sessionID)
			testutil.RequireStatus(t, resp, http.StatusOK)
			var got regenResponse
			testutil.ParseJSON(t, resp, &got)

			if got.Cards.SmartRecap == nil || got.Cards.SmartRecap.Recap != "Regenerated recap." {
				t.Fatalf("cards.smart_recap = %+v, want the regenerated recap", got.Cards.SmartRecap)
			}
			if got.SuggestedSessionTitle == nil || *got.SuggestedSessionTitle != "Regenerated Title" {
				t.Errorf("suggested_session_title = %v, want %q", got.SuggestedSessionTitle, "Regenerated Title")
			}
			want := analytics.SmartRecapQuotaInfo{Used: tc.prior + 1, Limit: tc.limit, Exceeded: tc.wantExceeded}
			if got.SmartRecapQuota == nil || *got.SmartRecapQuota != want {
				t.Errorf("smart_recap_quota = %+v, want %+v", got.SmartRecapQuota, want)
			}
			quota, err := recapquota.GetOrCreate(context.Background(), env.DB.Conn(), user.ID)
			if err != nil {
				t.Fatalf("GetOrCreate: %v", err)
			}
			if quota.ComputeCount != tc.prior+1 {
				t.Errorf("stored quota count = %d, want %d", quota.ComputeCount, tc.prior+1)
			}
		})
	}

	t.Run("omits quota info when no quota limit is configured", func(t *testing.T) {
		setRegenEnv(t, llm.URL, 0)
		env.CleanDB(t)
		user, sessionID := seedRegenClaudeSession(t, env, "regen-no-limit")
		token := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		resp := postRegenerate(t, env, token, sessionID)
		testutil.RequireStatus(t, resp, http.StatusOK)
		var got regenResponse
		testutil.ParseJSON(t, resp, &got)
		if got.SmartRecapQuota != nil {
			t.Errorf("smart_recap_quota = %+v, want omitted without a quota limit", got.SmartRecapQuota)
		}
	})

	t.Run("keeps message ids for Claude Code but clears them for Codex", func(t *testing.T) {
		setRegenEnv(t, llm.URL, 20)
		env.CleanDB(t)

		claudeUser, claudeSession := seedRegenClaudeSession(t, env, "regen-claude-ids")
		claudeItems := regenerateItems(t, env, claudeUser.ID, claudeSession)
		for _, item := range claudeItems {
			if item.MessageID == "" {
				t.Errorf("Claude Code item %q has an empty message_id; want it resolved through the id map", item.Text)
			}
		}

		codexUser := testutil.CreateTestUser(t, env, "regen-codex-ids@test.com", "Codex User")
		codexSession := testutil.CreateTestSessionWithProvider(t, env, codexUser.ID, "regen-codex-ids", models.ProviderCodex)
		testutil.UploadTestChunk(t, env, codexUser.ID, models.ProviderCodex, "regen-codex-ids", "rollout-main.jsonl", 1, 6, []byte(codexMainSubagentMain))
		testutil.CreateTestSyncFile(t, env, codexSession, "rollout-main.jsonl", "transcript", 6)
		codexItems := regenerateItems(t, env, codexUser.ID, codexSession)
		for _, item := range codexItems {
			if item.MessageID != "" {
				t.Errorf("Codex item %q has message_id %q; want it cleared", item.Text, item.MessageID)
			}
		}
	})
}

// regenerateItems regenerates sessionID as its owner and returns the recap's
// went_well and went_bad items from the response.
func regenerateItems(t *testing.T, env *testutil.TestEnvironment, ownerID int64, sessionID string) []analytics.AnnotatedItem {
	t.Helper()
	token := testutil.CreateTestWebSessionWithToken(t, env, ownerID)
	resp := postRegenerate(t, env, token, sessionID)
	testutil.RequireStatus(t, resp, http.StatusOK)
	var got regenResponse
	testutil.ParseJSON(t, resp, &got)
	if got.Cards.SmartRecap == nil {
		t.Fatal("expected cards.smart_recap in the response")
	}
	items := append(got.Cards.SmartRecap.WentWell, got.Cards.SmartRecap.WentBad...)
	if len(items) != 2 {
		t.Fatalf("got %d annotated items, want 2", len(items))
	}
	return items
}

// D3: a successful regenerate releases the worker's smart_recap quarantine,
// as a successful first-view generation already does.
func TestRegenerateSmartRecap_SuccessReleasesSmartRecapQuarantine(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}
	llm := newRegenLLM(t)
	setRegenEnv(t, llm.URL, 20)
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user, sessionID := seedRegenClaudeSession(t, env, "regen-release")
	quarantineBucket(t, env, sessionID, analytics.BucketSmartRecap)
	quarantineBucket(t, env, sessionID, analytics.BucketSearchIndex)
	token := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

	resp := postRegenerate(t, env, token, sessionID)
	testutil.RequireStatus(t, resp, http.StatusOK)

	if isQuarantined(t, env, sessionID, analytics.BucketSmartRecap) {
		t.Error("a successful regenerate must release the smart_recap quarantine")
	}
	if !isQuarantined(t, env, sessionID, analytics.BucketSearchIndex) {
		t.Error("regenerate must not release buckets it did not compute (search_index)")
	}
}

// A refused regenerate (lock held) leaves the quarantine in place.
func TestRegenerateSmartRecap_LockHeldKeepsQuarantine(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}
	llm := newRegenLLM(t)
	setRegenEnv(t, llm.URL, 20)
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user, sessionID := seedRegenClaudeSession(t, env, "regen-release-locked")
	quarantineBucket(t, env, sessionID, analytics.BucketSmartRecap)
	if ok, err := analytics.NewStore(env.DB.Conn()).AcquireSmartRecapLock(context.Background(), sessionID, analytics.SmartRecapLockTimeoutSecs); err != nil || !ok {
		t.Fatalf("AcquireSmartRecapLock = %v, %v; want true, nil", ok, err)
	}
	token := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

	resp := postRegenerate(t, env, token, sessionID)
	testutil.RequireStatus(t, resp, http.StatusConflict)
	if !isQuarantined(t, env, sessionID, analytics.BucketSmartRecap) {
		t.Error("a regenerate refused with 409 must not release the smart_recap quarantine")
	}
}
