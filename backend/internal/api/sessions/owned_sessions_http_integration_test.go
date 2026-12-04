package sessions_test

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// =============================================================================
// GET /api/v1/sessions/owned - API-key listing of the caller's own sessions (e6e0)
//
// Consumed by the confab CLI's `confab list` joined mode. The tests decode into
// local wire structs (not the Go response types) so they pin the JSON contract
// the CLI depends on.
// =============================================================================

type ownedSessionWire struct {
	ID             string  `json:"id"`
	ExternalID     string  `json:"external_id"`
	Provider       string  `json:"provider"`
	Title          *string `json:"title"`
	LastActivityAt string  `json:"last_activity_at"`
}

type ownedSessionsWire struct {
	Sessions   []ownedSessionWire `json:"sessions"`
	HasMore    bool               `json:"has_more"`
	NextCursor string             `json:"next_cursor"`
}

// ownedBaseTime is a fixed, microsecond-aligned instant (Postgres timestamptz
// precision) so round-tripped timestamps compare exactly.
var ownedBaseTime = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

// setOwnedSessionFields overwrites the columns the owned listing reads.
// lastMessageAt nil leaves last_message_at NULL (first_seen fallback).
func setOwnedSessionFields(t *testing.T, env *testutil.TestEnvironment, sessionID string, firstSeen time.Time, lastMessageAt *time.Time, customTitle, suggestedTitle, summary, firstUserMessage *string) {
	t.Helper()
	_, err := env.DB.Exec(env.Ctx, `
		UPDATE sessions
		SET first_seen = $2, last_message_at = $3, custom_title = $4,
			suggested_session_title = $5, summary = $6, first_user_message = $7
		WHERE id = $1`,
		sessionID, firstSeen, lastMessageAt, customTitle, suggestedTitle, summary, firstUserMessage)
	if err != nil {
		t.Fatalf("failed to set session fields: %v", err)
	}
}

// createOwnedSession creates a session for userID whose last activity is
// lastActivity (stored in last_message_at) with a summary-derived title.
func createOwnedSession(t *testing.T, env *testutil.TestEnvironment, userID int64, externalID, provider string, lastActivity time.Time) string {
	t.Helper()
	id := testutil.CreateTestSessionWithProvider(t, env, userID, externalID, provider)
	summary := "summary " + externalID
	setOwnedSessionFields(t, env, id, lastActivity.Add(-time.Hour), &lastActivity, nil, nil, &summary, nil)
	return id
}

func getOwnedSessions(t *testing.T, client *testutil.TestClient, query url.Values) (*http.Response, ownedSessionsWire) {
	t.Helper()
	path := "/api/v1/sessions/owned"
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	resp, err := client.Get(path)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	var result ownedSessionsWire
	if resp.StatusCode == http.StatusOK {
		testutil.ParseJSON(t, resp, &result)
	}
	resp.Body.Close()
	return resp, result
}

func requireOwnedStatus(t *testing.T, resp *http.Response, want int) {
	t.Helper()
	if resp.StatusCode != want {
		t.Fatalf("GET /api/v1/sessions/owned status = %d, want %d", resp.StatusCode, want)
	}
}

func ownedIDs(sessions []ownedSessionWire) []string {
	ids := make([]string, len(sessions))
	for i, s := range sessions {
		ids[i] = s.ID
	}
	return ids
}

func TestListOwnedSessions_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}
	env := testutil.SetupTestEnvironment(t)

	t.Run("API key lists the caller's sessions with the wire fields", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		key := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "CLI")

		id := createOwnedSession(t, env, user.ID, "ext-1", "codex", ownedBaseTime)

		ts := setupTestServerWithEnv(t, env)
		resp, result := getOwnedSessions(t, testutil.NewTestClient(t, ts).WithAPIKey(key.RawToken), nil)
		requireOwnedStatus(t, resp, http.StatusOK)

		if len(result.Sessions) != 1 {
			t.Fatalf("expected 1 owned session, got %d", len(result.Sessions))
		}
		got := result.Sessions[0]
		if got.ID != id || got.ExternalID != "ext-1" || got.Provider != "codex" {
			t.Errorf("session = %+v, want id=%s external_id=ext-1 provider=codex", got, id)
		}
		if got.Title == nil || *got.Title != "summary ext-1" {
			t.Errorf("title = %v, want %q", got.Title, "summary ext-1")
		}
		if ts, err := time.Parse(time.RFC3339, got.LastActivityAt); err != nil || !ts.Equal(ownedBaseTime) {
			t.Errorf("last_activity_at = %q (parse err %v), want RFC3339 %s", got.LastActivityAt, err, ownedBaseTime.Format(time.RFC3339))
		}
		if result.HasMore || result.NextCursor != "" {
			t.Errorf("single page must report has_more=false and no next_cursor, got %v %q", result.HasMore, result.NextCursor)
		}
	})

	t.Run("returns an empty array when the caller has no sessions", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		key := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "CLI")

		ts := setupTestServerWithEnv(t, env)
		resp, err := testutil.NewTestClient(t, ts).WithAPIKey(key.RawToken).Get("/api/v1/sessions/owned")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		requireOwnedStatus(t, resp, http.StatusOK)
		var raw map[string]any
		testutil.ParseJSON(t, resp, &raw)
		sessions, ok := raw["sessions"].([]any)
		if !ok || len(sessions) != 0 {
			t.Errorf("sessions must be an empty JSON array, got %#v", raw["sessions"])
		}
	})

	t.Run("no auth returns 401", func(t *testing.T) {
		env.CleanDB(t)
		ts := setupTestServerWithEnv(t, env)
		resp, _ := getOwnedSessions(t, testutil.NewTestClient(t, ts), nil)
		requireOwnedStatus(t, resp, http.StatusUnauthorized)
	})

	t.Run("web session cookie without API key returns 401", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		token := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		ts := setupTestServerWithEnv(t, env)
		resp, _ := getOwnedSessions(t, testutil.NewTestClient(t, ts).WithSession(token), nil)
		requireOwnedStatus(t, resp, http.StatusUnauthorized)
	})

	t.Run("never returns other users' sessions or sessions shared with the caller", func(t *testing.T) {
		env.CleanDB(t)
		caller := testutil.CreateTestUser(t, env, "caller@example.com", "Caller")
		other := testutil.CreateTestUser(t, env, "other@example.com", "Other")
		key := testutil.CreateTestAPIKeyWithToken(t, env, caller.ID, "CLI")

		own := createOwnedSession(t, env, caller.ID, "mine", "claude-code", ownedBaseTime)
		createOwnedSession(t, env, other.ID, "theirs", "claude-code", ownedBaseTime)
		recipientShared := createOwnedSession(t, env, other.ID, "shared-to-me", "claude-code", ownedBaseTime)
		testutil.CreateTestShare(t, env, recipientShared, false, nil, []string{"caller@example.com"})
		systemShared := createOwnedSession(t, env, other.ID, "system-shared", "claude-code", ownedBaseTime)
		testutil.CreateTestSystemShare(t, env, systemShared, nil)
		publicShared := createOwnedSession(t, env, other.ID, "public", "claude-code", ownedBaseTime)
		testutil.CreateTestShare(t, env, publicShared, true, nil, nil)

		ts := setupTestServerWithEnv(t, env)
		resp, result := getOwnedSessions(t, testutil.NewTestClient(t, ts).WithAPIKey(key.RawToken), nil)
		requireOwnedStatus(t, resp, http.StatusOK)

		if ids := ownedIDs(result.Sessions); len(ids) != 1 || ids[0] != own {
			t.Errorf("owned listing must contain only the caller's session %s, got %v", own, ids)
		}
	})

	t.Run("provider filter keeps matching rows and normalizes legacy Claude Code", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		key := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "CLI")

		cc := createOwnedSession(t, env, user.ID, "cc", "claude-code", ownedBaseTime)
		legacy := createOwnedSession(t, env, user.ID, "legacy", "Claude Code", ownedBaseTime.Add(-time.Minute))
		codex := createOwnedSession(t, env, user.ID, "cx", "codex", ownedBaseTime.Add(-2*time.Minute))

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(key.RawToken)

		resp, result := getOwnedSessions(t, client, url.Values{"provider": {"claude-code"}})
		requireOwnedStatus(t, resp, http.StatusOK)
		if ids := ownedIDs(result.Sessions); len(ids) != 2 || ids[0] != cc || ids[1] != legacy {
			t.Errorf("provider=claude-code must return [cc, legacy], got %v", ids)
		}
		for _, s := range result.Sessions {
			if s.Provider != "claude-code" {
				t.Errorf("provider must be canonical claude-code, got %q", s.Provider)
			}
		}

		resp, result = getOwnedSessions(t, client, url.Values{"provider": {"CODEX"}})
		requireOwnedStatus(t, resp, http.StatusOK)
		if ids := ownedIDs(result.Sessions); len(ids) != 1 || ids[0] != codex {
			t.Errorf("provider=CODEX must return [codex], got %v", ids)
		}

		resp, result = getOwnedSessions(t, client, url.Values{"provider": {"codex,claude-code"}})
		requireOwnedStatus(t, resp, http.StatusOK)
		if len(result.Sessions) != 3 {
			t.Errorf("provider comma list must return all 3 sessions, got %d", len(result.Sessions))
		}

		resp, _ = getOwnedSessions(t, client, url.Values{"provider": {"not-a-provider"}})
		requireOwnedStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("since keeps rows with last_activity_at >= since (inclusive)", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		key := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "CLI")

		after := createOwnedSession(t, env, user.ID, "after", "claude-code", ownedBaseTime.Add(time.Second))
		exact := createOwnedSession(t, env, user.ID, "exact", "claude-code", ownedBaseTime)
		createOwnedSession(t, env, user.ID, "before", "claude-code", ownedBaseTime.Add(-time.Second))

		// first_seen-only session at the boundary: the fallback must be filtered too.
		fallback := testutil.CreateTestSessionWithProvider(t, env, user.ID, "fallback", "claude-code")
		setOwnedSessionFields(t, env, fallback, ownedBaseTime, nil, nil, nil, nil, nil)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(key.RawToken)

		resp, result := getOwnedSessions(t, client, url.Values{"since": {ownedBaseTime.Format(time.RFC3339)}})
		requireOwnedStatus(t, resp, http.StatusOK)
		got := map[string]bool{}
		for _, id := range ownedIDs(result.Sessions) {
			got[id] = true
		}
		if len(got) != 3 || !got[after] || !got[exact] || !got[fallback] {
			t.Errorf("since must keep after, exact and fallback (3 rows), got %v", ownedIDs(result.Sessions))
		}

		// A non-UTC offset denoting the same instant is equivalent.
		offset := ownedBaseTime.In(time.FixedZone("x", -5*3600)).Format(time.RFC3339)
		resp, result = getOwnedSessions(t, client, url.Values{"since": {offset}})
		requireOwnedStatus(t, resp, http.StatusOK)
		if len(result.Sessions) != 3 {
			t.Errorf("since with a zone offset must return 3 rows, got %d", len(result.Sessions))
		}

		for _, bad := range []string{"yesterday", "2026-11-20", "1732104000"} {
			resp, _ = getOwnedSessions(t, client, url.Values{"since": {bad}})
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("since=%q must be rejected with 400, got %d", bad, resp.StatusCode)
			}
		}
	})

	t.Run("pagination round-trips with keyset ties on last_activity_at", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		key := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "CLI")

		// Three sessions share one timestamp so pages split inside the tie.
		created := map[string]bool{}
		for i := range 3 {
			created[createOwnedSession(t, env, user.ID, fmt.Sprintf("tie-%d", i), "claude-code", ownedBaseTime)] = true
		}
		created[createOwnedSession(t, env, user.ID, "newest", "claude-code", ownedBaseTime.Add(time.Minute))] = true
		created[createOwnedSession(t, env, user.ID, "oldest", "claude-code", ownedBaseTime.Add(-time.Minute))] = true

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(key.RawToken)

		var all []ownedSessionWire
		cursor := ""
		for page := 0; ; page++ {
			if page > 5 {
				t.Fatal("pagination did not terminate")
			}
			q := url.Values{"limit": {"2"}}
			if cursor != "" {
				q.Set("cursor", cursor)
			}
			resp, result := getOwnedSessions(t, client, q)
			requireOwnedStatus(t, resp, http.StatusOK)
			if len(result.Sessions) > 2 {
				t.Fatalf("page %d has %d rows, limit is 2", page, len(result.Sessions))
			}
			all = append(all, result.Sessions...)
			if !result.HasMore {
				if result.NextCursor != "" {
					t.Errorf("last page must not carry next_cursor, got %q", result.NextCursor)
				}
				break
			}
			if result.NextCursor == "" {
				t.Fatal("has_more=true must carry a next_cursor")
			}
			cursor = result.NextCursor
		}

		if len(all) != 5 {
			t.Fatalf("round trip must return all 5 sessions exactly once, got %d: %v", len(all), ownedIDs(all))
		}
		seen := map[string]bool{}
		for i, s := range all {
			if seen[s.ID] || !created[s.ID] {
				t.Errorf("unexpected or duplicate session %s at %d", s.ID, i)
			}
			seen[s.ID] = true
			if i == 0 {
				continue
			}
			prev := all[i-1]
			pt, _ := time.Parse(time.RFC3339Nano, prev.LastActivityAt)
			ct, _ := time.Parse(time.RFC3339Nano, s.LastActivityAt)
			if ct.After(pt) || (ct.Equal(pt) && s.ID >= prev.ID) {
				t.Errorf("order must be last_activity_at DESC, id DESC; %s (%s) follows %s (%s)", s.ID, s.LastActivityAt, prev.ID, prev.LastActivityAt)
			}
		}
		if all[0].ExternalID != "newest" || all[4].ExternalID != "oldest" {
			t.Errorf("expected newest first and oldest last, got %s .. %s", all[0].ExternalID, all[4].ExternalID)
		}
	})

	t.Run("malformed cursor returns 400", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		key := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "CLI")
		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(key.RawToken)

		for _, bad := range []string{"!!!", "bm90LWEtY3Vyc29y", "MjAyNi0xMS0yMFQxMjowMDowMFp8bm90LWEtdXVpZA"} {
			resp, _ := getOwnedSessions(t, client, url.Values{"cursor": {bad}})
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("cursor=%q must be rejected with 400, got %d", bad, resp.StatusCode)
			}
		}
	})

	t.Run("limit defaults to 200 and accepts 1..500", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		key := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "CLI")
		_, err := env.DB.Exec(env.Ctx, `
			INSERT INTO sessions (id, user_id, external_id, first_seen, session_type)
			SELECT gen_random_uuid(), $1, 'bulk-' || g, $2::timestamptz - g * interval '1 second', 'claude-code'
			FROM generate_series(1, 201) g`, user.ID, ownedBaseTime)
		if err != nil {
			t.Fatalf("failed to bulk insert sessions: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(key.RawToken)

		resp, result := getOwnedSessions(t, client, nil)
		requireOwnedStatus(t, resp, http.StatusOK)
		if len(result.Sessions) != 200 || !result.HasMore {
			t.Errorf("default limit must return 200 rows with has_more=true, got %d has_more=%v", len(result.Sessions), result.HasMore)
		}

		resp, result = getOwnedSessions(t, client, url.Values{"limit": {"500"}})
		requireOwnedStatus(t, resp, http.StatusOK)
		if len(result.Sessions) != 201 || result.HasMore {
			t.Errorf("limit=500 must return all 201 rows with has_more=false, got %d has_more=%v", len(result.Sessions), result.HasMore)
		}

		resp, result = getOwnedSessions(t, client, url.Values{"limit": {"1"}})
		requireOwnedStatus(t, resp, http.StatusOK)
		if len(result.Sessions) != 1 || !result.HasMore {
			t.Errorf("limit=1 must return 1 row with has_more=true, got %d", len(result.Sessions))
		}

		for _, bad := range []string{"0", "-1", "501", "abc", "2.5"} {
			resp, _ = getOwnedSessions(t, client, url.Values{"limit": {bad}})
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("limit=%q must be rejected with 400, got %d", bad, resp.StatusCode)
			}
		}
	})

	t.Run("title precedence is custom > suggested > summary > first user message, skipping empty strings, else null", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		key := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "CLI")

		cases := []struct {
			name                                string
			custom, suggested, summary, message *string
			want                                *string
		}{
			{"custom wins", new("custom"), new("suggested"), new("summary"), new("message"), new("custom")},
			{"suggested next", nil, new("suggested"), new("summary"), new("message"), new("suggested")},
			{"summary next", nil, nil, new("summary"), new("message"), new("summary")},
			{"first message last", nil, nil, nil, new("message"), new("message")},
			{"none is null", nil, nil, nil, nil, nil},
			{"empty custom title is skipped", new(""), nil, new("summary"), new("message"), new("summary")},
			{"empty suggested title is skipped", nil, new(""), nil, new("message"), new("message")},
			{"all empty is null", new(""), new(""), new(""), new(""), nil},
		}
		byExternal := map[string]*string{}
		for i, c := range cases {
			ext := fmt.Sprintf("title-%d", i)
			id := testutil.CreateTestSessionWithProvider(t, env, user.ID, ext, "claude-code")
			at := ownedBaseTime.Add(-time.Duration(i) * time.Minute)
			setOwnedSessionFields(t, env, id, at, &at, c.custom, c.suggested, c.summary, c.message)
			byExternal[ext] = c.want
		}

		ts := setupTestServerWithEnv(t, env)
		resp, result := getOwnedSessions(t, testutil.NewTestClient(t, ts).WithAPIKey(key.RawToken), nil)
		requireOwnedStatus(t, resp, http.StatusOK)
		if len(result.Sessions) != len(cases) {
			t.Fatalf("expected %d sessions, got %d", len(cases), len(result.Sessions))
		}
		for i, c := range cases {
			got := result.Sessions[i]
			want := byExternal[got.ExternalID]
			switch {
			case want == nil && got.Title != nil:
				t.Errorf("%s: title must be null, got %q", c.name, *got.Title)
			case want != nil && (got.Title == nil || *got.Title != *want):
				t.Errorf("%s: title = %v, want %q", c.name, got.Title, *want)
			}
		}
	})

	t.Run("last_activity_at prefers last_message_at and falls back to first_seen", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		key := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "CLI")

		withMsg := testutil.CreateTestSessionWithProvider(t, env, user.ID, "with-msg", "claude-code")
		msgAt := ownedBaseTime.Add(time.Hour)
		setOwnedSessionFields(t, env, withMsg, ownedBaseTime.Add(-time.Hour), &msgAt, nil, nil, nil, nil)
		noMsg := testutil.CreateTestSessionWithProvider(t, env, user.ID, "no-msg", "claude-code")
		setOwnedSessionFields(t, env, noMsg, ownedBaseTime, nil, nil, nil, nil, nil)

		ts := setupTestServerWithEnv(t, env)
		resp, result := getOwnedSessions(t, testutil.NewTestClient(t, ts).WithAPIKey(key.RawToken), nil)
		requireOwnedStatus(t, resp, http.StatusOK)
		if len(result.Sessions) != 2 {
			t.Fatalf("expected 2 sessions, got %d", len(result.Sessions))
		}
		want := map[string]time.Time{withMsg: msgAt, noMsg: ownedBaseTime}
		for _, s := range result.Sessions {
			got, err := time.Parse(time.RFC3339, s.LastActivityAt)
			if err != nil || !got.Equal(want[s.ID]) {
				t.Errorf("%s last_activity_at = %q, want %s", s.ExternalID, s.LastActivityAt, want[s.ID].Format(time.RFC3339))
			}
		}
		if result.Sessions[0].ID != withMsg {
			t.Errorf("the session with the later last_message_at must sort first")
		}
	})
}
