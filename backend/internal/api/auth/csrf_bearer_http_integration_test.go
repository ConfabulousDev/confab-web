package auth_test

import (
	"net/http"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/api"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// TestCSRFExemptionMatchesBearerAuth_HTTP_Integration is the wire-level proof
// that the CSRF exemption and the credential choice share one rule on the
// session-or-API-key group. csrfWhenSession skips CSRF for any Bearer request,
// so a Bearer request must authenticate by that key alone: a valid session
// cookie plus a junk Bearer header, sent cross-site, must not reach the handler
// as the cookie's user.
func TestCSRFExemptionMatchesBearerAuth_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)

	// crossSite makes the request look like a forged cross-site browser POST.
	crossSite := map[string]string{
		"Sec-Fetch-Site": "cross-site",
		"Origin":         "https://attacker.example",
	}
	linkBody := api.CreateGitHubLinkRequest{
		URL:    "https://github.com/owner/repo/pull/7",
		Source: models.GitHubLinkSourceManual,
	}

	// withBearer adds an Authorization: Bearer header to headers.
	withBearer := func(headers map[string]string, key string) map[string]string {
		out := map[string]string{"Authorization": "Bearer " + key}
		for k, v := range headers {
			out[k] = v
		}
		return out
	}

	type fixture struct {
		ts           *testutil.TestServer
		sessionToken string
		ownerKey     string
		otherKey     string
		path         string
		sessionID    string
	}
	setup := func(t *testing.T) fixture {
		t.Helper()
		env.CleanDB(t)
		owner := testutil.CreateTestUser(t, env, "owner@example.com", "Owner")
		other := testutil.CreateTestUser(t, env, "other@example.com", "Other")
		sessionID := testutil.CreateTestSession(t, env, owner.ID, "csrf-bearer-session")
		return fixture{
			ts:           setupTestServerWithEnv(t, env),
			sessionToken: testutil.CreateTestWebSessionWithToken(t, env, owner.ID),
			ownerKey:     testutil.CreateTestAPIKeyWithToken(t, env, owner.ID, "owner-key").RawToken,
			otherKey:     testutil.CreateTestAPIKeyWithToken(t, env, other.ID, "other-key").RawToken,
			path:         "/api/v1/sessions/" + sessionID + "/github-links",
			sessionID:    sessionID,
		}
	}
	linkCount := func(t *testing.T, sessionID string) int {
		t.Helper()
		var n int
		if err := env.DB.QueryRow(env.Ctx,
			"SELECT COUNT(*) FROM session_github_links WHERE session_id = $1", sessionID).Scan(&n); err != nil {
			t.Fatalf("count github links: %v", err)
		}
		return n
	}
	post := func(t *testing.T, c *testutil.TestClient, path string, headers map[string]string) *http.Response {
		t.Helper()
		resp, err := c.RequestWithHeaders(http.MethodPost, path, linkBody, headers)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}

	t.Run("cookie plus junk Bearer cross-site is 401 and creates no link", func(t *testing.T) {
		f := setup(t)
		client := testutil.NewTestClient(t, f.ts).WithSession(f.sessionToken)
		resp := post(t, client, f.path, withBearer(crossSite, "cfb_junk_not_a_key"))
		testutil.RequireStatus(t, resp, http.StatusUnauthorized)
		if n := linkCount(t, f.sessionID); n != 0 {
			t.Errorf("session_github_links rows = %d, want 0", n)
		}
	})

	t.Run("cookie alone cross-site is rejected by CSRF", func(t *testing.T) {
		f := setup(t)
		client := testutil.NewTestClient(t, f.ts).WithSession(f.sessionToken)
		resp := post(t, client, f.path, crossSite)
		testutil.RequireStatus(t, resp, http.StatusForbidden)
		var body map[string]string
		testutil.ParseJSON(t, resp, &body)
		if body["error"] != "CSRF validation failed" {
			t.Errorf("error = %q, want %q", body["error"], "CSRF validation failed")
		}
	})

	t.Run("valid key alone creates the link", func(t *testing.T) {
		f := setup(t)
		client := testutil.NewTestClient(t, f.ts).WithAPIKey(f.ownerKey)
		resp := post(t, client, f.path, nil)
		testutil.RequireStatus(t, resp, http.StatusCreated)
	})

	t.Run("cookie plus another user's valid key acts as the key user", func(t *testing.T) {
		f := setup(t)
		// The cookie belongs to the session's owner; the key to a non-owner.
		// The key wins, so the handler sees a non-owner: 404, no link.
		client := testutil.NewTestClient(t, f.ts).WithSession(f.sessionToken)
		resp := post(t, client, f.path, withBearer(nil, f.otherKey))
		testutil.RequireStatus(t, resp, http.StatusNotFound)
		if n := linkCount(t, f.sessionID); n != 0 {
			t.Errorf("session_github_links rows = %d, want 0 (key user does not own the session)", n)
		}
	})
}
