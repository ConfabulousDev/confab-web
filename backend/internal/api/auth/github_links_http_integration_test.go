package auth_test

import (
	"fmt"
	"github.com/ConfabulousDev/confab-web/internal/api"
	"net/http"
	"testing"

	dbaccess "github.com/ConfabulousDev/confab-web/internal/db/access"
	dbgithub "github.com/ConfabulousDev/confab-web/internal/db/github"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// =============================================================================
// GitHub Links HTTP Integration Tests
//
// These tests run against a real HTTP server with the production router.
// =============================================================================

// =============================================================================
// POST /api/v1/sessions/{id}/github-links - Create GitHub link
// =============================================================================

func TestCreateGitHubLink_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("creates PR link successfully", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		externalID := "test-session-123"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		title := "Add new feature"
		reqBody := api.CreateGitHubLinkRequest{
			URL:    "https://github.com/owner/repo/pull/123",
			Title:  &title,
			Source: models.GitHubLinkSourceManual,
		}

		resp, err := client.Post("/api/v1/sessions/"+sessionID+"/github-links", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusCreated)

		var result models.GitHubLink
		testutil.ParseJSON(t, resp, &result)

		if result.LinkType != models.GitHubLinkTypePullRequest {
			t.Errorf("expected link_type 'pull_request', got %s", result.LinkType)
		}
		if result.Owner != "owner" {
			t.Errorf("expected owner 'owner', got %s", result.Owner)
		}
		if result.Repo != "repo" {
			t.Errorf("expected repo 'repo', got %s", result.Repo)
		}
		if result.Ref != "123" {
			t.Errorf("expected ref '123', got %s", result.Ref)
		}
		if result.Title == nil || *result.Title != "Add new feature" {
			t.Error("expected title 'Add new feature'")
		}
		if result.Source != models.GitHubLinkSourceManual {
			t.Errorf("expected source 'manual', got %s", result.Source)
		}

		// Verify database state
		var count int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM session_github_links WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&count); err != nil {
			t.Fatalf("failed to query github links: %v", err)
		}
		if count != 1 {
			t.Errorf("expected 1 github link in database, got %d", count)
		}
	})

	t.Run("creates commit link successfully", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		externalID := "test-session-456"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		reqBody := api.CreateGitHubLinkRequest{
			URL:    "https://github.com/owner/repo/commit/abc123def456",
			Source: models.GitHubLinkSourceCLIHook,
		}

		resp, err := client.Post("/api/v1/sessions/"+sessionID+"/github-links", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusCreated)

		var result models.GitHubLink
		testutil.ParseJSON(t, resp, &result)

		if result.LinkType != models.GitHubLinkTypeCommit {
			t.Errorf("expected link_type 'commit', got %s", result.LinkType)
		}
		if result.Ref != "abc123def456" {
			t.Errorf("expected ref 'abc123def456', got %s", result.Ref)
		}
	})

	t.Run("creates link via API key", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		apiKeyInfo := testutil.CreateTestAPIKeyWithToken(t, env, user.ID, "test-key")
		externalID := "test-session-api"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithAPIKey(apiKeyInfo.RawToken)

		reqBody := api.CreateGitHubLinkRequest{
			URL:    "https://github.com/owner/repo/pull/999",
			Source: models.GitHubLinkSourceCLIHook,
		}

		resp, err := client.Post("/api/v1/sessions/"+sessionID+"/github-links", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusCreated)
	})

	t.Run("upserts duplicate link idempotently", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		externalID := "test-session-dup"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		reqBody := api.CreateGitHubLinkRequest{
			URL:    "https://github.com/owner/repo/pull/123",
			Source: models.GitHubLinkSourceManual,
		}

		// First request should succeed
		resp1, err := client.Post("/api/v1/sessions/"+sessionID+"/github-links", reqBody)
		if err != nil {
			t.Fatalf("first request failed: %v", err)
		}
		resp1.Body.Close()
		testutil.RequireStatus(t, resp1, http.StatusCreated)

		// Second request should also succeed (upsert is idempotent)
		resp2, err := client.Post("/api/v1/sessions/"+sessionID+"/github-links", reqBody)
		if err != nil {
			t.Fatalf("second request failed: %v", err)
		}
		defer resp2.Body.Close()

		testutil.RequireStatus(t, resp2, http.StatusCreated)

		// Verify only one link in database (not two)
		var count int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM session_github_links WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&count); err != nil {
			t.Fatalf("failed to query github links: %v", err)
		}
		if count != 1 {
			t.Errorf("expected 1 github link in database, got %d", count)
		}
	})

	t.Run("returns 400 for invalid URL", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		externalID := "test-session-bad-url"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		reqBody := api.CreateGitHubLinkRequest{
			URL:    "https://example.com/not-github",
			Source: models.GitHubLinkSourceManual,
		}

		resp, err := client.Post("/api/v1/sessions/"+sessionID+"/github-links", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("returns 404 for non-existent session", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		reqBody := api.CreateGitHubLinkRequest{
			URL:    "https://github.com/owner/repo/pull/123",
			Source: models.GitHubLinkSourceManual,
		}

		resp, err := client.Post("/api/v1/sessions/non-existent-uuid/github-links", reqBody)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	// Read access via a share does not grant write access: creating a link on
	// someone else's session is 404 (not 403) whether or not it is shared.
	for _, shared := range []bool{false, true} {
		name := "returns 404 and creates no link for another user's session"
		if shared {
			name += " (system-shared)"
		}
		t.Run(name, func(t *testing.T) {
			env.CleanDB(t)

			owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
			attacker := testutil.CreateTestUser(t, env, "attacker@example.com", "Attacker")
			sessionID := testutil.CreateTestSession(t, env, owner.ID, "owner-session")
			if shared {
				testutil.CreateTestSystemShare(t, env, sessionID, nil)
			}
			sessionToken := testutil.CreateTestWebSessionWithToken(t, env, attacker.ID)

			ts := setupTestServerWithEnv(t, env)
			client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

			resp, err := client.Post("/api/v1/sessions/"+sessionID+"/github-links", api.CreateGitHubLinkRequest{
				URL:    "https://github.com/owner/repo/pull/123",
				Source: models.GitHubLinkSourceManual,
			})
			if err != nil {
				t.Fatalf("request failed: %v", err)
			}
			defer resp.Body.Close()

			testutil.RequireStatus(t, resp, http.StatusNotFound)

			var count int
			if err := env.DB.QueryRow(env.Ctx, `SELECT COUNT(*) FROM session_github_links WHERE session_id = $1`, sessionID).Scan(&count); err != nil {
				t.Fatalf("count links: %v", err)
			}
			if count != 0 {
				t.Errorf("session_github_links rows = %d, want 0 (non-owner must not create a link)", count)
			}
		})
	}
}

// =============================================================================
// GET /api/v1/sessions/{id}/github-links - List GitHub links
// =============================================================================

func TestListGitHubLinks_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("lists links for owner", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		externalID := "test-session-list"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		// Create some links directly in DB
		githubStore := &dbgithub.Store{DB: env.DB}
		title1 := "First PR"
		link1 := &models.GitHubLink{
			SessionID: sessionID,
			LinkType:  models.GitHubLinkTypePullRequest,
			URL:       "https://github.com/owner/repo/pull/1",
			Owner:     "owner",
			Repo:      "repo",
			Ref:       "1",
			Title:     &title1,
			Source:    models.GitHubLinkSourceManual,
		}
		_, err := githubStore.CreateGitHubLink(env.Ctx, link1, true)
		if err != nil {
			t.Fatalf("failed to create link: %v", err)
		}

		link2 := &models.GitHubLink{
			SessionID: sessionID,
			LinkType:  models.GitHubLinkTypeCommit,
			URL:       "https://github.com/owner/repo/commit/abc123",
			Owner:     "owner",
			Repo:      "repo",
			Ref:       "abc123",
			Source:    models.GitHubLinkSourceCLIHook,
		}
		_, err = githubStore.CreateGitHubLink(env.Ctx, link2, true)
		if err != nil {
			t.Fatalf("failed to create link: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/github-links")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result struct {
			Links []models.GitHubLink `json:"links"`
		}
		testutil.ParseJSON(t, resp, &result)

		if len(result.Links) != 2 {
			t.Errorf("expected 2 links, got %d", len(result.Links))
		}
	})

	t.Run("lists links for shared session", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
		viewerToken := testutil.CreateTestWebSessionWithToken(t, env, viewer.ID)
		externalID := "test-session-shared"
		sessionID := testutil.CreateTestSession(t, env, owner.ID, externalID)

		// Create public share
		accessStore := &dbaccess.Store{DB: env.DB}
		_, err := accessStore.CreateShare(env.Ctx, sessionID, owner.ID, true, nil, nil)
		if err != nil {
			t.Fatalf("failed to create share: %v", err)
		}

		createListTestLink(t, env, sessionID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(viewerToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/github-links")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result struct {
			Links []models.GitHubLink `json:"links"`
		}
		testutil.ParseJSON(t, resp, &result)

		if len(result.Links) != 1 {
			t.Errorf("expected 1 link, got %d", len(result.Links))
		}
	})

	t.Run("returns empty array for session with no links", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		externalID := "test-session-empty"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/github-links")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result struct {
			Links []models.GitHubLink `json:"links"`
		}
		testutil.ParseJSON(t, resp, &result)

		if len(result.Links) != 0 {
			t.Errorf("expected 0 links, got %d", len(result.Links))
		}
	})

	t.Run("returns 404 for non-shared session by non-owner", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
		viewerToken := testutil.CreateTestWebSessionWithToken(t, env, viewer.ID)
		externalID := "test-session-private"
		sessionID := testutil.CreateTestSession(t, env, owner.ID, externalID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(viewerToken)

		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/github-links")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	// k2ph: the listing goes through the canonical access check, so it answers
	// exactly like the session's other reads (detail, analytics, sync).

	for _, share := range []struct {
		name     string
		isPublic bool
	}{{"public share", true}, {"recipient share", false}} {
		t.Run("returns 403 when session owner is deactivated ("+share.name+")", func(t *testing.T) {
			env.CleanDB(t)

			owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
			viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
			viewerToken := testutil.CreateTestWebSessionWithToken(t, env, viewer.ID)
			sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session-inactive-owner")
			var recipients []string
			if !share.isPublic {
				recipients = []string{viewer.Email}
			}
			if _, err := (&dbaccess.Store{DB: env.DB}).CreateShare(env.Ctx, sessionID, owner.ID, share.isPublic, nil, recipients); err != nil {
				t.Fatalf("failed to create share: %v", err)
			}
			createListTestLink(t, env, sessionID)
			deactivateUser(t, env, owner.ID)

			ts := setupTestServerWithEnv(t, env)
			resp, err := testutil.NewTestClient(t, ts).WithSession(viewerToken).Get("/api/v1/sessions/" + sessionID + "/github-links")
			if err != nil {
				t.Fatalf("request failed: %v", err)
			}
			defer resp.Body.Close()

			testutil.RequireStatus(t, resp, http.StatusForbidden)
		})
	}

	t.Run("admin can still list links when owner is deactivated", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		if _, err := env.DB.Exec(env.Ctx, `UPDATE users SET is_admin = true WHERE id = $1`, adminUser.ID); err != nil {
			t.Fatalf("failed to grant is_admin: %v", err)
		}
		sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session-admin-inactive")
		createListTestLink(t, env, sessionID)
		deactivateUser(t, env, owner.ID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(testutil.CreateTestWebSessionWithToken(t, env, adminUser.ID))
		resp, err := client.Get("/api/v1/sessions/" + sessionID + "/github-links")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusOK)
		var result struct {
			Links []models.GitHubLink `json:"links"`
		}
		testutil.ParseJSON(t, resp, &result)
		if len(result.Links) != 1 {
			t.Errorf("admin must still see the deactivated owner's links: expected 1 link, got %d", len(result.Links))
		}
	})

	for _, tc := range []struct {
		name       string
		share      string // "none", "public" or "recipient"
		wantStatus int
	}{
		{"anonymous viewer on non-public share gets 401", "recipient", http.StatusUnauthorized},
		{"anonymous viewer on public share gets 200", "public", http.StatusOK},
		{"anonymous viewer on unshared session gets 404", "none", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env.CleanDB(t)

			owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
			sessionID := testutil.CreateTestSession(t, env, owner.ID, "test-session-anon")
			if tc.share != "none" {
				var recipients []string
				if tc.share == "recipient" {
					recipients = []string{"recipient@example.com"}
				}
				if _, err := (&dbaccess.Store{DB: env.DB}).CreateShare(env.Ctx, sessionID, owner.ID, tc.share == "public", nil, recipients); err != nil {
					t.Fatalf("failed to create share: %v", err)
				}
			}
			createListTestLink(t, env, sessionID)

			ts := setupTestServerWithEnv(t, env)
			resp, err := testutil.NewTestClient(t, ts).Get("/api/v1/sessions/" + sessionID + "/github-links")
			if err != nil {
				t.Fatalf("request failed: %v", err)
			}
			defer resp.Body.Close()

			testutil.RequireStatus(t, resp, tc.wantStatus)
		})
	}
}

// createListTestLink inserts one PR link on the session directly in the DB.
func createListTestLink(t *testing.T, env *testutil.TestEnvironment, sessionID string) {
	t.Helper()
	link := &models.GitHubLink{
		SessionID: sessionID,
		LinkType:  models.GitHubLinkTypePullRequest,
		URL:       "https://github.com/owner/repo/pull/1",
		Owner:     "owner",
		Repo:      "repo",
		Ref:       "1",
		Source:    models.GitHubLinkSourceManual,
	}
	if _, err := (&dbgithub.Store{DB: env.DB}).CreateGitHubLink(env.Ctx, link, true); err != nil {
		t.Fatalf("failed to create link: %v", err)
	}
}

func deactivateUser(t *testing.T, env *testutil.TestEnvironment, userID int64) {
	t.Helper()
	if _, err := env.DB.Exec(env.Ctx, `UPDATE users SET status = 'inactive' WHERE id = $1`, userID); err != nil {
		t.Fatalf("failed to deactivate user: %v", err)
	}
}

// =============================================================================
// DELETE /api/v1/sessions/{id}/github-links/{linkID} - Delete GitHub link
// =============================================================================

func TestDeleteGitHubLink_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	t.Run("deletes link successfully", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		externalID := "test-session-del"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		// Create a link
		githubStore := &dbgithub.Store{DB: env.DB}
		link := &models.GitHubLink{
			SessionID: sessionID,
			LinkType:  models.GitHubLinkTypePullRequest,
			URL:       "https://github.com/owner/repo/pull/1",
			Owner:     "owner",
			Repo:      "repo",
			Ref:       "1",
			Source:    models.GitHubLinkSourceManual,
		}
		createdLink, err := githubStore.CreateGitHubLink(env.Ctx, link, true)
		if err != nil {
			t.Fatalf("failed to create link: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Delete("/api/v1/sessions/" + sessionID + "/github-links/" + fmt.Sprintf("%d", createdLink.ID))
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNoContent)

		// Verify database state
		var count int
		row := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM session_github_links WHERE session_id = $1",
			sessionID)
		if err := row.Scan(&count); err != nil {
			t.Fatalf("failed to query github links: %v", err)
		}
		if count != 0 {
			t.Errorf("expected 0 github links in database, got %d", count)
		}
	})

	t.Run("returns 404 for non-existent link", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)
		externalID := "test-session-notfound"
		sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		resp, err := client.Delete("/api/v1/sessions/" + sessionID + "/github-links/99999")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("returns 404 when deleting link from different session", func(t *testing.T) {
		env.CleanDB(t)

		user := testutil.CreateTestUser(t, env, "test@example.com", "Test User")
		sessionToken := testutil.CreateTestWebSessionWithToken(t, env, user.ID)

		sessionID1 := testutil.CreateTestSession(t, env, user.ID, "session-1")
		sessionID2 := testutil.CreateTestSession(t, env, user.ID, "session-2")

		// Create a link on session 1
		githubStore := &dbgithub.Store{DB: env.DB}
		link := &models.GitHubLink{
			SessionID: sessionID1,
			LinkType:  models.GitHubLinkTypePullRequest,
			URL:       "https://github.com/owner/repo/pull/1",
			Owner:     "owner",
			Repo:      "repo",
			Ref:       "1",
			Source:    models.GitHubLinkSourceManual,
		}
		createdLink, err := githubStore.CreateGitHubLink(env.Ctx, link, true)
		if err != nil {
			t.Fatalf("failed to create link: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(sessionToken)

		// Try to delete via session 2 - should fail
		resp, err := client.Delete("/api/v1/sessions/" + sessionID2 + "/github-links/" + fmt.Sprintf("%d", createdLink.ID))
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	t.Run("returns 404 for non-owner trying to delete", func(t *testing.T) {
		env.CleanDB(t)

		owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		viewer := testutil.CreateTestUser(t, env, "viewer@example.com", "Viewer")
		viewerToken := testutil.CreateTestWebSessionWithToken(t, env, viewer.ID)
		externalID := "test-session-noauth"
		sessionID := testutil.CreateTestSession(t, env, owner.ID, externalID)

		// Create a link
		githubStore := &dbgithub.Store{DB: env.DB}
		link := &models.GitHubLink{
			SessionID: sessionID,
			LinkType:  models.GitHubLinkTypePullRequest,
			URL:       "https://github.com/owner/repo/pull/1",
			Owner:     "owner",
			Repo:      "repo",
			Ref:       "1",
			Source:    models.GitHubLinkSourceManual,
		}
		createdLink, err := githubStore.CreateGitHubLink(env.Ctx, link, true)
		if err != nil {
			t.Fatalf("failed to create link: %v", err)
		}

		ts := setupTestServerWithEnv(t, env)
		client := testutil.NewTestClient(t, ts).WithSession(viewerToken)

		resp, err := client.Delete("/api/v1/sessions/" + sessionID + "/github-links/" + fmt.Sprintf("%d", createdLink.ID))
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		testutil.RequireStatus(t, resp, http.StatusNotFound)

		// The link must survive the rejected delete.
		var count int
		if err := env.DB.QueryRow(env.Ctx, `SELECT COUNT(*) FROM session_github_links WHERE id = $1`, createdLink.ID).Scan(&count); err != nil {
			t.Fatalf("count links: %v", err)
		}
		if count != 1 {
			t.Errorf("session_github_links rows = %d, want 1 (non-owner delete must not remove the link)", count)
		}
	})
}

// =============================================================================
// api.ParseGitHubURL Unit Tests
// =============================================================================

func TestParseGitHubURL(t *testing.T) {
	t.Run("parses PR URL", func(t *testing.T) {
		result, err := api.ParseGitHubURL("https://github.com/owner/repo/pull/123")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.LinkType != models.GitHubLinkTypePullRequest {
			t.Errorf("expected pull_request, got %s", result.LinkType)
		}
		if result.Owner != "owner" {
			t.Errorf("expected owner 'owner', got %s", result.Owner)
		}
		if result.Repo != "repo" {
			t.Errorf("expected repo 'repo', got %s", result.Repo)
		}
		if result.Ref != "123" {
			t.Errorf("expected ref '123', got %s", result.Ref)
		}
	})

	t.Run("parses commit URL", func(t *testing.T) {
		result, err := api.ParseGitHubURL("https://github.com/owner/repo/commit/abc123def")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.LinkType != models.GitHubLinkTypeCommit {
			t.Errorf("expected commit, got %s", result.LinkType)
		}
		if result.Ref != "abc123def" {
			t.Errorf("expected ref 'abc123def', got %s", result.Ref)
		}
	})

	t.Run("parses URL with HTTP", func(t *testing.T) {
		result, err := api.ParseGitHubURL("http://github.com/owner/repo/pull/456")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Ref != "456" {
			t.Errorf("expected ref '456', got %s", result.Ref)
		}
	})

	t.Run("fails for non-GitHub URL", func(t *testing.T) {
		_, err := api.ParseGitHubURL("https://gitlab.com/owner/repo/pull/123")
		if err == nil {
			t.Error("expected error for non-GitHub URL")
		}
	})

	t.Run("fails for GitHub URL without PR or commit", func(t *testing.T) {
		_, err := api.ParseGitHubURL("https://github.com/owner/repo")
		if err == nil {
			t.Error("expected error for non-PR/commit URL")
		}
	})

	t.Run("fails for issues URL", func(t *testing.T) {
		_, err := api.ParseGitHubURL("https://github.com/owner/repo/issues/123")
		if err == nil {
			t.Error("expected error for issues URL")
		}
	})
}
