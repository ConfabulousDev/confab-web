package sessions_test

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/api"
	"github.com/ConfabulousDev/confab-web/internal/api/apitest"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// Characterization table for every owner-only session endpoint (3489). It pins
// the status each endpoint returns today when the session exists but belongs
// to another user, when it is missing, and when the id is malformed. 3489
// deduplicated the ownership checks without changing any of these; this table
// is the guard. Do not change an expectation here without a decision to change
// the endpoint's contract (see backend/API.md "Ownership errors").
//
// The sync endpoints (chunk, event, summary) return 403 for another user's
// session on purpose: 403 is the CLI re-auth contract (the confab daemon
// re-inits on 401/403 and shuts down after 3 consecutive 404s). Do not change.
func TestOwnerOnlyEndpointStatuses_HTTP_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping HTTP integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	owner := testutil.CreateTestUser(t, env, "own-owner@example.com", "Owner")
	other := testutil.CreateTestUser(t, env, "own-other@example.com", "Other")
	otherKey := testutil.CreateTestAPIKeyWithToken(t, env, other.ID, "Other Key")
	otherWeb := testutil.CreateTestWebSessionWithToken(t, env, other.ID)

	const ownerExternalID = "own-owner-ext"
	sessionID := testutil.CreateTestSession(t, env, owner.ID, ownerExternalID)
	shareID := testutil.CreateTestShare(t, env, sessionID, false, nil, []string{"friend@example.com"})
	linkID := testutil.CreateTestGitHubLink(t, env, sessionID, "pull_request", "1")

	// The caller's own Codex session: the summary PATCH is Claude-only, so an
	// external_id the caller holds only under another provider is missing.
	const callerCodexExternalID = "own-other-codex-ext"
	testutil.CreateTestSessionWithProvider(t, env, other.ID, callerCodexExternalID, models.ProviderCodex)

	ts := apitest.NewServer(t, env, apitest.Options{EnableShareCreation: true})
	keyClient := testutil.NewTestClient(t, ts).WithAPIKey(otherKey.RawToken)
	webClient := testutil.NewTestClient(t, ts).WithSession(otherWeb)

	const (
		missingID   = "00000000-0000-4000-8000-000000000000"
		malformedID = "not-a-uuid"
	)

	type idCase struct {
		name string
		id   string
		want int
	}
	// standard is the not-yours / missing / malformed triple for an endpoint
	// keyed by session UUID.
	standard := func(notYours int) []idCase {
		return []idCase{
			{"another user's session", sessionID, notYours},
			{"missing session", missingID, http.StatusNotFound},
			{"malformed session id", malformedID, http.StatusNotFound},
		}
	}

	rows := []struct {
		endpoint string
		call     func(id string) (*http.Response, error)
		cases    []idCase
	}{
		{
			endpoint: "POST /sync/chunk",
			call: func(id string) (*http.Response, error) {
				return keyClient.Post("/api/v1/sync/chunk", api.SyncChunkRequest{
					SessionID: id, FileName: "transcript.jsonl", FileType: "transcript",
					FirstLine: 1, Lines: []string{`{"type":"user"}`},
				})
			},
			cases: standard(http.StatusForbidden),
		},
		{
			endpoint: "POST /sync/event",
			call: func(id string) (*http.Response, error) {
				return keyClient.Post("/api/v1/sync/event", map[string]any{
					"session_id": id, "event_type": "session_end", "timestamp": "2026-01-01T00:00:00Z",
				})
			},
			cases: standard(http.StatusForbidden),
		},
		{
			endpoint: "PATCH /sessions/{external_id}/summary",
			call: func(id string) (*http.Response, error) {
				return keyClient.Patch("/api/v1/sessions/"+id+"/summary", map[string]any{"summary": "hijacked"})
			},
			cases: []idCase{
				{"another user's external_id", ownerExternalID, http.StatusForbidden},
				{"missing external_id", "own-no-such-ext", http.StatusNotFound},
				{"caller's own non-Claude external_id", callerCodexExternalID, http.StatusNotFound},
			},
		},
		{
			endpoint: "DELETE /sessions/{id}",
			call: func(id string) (*http.Response, error) {
				return webClient.Delete("/api/v1/sessions/" + id)
			},
			cases: standard(http.StatusForbidden),
		},
		{
			endpoint: "PATCH /sessions/{id}/title",
			call: func(id string) (*http.Response, error) {
				return webClient.Patch("/api/v1/sessions/"+id+"/title", map[string]any{"custom_title": "hijacked"})
			},
			cases: standard(http.StatusForbidden),
		},
		{
			endpoint: "POST /sessions/{id}/github-links (API key)",
			call: func(id string) (*http.Response, error) {
				return keyClient.Post("/api/v1/sessions/"+id+"/github-links", map[string]any{
					"url": "https://github.com/acme/widgets/pull/7", "source": "manual",
				})
			},
			cases: standard(http.StatusNotFound),
		},
		{
			endpoint: "POST /sessions/{id}/github-links (web session)",
			call: func(id string) (*http.Response, error) {
				return webClient.Post("/api/v1/sessions/"+id+"/github-links", map[string]any{
					"url": "https://github.com/acme/widgets/pull/7", "source": "manual",
				})
			},
			cases: standard(http.StatusNotFound),
		},
		{
			endpoint: "DELETE /sessions/{id}/github-links/{linkID}",
			call: func(id string) (*http.Response, error) {
				return webClient.Delete(fmt.Sprintf("/api/v1/sessions/%s/github-links/%d", id, linkID))
			},
			cases: standard(http.StatusNotFound),
		},
		{
			endpoint: "POST /sessions/{id}/share",
			call: func(id string) (*http.Response, error) {
				return webClient.Post("/api/v1/sessions/"+id+"/share", map[string]any{"is_public": true})
			},
			cases: standard(http.StatusNotFound),
		},
		{
			endpoint: "GET /sessions/{id}/shares",
			call: func(id string) (*http.Response, error) {
				return webClient.Get("/api/v1/sessions/" + id + "/shares")
			},
			cases: standard(http.StatusNotFound),
		},
		{
			endpoint: "DELETE /shares/{shareID}",
			call: func(id string) (*http.Response, error) {
				return webClient.Delete("/api/v1/shares/" + id)
			},
			cases: []idCase{
				{"another user's share", strconv.FormatInt(shareID, 10), http.StatusNotFound},
				{"missing share", "999999999", http.StatusNotFound},
				{"malformed share id", "not-a-number", http.StatusBadRequest},
			},
		},
		{
			endpoint: "GET /sessions/{id} (canonical read)",
			call: func(id string) (*http.Response, error) {
				return webClient.Get("/api/v1/sessions/" + id)
			},
			cases: standard(http.StatusNotFound),
		},
		{
			endpoint: "GET /sessions/{id}/github-links (canonical read)",
			call: func(id string) (*http.Response, error) {
				return webClient.Get("/api/v1/sessions/" + id + "/github-links")
			},
			cases: standard(http.StatusNotFound),
		},
	}

	for _, row := range rows {
		for _, c := range row.cases {
			t.Run(row.endpoint+"/"+c.name, func(t *testing.T) {
				resp, err := row.call(c.id)
				if err != nil {
					t.Fatalf("request failed: %v", err)
				}
				defer resp.Body.Close()
				testutil.RequireStatus(t, resp, c.want)
			})
		}
	}

	// None of the rejected requests may have touched the owner's data.
	var summary, customTitle *string
	var shares, links int
	err := env.DB.Conn().QueryRowContext(context.Background(), `
		SELECT s.summary, s.custom_title,
		       (SELECT COUNT(*) FROM session_shares WHERE session_id = s.id),
		       (SELECT COUNT(*) FROM session_github_links WHERE session_id = s.id)
		FROM sessions s WHERE s.id = $1`, sessionID).Scan(&summary, &customTitle, &shares, &links)
	if err != nil {
		t.Fatalf("owner's session must still exist after rejected requests: %v", err)
	}
	if summary != nil || customTitle != nil {
		t.Errorf("rejected requests changed the owner's session: summary=%v custom_title=%v", summary, customTitle)
	}
	if shares != 1 || links != 1 {
		t.Errorf("rejected requests changed the owner's shares/links: shares=%d links=%d, want 1/1", shares, links)
	}
}
