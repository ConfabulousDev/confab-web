package admin_test

import (
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ConfabulousDev/confab-web/internal/admin"
	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// seedSessionWithTokens creates a session with a single session_card_tokens row.
// lastMsg is stored in both sessions.last_message_at and first_seen for simplicity.
func seedSessionWithTokens(t *testing.T, env *testutil.TestEnvironment, userID int64, lastMsg time.Time) string {
	t.Helper()
	sid := uuid.NewString()
	_, err := env.DB.Exec(env.Ctx, `
		INSERT INTO sessions (id, user_id, external_id, first_seen, last_message_at)
		VALUES ($1, $2, $3, $4, $5)
	`, sid, userID, "ext-"+sid[:8], lastMsg, lastMsg)
	if err != nil {
		t.Fatalf("insert session: %v", err)
	}
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_tokens (
			session_id, version, computed_at, up_to_line,
			input_tokens, output_tokens, cache_creation_tokens, cache_read_tokens, estimated_cost_usd
		) VALUES ($1, 1, NOW(), 100, 0, 0, 0, 0, '0.00')
	`, sid)
	if err != nil {
		t.Fatalf("insert tokens card: %v", err)
	}
	return sid
}

func TestInvalidateCards_AuthEnforcement(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("unauthenticated gets 401", func(t *testing.T) {
		env.CleanDB(t)
		ts := setupTestServer(t, env)
		client := testutil.NewTestClient(t, ts)

		resp, err := client.Post("/api/v1/admin/cards/invalidate", admin.InvalidateCardsRequest{
			StartDate: "2026-04-01T00:00:00Z",
			CardTypes: []string{"session_card_tokens"},
			Reason:    "test",
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("expected 401, got %d", resp.StatusCode)
		}
	})

	t.Run("non-admin gets 403", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "user@example.com", "User")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, user.ID)

		resp, err := client.Post("/api/v1/admin/cards/invalidate", admin.InvalidateCardsRequest{
			StartDate: "2026-04-01T00:00:00Z",
			CardTypes: []string{"session_card_tokens"},
			Reason:    "test",
		})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403, got %d", resp.StatusCode)
		}
	})
}

func TestInvalidateCards_ValidationErrors(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	cases := []struct {
		name string
		body admin.InvalidateCardsRequest
	}{
		{
			name: "missing start_date",
			body: admin.InvalidateCardsRequest{
				CardTypes: []string{"session_card_tokens"},
				Reason:    "r",
			},
		},
		{
			name: "empty card_types",
			body: admin.InvalidateCardsRequest{
				StartDate: "2026-04-01T00:00:00Z",
				CardTypes: []string{},
				Reason:    "r",
			},
		},
		{
			name: "unknown card_type",
			body: admin.InvalidateCardsRequest{
				StartDate: "2026-04-01T00:00:00Z",
				CardTypes: []string{"session_card_bogus"},
				Reason:    "r",
			},
		},
		{
			name: "empty reason",
			body: admin.InvalidateCardsRequest{
				StartDate: "2026-04-01T00:00:00Z",
				CardTypes: []string{"session_card_tokens"},
				Reason:    "",
			},
		},
		{
			name: "missing timezone on start_date",
			body: admin.InvalidateCardsRequest{
				StartDate: "2026-04-01T00:00:00",
				CardTypes: []string{"session_card_tokens"},
				Reason:    "r",
			},
		},
		{
			name: "end before start",
			body: admin.InvalidateCardsRequest{
				StartDate: "2026-04-20T00:00:00Z",
				EndDate:   "2026-04-01T00:00:00Z",
				CardTypes: []string{"session_card_tokens"},
				Reason:    "r",
			},
		},
		{
			name: "end_date without timezone",
			body: admin.InvalidateCardsRequest{
				StartDate: "2026-04-01T00:00:00Z",
				EndDate:   "2026-04-10T00:00:00",
				CardTypes: []string{"session_card_tokens"},
				Reason:    "r",
			},
		},
		{
			name: "reason over 500 chars",
			body: admin.InvalidateCardsRequest{
				StartDate: "2026-04-01T00:00:00Z",
				CardTypes: []string{"session_card_tokens"},
				Reason:    strings.Repeat("r", 501),
			},
		},
		{
			name: "unknown provider",
			body: admin.InvalidateCardsRequest{
				StartDate: "2026-04-01T00:00:00Z",
				CardTypes: []string{"session_card_tokens"},
				Providers: []string{"gpt-4"},
				Reason:    "r",
			},
		},
		{
			// Wire input is canonical-only; the legacy alias is expanded server-side.
			name: "legacy provider alias on the wire",
			body: admin.InvalidateCardsRequest{
				StartDate: "2026-04-01T00:00:00Z",
				CardTypes: []string{"session_card_tokens"},
				Providers: []string{"Claude Code"},
				Reason:    "r",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env.CleanDB(t)
			adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
			testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")
			ts := setupTestServer(t, env)
			client := adminClient(t, env, ts, adminUser.ID)

			resp, err := client.Post("/api/v1/admin/cards/invalidate", tc.body)
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("expected 400, got %d", resp.StatusCode)
			}
		})
	}
}

func TestInvalidateCards_DryRunReturnsCountsNoWrites(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
	user := testutil.CreateTestUser(t, env, "user@test.com", "User")
	testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

	now := time.Now().UTC()
	seedSessionWithTokens(t, env, user.ID, now.Add(-1*time.Hour))
	seedSessionWithTokens(t, env, user.ID, now.Add(-2*time.Hour))
	seedSessionWithTokens(t, env, user.ID, now.Add(-3*time.Hour))

	ts := setupTestServer(t, env)
	client := adminClient(t, env, ts, adminUser.ID)

	dryRun := true
	resp, err := client.Post("/api/v1/admin/cards/invalidate", admin.InvalidateCardsRequest{
		StartDate: now.Add(-4 * time.Hour).Format(time.RFC3339),
		EndDate:   now.Format(time.RFC3339),
		CardTypes: []string{"session_card_tokens"},
		Reason:    "dry run test",
		DryRun:    &dryRun,
	})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	testutil.RequireStatus(t, resp, http.StatusOK)

	var body admin.InvalidateCardsResponse
	testutil.ParseJSON(t, resp, &body)
	if body.AffectedSessions != 3 {
		t.Errorf("AffectedSessions = %d, want 3", body.AffectedSessions)
	}
	if body.Executed {
		t.Errorf("Executed should be false for dry run")
	}

	// No writes: audit table and card table unchanged
	var auditCount int
	_ = env.DB.QueryRow(env.Ctx, `SELECT COUNT(*) FROM admin_card_invalidations`).Scan(&auditCount)
	if auditCount != 0 {
		t.Errorf("expected 0 audit rows after dry run, got %d", auditCount)
	}
	var tokensCount int
	_ = env.DB.QueryRow(env.Ctx, `SELECT COUNT(*) FROM session_card_tokens`).Scan(&tokensCount)
	if tokensCount != 3 {
		t.Errorf("expected 3 tokens cards (unchanged), got %d", tokensCount)
	}
}

func TestInvalidateCards_DryRunDefaultWhenOmitted(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
	user := testutil.CreateTestUser(t, env, "user@test.com", "User")
	testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

	now := time.Now().UTC()
	seedSessionWithTokens(t, env, user.ID, now.Add(-1*time.Hour))

	ts := setupTestServer(t, env)
	client := adminClient(t, env, ts, adminUser.ID)

	// No DryRun field set — should default to true (no writes)
	resp, err := client.Post("/api/v1/admin/cards/invalidate", admin.InvalidateCardsRequest{
		StartDate: now.Add(-4 * time.Hour).Format(time.RFC3339),
		EndDate:   now.Format(time.RFC3339),
		CardTypes: []string{"session_card_tokens"},
		Reason:    "default dry run",
	})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	testutil.RequireStatus(t, resp, http.StatusOK)

	var body admin.InvalidateCardsResponse
	testutil.ParseJSON(t, resp, &body)
	if body.Executed {
		t.Errorf("Executed should default to false when dry_run field is omitted")
	}

	var tokensCount int
	_ = env.DB.QueryRow(env.Ctx, `SELECT COUNT(*) FROM session_card_tokens`).Scan(&tokensCount)
	if tokensCount != 1 {
		t.Errorf("expected 1 tokens card (unchanged), got %d", tokensCount)
	}
}

func TestInvalidateCards_ExecuteDeletesAndAudits(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
	user := testutil.CreateTestUser(t, env, "user@test.com", "User")
	testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

	now := time.Now().UTC()
	seedSessionWithTokens(t, env, user.ID, now.Add(-1*time.Hour))
	seedSessionWithTokens(t, env, user.ID, now.Add(-2*time.Hour))

	ts := setupTestServer(t, env)
	client := adminClient(t, env, ts, adminUser.ID)

	dryRun := false
	resp, err := client.Post("/api/v1/admin/cards/invalidate", admin.InvalidateCardsRequest{
		StartDate: now.Add(-4 * time.Hour).Format(time.RFC3339),
		EndDate:   now.Format(time.RFC3339),
		CardTypes: []string{"session_card_tokens"},
		Reason:    "execute test",
		DryRun:    &dryRun,
		Confirm:   "2", // kyrr: echo the affected-session count (2 seeded sessions)
	})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	testutil.RequireStatus(t, resp, http.StatusOK)

	var body admin.InvalidateCardsResponse
	testutil.ParseJSON(t, resp, &body)
	if !body.Executed {
		t.Errorf("Executed should be true for execute")
	}
	if body.AffectedSessions != 2 {
		t.Errorf("AffectedSessions = %d, want 2", body.AffectedSessions)
	}
	if body.CorrelationID == "" {
		t.Errorf("CorrelationID should be non-empty")
	}

	// Tokens cards deleted
	var tokensCount int
	_ = env.DB.QueryRow(env.Ctx, `SELECT COUNT(*) FROM session_card_tokens`).Scan(&tokensCount)
	if tokensCount != 0 {
		t.Errorf("expected 0 tokens cards after execute, got %d", tokensCount)
	}

	// Audit rows written
	var auditCount int
	_ = env.DB.QueryRow(env.Ctx, `SELECT COUNT(*) FROM admin_card_invalidations WHERE correlation_id = $1`, body.CorrelationID).Scan(&auditCount)
	if auditCount != 2 {
		t.Errorf("expected 2 audit rows, got %d", auditCount)
	}
}

// TestInvalidateCards_ExecuteRequiresMatchingCount verifies the kyrr typed-
// confirmation on the execute path: the admin must echo the affected-session count.
// Absent/wrong count → 400 with NO deletion (the server re-counts and rejects on
// mismatch, which also guards against a stale preview); correct count → executes.
func TestInvalidateCards_ExecuteRequiresMatchingCount(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")
	env := testutil.SetupTestEnvironment(t)

	tokensCount := func(t *testing.T) int {
		t.Helper()
		var n int
		if err := env.DB.QueryRow(env.Ctx, `SELECT COUNT(*) FROM session_card_tokens`).Scan(&n); err != nil {
			t.Fatalf("count tokens cards: %v", err)
		}
		return n
	}

	// setup seeds 2 sessions in-window and returns a ready execute request body
	// (dry_run=false) with the given confirm value.
	setup := func(t *testing.T) (*testutil.TestClient, func(confirm string) admin.InvalidateCardsRequest) {
		t.Helper()
		env.CleanDB(t)
		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		user := testutil.CreateTestUser(t, env, "user@test.com", "User")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")
		now := time.Now().UTC()
		seedSessionWithTokens(t, env, user.ID, now.Add(-1*time.Hour))
		seedSessionWithTokens(t, env, user.ID, now.Add(-2*time.Hour))
		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)
		dryRun := false
		return client, func(confirm string) admin.InvalidateCardsRequest {
			return admin.InvalidateCardsRequest{
				StartDate: now.Add(-4 * time.Hour).Format(time.RFC3339),
				EndDate:   now.Format(time.RFC3339),
				CardTypes: []string{"session_card_tokens"},
				Reason:    "confirm test",
				DryRun:    &dryRun,
				Confirm:   confirm,
			}
		}
	}

	t.Run("absent confirm → 400, nothing deleted", func(t *testing.T) {
		client, body := setup(t)
		resp, err := client.Post("/api/v1/admin/cards/invalidate", body(""))
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		if n := tokensCount(t); n != 2 {
			t.Errorf("tokens cards after rejected execute = %d, want 2 (unchanged)", n)
		}
	})

	t.Run("wrong count → 400, nothing deleted", func(t *testing.T) {
		client, body := setup(t)
		resp, err := client.Post("/api/v1/admin/cards/invalidate", body("5"))
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		if n := tokensCount(t); n != 2 {
			t.Errorf("tokens cards after wrong-count execute = %d, want 2 (unchanged)", n)
		}
	})

	t.Run("matching count → 200, deletes", func(t *testing.T) {
		client, body := setup(t)
		resp, err := client.Post("/api/v1/admin/cards/invalidate", body("2"))
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)
		var out admin.InvalidateCardsResponse
		testutil.ParseJSON(t, resp, &out)
		if !out.Executed {
			t.Error("Executed should be true with a matching confirm count")
		}
		if n := tokensCount(t); n != 0 {
			t.Errorf("tokens cards after confirmed execute = %d, want 0", n)
		}
	})
}

func TestListCardInvalidations_ReturnsRecentWithEmail(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
	user := testutil.CreateTestUser(t, env, "user@test.com", "User")
	testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

	now := time.Now().UTC()
	seedSessionWithTokens(t, env, user.ID, now.Add(-1*time.Hour))

	ts := setupTestServer(t, env)
	client := adminClient(t, env, ts, adminUser.ID)

	dryRun := false
	_, err := client.Post("/api/v1/admin/cards/invalidate", admin.InvalidateCardsRequest{
		StartDate: now.Add(-4 * time.Hour).Format(time.RFC3339),
		EndDate:   now.Format(time.RFC3339),
		CardTypes: []string{"session_card_tokens"},
		Reason:    "listing test",
		DryRun:    &dryRun,
		Confirm:   "1", // kyrr: 1 seeded session
	})
	if err != nil {
		t.Fatalf("invalidate: %v", err)
	}

	resp, err := client.Get("/api/v1/admin/cards/invalidations")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	testutil.RequireStatus(t, resp, http.StatusOK)

	var body admin.CardInvalidationsListResponse
	testutil.ParseJSON(t, resp, &body)
	if len(body.Rows) != 1 {
		t.Fatalf("expected 1 audit row, got %d", len(body.Rows))
	}
	row := body.Rows[0]
	if row.AdminEmail != "admin@example.com" {
		t.Errorf("AdminEmail = %q, want admin@example.com", row.AdminEmail)
	}
	if row.Reason != "listing test" {
		t.Errorf("Reason = %q, want listing test", row.Reason)
	}
	if len(row.CardTypes) != 1 || row.CardTypes[0] != "session_card_tokens" {
		t.Errorf("CardTypes = %v, want [session_card_tokens]", row.CardTypes)
	}
}

func TestListCardInvalidations_FilterByCorrelationID(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
	user := testutil.CreateTestUser(t, env, "user@test.com", "User")
	testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

	now := time.Now().UTC()
	seedSessionWithTokens(t, env, user.ID, now.Add(-1*time.Hour))
	seedSessionWithTokens(t, env, user.ID, now.Add(-2*time.Hour))

	ts := setupTestServer(t, env)
	client := adminClient(t, env, ts, adminUser.ID)

	dryRun := false
	// First invalidation
	resp1, err := client.Post("/api/v1/admin/cards/invalidate", admin.InvalidateCardsRequest{
		StartDate: now.Add(-4 * time.Hour).Format(time.RFC3339),
		EndDate:   now.Format(time.RFC3339),
		CardTypes: []string{"session_card_tokens"},
		Reason:    "first",
		DryRun:    &dryRun,
		Confirm:   "2", // kyrr: 2 seeded sessions in window
	})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	var body1 admin.InvalidateCardsResponse
	testutil.ParseJSON(t, resp1, &body1)

	// Reseed + second invalidation
	seedSessionWithTokens(t, env, user.ID, now.Add(-30*time.Minute))
	resp2, err := client.Post("/api/v1/admin/cards/invalidate", admin.InvalidateCardsRequest{
		StartDate: now.Add(-4 * time.Hour).Format(time.RFC3339),
		EndDate:   now.Format(time.RFC3339),
		CardTypes: []string{"session_card_tokens"},
		Reason:    "second",
		DryRun:    &dryRun,
		Confirm:   "1", // kyrr: first execute deleted the 2 original cards; only the reseeded session remains
	})
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	var body2 admin.InvalidateCardsResponse
	testutil.ParseJSON(t, resp2, &body2)

	// Filter to second correlation_id
	resp, err := client.Get("/api/v1/admin/cards/invalidations?correlation_id=" + body2.CorrelationID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	testutil.RequireStatus(t, resp, http.StatusOK)

	var list admin.CardInvalidationsListResponse
	testutil.ParseJSON(t, resp, &list)
	for _, row := range list.Rows {
		if row.CorrelationID != body2.CorrelationID {
			t.Errorf("row correlation = %s, want %s", row.CorrelationID, body2.CorrelationID)
		}
		if row.Reason != "second" {
			t.Errorf("row reason = %q, want second", row.Reason)
		}
	}
}

// TestInvalidateCards_SessionTitleWithProviderFilter covers the nbrd extension:
// session_title is an accepted target, the providers filter scopes both card and
// title candidates, and execute marks only title candidates for the worker.
func TestListCardInvalidations_InvalidCorrelationID(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
	testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")
	ts := setupTestServer(t, env)
	client := adminClient(t, env, ts, adminUser.ID)

	resp, err := client.Get("/api/v1/admin/cards/invalidations?correlation_id=not-a-uuid")
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", resp.StatusCode)
	}
}

func TestInvalidateCards_SessionTitleWithProviderFilter(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
	user := testutil.CreateTestUser(t, env, "user@test.com", "User")
	testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

	now := time.Now().UTC()
	// Codex, untitled, with a tokens card: a title candidate and a card row.
	codexID := seedSessionWithTokens(t, env, user.ID, now.Add(-1*time.Hour))
	if _, err := env.DB.Exec(env.Ctx, `UPDATE sessions SET session_type = 'codex', first_user_message = NULL WHERE id = $1`, codexID); err != nil {
		t.Fatalf("make codex: %v", err)
	}
	// Claude Code, untitled, with a tokens card: outside the codex filter entirely.
	claudeID := seedSessionWithTokens(t, env, user.ID, now.Add(-2*time.Hour))

	ts := setupTestServer(t, env)
	client := adminClient(t, env, ts, adminUser.ID)

	request := func(dryRun bool, confirm string) admin.InvalidateCardsRequest {
		return admin.InvalidateCardsRequest{
			StartDate: now.Add(-4 * time.Hour).Format(time.RFC3339),
			CardTypes: []string{"session_card_tokens", analytics.SessionTitleInvalidationTarget},
			Providers: []string{"codex"},
			Reason:    "codex title repair",
			DryRun:    &dryRun,
			Confirm:   confirm,
		}
	}

	resp, err := client.Post("/api/v1/admin/cards/invalidate", request(true, ""))
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	testutil.RequireStatus(t, resp, http.StatusOK)
	var preview admin.InvalidateCardsResponse
	testutil.ParseJSON(t, resp, &preview)
	if preview.AffectedSessions != 1 {
		t.Errorf("dry-run AffectedSessions = %d, want 1 (codex only)", preview.AffectedSessions)
	}
	if preview.AffectedCards[analytics.SessionTitleInvalidationTarget] != 1 || preview.AffectedCards["session_card_tokens"] != 1 {
		t.Errorf("dry-run AffectedCards = %v, want session_title=1 tokens=1", preview.AffectedCards)
	}

	resp, err = client.Post("/api/v1/admin/cards/invalidate", request(false, "1"))
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	testutil.RequireStatus(t, resp, http.StatusOK)

	marked := func(sid string) bool {
		var m bool
		if err := env.DB.QueryRow(env.Ctx, `SELECT title_recompute_requested_at IS NOT NULL FROM sessions WHERE id = $1`, sid).Scan(&m); err != nil {
			t.Fatalf("read marker: %v", err)
		}
		return m
	}
	if !marked(codexID) {
		t.Error("codex session should be marked for title recompute")
	}
	if marked(claudeID) {
		t.Error("claude session must not be marked (outside provider filter, not a title candidate)")
	}
	var claudeTokens int
	if err := env.DB.QueryRow(env.Ctx, `SELECT COUNT(*) FROM session_card_tokens WHERE session_id = $1`, claudeID).Scan(&claudeTokens); err != nil {
		t.Fatalf("count tokens: %v", err)
	}
	if claudeTokens != 1 {
		t.Errorf("claude tokens card deleted despite provider filter (count %d)", claudeTokens)
	}
}

// TestGetCardTypes_ReturnsAllCardTableNames is the vd31 contract: the admin
// endpoint serves the backend's AllCardTableNames verbatim so the frontend
// checkbox list can't drift from the source of truth. Pins that the two
// previously-dropped entries (session_card_tokens_v2, session_card_workflows)
// are present.
func TestGetCardTypes_ReturnsAllCardTableNames(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
	user := testutil.CreateTestUser(t, env, "user@test.com", "User")
	testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")
	ts := setupTestServer(t, env)

	t.Run("non-admin gets 403", func(t *testing.T) {
		client := adminClient(t, env, ts, user.ID)
		resp, err := client.Get("/api/v1/admin/cards/types")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403, got %d", resp.StatusCode)
		}
	})

	t.Run("admin gets AllInvalidationTargets", func(t *testing.T) {
		client := adminClient(t, env, ts, adminUser.ID)
		resp, err := client.Get("/api/v1/admin/cards/types")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)

		var body struct {
			CardTypes []string `json:"card_types"`
		}
		testutil.ParseJSON(t, resp, &body)

		if !reflect.DeepEqual(body.CardTypes, analytics.AllInvalidationTargets) {
			t.Errorf("card_types = %v, want %v", body.CardTypes, analytics.AllInvalidationTargets)
		}
		for _, want := range []string{"session_card_tokens_v2", "session_card_workflows", analytics.SessionTitleInvalidationTarget} {
			found := false
			for _, ct := range body.CardTypes {
				if ct == want {
					found = true
				}
			}
			if !found {
				t.Errorf("served list missing %q (the drift this fixes): %v", want, body.CardTypes)
			}
		}
	})
}
