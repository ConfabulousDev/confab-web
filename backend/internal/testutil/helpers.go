package testutil

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/google/uuid"
)

// AuthenticatedRequest creates an HTTP request with user authentication context
func AuthenticatedRequest(t *testing.T, method, url string, body any, userID int64) *http.Request {
	t.Helper()

	var bodyReader io.Reader
	if body != nil {
		bodyJSON, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("failed to marshal request body: %v", err)
		}
		bodyReader = bytes.NewReader(bodyJSON)
	}

	req := httptest.NewRequest(method, url, bodyReader)
	req.Header.Set("Content-Type", "application/json")

	// Add user ID to context (simulating auth middleware)
	ctx := auth.SetUserIDForTest(req.Context(), userID)
	return req.WithContext(ctx)
}

// ParseJSONResponse decodes JSON response body into v
func ParseJSONResponse(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()

	if err := json.NewDecoder(w.Body).Decode(v); err != nil {
		t.Fatalf("failed to decode response: %v. Body: %s", err, w.Body.String())
	}
}

// AssertStatus checks HTTP status code matches expected
func AssertStatus(t *testing.T, w *httptest.ResponseRecorder, expected int) {
	t.Helper()

	if w.Code != expected {
		t.Errorf("expected status %d, got %d. Body: %s", expected, w.Code, w.Body.String())
	}
}

// CreateTestUser creates a user in the database for testing
func CreateTestUser(t *testing.T, env *TestEnvironment, email, name string) *models.User {
	t.Helper()

	userQuery := `
		INSERT INTO users AS u (email, name, avatar_url, status, created_at, updated_at)
		VALUES ($1, $2, $3, 'active', NOW(), NOW())
		RETURNING ` + db.UserColumns + `
	`

	avatarURL := "https://github.com/avatar.png"

	var user models.User
	row := env.DB.QueryRow(env.Ctx, userQuery, email, name, avatarURL)
	err := row.Scan(db.UserScanTargets(&user)...)
	if err != nil {
		t.Fatalf("failed to create test user: %v", err)
	}

	// Create a GitHub identity for the user (for test compatibility)
	identityQuery := `
		INSERT INTO user_identities (user_id, provider, provider_id, created_at)
		VALUES ($1, 'github', $2, NOW())
	`
	githubID := "test-github-" + email
	_, err = env.DB.Exec(env.Ctx, identityQuery, user.ID, githubID)
	if err != nil {
		t.Fatalf("failed to create test user identity: %v", err)
	}

	return &user
}

// CreateTestSession creates a session in the database for testing
// Returns the session's UUID primary key (id)
func CreateTestSession(t *testing.T, env *TestEnvironment, userID int64, externalID string) string {
	t.Helper()

	sessionID := uuid.New().String()

	query := `
		INSERT INTO sessions (id, user_id, external_id, first_seen)
		VALUES ($1, $2, $3, NOW())
	`

	_, err := env.DB.Exec(env.Ctx, query, sessionID, userID, externalID)
	if err != nil {
		t.Fatalf("failed to create test session: %v", err)
	}

	return sessionID
}

// CreateTestSessionWithProvider creates a session with an explicit session_type
// value. Use for testing provider-aware code paths and dedupe isolation.
// Pass a canonical value from models.CanonicalProviders; for the
// legacy 'Claude Code' value, use CreateTestSessionLegacyClaudeCode.
func CreateTestSessionWithProvider(t *testing.T, env *TestEnvironment, userID int64, externalID, provider string) string {
	t.Helper()

	sessionID := uuid.New().String()

	query := `
		INSERT INTO sessions (id, user_id, external_id, first_seen, session_type)
		VALUES ($1, $2, $3, NOW(), $4)
	`

	_, err := env.DB.Exec(env.Ctx, query, sessionID, userID, externalID, provider)
	if err != nil {
		t.Fatalf("failed to create test session with provider %q: %v", provider, err)
	}

	return sessionID
}

// CreateTestSessionLegacyClaudeCode creates a session with the legacy display
// value `'Claude Code'` in session_type. Use to exercise read-side normalization
// and SELECT-side IN-clause behavior that must coexist with rows written by
// older binaries.
func CreateTestSessionLegacyClaudeCode(t *testing.T, env *TestEnvironment, userID int64, externalID string) string {
	t.Helper()
	return CreateTestSessionWithProvider(t, env, userID, externalID, "Claude Code")
}

// CreateTestSessionWithGitInfo creates a session with git_info in the database for testing
func CreateTestSessionWithGitInfo(t *testing.T, env *TestEnvironment, userID int64, externalID, repoURL string) string {
	t.Helper()

	sessionID := uuid.New().String()

	gitInfo := map[string]any{
		"repo_url": repoURL,
	}
	gitInfoJSON, err := json.Marshal(gitInfo)
	if err != nil {
		t.Fatalf("failed to marshal git_info: %v", err)
	}

	query := `
		INSERT INTO sessions (id, user_id, external_id, first_seen, git_info)
		VALUES ($1, $2, $3, NOW(), $4)
	`

	_, err = env.DB.Exec(env.Ctx, query, sessionID, userID, externalID, gitInfoJSON)
	if err != nil {
		t.Fatalf("failed to create test session with git info: %v", err)
	}

	return sessionID
}

// CreateTestSessionWithGitInfoMap creates a session whose git_info JSONB is the
// caller-supplied map verbatim, for tests that need a rich blob (remotes,
// tracking_remote, author, credential-bearing repo_url, etc.).
func CreateTestSessionWithGitInfoMap(t *testing.T, env *TestEnvironment, userID int64, externalID string, gitInfo map[string]any) string {
	t.Helper()

	sessionID := uuid.New().String()

	gitInfoJSON, err := json.Marshal(gitInfo)
	if err != nil {
		t.Fatalf("failed to marshal git_info: %v", err)
	}

	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO sessions (id, user_id, external_id, first_seen, git_info)
		VALUES ($1, $2, $3, NOW(), $4)
	`, sessionID, userID, externalID, gitInfoJSON)
	if err != nil {
		t.Fatalf("failed to create test session with git info map: %v", err)
	}

	return sessionID
}

// SetSessionUpstream rewrites a session's git_info so its tracking_remote
// ("upstream") points at upstreamURL, making db.RepoRootExpr collapse the fork
// (forkURL) into upstreamURL's owner/repo. For repo-root collapse tests that
// create a session first and add the upstream signal after.
func SetSessionUpstream(t *testing.T, env *TestEnvironment, sessionID, forkURL, upstreamURL string) {
	t.Helper()
	gitInfoJSON, err := json.Marshal(map[string]any{
		"repo_url": forkURL,
		"branch":   "main",
		"remotes": []map[string]string{
			{"name": "origin", "fetch_url": forkURL},
			{"name": "upstream", "fetch_url": upstreamURL},
		},
		"tracking_remote": "upstream",
	})
	if err != nil {
		t.Fatalf("marshal git_info: %v", err)
	}
	if _, err := env.DB.Exec(env.Ctx, `UPDATE sessions SET git_info = $2 WHERE id = $1`, sessionID, gitInfoJSON); err != nil {
		t.Fatalf("set session upstream: %v", err)
	}
}

// CreateTestSyncFile creates a sync_file in the database for testing
func CreateTestSyncFile(t *testing.T, env *TestEnvironment, sessionID string, fileName, fileType string, lastSyncedLine int) {
	t.Helper()

	query := `
		INSERT INTO sync_files (session_id, file_name, file_type, last_synced_line, updated_at)
		VALUES ($1, $2, $3, $4, NOW())
		ON CONFLICT (session_id, file_name) DO UPDATE SET
			last_synced_line = EXCLUDED.last_synced_line,
			updated_at = NOW()
	`

	_, err := env.DB.Exec(env.Ctx, query, sessionID, fileName, fileType, lastSyncedLine)
	if err != nil {
		t.Fatalf("failed to create test sync file: %v", err)
	}
}

// createTestShareRow inserts a session_shares row and returns its ID.
func createTestShareRow(t *testing.T, env *TestEnvironment, sessionID string, expiresAt *time.Time) int64 {
	t.Helper()

	query := `
		INSERT INTO session_shares (session_id, expires_at, created_at)
		VALUES ($1, $2, NOW())
		RETURNING id
	`

	var id int64
	err := env.DB.QueryRow(env.Ctx, query, sessionID, expiresAt).Scan(&id)
	if err != nil {
		t.Fatalf("failed to create test share: %v", err)
	}

	return id
}

// CreateTestShare creates a share in the database for testing
// sessionID is the UUID primary key of the session
// isPublic: true creates a public share (anyone with link), false creates a recipient-only share
func CreateTestShare(t *testing.T, env *TestEnvironment, sessionID string, isPublic bool, expiresAt *time.Time, recipients []string) int64 {
	t.Helper()

	id := createTestShareRow(t, env, sessionID, expiresAt)

	if isPublic {
		_, err := env.DB.Exec(env.Ctx,
			"INSERT INTO session_share_public (share_id) VALUES ($1)",
			id)
		if err != nil {
			t.Fatalf("failed to add public flag: %v", err)
		}
	}

	if !isPublic && len(recipients) > 0 {
		for _, email := range recipients {
			var userID *int64
			var uid int64
			if err := env.DB.QueryRow(env.Ctx, "SELECT id FROM users WHERE LOWER(email) = LOWER($1)", email).Scan(&uid); err == nil {
				userID = &uid
			}

			_, err := env.DB.Exec(env.Ctx,
				"INSERT INTO session_share_recipients (share_id, email, user_id) VALUES ($1, $2, $3)",
				id, email, userID)
			if err != nil {
				t.Fatalf("failed to add recipient: %v", err)
			}
		}
	}

	return id
}

// CreateTestAPIKey creates an API key in the database for testing
func CreateTestAPIKey(t *testing.T, env *TestEnvironment, userID int64, keyHash, name string) int64 {
	t.Helper()

	query := `
		INSERT INTO api_keys (user_id, key_hash, name, created_at)
		VALUES ($1, $2, $3, NOW())
		RETURNING id
	`

	var id int64
	row := env.DB.QueryRow(env.Ctx, query, userID, keyHash, name)
	err := row.Scan(&id)
	if err != nil {
		t.Fatalf("failed to create test API key: %v", err)
	}

	return id
}

// CreateTestDeviceCode creates a device code in the database for testing.
// expiresAt should be in UTC for consistent behavior with PostgreSQL NOW().
func CreateTestDeviceCode(t *testing.T, env *TestEnvironment, deviceCode, userCode, keyName string, expiresAt time.Time) int64 {
	t.Helper()

	query := `
		INSERT INTO device_codes (device_code, user_code, key_name, expires_at, created_at)
		VALUES ($1, $2, $3, $4, NOW())
		RETURNING id
	`

	// device_code is hashed at rest (40hj); mirror the store so lookups by the
	// raw device code round-trip. user_code stays plaintext.
	var id int64
	row := env.DB.QueryRow(env.Ctx, query, db.HashToken(deviceCode), userCode, keyName, expiresAt.UTC())
	err := row.Scan(&id)
	if err != nil {
		t.Fatalf("failed to create test device code: %v", err)
	}

	return id
}

// AuthorizeTestDeviceCode marks a device code as authorized by a user
func AuthorizeTestDeviceCode(t *testing.T, env *TestEnvironment, userCode string, userID int64) {
	t.Helper()

	query := `UPDATE device_codes SET user_id = $1, authorized_at = NOW() WHERE user_code = $2`
	_, err := env.DB.Exec(env.Ctx, query, userID, userCode)
	if err != nil {
		t.Fatalf("failed to authorize test device code: %v", err)
	}
}

// CreateTestWebSession creates a web session in the database for testing
func CreateTestWebSession(t *testing.T, env *TestEnvironment, sessionID string, userID int64, expiresAt time.Time) {
	t.Helper()

	query := `
		INSERT INTO web_sessions (id, user_id, expires_at, created_at)
		VALUES ($1, $2, $3, NOW())
	`

	// web_sessions.id is the hash of the cookie value (40hj); mirror the store
	// so GetWebSession(rawSessionID) round-trips.
	_, err := env.DB.Exec(env.Ctx, query, db.HashToken(sessionID), userID, expiresAt)
	if err != nil {
		t.Fatalf("failed to create test web session: %v", err)
	}
}

// CreateTestSystemShare creates a system share in the database for testing.
// System shares are accessible to all authenticated users.
func CreateTestSystemShare(t *testing.T, env *TestEnvironment, sessionID string, expiresAt *time.Time) int64 {
	t.Helper()

	id := createTestShareRow(t, env, sessionID, expiresAt)

	_, err := env.DB.Exec(env.Ctx,
		"INSERT INTO session_share_system (share_id) VALUES ($1)",
		id)
	if err != nil {
		t.Fatalf("failed to add system share flag: %v", err)
	}

	return id
}

// CreateTestGitHubLink creates a GitHub link in the database for testing
func CreateTestGitHubLink(t *testing.T, env *TestEnvironment, sessionID, linkType, ref string) int64 {
	t.Helper()

	query := `
		INSERT INTO session_github_links (session_id, link_type, url, owner, repo, ref, source, created_at)
		VALUES ($1, $2, $3, 'test-owner', 'test-repo', $4, 'manual', NOW())
		RETURNING id
	`

	url := "https://github.com/test-owner/test-repo/"
	if linkType == "pull_request" {
		url += "pull/" + ref
	} else {
		url += "commit/" + ref
	}

	var id int64
	row := env.DB.QueryRow(env.Ctx, query, sessionID, linkType, url, ref)
	err := row.Scan(&id)
	if err != nil {
		t.Fatalf("failed to create test github link: %v", err)
	}

	return id
}

// UploadTestChunk uploads a JSONL chunk to S3 storage for testing. The
// provider argument is the canonical typed provider segment that ends up in
// the S3 path; pass models.ProviderClaudeCode for tests that don't care
// about the provider dimension.
func UploadTestChunk(t *testing.T, env *TestEnvironment, userID int64, provider string, externalID, fileName string, firstLine, lastLine int, data []byte) {
	t.Helper()

	_, err := env.Storage.UploadChunk(env.Ctx, userID, provider, externalID, fileName, firstLine, lastLine, data)
	if err != nil {
		t.Fatalf("failed to upload test chunk: %v", err)
	}
}

// UploadTestTranscript uploads transcript bytes to S3 as a single chunk.
// See UploadTestChunk for the provider semantics.
func UploadTestTranscript(t *testing.T, env *TestEnvironment, userID int64, provider string, externalID, fileName string, data []byte) {
	t.Helper()

	lineCount := bytes.Count(data, []byte{'\n'})
	if len(data) > 0 && data[len(data)-1] != '\n' {
		lineCount++
	}

	_, err := env.Storage.UploadChunk(env.Ctx, userID, provider, externalID, fileName, 1, lineCount, data)
	if err != nil {
		t.Fatalf("failed to upload test transcript: %v", err)
	}
}

// MinimalTranscript returns a minimal valid JSONL transcript for testing
func MinimalTranscript() []byte {
	// Minimal transcript with 3 lines: init, user message, assistant response
	return []byte(`{"type":"init","timestamp":"2024-01-01T00:00:00Z","session_id":"test","model":"claude-sonnet-4-20250514"}
{"type":"human","timestamp":"2024-01-01T00:00:01Z","message":{"role":"user","content":"Hello"}}
{"type":"assistant","timestamp":"2024-01-01T00:00:02Z","message":{"role":"assistant","content":"Hi there!"},"usage":{"input_tokens":10,"output_tokens":5}}
`)
}

// TestGitHubUser creates an OAuthUserInfo for a GitHub user for testing
func TestGitHubUser(suffix string) models.OAuthUserInfo {
	return models.OAuthUserInfo{
		Provider:   models.ProviderGitHub,
		ProviderID: "github-" + suffix,
		Email:      suffix + "@github-test.com",
		Name:       "Test User " + suffix,
		AvatarURL:  "https://github.com/avatar/" + suffix + ".png",
	}
}

// TestSessionFullOpts contains options for creating a fully-populated test session.
type TestSessionFullOpts struct {
	RepoURL          string // e.g., "https://github.com/org/repo.git"
	Branch           string // e.g., "main"
	Summary          string // session summary text
	FirstUserMessage string // first user message text
	SyncLines        int    // total_lines for the sync file (default 100, use -1 to skip creating sync file)

	// Remotes + TrackingRemote populate the CF-510 git_remote signal so the
	// read-time fork→upstream resolver in db.RepoRootExpr can collapse a fork
	// to its upstream. Each remote is {name, fetch_url, push_url}.
	Remotes        []TestGitRemote
	TrackingRemote string
}

// TestGitRemote mirrors one entry of git_info.remotes for test setup.
type TestGitRemote struct {
	Name     string
	FetchURL string
	PushURL  string
}

// CreateTestSessionFull creates a session with git info, summary, first_user_message,
// and a sync file with total_lines > 0 (making it "visible" for server-side filtering).
// Returns the session UUID primary key.
func CreateTestSessionFull(t *testing.T, env *TestEnvironment, userID int64, externalID string, opts TestSessionFullOpts) string {
	t.Helper()

	sessionID := uuid.New().String()

	gitInfo := map[string]any{}
	if opts.RepoURL != "" {
		gitInfo["repo_url"] = opts.RepoURL
	}
	if opts.Branch != "" {
		gitInfo["branch"] = opts.Branch
	}
	if len(opts.Remotes) > 0 {
		remotes := make([]map[string]string, len(opts.Remotes))
		for i, r := range opts.Remotes {
			remotes[i] = map[string]string{"name": r.Name, "fetch_url": r.FetchURL, "push_url": r.PushURL}
		}
		gitInfo["remotes"] = remotes
	}
	if opts.TrackingRemote != "" {
		gitInfo["tracking_remote"] = opts.TrackingRemote
	}
	gitInfoJSON, err := json.Marshal(gitInfo)
	if err != nil {
		t.Fatalf("failed to marshal git_info: %v", err)
	}

	var summary, firstMsg *string
	if opts.Summary != "" {
		summary = &opts.Summary
	}
	if opts.FirstUserMessage != "" {
		firstMsg = &opts.FirstUserMessage
	}

	query := `
		INSERT INTO sessions (id, user_id, external_id, first_seen, git_info, summary, first_user_message, last_message_at)
		VALUES ($1, $2, $3, NOW(), $4, $5, $6, NOW())
	`
	_, err = env.DB.Exec(env.Ctx, query, sessionID, userID, externalID, gitInfoJSON, summary, firstMsg)
	if err != nil {
		t.Fatalf("failed to create test session: %v", err)
	}

	// Add a sync file to make total_lines > 0 (required for visibility)
	// SyncLines: 0 → default 100 lines, SyncLines: -1 → skip (invisible session)
	syncLines := opts.SyncLines
	if syncLines == 0 {
		syncLines = 100
	}
	if syncLines > 0 {
		CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", syncLines)
	}

	return sessionID
}

// CreateTestSearchIndex inserts a search index row with a weighted tsvector for testing.
// The text is indexed with weight 'A' for simplicity.
func CreateTestSearchIndex(t *testing.T, env *TestEnvironment, sessionID string, text string, indexedUpToLine int64) {
	t.Helper()

	query := `
		INSERT INTO session_search_index (
			session_id, version, content_text, search_vector,
			indexed_up_to_line, metadata_hash, updated_at
		) VALUES (
			$1, $4, $2,
			setweight(to_tsvector('english', $2), 'A'),
			$3, '', NOW()
		)
		ON CONFLICT (session_id) DO UPDATE SET
			content_text = EXCLUDED.content_text,
			search_vector = EXCLUDED.search_vector,
			indexed_up_to_line = EXCLUDED.indexed_up_to_line,
			updated_at = NOW()
	`

	_, err := env.DB.Exec(env.Ctx, query, sessionID, text, indexedUpToLine, analytics.SearchIndexVersion)
	if err != nil {
		t.Fatalf("failed to create test search index: %v", err)
	}
}

// SeedTokensV2Card upserts a session_card_tokens_v2 row carrying the given
// per-model tree at the current TokensV2CardVersion. It lets tests exercise the
// per-model cost aggregation (c30r/2hh1) without running the full analyzer.
// Build `data` with multiple model keys (and a "<family> · fast" variant) to
// cover the breakdown; up_to_line is fixed at a nonzero sentinel.
func SeedTokensV2Card(t *testing.T, env *TestEnvironment, sessionID string, data analytics.TokensV2Data) {
	t.Helper()
	jsonData, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal tokens_v2 data: %v", err)
	}
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_tokens_v2 (session_id, version, computed_at, up_to_line, data)
		VALUES ($1, $2, now(), $3, $4)
		ON CONFLICT (session_id) DO UPDATE
		SET version = EXCLUDED.version, computed_at = EXCLUDED.computed_at,
		    up_to_line = EXCLUDED.up_to_line, data = EXCLUDED.data`,
		sessionID, analytics.TokensV2CardVersion, int64(100), jsonData)
	if err != nil {
		t.Fatalf("seed tokens_v2 card: %v", err)
	}
}

// MakeSessionListable backfills the "listability" signal (a summary + synced
// lines) onto an already-created session so it passes the filter-option /
// list-visibility gate (0407: db.ListableSessionPredicate). Use it for
// sessions created via the bare CreateTestSessionWithProvider helper that need
// to surface in filter dropdowns.
func MakeSessionListable(t *testing.T, env *TestEnvironment, sessionID string) {
	t.Helper()
	if _, err := env.DB.Exec(env.Ctx,
		`UPDATE sessions SET summary = COALESCE(summary, 'listable') WHERE id = $1`, sessionID); err != nil {
		t.Fatalf("make session listable (summary): %v", err)
	}
	CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
}

// GetUserByEmail reads a user row by exact (case-sensitive) email.
// Returns nil when no user has that email.
func GetUserByEmail(t *testing.T, env *TestEnvironment, email string) *models.User {
	t.Helper()

	var user models.User
	err := env.DB.QueryRow(env.Ctx,
		`SELECT `+db.UserColumns+` FROM users u WHERE u.email = $1`,
		email,
	).Scan(db.UserScanTargets(&user)...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		t.Fatalf("failed to get user by email %q: %v", email, err)
	}
	return &user
}

// AssertUserMatchesRow fails the test unless every field of got equals the
// users row with got.ID. It guards loaders against the subset-of-columns trap:
// a SELECT/RETURNING that skips a column leaves that field zero-valued, which
// shows up here as a mismatch whenever the row holds a non-zero value.
func AssertUserMatchesRow(t *testing.T, env *TestEnvironment, got *models.User) {
	t.Helper()

	if got == nil {
		t.Fatal("AssertUserMatchesRow: got a nil user")
	}
	var want models.User
	if err := env.DB.QueryRow(env.Ctx,
		`SELECT `+db.UserColumns+` FROM users u WHERE u.id = $1`, got.ID,
	).Scan(db.UserScanTargets(&want)...); err != nil {
		t.Fatalf("failed to read user %d: %v", got.ID, err)
	}

	deref := func(s *string) string {
		if s == nil {
			return "<nil>"
		}
		return *s
	}
	if got.Email != want.Email {
		t.Errorf("user %d: Email = %q, row has %q", got.ID, got.Email, want.Email)
	}
	if deref(got.Name) != deref(want.Name) {
		t.Errorf("user %d: Name = %q, row has %q", got.ID, deref(got.Name), deref(want.Name))
	}
	if deref(got.AvatarURL) != deref(want.AvatarURL) {
		t.Errorf("user %d: AvatarURL = %q, row has %q", got.ID, deref(got.AvatarURL), deref(want.AvatarURL))
	}
	if got.Status != want.Status {
		t.Errorf("user %d: Status = %q, row has %q", got.ID, got.Status, want.Status)
	}
	if got.ReadOnly != want.ReadOnly {
		t.Errorf("user %d: ReadOnly = %v, row has %v", got.ID, got.ReadOnly, want.ReadOnly)
	}
	if got.IsAdmin != want.IsAdmin {
		t.Errorf("user %d: IsAdmin = %v, row has %v", got.ID, got.IsAdmin, want.IsAdmin)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) {
		t.Errorf("user %d: CreatedAt = %v, row has %v", got.ID, got.CreatedAt, want.CreatedAt)
	}
	if !got.UpdatedAt.Equal(want.UpdatedAt) {
		t.Errorf("user %d: UpdatedAt = %v, row has %v", got.ID, got.UpdatedAt, want.UpdatedAt)
	}
}

// IsUserAdmin reads users.is_admin for userID. Fails the test if the user does not exist.
func IsUserAdmin(t *testing.T, env *TestEnvironment, userID int64) bool {
	t.Helper()

	var isAdmin bool
	if err := env.DB.QueryRow(env.Ctx, `SELECT is_admin FROM users WHERE id = $1`, userID).Scan(&isAdmin); err != nil {
		t.Fatalf("failed to read is_admin for user %d: %v", userID, err)
	}
	return isAdmin
}

// UserSessionIDs returns the IDs of every session row owned by userID.
func UserSessionIDs(t *testing.T, env *TestEnvironment, userID int64) []string {
	t.Helper()

	rows, err := env.DB.Conn().QueryContext(env.Ctx, `SELECT id FROM sessions WHERE user_id = $1`, userID)
	if err != nil {
		t.Fatalf("failed to list sessions for user %d: %v", userID, err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("failed to scan session id: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("failed to iterate sessions for user %d: %v", userID, err)
	}
	return ids
}

// SetSessionSuggestedTitle writes sessions.suggested_session_title directly
// (the column smart recap generation fills in).
func SetSessionSuggestedTitle(t *testing.T, env *TestEnvironment, sessionID, title string) {
	t.Helper()

	if _, err := env.DB.Exec(env.Ctx, `UPDATE sessions SET suggested_session_title = $1 WHERE id = $2`, title, sessionID); err != nil {
		t.Fatalf("failed to set suggested title for session %s: %v", sessionID, err)
	}
}

// SetSessionCustomTitle writes sessions.custom_title directly (an owner rename).
// An empty title is stored as the empty string, not NULL, so tests can exercise the
// empty-string skipping in db.SessionTitleExpr.
func SetSessionCustomTitle(t *testing.T, env *TestEnvironment, sessionID, title string) {
	t.Helper()

	if _, err := env.DB.Exec(env.Ctx, `UPDATE sessions SET custom_title = $1 WHERE id = $2`, title, sessionID); err != nil {
		t.Fatalf("failed to set custom title for session %s: %v", sessionID, err)
	}
}
