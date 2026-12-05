package sync_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/api"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// =============================================================================
// POST /api/v1/sync/event - Record a session lifecycle event
// =============================================================================

func TestSyncEvent_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	eventTS := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

	countEvents := func(t *testing.T) int {
		t.Helper()
		var n int
		if err := env.DB.QueryRow(env.Ctx, `SELECT COUNT(*) FROM session_events`).Scan(&n); err != nil {
			t.Fatalf("count session_events: %v", err)
		}
		return n
	}

	t.Run("records session_end event for owned session", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "event@example.com", "Event User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "event-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		resp, err := client.Post("/api/v1/sync/event", api.SyncEventRequest{
			SessionID: sessionID,
			EventType: "session_end",
			Timestamp: eventTS,
			Payload:   json.RawMessage(`{"reason":"exit"}`),
		})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result api.SyncEventResponse
		testutil.ParseJSON(t, resp, &result)
		if !result.Success {
			t.Error("expected success = true")
		}

		var (
			eventType string
			gotTS     time.Time
			reason    string
		)
		if err := env.DB.QueryRow(env.Ctx,
			`SELECT event_type, event_timestamp, payload->>'reason' FROM session_events WHERE session_id = $1`,
			sessionID).Scan(&eventType, &gotTS, &reason); err != nil {
			t.Fatalf("query session_events: %v", err)
		}
		if eventType != "session_end" {
			t.Errorf("event_type = %q, want session_end", eventType)
		}
		if !gotTS.Equal(eventTS) {
			t.Errorf("event_timestamp = %v, want %v", gotTS, eventTS)
		}
		if reason != "exit" {
			t.Errorf("payload.reason = %q, want exit", reason)
		}
	})

	t.Run("validation errors return 400 with specific message", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "event-val@example.com", "Event User")
		apiKey := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "Test Key")
		sessionID := testutil.CreateTestSession(t, env, user.ID, "event-val-session")

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKey.RawToken)

		cases := []struct {
			name    string
			body    any
			wantErr string
		}{
			{"invalid JSON", "{not json", "Invalid request body"},
			{"missing session_id", api.SyncEventRequest{EventType: "session_end", Timestamp: eventTS}, "session_id is required"},
			{"missing event_type", api.SyncEventRequest{SessionID: sessionID, Timestamp: eventTS}, "event_type is required"},
			{"unknown event_type", api.SyncEventRequest{SessionID: sessionID, EventType: "session_start", Timestamp: eventTS}, "invalid event_type: must be 'session_end'"},
			{"missing timestamp", api.SyncEventRequest{SessionID: sessionID, EventType: "session_end"}, "timestamp is required"},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				resp, err := client.Post("/api/v1/sync/event", c.body)
				if err != nil {
					t.Fatalf("request failed: %v", err)
				}
				defer resp.Body.Close()
				testutil.RequireStatus(t, resp, http.StatusBadRequest)

				var result map[string]string
				testutil.ParseJSON(t, resp, &result)
				if result["error"] != c.wantErr {
					t.Errorf("error = %q, want %q", result["error"], c.wantErr)
				}
			})
		}

		if n := countEvents(t); n != 0 {
			t.Errorf("session_events rows = %d, want 0 after rejected requests", n)
		}
	})

	t.Run("access errors", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "event-owner@example.com", "Owner")
		other := testutil.CreateTestUser(t, env, "event-other@example.com", "Other")
		otherKey := testutil.CreateTestAPIKeyWithToken(t, env, other.ID, "Other Key")
		sessionID := testutil.CreateTestSession(t, env, owner.ID, "event-owner-session")

		ts := setupTestServerWithEnv(t, env)

		cases := []struct {
			name       string
			apiKey     string
			sessionID  string
			wantStatus int
		}{
			{"no API key", "", sessionID, http.StatusUnauthorized},
			{"invalid API key", "cfb_invalid_key_that_does_not_exist", sessionID, http.StatusUnauthorized},
			{"another user's session", otherKey.RawToken, sessionID, http.StatusForbidden},
			{"nonexistent session", otherKey.RawToken, "00000000-0000-4000-8000-000000000000", http.StatusNotFound},
			{"malformed session id", otherKey.RawToken, "not-a-uuid", http.StatusNotFound},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				client := testutil.NewTestClient(t, ts)
				if c.apiKey != "" {
					client = client.WithAPIKey(c.apiKey)
				}
				resp, err := client.Post("/api/v1/sync/event", api.SyncEventRequest{
					SessionID: c.sessionID,
					EventType: "session_end",
					Timestamp: eventTS,
				})
				if err != nil {
					t.Fatalf("request failed: %v", err)
				}
				defer resp.Body.Close()
				testutil.RequireStatus(t, resp, c.wantStatus)
			})
		}

		if n := countEvents(t); n != 0 {
			t.Errorf("session_events rows = %d, want 0 after rejected requests", n)
		}
	})
}
