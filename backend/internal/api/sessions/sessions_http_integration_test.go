package sessions_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/db"
	dbsession "github.com/ConfabulousDev/confab-web/internal/db/session"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// =============================================================================
// Session Endpoint HTTP Integration Tests
//
// These tests use session cookie authentication (web dashboard endpoints).
// =============================================================================

// =============================================================================
// GET /api/v1/sessions - List user's sessions
// =============================================================================

func TestListSessions_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("lists all sessions for user with session auth", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		// Create test sessions with content (required for visibility in paginated endpoint)
		testutil.CreateTestSessionFull(t, env, user.ID, "session-1", testutil.TestSessionFullOpts{Summary: "s1"})
		testutil.CreateTestSessionFull(t, env, user.ID, "session-2", testutil.TestSessionFullOpts{Summary: "s2"})
		testutil.CreateTestSessionFull(t, env, user.ID, "session-3", testutil.TestSessionFullOpts{Summary: "s3"})

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result db.SessionListResult
		testutil.ParseJSON(t, resp, &result)

		if len(result.Sessions) != 3 {
			t.Errorf("expected 3 sessions, got %d", len(result.Sessions))
		}
	})

	t.Run("returns empty sessions when user has no sessions", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result db.SessionListResult
		testutil.ParseJSON(t, resp, &result)

		if len(result.Sessions) != 0 {
			t.Errorf("expected 0 sessions, got %d", len(result.Sessions))
		}
	})

	t.Run("returns 401 without session cookie", func(t *testing.T) {
		env.CleanDB(t)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts) // No session

		resp, err := client.Get("/api/v1/sessions")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusUnauthorized)
	})

	// CF-355: SessionListItem.LastMessageAt → JSON last_sync_time projection
	// must work for both providers. Pre-fix, codex sessions had
	// last_message_at = NULL because chunk-ingest skipped timestamp
	// extraction; this test pins that the wire shape works once the column
	// is populated, for both claude-code and codex.
	t.Run("populates last_sync_time for both claude-code and codex sessions", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		ccID := testutil.CreateTestSessionFull(t, env, user.ID, "cc-session", testutil.TestSessionFullOpts{Summary: "claude"})
		// CreateTestSessionFull doesn't accept a provider; flip session_type after
		// the fact so the row stays visible (has content) and is tagged as codex.
		cxID := testutil.CreateTestSessionFull(t, env, user.ID, "cx-session", testutil.TestSessionFullOpts{Summary: "codex"})
		if _, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET session_type = $1 WHERE id = $2", models.ProviderCodex, cxID); err != nil {
			t.Fatalf("set codex session_type: %v", err)
		}

		ccWant := time.Date(2026, 5, 13, 12, 0, 0, 0, time.UTC)
		cxWant := time.Date(2026, 5, 13, 12, 30, 0, 0, time.UTC)
		if _, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET last_message_at = $1 WHERE id = $2", ccWant, ccID); err != nil {
			t.Fatalf("set cc last_message_at: %v", err)
		}
		if _, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET last_message_at = $1 WHERE id = $2", cxWant, cxID); err != nil {
			t.Fatalf("set cx last_message_at: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		var result db.SessionListResult
		if err := json.Unmarshal(body, &result); err != nil {
			t.Fatalf("decode body: %v", err)
		}

		// The Go field is LastMessageAt, but the wire key must stay
		// last_sync_time (the frontend reads that key). Decoding into the struct
		// alone would follow a tag change silently, so also check the raw key.
		var raw struct {
			Sessions []map[string]any `json:"sessions"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			t.Fatalf("decode raw body: %v", err)
		}
		rawWant := map[string]time.Time{"cc-session": ccWant, "cx-session": cxWant}
		for _, s := range raw.Sessions {
			ext, _ := s["external_id"].(string)
			want, tracked := rawWant[ext]
			if !tracked {
				continue
			}
			delete(rawWant, ext)
			if _, leaked := s["last_message_at"]; leaked {
				t.Errorf("%s: wire has key last_message_at, want only last_sync_time", ext)
			}
			v, ok := s["last_sync_time"].(string)
			if !ok {
				t.Errorf("%s: wire key last_sync_time = %#v, want an RFC 3339 string", ext, s["last_sync_time"])
				continue
			}
			got, err := time.Parse(time.RFC3339Nano, v)
			if err != nil || !got.Equal(want) {
				t.Errorf("%s: wire last_sync_time = %q (parse err %v), want %v", ext, v, err, want)
			}
		}
		if len(rawWant) != 0 {
			t.Errorf("sessions missing from raw wire body: %v", rawWant)
		}

		byExtID := make(map[string]db.SessionListItem, len(result.Sessions))
		for _, s := range result.Sessions {
			byExtID[s.ExternalID] = s
		}

		cc, ok := byExtID["cc-session"]
		if !ok {
			t.Fatalf("claude-code session not in list: got %d sessions", len(result.Sessions))
		}
		if cc.LastMessageAt == nil {
			t.Error("claude-code session last_sync_time is nil")
		} else if !cc.LastMessageAt.Equal(ccWant) {
			t.Errorf("claude-code last_sync_time = %v, want %v", cc.LastMessageAt, ccWant)
		}
		if cc.Provider != models.ProviderClaudeCode {
			t.Errorf("claude-code provider = %q, want %q", cc.Provider, models.ProviderClaudeCode)
		}

		cx, ok := byExtID["cx-session"]
		if !ok {
			t.Fatalf("codex session not in list: got %d sessions", len(result.Sessions))
		}
		if cx.LastMessageAt == nil {
			t.Error("codex session last_sync_time is nil")
		} else if !cx.LastMessageAt.Equal(cxWant) {
			t.Errorf("codex last_sync_time = %v, want %v", cx.LastMessageAt, cxWant)
		}
		if cx.Provider != models.ProviderCodex {
			t.Errorf("codex provider = %q, want %q", cx.Provider, models.ProviderCodex)
		}
	})

	// CF-393: provider filter
	t.Run("filters by provider=claude-code", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		testutil.CreateTestSessionFull(t, env, user.ID, "cc-1", testutil.TestSessionFullOpts{Summary: "cc"})
		cxID := testutil.CreateTestSessionFull(t, env, user.ID, "cx-1", testutil.TestSessionFullOpts{Summary: "cx"})
		if _, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET session_type = $1 WHERE id = $2", models.ProviderCodex, cxID); err != nil {
			t.Fatalf("set codex session_type: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions?provider=claude-code")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result db.SessionListResult
		testutil.ParseJSON(t, resp, &result)
		if len(result.Sessions) != 1 {
			t.Fatalf("expected 1 session, got %d", len(result.Sessions))
		}
		if result.Sessions[0].ExternalID != "cc-1" {
			t.Errorf("expected cc-1, got %s", result.Sessions[0].ExternalID)
		}
	})

	t.Run("filters by provider=codex", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		testutil.CreateTestSessionFull(t, env, user.ID, "cc-1", testutil.TestSessionFullOpts{Summary: "cc"})
		cxID := testutil.CreateTestSessionFull(t, env, user.ID, "cx-1", testutil.TestSessionFullOpts{Summary: "cx"})
		if _, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET session_type = $1 WHERE id = $2", models.ProviderCodex, cxID); err != nil {
			t.Fatalf("set codex session_type: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions?provider=codex")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result db.SessionListResult
		testutil.ParseJSON(t, resp, &result)
		if len(result.Sessions) != 1 {
			t.Fatalf("expected 1 session, got %d", len(result.Sessions))
		}
		if result.Sessions[0].ExternalID != "cx-1" {
			t.Errorf("expected cx-1, got %s", result.Sessions[0].ExternalID)
		}
	})

	t.Run("provider=claude-code matches legacy 'Claude Code' rows", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		legacyID := testutil.CreateTestSessionFull(t, env, user.ID, "legacy-1", testutil.TestSessionFullOpts{Summary: "legacy"})
		if _, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET session_type = $1 WHERE id = $2",
			models.ProviderClaudeCodeLegacy, legacyID); err != nil {
			t.Fatalf("set legacy session_type: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions?provider=claude-code")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result db.SessionListResult
		testutil.ParseJSON(t, resp, &result)
		if len(result.Sessions) != 1 {
			t.Fatalf("expected 1 legacy session matched by claude-code filter, got %d", len(result.Sessions))
		}
		if result.Sessions[0].Provider != models.ProviderClaudeCode {
			t.Errorf("provider on wire = %q, want canonical %q",
				result.Sessions[0].Provider, models.ProviderClaudeCode)
		}
	})

	t.Run("provider=claude-code,codex returns both", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		testutil.CreateTestSessionFull(t, env, user.ID, "cc-1", testutil.TestSessionFullOpts{Summary: "cc"})
		cxID := testutil.CreateTestSessionFull(t, env, user.ID, "cx-1", testutil.TestSessionFullOpts{Summary: "cx"})
		if _, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET session_type = $1 WHERE id = $2", models.ProviderCodex, cxID); err != nil {
			t.Fatalf("set codex session_type: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions?provider=claude-code,codex")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result db.SessionListResult
		testutil.ParseJSON(t, resp, &result)
		if len(result.Sessions) != 2 {
			t.Fatalf("expected 2 sessions, got %d", len(result.Sessions))
		}
	})

	t.Run("empty provider param returns all sessions", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		testutil.CreateTestSessionFull(t, env, user.ID, "cc-1", testutil.TestSessionFullOpts{Summary: "cc"})
		cxID := testutil.CreateTestSessionFull(t, env, user.ID, "cx-1", testutil.TestSessionFullOpts{Summary: "cx"})
		if _, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET session_type = $1 WHERE id = $2", models.ProviderCodex, cxID); err != nil {
			t.Fatalf("set codex session_type: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions?provider=")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result db.SessionListResult
		testutil.ParseJSON(t, resp, &result)
		if len(result.Sessions) != 2 {
			t.Errorf("expected 2 sessions (empty filter = no filter), got %d", len(result.Sessions))
		}
	})

	t.Run("case-insensitive accept", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		testutil.CreateTestSessionFull(t, env, user.ID, "cc-1", testutil.TestSessionFullOpts{Summary: "cc"})
		cxID := testutil.CreateTestSessionFull(t, env, user.ID, "cx-1", testutil.TestSessionFullOpts{Summary: "cx"})
		if _, err := env.DB.Exec(env.Ctx,
			"UPDATE sessions SET session_type = $1 WHERE id = $2", models.ProviderCodex, cxID); err != nil {
			t.Fatalf("set codex session_type: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		// Mixed case canonical values must be accepted and applied as canonical.
		resp, err := client.Get("/api/v1/sessions?provider=Claude-Code,CODEX")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result db.SessionListResult
		testutil.ParseJSON(t, resp, &result)
		if len(result.Sessions) != 2 {
			t.Errorf("expected 2 sessions (case-insensitive match), got %d", len(result.Sessions))
		}
	})

	t.Run("legacy DB form rejected as URL value", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		// `Claude Code` (with space) is a DB artifact, not a valid wire value.
		// URL-encoded space comes through as `Claude%20Code`.
		resp, err := client.Get("/api/v1/sessions?provider=Claude%20Code")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("unknown provider value returns 400", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions?provider=gpt-4")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("filter_options includes static providers list", func(t *testing.T) {
		env.CleanDB(t)

		// Even with no sessions at all, every canonical provider must be
		// present in filter_options.providers — the list is a static enum,
		// not derived from user data.
		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result db.SessionListResult
		testutil.ParseJSON(t, resp, &result)

		want := map[string]bool{
			models.ProviderClaudeCode: false,
			models.ProviderCodex:      false,
			models.ProviderOpencode:   false,
			models.ProviderCursor:     false,
		}
		for _, p := range result.FilterOptions.Providers {
			if _, ok := want[p]; ok {
				want[p] = true
			}
		}
		for p, seen := range want {
			if !seen {
				t.Errorf("filter_options.providers missing %q (got %v)", p, result.FilterOptions.Providers)
			}
		}
		if len(result.FilterOptions.Providers) != len(want) {
			t.Errorf("filter_options.providers = %v, want exactly %d entries", result.FilterOptions.Providers, len(want))
		}
	})

	t.Run("isolates sessions between users", func(t *testing.T) {
		env.CleanDB(t)

		user1 := testutil.CreateTestUser(t, env, "user1@example.com", "User 1")
		user2 := testutil.CreateTestUser(t, env, "user2@example.com", "User 2")
		session1 := testutil.CreateTestWebSessionWithToken(t, env, user1.ID)

		// Create sessions for both users (with content for visibility)
		testutil.CreateTestSessionFull(t, env, user1.ID, "user1-session", testutil.TestSessionFullOpts{Summary: "u1"})
		testutil.CreateTestSessionFull(t, env, user2.ID, "user2-session", testutil.TestSessionFullOpts{Summary: "u2"})

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(session1)

		resp, err := client.Get("/api/v1/sessions")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result db.SessionListResult
		testutil.ParseJSON(t, resp, &result)

		// User1 should only see their own session
		if len(result.Sessions) != 1 {
			t.Errorf("expected 1 session for user1, got %d", len(result.Sessions))
		}
		if len(result.Sessions) > 0 && result.Sessions[0].ExternalID != "user1-session" {
			t.Errorf("expected 'user1-session', got %s", result.Sessions[0].ExternalID)
		}
	})
}

// =============================================================================
// GET /api/v1/sessions/{id} - Get session details
// =============================================================================

func TestGetSession_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("returns session details with sync files", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		sessionID := testutil.CreateTestSession(t, env, user.ID, "test-session-detail")
		testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
		testutil.CreateTestSyncFile(t, env, sessionID, "agent.jsonl", "agent", 200)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var session db.SessionDetail
		testutil.ParseJSON(t, resp, &session)

		if session.ExternalID != "test-session-detail" {
			t.Errorf("expected external_id 'test-session-detail', got %s", session.ExternalID)
		}

		if len(session.Files) != 2 {
			t.Errorf("expected 2 files, got %d", len(session.Files))
		}
	})

	// Wire-level guard against the CF-347 class of bug: a SessionDetail
	// reader that forgets a column ships an empty field on the JSON. The
	// original incident was `session_type` missing from the canonical-access
	// SELECT, so the API returned `"provider": ""` for Codex sessions and
	// the frontend routed them through the wrong renderer.
	t.Run("echoes canonical provider for each provider value", func(t *testing.T) {
		cases := []struct {
			name      string
			stored    string // what goes into sessions.session_type
			canonical string // what the API must echo
		}{
			{name: "claude-code", stored: models.ProviderClaudeCode, canonical: models.ProviderClaudeCode},
			{name: "codex", stored: models.ProviderCodex, canonical: models.ProviderCodex},
			{name: "legacy Claude Code row", stored: models.ProviderClaudeCodeLegacy, canonical: models.ProviderClaudeCode},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env.CleanDB(t)

				user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
				sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
				sessionID := testutil.CreateTestSessionWithProvider(
					t, env, user.ID, "ext-"+tc.name, tc.stored,
				)

				ts := setupTestServerWithEnv(t, env)
				client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

				resp, err := client.Get("/api/v1/sessions/" + sessionID)
				if err != nil {
					t.Fatalf("request failed: %v", err)
				}
				defer resp.Body.Close()
				testutil.RequireStatus(t, resp, http.StatusOK)

				var got db.SessionDetail
				testutil.ParseJSON(t, resp, &got)

				if got.Provider != tc.canonical {
					t.Errorf("provider = %q, want %q (stored as %q)",
						got.Provider, tc.canonical, tc.stored)
				}
			})
		}
	})

	t.Run("returns 404 for non-existent session", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions/00000000-0000-0000-0000-000000000000")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("prevents accessing another user's session", func(t *testing.T) {
		env.CleanDB(t)

		user1 := testutil.CreateTestUser(t, env, "user1@example.com", "User 1")
		user2 := testutil.CreateTestUser(t, env, "user2@example.com", "User 2")
		session1 := testutil.CreateTestWebSessionWithToken(t, env, user1.ID)

		// Session owned by user2
		sessionID := testutil.CreateTestSession(t, env, user2.ID, "user2-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(session1)

		// User1 tries to access user2's session
		resp, err := client.Get("/api/v1/sessions/" + sessionID)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		// Should return 404 (not 403) to not reveal session existence
		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("allows access via API key auth", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		sessionID := testutil.CreateTestSession(t, env, user.ID, "api-key-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var session db.SessionDetail
		testutil.ParseJSON(t, resp, &session)

		if session.ExternalID != "api-key-session" {
			t.Errorf("expected external_id 'api-key-session', got %s", session.ExternalID)
		}
	})
}

// =============================================================================
// PATCH /api/v1/sessions/{id}/title - Update session custom title
// =============================================================================

func TestUpdateSessionTitle_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("successfully sets custom title", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		sessionID := testutil.CreateTestSession(t, env, user.ID, "session-1")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		body := map[string]any{"custom_title": "My Custom Title"}
		resp, err := client.Patch("/api/v1/sessions/"+sessionID+"/title", body)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result db.SessionDetail
		testutil.ParseJSON(t, resp, &result)

		if result.CustomTitle == nil || *result.CustomTitle != "My Custom Title" {
			t.Errorf("expected custom_title 'My Custom Title', got %v", result.CustomTitle)
		}
	})

	t.Run("clears custom title when null", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		sessionID := testutil.CreateTestSession(t, env, user.ID, "session-1")

		// First set a custom title via database
		customTitle := "Initial Title"
		sessionStore := &dbsession.Store{DB: env.DB}
		err := sessionStore.UpdateSessionCustomTitle(env.Ctx, sessionID, user.ID, &customTitle)
		if err != nil {
			t.Fatalf("failed to set initial custom title: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		// Clear it by setting to null
		body := map[string]any{"custom_title": nil}
		resp, err := client.Patch("/api/v1/sessions/"+sessionID+"/title", body)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result db.SessionDetail
		testutil.ParseJSON(t, resp, &result)

		if result.CustomTitle != nil {
			t.Errorf("expected custom_title to be nil, got %v", *result.CustomTitle)
		}
	})

	// fs3n: a blank title is stored as NULL (reverting to the auto-derived
	// title), and surrounding whitespace is trimmed, matching the web UI.
	normalizeCases := []struct {
		name  string
		input string
		want  *string // nil means NULL in the DB and absent in the response
	}{
		{"stores empty string as NULL", "", nil},
		{"stores whitespace-only as NULL", "   \t ", nil},
		{"trims surrounding whitespace", "  My Title  ", new("My Title")},
		{"accepts a max-length title padded with spaces", "  " + strings.Repeat("x", db.MaxCustomTitleLength) + "  ", new(strings.Repeat("x", db.MaxCustomTitleLength))},
	}
	for _, tc := range normalizeCases {
		t.Run(tc.name, func(t *testing.T) {
			env.CleanDB(t)

			user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
			sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
			sessionID := testutil.CreateTestSession(t, env, user.ID, "session-1")

			// Seed a custom title so a blank PATCH has something to clear.
			initial := "Initial Title"
			sessionStore := &dbsession.Store{DB: env.DB}
			if err := sessionStore.UpdateSessionCustomTitle(env.Ctx, sessionID, user.ID, &initial); err != nil {
				t.Fatalf("failed to set initial custom title: %v", err)
			}

			ts := setupTestServerWithEnv(t, env)
			client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

			resp, err := client.Patch("/api/v1/sessions/"+sessionID+"/title", map[string]any{"custom_title": tc.input})
			if err != nil {
				t.Fatalf("request failed: %v", err)
			}
			defer resp.Body.Close()

			testutil.RequireStatus(t, resp, http.StatusOK)

			var result db.SessionDetail
			testutil.ParseJSON(t, resp, &result)

			var stored *string
			if err := env.DB.QueryRow(env.Ctx, `SELECT custom_title FROM sessions WHERE id = $1`, sessionID).Scan(&stored); err != nil {
				t.Fatalf("failed to read stored custom_title: %v", err)
			}

			if tc.want == nil {
				if result.CustomTitle != nil {
					t.Errorf("response custom_title = %q, want absent", *result.CustomTitle)
				}
				if stored != nil {
					t.Errorf("stored custom_title = %q, want NULL", *stored)
				}
				return
			}
			if result.CustomTitle == nil || *result.CustomTitle != *tc.want {
				t.Errorf("response custom_title = %s, want %q", fmtTitle(result.CustomTitle), *tc.want)
			}
			if stored == nil || *stored != *tc.want {
				t.Errorf("stored custom_title = %s, want %q", fmtTitle(stored), *tc.want)
			}
		})
	}

	t.Run("rejects a title over the max length after trimming", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		sessionID := testutil.CreateTestSession(t, env, user.ID, "session-1")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		body := map[string]any{"custom_title": " " + strings.Repeat("x", db.MaxCustomTitleLength+1) + " "}
		resp, err := client.Patch("/api/v1/sessions/"+sessionID+"/title", body)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		var errBody map[string]string
		testutil.ParseJSON(t, resp, &errBody)
		if want := fmt.Sprintf("Custom title exceeds maximum length of %d bytes", db.MaxCustomTitleLength); errBody["error"] != want {
			t.Errorf("error = %q, want %q", errBody["error"], want)
		}
	})

	t.Run("returns 403 for session owned by another user", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		other := testutil.CreateTestUser(t, env, "other@example.com", "Other")
		otherSession := testutil.CreateTestWebSessionWithToken(t, env, other.ID)

		sessionID := testutil.CreateTestSession(t, env, owner.ID, "owner-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(otherSession)

		body := map[string]any{"custom_title": "Hacked Title"}
		resp, err := client.Patch("/api/v1/sessions/"+sessionID+"/title", body)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusForbidden)
	})

	t.Run("returns 401 without session cookie", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "session-1")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts) // No session

		body := map[string]any{"custom_title": "Test"}
		resp, err := client.Patch("/api/v1/sessions/"+sessionID+"/title", body)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		// filippo.io/csrf uses Fetch metadata headers for CSRF validation,
		// so browser-like requests pass CSRF and fail at auth middleware
		testutil.RequireStatus(t, resp, http.StatusUnauthorized)
	})
}

// =============================================================================
// GET /api/v1/sessions/by-external-id/{external_id} - Lookup by external ID
// =============================================================================

func TestLookupSessionByExternalID_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("finds session by external ID with API key auth", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		sessionID := testutil.CreateTestSession(t, env, user.ID, "lookup-test-123")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/by-external-id/lookup-test-123")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result struct {
			SessionID string `json:"session_id"`
		}
		testutil.ParseJSON(t, resp, &result)

		if result.SessionID != sessionID {
			t.Errorf("expected session_id %s, got %s", sessionID, result.SessionID)
		}
	})

	t.Run("finds session by external ID with session auth", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		webSession := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		sessionID := testutil.CreateTestSession(t, env, user.ID, "lookup-test-456")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(webSession)

		resp, err := client.Get("/api/v1/sessions/by-external-id/lookup-test-456")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result struct {
			SessionID string `json:"session_id"`
		}
		testutil.ParseJSON(t, resp, &result)

		if result.SessionID != sessionID {
			t.Errorf("expected session_id %s, got %s", sessionID, result.SessionID)
		}
	})

	t.Run("returns 404 for non-existent external ID", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Get("/api/v1/sessions/by-external-id/non-existent-id")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("returns 401 without auth", func(t *testing.T) {
		env.CleanDB(t)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts) // No auth

		resp, err := client.Get("/api/v1/sessions/by-external-id/some-id")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusUnauthorized)
	})
}

// fmtTitle renders an optional title for test failure messages.
func fmtTitle(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%q", *p)
}
