package analytics_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/recapquota"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// =============================================================================
// FindStaleSessions Integration Tests
// =============================================================================

// defaultTestConfig returns a PrecomputeConfig with default thresholds for testing.
func defaultTestConfig() analytics.PrecomputeConfig {
	return analytics.PrecomputeConfig{
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	}
}

func TestFindStaleSessions_NoSessions(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions, got %d", len(sessions))
	}
}

func TestFindStaleSessions_SessionWithNoCards(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session
	user := testutil.CreateTestUser(t, env, "stale@test.com", "Stale User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "stale-external-id")

	// Add transcript sync file (required for session to be considered)
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}

	if sessions[0].SessionID != sessionID {
		t.Errorf("session ID = %s, want %s", sessions[0].SessionID, sessionID)
	}
	if sessions[0].UserID != user.ID {
		t.Errorf("user ID = %d, want %d", sessions[0].UserID, user.ID)
	}
	if sessions[0].TotalLines != 100 {
		t.Errorf("total lines = %d, want 100", sessions[0].TotalLines)
	}
}

func TestFindStaleSessions_SessionWithUpToDateCards(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session
	user := testutil.CreateTestUser(t, env, "uptodate@test.com", "UpToDate User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "uptodate-external-id")

	// Add transcript sync file
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	// Insert all up-to-date cards (versions match, line counts match)
	insertAllCards(t, env, sessionID, 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should not find this session since cards are up to date
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (cards up to date), got %d", len(sessions))
	}
}

func TestFindStaleSessions_SessionWithOutdatedVersion(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session
	user := testutil.CreateTestUser(t, env, "oldversion@test.com", "OldVersion User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "oldversion-external-id")

	// Add transcript sync file
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	// Insert outdated tokens card (old version)
	insertTokensCard(t, env, sessionID, analytics.TokensV2CardVersion-1, 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should find this session since version is outdated
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (outdated version), got %d", len(sessions))
	}
}

func TestFindStaleSessions_SessionWithNewLines(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session
	user := testutil.CreateTestUser(t, env, "newlines@test.com", "NewLines User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "newlines-external-id")

	// Add transcript sync file with 150 lines
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 150)

	// Insert tokens card computed at 100 lines (stale because current is 150)
	insertTokensCard(t, env, sessionID, analytics.TokensV2CardVersion, 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should find this session since line count increased
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (new lines), got %d", len(sessions))
	}
	if sessions[0].TotalLines != 150 {
		t.Errorf("total lines = %d, want 150", sessions[0].TotalLines)
	}
}

func TestFindStaleSessions_IncludesAgentFiles(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session
	user := testutil.CreateTestUser(t, env, "agents@test.com", "Agents User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "agents-external-id")

	// Add transcript and agent files
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	testutil.CreateTestSyncFile(t, env, sessionID, "agent-abc123.jsonl", "agent", 50)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}

	// Total lines should include both transcript and agent files
	if sessions[0].TotalLines != 150 {
		t.Errorf("total lines = %d, want 150 (100 + 50)", sessions[0].TotalLines)
	}
}

func TestFindStaleSessions_IgnoresNonAnalyticsProviders(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Sessions with provider strings outside the analytics-eligible set
	// ('claude-code', 'Claude Code', 'codex') must be excluded by the
	// precompute filter. Use a synthetic provider value to exercise this.
	user := testutil.CreateTestUser(t, env, "regular@test.com", "Regular User")
	sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "regular-external-id", "future-provider-not-yet-supported")

	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (unsupported provider), got %d", len(sessions))
	}
}

// TestFindStaleSessions_IncludesCodex verifies that Codex sessions are picked
// up by the stale-session filter alongside Claude Code sessions. Spec: §2a.
func TestFindStaleSessions_IncludesCodex(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "mixed@test.com", "Mixed User")

	claudeSessionID := testutil.CreateTestSession(t, env, user.ID, "claude-external-id")
	testutil.CreateTestSyncFile(t, env, claudeSessionID, "transcript.jsonl", "transcript", 100)

	codexSessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "codex-external-id", "codex")
	testutil.CreateTestSyncFile(t, env, codexSessionID, "transcript.jsonl", "transcript", 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	var sawClaude, sawCodex bool
	for _, s := range sessions {
		if s.SessionID == claudeSessionID {
			sawClaude = true
		}
		if s.SessionID == codexSessionID {
			sawCodex = true
			if s.Provider != "codex" {
				t.Errorf("codex session Provider = %q, want %q", s.Provider, "codex")
			}
		}
	}
	if !sawClaude {
		t.Error("expected Claude session in stale list")
	}
	if !sawCodex {
		t.Error("expected Codex session in stale list")
	}
}

// TestPrecomputeRegularCards_UnsupportedProvider_LoudError verifies the
// default-case guard in the dispatch switch. If the SQL filter ever drifts
// from the switch, we want a clear error instead of a silent no-op. Spec: §2b.
func TestPrecomputeRegularCards_UnsupportedProvider_LoudError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	stale := analytics.StaleSession{
		SessionID:  "irrelevant",
		UserID:     1,
		ExternalID: "irrelevant",
		Provider:   "future-provider",
		TotalLines: 1,
	}
	err := precomputer.PrecomputeRegularCards(context.Background(), stale)
	if err == nil {
		t.Fatal("expected error for unsupported provider, got nil")
	}
	if !strings.Contains(err.Error(), "unsupported provider") {
		t.Errorf("expected error to mention 'unsupported provider', got %q", err)
	}
}

// TestBuildSearchIndexOnly_UnsupportedProvider_LoudError mirrors the regular-cards
// loud-error test for the search-index dispatcher. CF-352: ensures the default
// guard fires when StaleSession.Provider is outside the SQL filter's allow-list,
// so a future filter widening / switch shrinkage can't silently no-op.
func TestBuildSearchIndexOnly_UnsupportedProvider_LoudError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	stale := analytics.StaleSession{
		SessionID:  "irrelevant",
		UserID:     1,
		ExternalID: "irrelevant",
		Provider:   "future-provider",
		TotalLines: 1,
	}
	err := precomputer.BuildSearchIndexOnly(context.Background(), stale)
	if err == nil {
		t.Fatal("expected error for unsupported provider, got nil")
	}
	if !strings.Contains(err.Error(), "unsupported provider") {
		t.Errorf("expected error to mention 'unsupported provider', got %q", err)
	}
}

// TestPrecomputeSmartRecapOnly_UnsupportedProvider_LoudError mirrors the
// regular-cards loud-error test for the smart-recap dispatcher. CF-352:
// the dispatch switch's default arm fires before the SmartRecapEnabled check
// inside each per-provider branch, so defaultTestConfig is sufficient.
func TestPrecomputeSmartRecapOnly_UnsupportedProvider_LoudError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	stale := analytics.StaleSession{
		SessionID:  "irrelevant",
		UserID:     1,
		ExternalID: "irrelevant",
		Provider:   "future-provider",
		TotalLines: 1,
	}
	err := precomputer.PrecomputeSmartRecapOnly(context.Background(), stale)
	if err == nil {
		t.Fatal("expected error for unsupported provider, got nil")
	}
	if !strings.Contains(err.Error(), "unsupported provider") {
		t.Errorf("expected error to mention 'unsupported provider', got %q", err)
	}
}

func TestFindStaleSessions_RespectsLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create multiple stale sessions
	user := testutil.CreateTestUser(t, env, "limit@test.com", "Limit User")
	for i := range 5 {
		sessionID := testutil.CreateTestSession(t, env, user.ID, "limit-external-id-"+string(rune('a'+i)))
		testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	}

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	// Request only 2
	sessions, err := precomputer.FindStaleSessions(context.Background(), 2)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	if len(sessions) != 2 {
		t.Errorf("expected 2 sessions (limit), got %d", len(sessions))
	}
}

func TestFindStaleSessions_IgnoresEmptySessions(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a session with no sync files
	user := testutil.CreateTestUser(t, env, "empty@test.com", "Empty User")
	_ = testutil.CreateTestSession(t, env, user.ID, "empty-external-id")

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should not find empty sessions
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (empty), got %d", len(sessions))
	}
}

// =============================================================================
// PrecomputeRegularCards Integration Tests
// =============================================================================

func TestPrecomputeRegularCards_ComputesAndUpsertsCards(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create user and session
	user := testutil.CreateTestUser(t, env, "precompute@test.com", "Precompute User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "precompute-external-id")

	// Create sync file record
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 3)

	// Upload test transcript to S3
	transcript := testutil.MinimalTranscript()
	testutil.UploadTestTranscript(t, env, user.ID, models.ProviderClaudeCode, "precompute-external-id", "transcript.jsonl", transcript)

	// Create precomputer and run
	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	staleSession := analytics.StaleSession{
		SessionID:  sessionID,
		UserID:     user.ID,
		ExternalID: "precompute-external-id",
		Provider:   models.ProviderClaudeCode,
		TotalLines: 3,
	}

	err := precomputer.PrecomputeRegularCards(context.Background(), staleSession)
	if err != nil {
		t.Fatalf("PrecomputeRegularCards failed: %v", err)
	}

	// Verify cards were created
	cards, err := analyticsStore.GetCards(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("GetCards failed: %v", err)
	}

	if cards == nil {
		t.Fatal("expected cards to be created, got nil")
	}

	// Verify tokens_v2 card
	if cards.TokensV2 == nil {
		t.Error("expected tokens_v2 card to be created")
	} else {
		if cards.TokensV2.UpToLine != 3 {
			t.Errorf("tokens_v2 card up_to_line = %d, want 3", cards.TokensV2.UpToLine)
		}
		if cards.TokensV2.Version != analytics.TokensV2CardVersion {
			t.Errorf("tokens_v2 card version = %d, want %d", cards.TokensV2.Version, analytics.TokensV2CardVersion)
		}
	}

	// Verify session card
	if cards.Session == nil {
		t.Error("expected session card to be created")
	}

	// Verify tools card
	if cards.Tools == nil {
		t.Error("expected tools card to be created")
	}
}

func TestPrecomputeRegularCards_EmptyTranscript(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create user and session
	user := testutil.CreateTestUser(t, env, "empty@test.com", "Empty User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "empty-external-id")

	// Create sync file record but don't upload any S3 data
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 0)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	staleSession := analytics.StaleSession{
		SessionID:  sessionID,
		UserID:     user.ID,
		ExternalID: "empty-external-id",
		Provider:   models.ProviderClaudeCode,
		TotalLines: 0,
	}

	// Should not error on empty transcript
	err := precomputer.PrecomputeRegularCards(context.Background(), staleSession)
	if err != nil {
		t.Fatalf("PrecomputeRegularCards failed on empty transcript: %v", err)
	}

	// Cards should not be created for empty transcript
	cards, err := analyticsStore.GetCards(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("GetCards failed: %v", err)
	}

	if cards != nil && cards.TokensV2 != nil {
		t.Error("expected no cards for empty transcript")
	}
}

func TestPrecomputeRegularCards_UpdatesExistingCards(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create user and session
	user := testutil.CreateTestUser(t, env, "update@test.com", "Update User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "update-external-id")

	// Insert old tokens card
	insertTokensCard(t, env, sessionID, analytics.TokensV2CardVersion, 1)

	// Create sync file with more lines
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 3)

	// Upload test transcript
	transcript := testutil.MinimalTranscript()
	testutil.UploadTestTranscript(t, env, user.ID, models.ProviderClaudeCode, "update-external-id", "transcript.jsonl", transcript)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	staleSession := analytics.StaleSession{
		SessionID:  sessionID,
		UserID:     user.ID,
		ExternalID: "update-external-id",
		Provider:   models.ProviderClaudeCode,
		TotalLines: 3,
	}

	err := precomputer.PrecomputeRegularCards(context.Background(), staleSession)
	if err != nil {
		t.Fatalf("PrecomputeRegularCards failed: %v", err)
	}

	// Verify card was updated
	cards, err := analyticsStore.GetCards(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("GetCards failed: %v", err)
	}

	if cards.TokensV2.UpToLine != 3 {
		t.Errorf("tokens_v2 card up_to_line = %d, want 3 (updated)", cards.TokensV2.UpToLine)
	}
}

// =============================================================================
// Helper functions
// =============================================================================

// insertTokensCard inserts a tokens_v2 card with the given version and line
// count. pjnz retired the flat v1 session_card_tokens card and pointed the
// precompute staleness gate at session_card_tokens_v2, so the tokens card whose
// version/line drives staleness here is the v2 card.
func insertTokensCard(t *testing.T, env *testutil.TestEnvironment, sessionID string, version int, upToLine int64) {
	t.Helper()

	query := `
		INSERT INTO session_card_tokens_v2 (
			session_id, version, computed_at, up_to_line, data
		) VALUES ($1, $2, $3, $4, '{}')
	`

	_, err := env.DB.Exec(env.Ctx, query, sessionID, version, time.Now().UTC(), upToLine)
	if err != nil {
		t.Fatalf("failed to insert tokens_v2 card: %v", err)
	}
}

// insertAllCards inserts every regular card type with matching versions and line counts.
// This is needed for testing that sessions with fully up-to-date cards are not marked stale.
func insertAllCards(t *testing.T, env *testutil.TestEnvironment, sessionID string, upToLine int64) {
	t.Helper()
	now := time.Now().UTC()

	// Session card
	_, err := env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_session (
			session_id, version, computed_at, up_to_line,
			total_messages, user_messages, assistant_messages,
			human_prompts, tool_results, text_responses, tool_calls, thinking_blocks,
			duration_ms, models_used,
			compaction_auto, compaction_manual, compaction_avg_time_ms
		) VALUES ($1, $2, $3, $4, 0, 0, 0, 0, 0, 0, 0, 0, 0, '[]', 0, 0, 0)
	`, sessionID, analytics.SessionCardVersion, now, upToLine)
	if err != nil {
		t.Fatalf("failed to insert session card: %v", err)
	}

	// Tools card
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_tools (
			session_id, version, computed_at, up_to_line,
			total_calls, tool_breakdown, error_count
		) VALUES ($1, $2, $3, $4, 0, '{}', 0)
	`, sessionID, analytics.ToolsCardVersion, now, upToLine)
	if err != nil {
		t.Fatalf("failed to insert tools card: %v", err)
	}

	// Code activity card
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_code_activity (
			session_id, version, computed_at, up_to_line,
			files_read, files_modified, lines_added, lines_removed, search_count,
			language_breakdown
		) VALUES ($1, $2, $3, $4, 0, 0, 0, 0, 0, '{}')
	`, sessionID, analytics.CodeActivityCardVersion, now, upToLine)
	if err != nil {
		t.Fatalf("failed to insert code activity card: %v", err)
	}

	// Conversation card
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_conversation (
			session_id, version, computed_at, up_to_line,
			user_turns, assistant_turns, avg_assistant_turn_ms, avg_user_thinking_ms,
			total_assistant_duration_ms, total_user_duration_ms, assistant_utilization_pct
		) VALUES ($1, $2, $3, $4, 0, 0, 0, 0, 0, 0, 0)
	`, sessionID, analytics.ConversationCardVersion, now, upToLine)
	if err != nil {
		t.Fatalf("failed to insert conversation card: %v", err)
	}

	// Agents and skills card
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_agents_and_skills (
			session_id, version, computed_at, up_to_line,
			agent_invocations, skill_invocations, agent_stats, skill_stats
		) VALUES ($1, $2, $3, $4, 0, 0, '{}', '{}')
	`, sessionID, analytics.AgentsAndSkillsCardVersion, now, upToLine)
	if err != nil {
		t.Fatalf("failed to insert agents and skills card: %v", err)
	}

	// Redactions card
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_redactions (
			session_id, version, computed_at, up_to_line,
			total_redactions, redaction_counts
		) VALUES ($1, $2, $3, $4, 0, '{}')
	`, sessionID, analytics.RedactionsCardVersion, now, upToLine)
	if err != nil {
		t.Fatalf("failed to insert redactions card: %v", err)
	}

	// Workflows card
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_workflows (
			session_id, version, computed_at, up_to_line, runs
		) VALUES ($1, $2, $3, $4, '[]')
	`, sessionID, analytics.WorkflowsCardVersion, now, upToLine)
	if err != nil {
		t.Fatalf("failed to insert workflows card: %v", err)
	}

	// Tokens v2 card (always-written peer card; empty data for non-OpenCode)
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_tokens_v2 (
			session_id, version, computed_at, up_to_line, data
		) VALUES ($1, $2, $3, $4, '{}')
	`, sessionID, analytics.TokensV2CardVersion, now, upToLine)
	if err != nil {
		t.Fatalf("failed to insert tokens_v2 card: %v", err)
	}
}

// insertSmartRecapCard inserts a smart recap card with the given parameters.
func insertSmartRecapCard(t *testing.T, env *testutil.TestEnvironment, sessionID string, version int, upToLine int64, computedAt time.Time) {
	t.Helper()

	_, err := env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_smart_recap (
			session_id, version, computed_at, up_to_line,
			recap, went_well, went_bad, human_suggestions, environment_suggestions, default_context_suggestions,
			model_used, input_tokens, output_tokens, generation_time_ms
		) VALUES ($1, $2, $3, $4, '', '[]', '[]', '[]', '[]', '[]', 'test-model', 0, 0, 0)
	`, sessionID, version, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert smart recap card: %v", err)
	}
}

// =============================================================================
// FindStaleSmartRecapSessions Integration Tests
// =============================================================================

func TestFindStaleSmartRecapSessions_DisabledReturnsNil(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	// Smart recap disabled (no API key, etc.)
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      false,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	})

	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	if sessions != nil {
		t.Errorf("expected nil when smart recap disabled, got %d sessions", len(sessions))
	}
}

func TestFindStaleSmartRecapSessions_RegularCardsStale_NotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session
	user := testutil.CreateTestUser(t, env, "regularstale@test.com", "RegularStale User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "regularstale-external-id")

	// Add transcript sync file
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	// Insert outdated tokens card (regular cards are stale)
	insertTokensCard(t, env, sessionID, analytics.TokensV2CardVersion-1, 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	})

	// Should NOT find this session - regular cards are stale (Query 1's job)
	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (regular cards stale), got %d", len(sessions))
	}
}

// workflowsGateCases degrade only the workflows card of a session whose other
// regular cards are current. The smart-recap and search-index gates must treat
// workflows like every other regular card (z5p5): a stale or missing workflows
// row keeps the session out; a current one lets it through.
var workflowsGateCases = []struct {
	name      string
	degrade   string // SQL run against the session after insertAllCards; "" leaves workflows current
	wantFound bool
}{
	{"workflows current", "", true},
	{"workflows version stale", `UPDATE session_card_workflows SET version = version - 1 WHERE session_id = $1`, false},
	{"workflows behind transcript", `UPDATE session_card_workflows SET up_to_line = up_to_line - 1 WHERE session_id = $1`, false},
	{"workflows missing", `DELETE FROM session_card_workflows WHERE session_id = $1`, false},
}

// seedWorkflowsGateCase seeds a session with 100 transcript lines and all
// regular cards current, then applies the case's workflows degradation.
func seedWorkflowsGateCase(t *testing.T, env *testutil.TestEnvironment, degrade string) string {
	t.Helper()
	user := testutil.CreateTestUser(t, env, "wfgate@test.com", "WFGate User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "wfgate-external-id")
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	insertAllCards(t, env, sessionID, 100)
	if degrade != "" {
		if _, err := env.DB.Exec(env.Ctx, degrade, sessionID); err != nil {
			t.Fatalf("failed to degrade workflows card: %v", err)
		}
	}
	return sessionID
}

func TestFindStaleSmartRecapSessions_GatesOnWorkflowsCard(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)

	for _, tc := range workflowsGateCases {
		t.Run(tc.name, func(t *testing.T) {
			env.CleanDB(t)
			sessionID := seedWorkflowsGateCase(t, env, tc.degrade)

			analyticsStore := analytics.NewStore(env.DB.Conn())
			precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
				SmartRecapEnabled:      true,
				SmartRecapAPIKey:       "test-key",
				SmartRecapModel:        "test-model",
				SmartRecapQuota:        100,
				LockTimeoutSeconds:     60,
				RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
				SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
			})

			sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
			if err != nil {
				t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
			}
			found := len(sessions) == 1 && sessions[0].SessionID == sessionID
			if found != tc.wantFound {
				t.Errorf("smart-recap gate with %s: found=%v (%d sessions), want found=%v",
					tc.name, found, len(sessions), tc.wantFound)
			}
		})
	}
}

func TestFindStaleSmartRecapSessions_AllFresh_NotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session
	user := testutil.CreateTestUser(t, env, "allfresh@test.com", "AllFresh User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "allfresh-external-id")

	// Add transcript sync file
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	// Insert all up-to-date regular cards
	insertAllCards(t, env, sessionID, 100)

	// Insert up-to-date smart recap card (same line count, recent computed_at)
	insertSmartRecapCard(t, env, sessionID, analytics.SmartRecapCardVersion, 100, time.Now().UTC())

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	})

	// Should NOT find this session - everything is up-to-date
	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (all fresh), got %d", len(sessions))
	}
}

func TestFindStaleSmartRecapSessions_SmartRecapMissing_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session
	user := testutil.CreateTestUser(t, env, "srmissing@test.com", "SRMissing User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "srmissing-external-id")

	// Add transcript sync file
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	// Insert all up-to-date regular cards (no smart recap)
	insertAllCards(t, env, sessionID, 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	})

	// Should find this session - smart recap is missing
	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (smart recap missing), got %d", len(sessions))
	}
	if sessions[0].SessionID != sessionID {
		t.Errorf("session ID = %s, want %s", sessions[0].SessionID, sessionID)
	}
}

// TestFindStaleSmartRecapSessions_IncludesCodex defends the WHERE clause widening
// in CF-350. CF-352: the original CF-347 dual-value match
// (IN ('claude-code', 'Claude Code')) silently excluded Codex sessions from
// smart-recap precompute. A mixed Claude+Codex fleet must surface both.
func TestFindStaleSmartRecapSessions_IncludesCodex(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "sr-mixed@test.com", "SR Mixed User")

	claudeSessionID := testutil.CreateTestSession(t, env, user.ID, "sr-claude-external-id")
	testutil.CreateTestSyncFile(t, env, claudeSessionID, "transcript.jsonl", "transcript", 100)
	insertAllCards(t, env, claudeSessionID, 100)

	codexSessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "sr-codex-external-id", "codex")
	testutil.CreateTestSyncFile(t, env, codexSessionID, "transcript.jsonl", "transcript", 100)
	insertAllCards(t, env, codexSessionID, 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	})

	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	var sawClaude, sawCodex bool
	for _, s := range sessions {
		if s.SessionID == claudeSessionID {
			sawClaude = true
		}
		if s.SessionID == codexSessionID {
			sawCodex = true
			if s.Provider != "codex" {
				t.Errorf("codex session Provider = %q, want %q", s.Provider, "codex")
			}
		}
	}
	if !sawClaude {
		t.Error("expected Claude session in stale smart-recap list")
	}
	if !sawCodex {
		t.Error("expected Codex session in stale smart-recap list")
	}
}

func TestFindStaleSmartRecapSessions_SmartRecapOutdatedVersion_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session
	user := testutil.CreateTestUser(t, env, "sroldver@test.com", "SROldVer User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "sroldver-external-id")

	// Add transcript sync file
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	// Insert all up-to-date regular cards
	insertAllCards(t, env, sessionID, 100)

	// Insert smart recap with outdated version
	insertSmartRecapCard(t, env, sessionID, analytics.SmartRecapCardVersion-1, 100, time.Now().UTC())

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	})

	// Should find this session - smart recap version is outdated
	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (smart recap outdated version), got %d", len(sessions))
	}
}

func TestFindStaleSmartRecapSessions_NewLines_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session
	user := testutil.CreateTestUser(t, env, "newlines@test.com", "NewLines User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "newlines-external-id")

	// Add transcript sync file with 1000 lines (200 new lines since recap at 800)
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 1000)

	// Insert all up-to-date regular cards
	insertAllCards(t, env, sessionID, 1000)

	// Insert smart recap at 800 lines (gap = 200, threshold = max(150, 800*0.20=160) = 160)
	// Gap 200 > 160, so should be stale
	insertSmartRecapCard(t, env, sessionID, analytics.SmartRecapCardVersion, 800, time.Now().UTC())

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	})

	// Should find - has new lines (up_to_line 800 < total_lines 1000, gap 200 > threshold 160)
	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (has new lines), got %d", len(sessions))
	}
	if sessions[0].TotalLines != 1000 {
		t.Errorf("total lines = %d, want 1000", sessions[0].TotalLines)
	}
}

// =============================================================================
// Two-Bucket Discovery Integration Tests
// =============================================================================

func TestTwoBucketDiscovery_BothStale_FoundByQuery1Only(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session
	user := testutil.CreateTestUser(t, env, "bothstale@test.com", "BothStale User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "bothstale-external-id")

	// Add transcript sync file
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	// Insert outdated tokens card (regular cards stale) - no other cards
	insertTokensCard(t, env, sessionID, analytics.TokensV2CardVersion-1, 100)
	// No smart recap card either

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	})

	// Query 1 should find it (regular cards stale)
	regularSessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}
	if len(regularSessions) != 1 {
		t.Errorf("Query 1: expected 1 session, got %d", len(regularSessions))
	}

	// Query 2 should NOT find it (regular cards not up-to-date)
	smartRecapSessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}
	if len(smartRecapSessions) != 0 {
		t.Errorf("Query 2: expected 0 sessions (regular cards stale), got %d", len(smartRecapSessions))
	}
}

func TestTwoBucketDiscovery_OnlySmartRecapStale_FoundByQuery2Only(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session
	user := testutil.CreateTestUser(t, env, "onlysrstale@test.com", "OnlySRStale User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "onlysrstale-external-id")

	// Add transcript sync file
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	// Insert all up-to-date regular cards
	insertAllCards(t, env, sessionID, 100)
	// No smart recap card (missing = stale)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	})

	// Query 1 should NOT find it (regular cards up-to-date)
	regularSessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}
	if len(regularSessions) != 0 {
		t.Errorf("Query 1: expected 0 sessions (regular cards fresh), got %d", len(regularSessions))
	}

	// Query 2 should find it (smart recap missing)
	smartRecapSessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}
	if len(smartRecapSessions) != 1 {
		t.Errorf("Query 2: expected 1 session (smart recap stale), got %d", len(smartRecapSessions))
	}
}

func TestTwoBucketDiscovery_AllFresh_FoundByNeither(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session
	user := testutil.CreateTestUser(t, env, "alluptodate@test.com", "AllUpToDate User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "alluptodate-external-id")

	// Add transcript sync file
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	// Insert all up-to-date regular cards
	insertAllCards(t, env, sessionID, 100)
	// Insert up-to-date smart recap
	insertSmartRecapCard(t, env, sessionID, analytics.SmartRecapCardVersion, 100, time.Now().UTC())

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	})

	// Query 1 should NOT find it
	regularSessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}
	if len(regularSessions) != 0 {
		t.Errorf("Query 1: expected 0 sessions, got %d", len(regularSessions))
	}

	// Query 2 should NOT find it
	smartRecapSessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}
	if len(smartRecapSessions) != 0 {
		t.Errorf("Query 2: expected 0 sessions, got %d", len(smartRecapSessions))
	}
}

// =============================================================================
// Staleness Threshold Integration Tests
// =============================================================================

// testThresholds returns low thresholds suitable for testing.
func testThresholds() analytics.StalenessThresholds {
	return analytics.StalenessThresholds{
		ThresholdPct:    0.20, // 20%
		BaseMinLines:    5,
		BaseMinTime:     3 * time.Minute,
		MinInitialLines: 10,
		MinSessionAge:   10 * time.Minute,
	}
}

// setSessionFirstSeen updates a session's first_seen timestamp for testing.
// Note: Converts to UTC for consistent behavior with PostgreSQL NOW().
func setSessionFirstSeen(t *testing.T, env *testutil.TestEnvironment, sessionID string, firstSeen time.Time) {
	t.Helper()
	// Convert to UTC to match PostgreSQL's timestamp handling
	firstSeenUTC := firstSeen.UTC()
	_, err := env.DB.Exec(env.Ctx, "UPDATE sessions SET first_seen = $1 WHERE id = $2", firstSeenUTC, sessionID)
	if err != nil {
		t.Fatalf("failed to set first_seen: %v", err)
	}
}

// insertAllCardsWithComputedAt inserts every regular card type with the specified computed_at time.
// Note: Converts to UTC for consistent behavior with PostgreSQL NOW().
func insertAllCardsWithComputedAt(t *testing.T, env *testutil.TestEnvironment, sessionID string, upToLine int64, computedAt time.Time) {
	t.Helper()
	// Convert to UTC to match PostgreSQL's timestamp handling
	computedAt = computedAt.UTC()

	// Session card
	_, err := env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_session (
			session_id, version, computed_at, up_to_line,
			total_messages, user_messages, assistant_messages,
			human_prompts, tool_results, text_responses, tool_calls, thinking_blocks,
			duration_ms, models_used,
			compaction_auto, compaction_manual, compaction_avg_time_ms
		) VALUES ($1, $2, $3, $4, 0, 0, 0, 0, 0, 0, 0, 0, 0, '[]', 0, 0, 0)
	`, sessionID, analytics.SessionCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert session card: %v", err)
	}

	// Tools card
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_tools (
			session_id, version, computed_at, up_to_line,
			total_calls, tool_breakdown, error_count
		) VALUES ($1, $2, $3, $4, 0, '{}', 0)
	`, sessionID, analytics.ToolsCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert tools card: %v", err)
	}

	// Code activity card
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_code_activity (
			session_id, version, computed_at, up_to_line,
			files_read, files_modified, lines_added, lines_removed, search_count,
			language_breakdown
		) VALUES ($1, $2, $3, $4, 0, 0, 0, 0, 0, '{}')
	`, sessionID, analytics.CodeActivityCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert code activity card: %v", err)
	}

	// Conversation card
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_conversation (
			session_id, version, computed_at, up_to_line,
			user_turns, assistant_turns, avg_assistant_turn_ms, avg_user_thinking_ms,
			total_assistant_duration_ms, total_user_duration_ms, assistant_utilization_pct
		) VALUES ($1, $2, $3, $4, 0, 0, 0, 0, 0, 0, 0)
	`, sessionID, analytics.ConversationCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert conversation card: %v", err)
	}

	// Agents and skills card
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_agents_and_skills (
			session_id, version, computed_at, up_to_line,
			agent_invocations, skill_invocations, agent_stats, skill_stats
		) VALUES ($1, $2, $3, $4, 0, 0, '{}', '{}')
	`, sessionID, analytics.AgentsAndSkillsCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert agents and skills card: %v", err)
	}

	// Redactions card
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_redactions (
			session_id, version, computed_at, up_to_line,
			total_redactions, redaction_counts
		) VALUES ($1, $2, $3, $4, 0, '{}')
	`, sessionID, analytics.RedactionsCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert redactions card: %v", err)
	}

	// Workflows card
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_workflows (
			session_id, version, computed_at, up_to_line, runs
		) VALUES ($1, $2, $3, $4, '[]')
	`, sessionID, analytics.WorkflowsCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert workflows card: %v", err)
	}

	// Tokens v2 card (always-written peer card; empty data for non-OpenCode)
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_tokens_v2 (
			session_id, version, computed_at, up_to_line, data
		) VALUES ($1, $2, $3, $4, '{}')
	`, sessionID, analytics.TokensV2CardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert tokens_v2 card: %v", err)
	}
}

// insertAllCardsWithWrongTokensVersion inserts all regular cards but with the
// specified version for the tokens_v2 card (to test version mismatch scenarios).
// pjnz pointed the staleness gate at session_card_tokens_v2, so the wrong
// version goes on the v2 card.
func insertAllCardsWithWrongTokensVersion(t *testing.T, env *testutil.TestEnvironment, sessionID string, upToLine int64, tokensVersion int) {
	t.Helper()
	computedAt := time.Now().UTC()

	// Tokens v2 card with wrong version (only the tokens card is mismatched)
	_, err := env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_tokens_v2 (
			session_id, version, computed_at, up_to_line, data
		) VALUES ($1, $2, $3, $4, '{}')
	`, sessionID, tokensVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert tokens_v2 card: %v", err)
	}

	// Session card (correct version)
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_session (
			session_id, version, computed_at, up_to_line,
			total_messages, user_messages, assistant_messages,
			human_prompts, tool_results, text_responses, tool_calls, thinking_blocks,
			duration_ms, models_used,
			compaction_auto, compaction_manual, compaction_avg_time_ms
		) VALUES ($1, $2, $3, $4, 0, 0, 0, 0, 0, 0, 0, 0, 0, '[]', 0, 0, 0)
	`, sessionID, analytics.SessionCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert session card: %v", err)
	}

	// Tools card (correct version)
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_tools (
			session_id, version, computed_at, up_to_line,
			total_calls, tool_breakdown, error_count
		) VALUES ($1, $2, $3, $4, 0, '{}', 0)
	`, sessionID, analytics.ToolsCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert tools card: %v", err)
	}

	// Code activity card (correct version)
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_code_activity (
			session_id, version, computed_at, up_to_line,
			files_read, files_modified, lines_added, lines_removed, search_count,
			language_breakdown
		) VALUES ($1, $2, $3, $4, 0, 0, 0, 0, 0, '{}')
	`, sessionID, analytics.CodeActivityCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert code activity card: %v", err)
	}

	// Conversation card (correct version)
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_conversation (
			session_id, version, computed_at, up_to_line,
			user_turns, assistant_turns, avg_assistant_turn_ms, avg_user_thinking_ms,
			total_assistant_duration_ms, total_user_duration_ms, assistant_utilization_pct
		) VALUES ($1, $2, $3, $4, 0, 0, 0, 0, 0, 0, 0)
	`, sessionID, analytics.ConversationCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert conversation card: %v", err)
	}

	// Agents and skills card (correct version)
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_agents_and_skills (
			session_id, version, computed_at, up_to_line,
			agent_invocations, skill_invocations, agent_stats, skill_stats
		) VALUES ($1, $2, $3, $4, 0, 0, '{}', '{}')
	`, sessionID, analytics.AgentsAndSkillsCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert agents and skills card: %v", err)
	}

	// Redactions card (correct version)
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_redactions (
			session_id, version, computed_at, up_to_line,
			total_redactions, redaction_counts
		) VALUES ($1, $2, $3, $4, 0, '{}')
	`, sessionID, analytics.RedactionsCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert redactions card: %v", err)
	}

	// Workflows card (correct version)
	_, err = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_workflows (
			session_id, version, computed_at, up_to_line, runs
		) VALUES ($1, $2, $3, $4, '[]')
	`, sessionID, analytics.WorkflowsCardVersion, computedAt, upToLine)
	if err != nil {
		t.Fatalf("failed to insert workflows card: %v", err)
	}
}

func TestFindStaleSessions_NewSession_BelowMinLines_Young_Skipped(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a session with 5 lines (below min_initial_lines=10) and young (2 min old)
	user := testutil.CreateTestUser(t, env, "newsmall@test.com", "NewSmall User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "newsmall-external-id")

	// Set first_seen to 2 minutes ago (below min_session_age=10m)
	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-2*time.Minute))

	// Add 5 lines (below min_initial_lines=10)
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 5)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		RegularCardsThresholds: testThresholds(),
	})

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should NOT find - too few lines AND too young
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (below min lines and young), got %d", len(sessions))
	}
}

func TestFindStaleSessions_NewSession_MeetsMinLines_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a session with 15 lines (above min_initial_lines=10)
	user := testutil.CreateTestUser(t, env, "newlarge@test.com", "NewLarge User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "newlarge-external-id")

	// Young session (2 min old) - should still be found due to line count
	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-2*time.Minute))

	// Add 15 lines (above min_initial_lines=10)
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 15)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		RegularCardsThresholds: testThresholds(),
	})

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should find - meets min_initial_lines
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (meets min lines), got %d", len(sessions))
	}
}

func TestFindStaleSessions_NewSession_BelowMinLines_Old_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a session with 5 lines but old (15 min, above min_session_age=10m)
	user := testutil.CreateTestUser(t, env, "newold@test.com", "NewOld User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "newold-external-id")

	// Set first_seen to 15 minutes ago (above min_session_age=10m)
	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-15*time.Minute))

	// Add 5 lines (below min_initial_lines=10)
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 5)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		RegularCardsThresholds: testThresholds(),
	})

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should find - session is old enough (catch-all)
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (old enough), got %d", len(sessions))
	}
}

func TestFindStaleSessions_Cached_NoLineGap_Skipped(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a session with all cards up-to-date (line_gap = 0)
	user := testutil.CreateTestUser(t, env, "nogap@test.com", "NoGap User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "nogap-external-id")

	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	// Insert all cards at line 100 (fully up-to-date)
	insertAllCards(t, env, sessionID, 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		RegularCardsThresholds: testThresholds(),
	})

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should NOT find - line_gap = 0
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (no line gap), got %d", len(sessions))
	}
}

func TestFindStaleSessions_Cached_SmallLineGap_Recent_Skipped(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a session: 105 lines, cards at 100 (5 line gap, below 20% threshold)
	user := testutil.CreateTestUser(t, env, "smallgap@test.com", "SmallGap User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "smallgap-external-id")

	// Session started 1 hour ago
	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-1*time.Hour))

	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 105)

	// Insert cards at 100 lines, computed 1 minute ago (recent)
	insertAllCardsWithComputedAt(t, env, sessionID, 100, time.Now().Add(-1*time.Minute))

	th := testThresholds()

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		RegularCardsThresholds: th,
	})

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should NOT find - line_gap=5 < line_threshold=max(5, 100*0.20)=20, time_gap=1m < time_threshold
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (below thresholds), got %d", len(sessions))
	}
}

func TestFindStaleSessions_Cached_LineThresholdMet_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a session: 125 lines, cards at 100 (25 line gap, meets 20% threshold)
	user := testutil.CreateTestUser(t, env, "linethreshold@test.com", "LineThreshold User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "linethreshold-external-id")

	// Session started 1 hour ago
	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-1*time.Hour))

	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 125)

	// Insert cards at 100 lines, computed 1 minute ago
	insertAllCardsWithComputedAt(t, env, sessionID, 100, time.Now().Add(-1*time.Minute))

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		RegularCardsThresholds: testThresholds(),
	})

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should find - line_gap=25 >= line_threshold=max(5, 100*0.20)=20
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (line threshold met), got %d", len(sessions))
	}
}

func TestFindStaleSessions_Cached_TimeThresholdMet_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a session: 105 lines, cards at 100 (5 line gap), but computed long ago
	user := testutil.CreateTestUser(t, env, "timethreshold@test.com", "TimeThreshold User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "timethreshold-external-id")

	// Session started 1 hour ago
	firstSeen := time.Now().Add(-1 * time.Hour)
	setSessionFirstSeen(t, env, sessionID, firstSeen)

	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 105)

	// Insert cards at 100 lines, computed 30 minutes ago (long time_gap)
	// prior_duration = computed_at - first_seen = 30 min
	// time_threshold = max(3m, 30m * 0.20) = max(3m, 6m) = 6m
	// time_gap = now - computed_at = 30m
	// 30m >= 6m ✓
	insertAllCardsWithComputedAt(t, env, sessionID, 100, time.Now().Add(-30*time.Minute))

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		RegularCardsThresholds: testThresholds(),
	})

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should find - time_gap meets threshold
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (time threshold met), got %d", len(sessions))
	}
}

func TestFindStaleSessions_LargeSession_SmallGap_Skipped(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a large session: 1050 lines, cards at 1000 (50 line gap)
	// line_threshold = max(5, 1000*0.20) = 200
	// 50 < 200 - should be skipped
	user := testutil.CreateTestUser(t, env, "largesmall@test.com", "LargeSmall User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "largesmall-external-id")

	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-2*time.Hour))
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 1050)

	// Insert cards at 1000 lines, computed 5 minutes ago
	insertAllCardsWithComputedAt(t, env, sessionID, 1000, time.Now().Add(-5*time.Minute))

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		RegularCardsThresholds: testThresholds(),
	})

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should NOT find - gap=50 < threshold=200
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (large session, small gap), got %d", len(sessions))
	}
}

func TestFindStaleSessions_LargeSession_20PercentGap_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a large session: 1250 lines, cards at 1000 (250 line gap = 25%)
	// line_threshold = max(5, 1000*0.20) = 200
	// 250 >= 200 - should be found
	user := testutil.CreateTestUser(t, env, "largelarge@test.com", "LargeLarge User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "largelarge-external-id")

	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-2*time.Hour))
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 1250)

	// Insert cards at 1000 lines, computed 1 minute ago (recent, but line gap is large)
	insertAllCardsWithComputedAt(t, env, sessionID, 1000, time.Now().Add(-1*time.Minute))

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		RegularCardsThresholds: testThresholds(),
	})

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should find - gap=250 >= threshold=200
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (large gap percentage), got %d", len(sessions))
	}
}

func TestFindStaleSessions_VersionMismatch_AlwaysFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a session with wrong version card (even with no line gap)
	user := testutil.CreateTestUser(t, env, "wrongver@test.com", "WrongVer User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "wrongver-external-id")

	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-1*time.Hour))
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	// Insert tokens card with old version (all others current)
	// insertTokensCard seeds the tokens_v2 card at the wrong version above; the
	// rest of the regular cards are current, so the staleness gate fires solely on
	// the tokens_v2 version mismatch.
	insertTokensCard(t, env, sessionID, analytics.TokensV2CardVersion-1, 100)
	// Insert other cards with current version
	now := time.Now().UTC()
	_, _ = env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_session (session_id, version, computed_at, up_to_line, total_messages, user_messages, assistant_messages, human_prompts, tool_results, text_responses, tool_calls, thinking_blocks, duration_ms, models_used, compaction_auto, compaction_manual, compaction_avg_time_ms)
		VALUES ($1, $2, $3, $4, 0, 0, 0, 0, 0, 0, 0, 0, 0, '[]', 0, 0, 0)
	`, sessionID, analytics.SessionCardVersion, now, 100)
	_, _ = env.DB.Exec(env.Ctx, `INSERT INTO session_card_tools (session_id, version, computed_at, up_to_line, total_calls, tool_breakdown, error_count) VALUES ($1, $2, $3, $4, 0, '{}', 0)`, sessionID, analytics.ToolsCardVersion, now, 100)
	_, _ = env.DB.Exec(env.Ctx, `INSERT INTO session_card_code_activity (session_id, version, computed_at, up_to_line, files_read, files_modified, lines_added, lines_removed, search_count, language_breakdown) VALUES ($1, $2, $3, $4, 0, 0, 0, 0, 0, '{}')`, sessionID, analytics.CodeActivityCardVersion, now, 100)
	_, _ = env.DB.Exec(env.Ctx, `INSERT INTO session_card_conversation (session_id, version, computed_at, up_to_line, user_turns, assistant_turns, avg_assistant_turn_ms, avg_user_thinking_ms, total_assistant_duration_ms, total_user_duration_ms, assistant_utilization_pct) VALUES ($1, $2, $3, $4, 0, 0, 0, 0, 0, 0, 0)`, sessionID, analytics.ConversationCardVersion, now, 100)
	_, _ = env.DB.Exec(env.Ctx, `INSERT INTO session_card_agents_and_skills (session_id, version, computed_at, up_to_line, agent_invocations, skill_invocations, agent_stats, skill_stats) VALUES ($1, $2, $3, $4, 0, 0, '{}', '{}')`, sessionID, analytics.AgentsAndSkillsCardVersion, now, 100)
	_, _ = env.DB.Exec(env.Ctx, `INSERT INTO session_card_redactions (session_id, version, computed_at, up_to_line, total_redactions, redaction_counts) VALUES ($1, $2, $3, $4, 0, '{}')`, sessionID, analytics.RedactionsCardVersion, now, 100)
	_, _ = env.DB.Exec(env.Ctx, `INSERT INTO session_card_workflows (session_id, version, computed_at, up_to_line, runs) VALUES ($1, $2, $3, $4, '[]')`, sessionID, analytics.WorkflowsCardVersion, now, 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		RegularCardsThresholds: testThresholds(),
	})

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	// Should find - version mismatch always triggers recompute
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (version mismatch), got %d", len(sessions))
	}
}

func TestFindStaleSessions_OrdersByPriority(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "ordering@test.com", "Ordering User")

	// Create session 1: new session (highest priority)
	session1 := testutil.CreateTestSession(t, env, user.ID, "ordering-1")
	setSessionFirstSeen(t, env, session1, time.Now().Add(-15*time.Minute))
	testutil.CreateTestSyncFile(t, env, session1, "transcript.jsonl", "transcript", 50)

	// Create session 2: version mismatch (second priority)
	// All cards must exist for version mismatch to be detected (not Case 1)
	session2 := testutil.CreateTestSession(t, env, user.ID, "ordering-2")
	setSessionFirstSeen(t, env, session2, time.Now().Add(-1*time.Hour))
	testutil.CreateTestSyncFile(t, env, session2, "transcript.jsonl", "transcript", 100)
	insertAllCardsWithWrongTokensVersion(t, env, session2, 100, analytics.TokensV2CardVersion-1) // wrong version

	// Create session 3: large line gap (third priority but larger gap)
	session3 := testutil.CreateTestSession(t, env, user.ID, "ordering-3")
	setSessionFirstSeen(t, env, session3, time.Now().Add(-2*time.Hour))
	testutil.CreateTestSyncFile(t, env, session3, "transcript.jsonl", "transcript", 150)
	insertAllCardsWithComputedAt(t, env, session3, 100, time.Now().Add(-1*time.Minute)) // 50 line gap

	// Create session 4: smaller line gap
	session4 := testutil.CreateTestSession(t, env, user.ID, "ordering-4")
	setSessionFirstSeen(t, env, session4, time.Now().Add(-2*time.Hour))
	testutil.CreateTestSyncFile(t, env, session4, "transcript.jsonl", "transcript", 130)
	insertAllCardsWithComputedAt(t, env, session4, 100, time.Now().Add(-1*time.Minute)) // 30 line gap

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		RegularCardsThresholds: testThresholds(),
	})

	sessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}

	if len(sessions) != 4 {
		t.Fatalf("expected 4 sessions, got %d", len(sessions))
	}

	// Verify ordering: new session first, then version mismatch, then by line gap
	if sessions[0].SessionID != session1 {
		t.Errorf("expected session1 (new) first, got %s", sessions[0].SessionID)
	}
	if sessions[1].SessionID != session2 {
		t.Errorf("expected session2 (version mismatch) second, got %s", sessions[1].SessionID)
	}
	if sessions[2].SessionID != session3 {
		t.Errorf("expected session3 (larger gap=50) third, got %s", sessions[2].SessionID)
	}
	if sessions[3].SessionID != session4 {
		t.Errorf("expected session4 (smaller gap=30) fourth, got %s", sessions[3].SessionID)
	}
}

// =============================================================================
// Smart Recap Staleness Threshold Tests
// =============================================================================

func TestFindStaleSmartRecapSessions_NewRecap_BelowMinLines_Young_Skipped(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create session with all regular cards up-to-date, but no smart recap
	user := testutil.CreateTestUser(t, env, "srnewsmall@test.com", "SRNewSmall User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "srnewsmall-external-id")

	// Young session (2 min old)
	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-2*time.Minute))

	// 5 lines (below MinInitialLines=10)
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 5)
	insertAllCards(t, env, sessionID, 5)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   testThresholds(), // Using test thresholds
	})

	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	// Should NOT find - too few lines AND too young
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (below min lines and young), got %d", len(sessions))
	}
}

func TestFindStaleSmartRecapSessions_NewRecap_MeetsMinLines_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create session with all regular cards up-to-date, no smart recap, meets min lines
	user := testutil.CreateTestUser(t, env, "srnewlarge@test.com", "SRNewLarge User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "srnewlarge-external-id")

	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-2*time.Minute))

	// 15 lines (above MinInitialLines=10)
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 15)
	insertAllCards(t, env, sessionID, 15)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   testThresholds(),
	})

	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	// Should find - meets min_initial_lines
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (meets min lines), got %d", len(sessions))
	}
}

func TestFindStaleSmartRecapSessions_NewRecap_BelowMinLines_Old_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create session with all regular cards up-to-date, no smart recap
	// Below min lines but old enough (catch-all)
	user := testutil.CreateTestUser(t, env, "srnewold@test.com", "SRNewOld User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "srnewold-external-id")

	// Old session (15 min, above MinSessionAge=10m)
	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-15*time.Minute))

	// 5 lines (below MinInitialLines=10)
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 5)
	insertAllCards(t, env, sessionID, 5)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   testThresholds(),
	})

	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	// Should find - session is old enough (catch-all)
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (old enough), got %d", len(sessions))
	}
}

func TestFindStaleSmartRecapSessions_Cached_SmallLineGap_Recent_Skipped(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create session: 105 lines, smart recap at 100 (5 line gap, below 20% threshold)
	user := testutil.CreateTestUser(t, env, "srsmallgap@test.com", "SRSmallGap User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "srsmallgap-external-id")

	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-1*time.Hour))
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 105)
	insertAllCards(t, env, sessionID, 105)
	// Smart recap at 100 lines, computed 1 minute ago (recent)
	insertSmartRecapCard(t, env, sessionID, analytics.SmartRecapCardVersion, 100, time.Now().Add(-1*time.Minute))

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   testThresholds(),
	})

	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	// Should NOT find - line_gap=5 < line_threshold=max(5, 100*0.20)=20, time_gap=1m < time_threshold
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (below thresholds), got %d", len(sessions))
	}
}

func TestFindStaleSmartRecapSessions_Cached_TimeThresholdMet_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create session: 105 lines, smart recap at 100 (5 line gap), but computed long ago
	user := testutil.CreateTestUser(t, env, "srtimethresh@test.com", "SRTimeThresh User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "srtimethresh-external-id")

	// Session started 1 hour ago
	firstSeen := time.Now().Add(-1 * time.Hour)
	setSessionFirstSeen(t, env, sessionID, firstSeen)

	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 105)
	insertAllCards(t, env, sessionID, 105)
	// Smart recap at 100 lines, computed 30 minutes ago (long time_gap)
	// prior_duration = computed_at - first_seen = 30 min
	// time_threshold = max(3m, 30m * 0.20) = max(3m, 6m) = 6m
	// time_gap = now - computed_at = 30m
	// 30m >= 6m ✓
	insertSmartRecapCard(t, env, sessionID, analytics.SmartRecapCardVersion, 100, time.Now().Add(-30*time.Minute))

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   testThresholds(),
	})

	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	// Should find - time_gap meets threshold
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (time threshold met), got %d", len(sessions))
	}
}

func TestFindStaleSmartRecapSessions_Cached_NoLineGap_Skipped(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create session with smart recap fully up-to-date (line_gap = 0)
	user := testutil.CreateTestUser(t, env, "srnogap@test.com", "SRNoGap User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "srnogap-external-id")

	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	insertAllCards(t, env, sessionID, 100)
	// Smart recap at exactly 100 lines (no gap)
	insertSmartRecapCard(t, env, sessionID, analytics.SmartRecapCardVersion, 100, time.Now().UTC())

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   testThresholds(),
	})

	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	// Should NOT find - line_gap = 0
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (no line gap), got %d", len(sessions))
	}
}

func TestFindStaleSmartRecapSessions_Cached_LineThresholdMet_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create session: 125 lines, smart recap at 100 (25 line gap, meets 20% threshold)
	user := testutil.CreateTestUser(t, env, "srlinethresh@test.com", "SRLineThresh User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "srlinethresh-external-id")

	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-1*time.Hour))
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 125)
	insertAllCards(t, env, sessionID, 125)
	insertSmartRecapCard(t, env, sessionID, analytics.SmartRecapCardVersion, 100, time.Now().Add(-1*time.Minute))

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   testThresholds(),
	})

	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	// Should find - line_gap=25 >= threshold=20
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (line threshold met), got %d", len(sessions))
	}
}

func TestFindStaleSmartRecapSessions_LargeSession_SmallGap_Skipped(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a large session: 1050 lines, smart recap at 1000 (50 line gap)
	// line_threshold = max(BaseMinLines=5, 1000*0.20) = 200
	// 50 < 200 - should be skipped (percentage scaling)
	user := testutil.CreateTestUser(t, env, "srlargesmall@test.com", "SRLargeSmall User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "srlargesmall-external-id")

	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-2*time.Hour))
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 1050)
	insertAllCards(t, env, sessionID, 1050)
	// Smart recap at 1000 lines, computed 5 minutes ago
	insertSmartRecapCard(t, env, sessionID, analytics.SmartRecapCardVersion, 1000, time.Now().Add(-5*time.Minute))

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   testThresholds(),
	})

	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	// Should NOT find - gap=50 < threshold=200
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (large session, small gap), got %d", len(sessions))
	}
}

// =============================================================================
// Independence Tests - Different Thresholds for Regular vs Smart Recap
// =============================================================================

func TestIndependentThresholds_RegularCardsHigherBaseMin_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Test that different BaseMinLines thresholds work independently
	// Regular cards: BaseMinLines=5, Smart recap: BaseMinLines=50
	user := testutil.CreateTestUser(t, env, "indepthresh@test.com", "IndepThresh User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "indepthresh-external-id")

	setSessionFirstSeen(t, env, sessionID, time.Now().Add(-1*time.Hour))
	// Session has 120 lines, all cards/recap at 100
	// Line gap = 20
	// Regular cards: threshold = max(5, 100*0.20) = 20, gap=20 >= 20 ✓
	// Smart recap: threshold = max(50, 100*0.20) = 50, gap=20 < 50 ✗
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 120)
	insertAllCardsWithComputedAt(t, env, sessionID, 100, time.Now().Add(-1*time.Minute))
	insertSmartRecapCard(t, env, sessionID, analytics.SmartRecapCardVersion, 100, time.Now().Add(-1*time.Minute))

	analyticsStore := analytics.NewStore(env.DB.Conn())
	// Use different thresholds for regular vs recap
	regularThresholds := analytics.StalenessThresholds{
		ThresholdPct:    0.20,
		BaseMinLines:    5, // Low floor
		BaseMinTime:     3 * time.Minute,
		MinInitialLines: 10,
		MinSessionAge:   10 * time.Minute,
	}
	recapThresholds := analytics.StalenessThresholds{
		ThresholdPct:    0.20,
		BaseMinLines:    50, // Higher floor
		BaseMinTime:     15 * time.Minute,
		MinInitialLines: 10,
		MinSessionAge:   10 * time.Minute,
	}

	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: regularThresholds,
		SmartRecapThresholds:   recapThresholds,
	})

	// Regular cards query should find (meets its lower threshold)
	regularSessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}
	if len(regularSessions) != 1 {
		t.Errorf("Regular cards: expected 1 session (threshold met), got %d", len(regularSessions))
	}

	// Smart recap query should NOT find (below its higher threshold)
	recapSessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}
	if len(recapSessions) != 0 {
		t.Errorf("Smart recap: expected 0 sessions (below threshold), got %d", len(recapSessions))
	}
}

func TestIndependentThresholds_SmartRecapTimeThreshold_RegularFresh(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Test: Regular cards are fresh (up-to-date), but smart recap is stale due to time threshold
	// This demonstrates the independence: recap query only runs when regular cards are fresh
	user := testutil.CreateTestUser(t, env, "indeptime@test.com", "IndepTime User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "indeptime-external-id")

	firstSeen := time.Now().Add(-1 * time.Hour)
	setSessionFirstSeen(t, env, sessionID, firstSeen)

	// Session has 100 lines, regular cards at 100 (fully fresh)
	// Smart recap at 95 lines (small line gap=5, won't meet 20% threshold via lines)
	// But smart recap computed 30 min ago, so time gap triggers
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	insertAllCardsWithComputedAt(t, env, sessionID, 100, time.Now().Add(-1*time.Minute)) // Fresh
	// Smart recap has small gap (100-95=5) but old computed_at
	// prior_duration = 30m, time_gap = 30m
	// time_threshold = max(3m, 30m*0.20) = 6m, 30m >= 6m ✓
	insertSmartRecapCard(t, env, sessionID, analytics.SmartRecapCardVersion, 95, time.Now().Add(-30*time.Minute))

	analyticsStore := analytics.NewStore(env.DB.Conn())
	thresholds := testThresholds()

	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        100,
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: thresholds,
		SmartRecapThresholds:   thresholds,
	})

	// Regular cards query should NOT find (cards are up-to-date)
	regularSessions, err := precomputer.FindStaleSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSessions failed: %v", err)
	}
	if len(regularSessions) != 0 {
		t.Errorf("Regular cards: expected 0 sessions (fresh), got %d", len(regularSessions))
	}

	// Smart recap query should find (time threshold met)
	recapSessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}
	if len(recapSessions) != 1 {
		t.Errorf("Smart recap: expected 1 session (time threshold met), got %d", len(recapSessions))
	}
}

// =============================================================================
// Precompute Quota Month Integration Tests
// =============================================================================

// TestPrecomputeQuota_StaleMonthReturnsZero verifies that GetCount returns 0
// when the stored quota_month is from a previous month, ensuring the precompute
// worker correctly allows quota-exceeded users to generate again in a new month.
func TestPrecomputeQuota_StaleMonthReturnsZero(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "quotastale@test.com", "QuotaStale User")
	ctx := context.Background()
	conn := env.DB.Conn()

	// Create a quota record with count at limit, quota_month set to last month
	_, err := conn.ExecContext(ctx, `
		INSERT INTO smart_recap_quota (user_id, compute_count, quota_month, last_compute_at)
		VALUES ($1, 100, TO_CHAR((NOW() - INTERVAL '35 days') AT TIME ZONE 'UTC', 'YYYY-MM'), NOW() - INTERVAL '35 days')
	`, user.ID)
	if err != nil {
		t.Fatalf("failed to insert quota: %v", err)
	}

	// GetCount for current month should return 0 (stale month)
	count, err := recapquota.GetCount(ctx, conn, user.ID)
	if err != nil {
		t.Fatalf("GetCount failed: %v", err)
	}
	if count != 0 {
		t.Errorf("expected count=0 for stale month, got %d", count)
	}
}

// TestPrecomputeQuota_CurrentMonthPreserved verifies that GetCount returns the
// correct count when the stored quota_month matches the current month.
func TestPrecomputeQuota_CurrentMonthPreserved(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "quotacurrent@test.com", "QuotaCurrent User")
	ctx := context.Background()
	conn := env.DB.Conn()

	// Create a quota record with count at 50, quota_month set to current month
	_, err := conn.ExecContext(ctx, `
		INSERT INTO smart_recap_quota (user_id, compute_count, quota_month, last_compute_at)
		VALUES ($1, 50, TO_CHAR(NOW() AT TIME ZONE 'UTC', 'YYYY-MM'), NOW())
	`, user.ID)
	if err != nil {
		t.Fatalf("failed to insert quota: %v", err)
	}

	count, err := recapquota.GetCount(ctx, conn, user.ID)
	if err != nil {
		t.Fatalf("GetCount failed: %v", err)
	}
	if count != 50 {
		t.Errorf("expected count=50 for current month, got %d", count)
	}
}

// =============================================================================
// FindStaleSearchIndexSessions Integration Tests
// =============================================================================

func TestFindStaleSearchIndexSessions_NoIndex_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "searchnoindex@test.com", "SearchNoIndex User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "searchnoindex-external-id")
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	// Insert all up-to-date regular cards (search index requires these)
	insertAllCards(t, env, sessionID, 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSearchIndexSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSearchIndexSessions failed: %v", err)
	}

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (no index), got %d", len(sessions))
	}
	if sessions[0].SessionID != sessionID {
		t.Errorf("session ID = %s, want %s", sessions[0].SessionID, sessionID)
	}
}

// TestFindStaleSearchIndexSessions_IncludesCodex defends the WHERE clause
// widening in CF-350. CF-352: the original CF-347 dual-value match
// (IN ('claude-code', 'Claude Code')) silently excluded Codex sessions from
// search-index precompute. A mixed Claude+Codex fleet must surface both.
// insertAllCards writes Claude-shaped zero-valued rows; that's fine here
// because we're isolating the WHERE filter, not the Codex compute path
// (covered by TestPrecomputeRegularCards_CodexSession).
func TestFindStaleSearchIndexSessions_IncludesCodex(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "si-mixed@test.com", "SI Mixed User")

	claudeSessionID := testutil.CreateTestSession(t, env, user.ID, "si-claude-external-id")
	testutil.CreateTestSyncFile(t, env, claudeSessionID, "transcript.jsonl", "transcript", 100)
	insertAllCards(t, env, claudeSessionID, 100)

	codexSessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "si-codex-external-id", "codex")
	testutil.CreateTestSyncFile(t, env, codexSessionID, "transcript.jsonl", "transcript", 100)
	insertAllCards(t, env, codexSessionID, 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSearchIndexSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSearchIndexSessions failed: %v", err)
	}

	var sawClaude, sawCodex bool
	for _, s := range sessions {
		if s.SessionID == claudeSessionID {
			sawClaude = true
		}
		if s.SessionID == codexSessionID {
			sawCodex = true
			if s.Provider != "codex" {
				t.Errorf("codex session Provider = %q, want %q", s.Provider, "codex")
			}
		}
	}
	if !sawClaude {
		t.Error("expected Claude session in stale search-index list")
	}
	if !sawCodex {
		t.Error("expected Codex session in stale search-index list")
	}
}

func TestFindStaleSearchIndexSessions_RegularCardsStale_NotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "searchregstale@test.com", "SearchRegStale User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "searchregstale-external-id")
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)

	// Only insert tokens card (other regular cards missing)
	insertTokensCard(t, env, sessionID, analytics.TokensV2CardVersion, 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSearchIndexSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSearchIndexSessions failed: %v", err)
	}

	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (regular cards stale), got %d", len(sessions))
	}
}

func TestFindStaleSearchIndexSessions_GatesOnWorkflowsCard(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)

	for _, tc := range workflowsGateCases {
		t.Run(tc.name, func(t *testing.T) {
			env.CleanDB(t)
			sessionID := seedWorkflowsGateCase(t, env, tc.degrade)

			analyticsStore := analytics.NewStore(env.DB.Conn())
			precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

			sessions, err := precomputer.FindStaleSearchIndexSessions(context.Background(), 100)
			if err != nil {
				t.Fatalf("FindStaleSearchIndexSessions failed: %v", err)
			}
			found := len(sessions) == 1 && sessions[0].SessionID == sessionID
			if found != tc.wantFound {
				t.Errorf("search-index gate with %s: found=%v (%d sessions), want found=%v",
					tc.name, found, len(sessions), tc.wantFound)
			}
		})
	}
}

func TestFindStaleSearchIndexSessions_TranscriptGrew_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "searchtranscript@test.com", "SearchTranscript User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "searchtranscript-external-id")
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 200)
	insertAllCards(t, env, sessionID, 200)

	// Insert search index at 100 lines (transcript has 200)
	testutil.CreateTestSearchIndex(t, env, sessionID, "old content", 100)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSearchIndexSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSearchIndexSessions failed: %v", err)
	}

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (transcript grew), got %d", len(sessions))
	}
}

func TestFindStaleSearchIndexSessions_RecapChanged_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "searchrecap@test.com", "SearchRecap User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "searchrecap-external-id")
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	insertAllCards(t, env, sessionID, 100)

	// Insert search index at 100 lines with no recap_indexed_at
	testutil.CreateTestSearchIndex(t, env, sessionID, "content", 100)

	// Insert a smart recap card (recap exists, but search index has no recap_indexed_at)
	insertSmartRecapCard(t, env, sessionID, analytics.SmartRecapCardVersion, 100, time.Now().UTC())

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSearchIndexSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSearchIndexSessions failed: %v", err)
	}

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (recap not indexed), got %d", len(sessions))
	}
}

func TestFindStaleSearchIndexSessions_MetadataChanged_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "searchmeta@test.com", "SearchMeta User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "searchmeta-external-id")
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	insertAllCards(t, env, sessionID, 100)

	// Insert search index with a metadata_hash
	testutil.CreateTestSearchIndex(t, env, sessionID, "content", 100)
	// Update the metadata hash to something that won't match
	_, err := env.DB.Exec(env.Ctx,
		"UPDATE session_search_index SET metadata_hash = 'old_hash' WHERE session_id = $1",
		sessionID)
	if err != nil {
		t.Fatalf("failed to update metadata_hash: %v", err)
	}

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSearchIndexSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSearchIndexSessions failed: %v", err)
	}

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (metadata changed), got %d", len(sessions))
	}
}

func TestFindStaleSearchIndexSessions_AllCurrent_NotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "searchcurrent@test.com", "SearchCurrent User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "searchcurrent-external-id")
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	insertAllCards(t, env, sessionID, 100)

	// Insert search index at 100 lines with matching metadata hash
	testutil.CreateTestSearchIndex(t, env, sessionID, "content", 100)
	// Compute the correct metadata hash (session has no custom_title/summary/etc so all empty)
	_, err := env.DB.Exec(env.Ctx,
		"UPDATE session_search_index SET metadata_hash = MD5('|||') WHERE session_id = $1",
		sessionID)
	if err != nil {
		t.Fatalf("failed to update metadata_hash: %v", err)
	}

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSearchIndexSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSearchIndexSessions failed: %v", err)
	}

	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (all current), got %d", len(sessions))
	}
}

func TestFindStaleSearchIndexSessions_VersionMismatch_Found(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "searchversion@test.com", "SearchVersion User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "searchversion-external-id")
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	insertAllCards(t, env, sessionID, 100)

	// Insert search index with correct metadata hash but wrong version
	testutil.CreateTestSearchIndex(t, env, sessionID, "content", 100)
	_, err := env.DB.Exec(env.Ctx,
		"UPDATE session_search_index SET version = 0, metadata_hash = MD5('|||') WHERE session_id = $1",
		sessionID)
	if err != nil {
		t.Fatalf("failed to update version: %v", err)
	}

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	sessions, err := precomputer.FindStaleSearchIndexSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSearchIndexSessions failed: %v", err)
	}

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (version mismatch), got %d", len(sessions))
	}
}

// =============================================================================
// ExtractSearchContent Integration Tests
// =============================================================================

func TestExtractSearchContent_SanitizesNULAndInvalidUTF8(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "extractsanitize@test.com", "ExtractSanitize User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "extractsanitize-external-id")
	if _, err := env.DB.Exec(env.Ctx, `UPDATE sessions SET summary = $2 WHERE id = $1`, sessionID, "Clean summary"); err != nil {
		t.Fatalf("failed to update session metadata: %v", err)
	}

	content, err := analytics.ExtractSearchContent(context.Background(), env.DB.Conn(), analytics.NewStore(env.DB.Conn()), sessionID, "a\x00b\xffc")
	if err != nil {
		t.Fatalf("ExtractSearchContent failed: %v", err)
	}
	if content.UserMessagesText != "ab\uFFFDc" {
		t.Errorf("UserMessagesText = %q, want NUL stripped and the invalid byte replaced", content.UserMessagesText)
	}
	if content.MetadataText != "Clean summary" {
		t.Errorf("MetadataText = %q, want valid metadata unchanged", content.MetadataText)
	}
}

func TestExtractSearchContent_MetadataAndRecap(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "extractcontent@test.com", "ExtractContent User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "extractcontent-external-id")

	// Set metadata fields on the session
	_, err := env.DB.Exec(env.Ctx,
		`UPDATE sessions SET summary = $2, first_user_message = $3, suggested_session_title = $4 WHERE id = $1`,
		sessionID, "Fix login bug", "Help me fix the login page", "Debugging login issues")
	if err != nil {
		t.Fatalf("failed to update session metadata: %v", err)
	}

	// Insert a smart recap card whose list items are JSONB objects, the shape
	// UpsertSmartRecapCard writes (message_id omitted for Codex items).
	insertSmartRecapRow(t, env, sessionID,
		"Session focused on debugging a login redirect issue",
		`[{"text": "Found the root cause quickly, with {braces}", "message_id": "12"}]`,
		`[{"text": "Initial approach was wrong"}]`,
		`[{"text": "Consider adding test coverage", "message_id": "7"}]`)

	// Call ExtractSearchContent with no user-message text (no transcript)
	content, err := analytics.ExtractSearchContent(context.Background(), env.DB.Conn(), analytics.NewStore(env.DB.Conn()), sessionID, "")
	if err != nil {
		t.Fatalf("ExtractSearchContent failed: %v", err)
	}

	// Verify metadata text includes all set fields
	if content.MetadataText == "" {
		t.Error("expected MetadataText to be non-empty")
	}
	for _, expected := range []string{"Debugging login issues", "Fix login bug", "Help me fix the login page"} {
		if !strContains(content.MetadataText, expected) {
			t.Errorf("MetadataText missing %q, got %q", expected, content.MetadataText)
		}
	}

	// Verify recap text includes recap and flattened suggestions
	if content.RecapText == "" {
		t.Error("expected RecapText to be non-empty")
	}
	for _, expected := range []string{"debugging a login redirect issue", "Found the root cause quickly, with {braces}", "Initial approach was wrong", "Consider adding test coverage"} {
		if !strContains(content.RecapText, expected) {
			t.Errorf("RecapText missing %q, got %q", expected, content.RecapText)
		}
	}
	assertRecapTextHasNoJSONFragments(t, content.RecapText)

	// Verify user messages text is empty (no transcript)
	if content.UserMessagesText != "" {
		t.Errorf("expected empty UserMessagesText, got %q", content.UserMessagesText)
	}

	// Verify metadata hash is non-empty and deterministic
	if content.MetadataHash == "" {
		t.Error("expected MetadataHash to be non-empty")
	}
	content2, err := analytics.ExtractSearchContent(context.Background(), env.DB.Conn(), analytics.NewStore(env.DB.Conn()), sessionID, "")
	if err != nil {
		t.Fatalf("second ExtractSearchContent failed: %v", err)
	}
	if content.MetadataHash != content2.MetadataHash {
		t.Errorf("MetadataHash not deterministic: %q != %q", content.MetadataHash, content2.MetadataHash)
	}
}

// insertSmartRecapRow seeds session_card_smart_recap with raw JSONB for the
// went_well / went_bad / human_suggestions lists (the other two lists empty).
func insertSmartRecapRow(t *testing.T, env *testutil.TestEnvironment, sessionID, recap, wentWell, wentBad, humanSuggestions string) {
	t.Helper()
	_, err := env.DB.Exec(env.Ctx, `
		INSERT INTO session_card_smart_recap (
			session_id, version, computed_at, up_to_line,
			recap, went_well, went_bad, human_suggestions, environment_suggestions, default_context_suggestions,
			model_used, input_tokens, output_tokens, generation_time_ms
		) VALUES ($1, 1, NOW(), 100, $2, $3::jsonb, $4::jsonb, $5::jsonb, '[]', '[]', 'test-model', 0, 0, 0)
	`, sessionID, recap, wentWell, wentBad, humanSuggestions)
	if err != nil {
		t.Fatalf("failed to insert smart recap: %v", err)
	}
}

// assertRecapTextHasNoJSONFragments fails if Weight B text carries JSON syntax
// or object keys from the stored recap items instead of just their text.
func assertRecapTextHasNoJSONFragments(t *testing.T, recapText string) {
	t.Helper()
	for _, fragment := range []string{`{"`, `"text"`, "message_id", `"}`} {
		if strContains(recapText, fragment) {
			t.Errorf("RecapText must hold only item text, but contains JSON fragment %q: %q", fragment, recapText)
		}
	}
}

func TestExtractSearchContent_LegacyStringRecapItems(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "legacyrecap@test.com", "LegacyRecap User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "legacyrecap-external-id")

	// Legacy rows (pre-AnnotatedItem) store plain JSON string arrays.
	insertSmartRecapRow(t, env, sessionID,
		"Legacy recap summary",
		`["Shipped the fix, \"carefully\""]`,
		`["Flaky CI"]`,
		`[]`)

	content, err := analytics.ExtractSearchContent(context.Background(), env.DB.Conn(), analytics.NewStore(env.DB.Conn()), sessionID, "")
	if err != nil {
		t.Fatalf("ExtractSearchContent failed: %v", err)
	}
	want := "Legacy recap summary\nShipped the fix, \"carefully\"\nFlaky CI"
	if content.RecapText != want {
		t.Errorf("RecapText = %q, want %q", content.RecapText, want)
	}
}

// TestSearchIndex_RecapObjectKeysNotSearchable: indexing a recap whose items
// are JSON objects must not make the object keys ("text", "message_id")
// searchable — prefix queries like "tex" or "mess" previously matched every
// recapped session.
func TestSearchIndex_RecapObjectKeysNotSearchable(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "recapkeys@test.com", "RecapKeys User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "recapkeys-external-id")
	insertSmartRecapRow(t, env, sessionID,
		"Refactored the parser",
		`[{"text": "Clean diff", "message_id": "42"}]`,
		`[]`, `[]`)

	ctx := context.Background()
	store := analytics.NewStore(env.DB.Conn())
	content, err := analytics.ExtractSearchContent(ctx, env.DB.Conn(), store, sessionID, "")
	if err != nil {
		t.Fatalf("ExtractSearchContent failed: %v", err)
	}
	record := &analytics.SearchIndexRecord{SessionID: sessionID, Version: analytics.SearchIndexVersion, IndexedUpToLine: 1}
	if err := store.UpsertSearchIndex(ctx, record, content); err != nil {
		t.Fatalf("UpsertSearchIndex failed: %v", err)
	}

	for query, wantMatch := range map[string]bool{"diff": true, "text": false, "messag:*": false, "42": false} {
		var matches bool
		if err := env.DB.QueryRow(env.Ctx,
			`SELECT search_vector @@ to_tsquery('english', $2) FROM session_search_index WHERE session_id = $1`,
			sessionID, query).Scan(&matches); err != nil {
			t.Fatalf("query search vector for %q: %v", query, err)
		}
		if matches != wantMatch {
			t.Errorf("search_vector @@ %q = %v, want %v", query, matches, wantMatch)
		}
	}
}

func TestExtractSearchContent_NoRecap(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "norecap@test.com", "NoRecap User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "norecap-external-id")

	_, err := env.DB.Exec(env.Ctx,
		`UPDATE sessions SET summary = $2 WHERE id = $1`,
		sessionID, "Some work")
	if err != nil {
		t.Fatalf("failed to update session: %v", err)
	}

	content, err := analytics.ExtractSearchContent(context.Background(), env.DB.Conn(), analytics.NewStore(env.DB.Conn()), sessionID, "")
	if err != nil {
		t.Fatalf("ExtractSearchContent failed: %v", err)
	}

	if content.MetadataText != "Some work" {
		t.Errorf("MetadataText = %q, want %q", content.MetadataText, "Some work")
	}
	if content.RecapText != "" {
		t.Errorf("expected empty RecapText, got %q", content.RecapText)
	}
}

// strContains is a test helper to check substring containment.
func strContains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// =============================================================================
// BuildSearchIndexOnly Integration Tests
// =============================================================================

func TestBuildSearchIndexOnly_EndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "buildindex@test.com", "BuildIndex User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "buildindex-external-id")

	// Set metadata
	_, err := env.DB.Exec(env.Ctx,
		`UPDATE sessions SET summary = $2, first_user_message = $3 WHERE id = $1`,
		sessionID, "Implementing OAuth2", "Help me add OAuth")
	if err != nil {
		t.Fatalf("failed to update session: %v", err)
	}

	// Create sync file and upload transcript to S3
	// Lines must include uuid/parentUuid/isSidechain/userType/cwd/sessionId/version to pass validation
	transcript := []byte(`{"type":"init","timestamp":"2024-01-01T00:00:00Z","session_id":"test","model":"claude-sonnet-4-20250514"}
{"type":"user","message":{"role":"user","content":"Help me implement OAuth login"},"uuid":"u1","timestamp":"2024-01-01T00:00:01Z","parentUuid":null,"isSidechain":false,"userType":"external","cwd":"/test","sessionId":"test","version":"1.0"}
{"type":"assistant","message":{"role":"assistant","content":"Sure!"},"uuid":"a1","timestamp":"2024-01-01T00:00:02Z","parentUuid":"u1","isSidechain":false,"usage":{"input_tokens":10,"output_tokens":5}}
`)
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 3)
	testutil.UploadTestTranscript(t, env, user.ID, models.ProviderClaudeCode, "buildindex-external-id", "transcript.jsonl", transcript)

	// Run BuildSearchIndexOnly
	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	staleSession := analytics.StaleSession{
		SessionID:  sessionID,
		UserID:     user.ID,
		ExternalID: "buildindex-external-id",
		Provider:   models.ProviderClaudeCode,
		TotalLines: 3,
	}

	err = precomputer.BuildSearchIndexOnly(context.Background(), staleSession)
	if err != nil {
		t.Fatalf("BuildSearchIndexOnly failed: %v", err)
	}

	// Verify search index was created
	record, err := analyticsStore.GetSearchIndex(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("GetSearchIndex failed: %v", err)
	}
	if record == nil {
		t.Fatal("expected search index record to be created")
	}

	// Verify fields
	if record.Version != analytics.SearchIndexVersion {
		t.Errorf("Version = %d, want %d", record.Version, analytics.SearchIndexVersion)
	}
	if record.IndexedUpToLine != 3 {
		t.Errorf("IndexedUpToLine = %d, want 3", record.IndexedUpToLine)
	}
	if record.MetadataHash == "" {
		t.Error("expected MetadataHash to be non-empty")
	}
	// Content should include metadata
	if !strContains(record.ContentText, "Implementing OAuth2") {
		t.Errorf("ContentText missing metadata, got %q", record.ContentText)
	}
	// Content should include user message from transcript
	if !strContains(record.ContentText, "Help me implement OAuth login") {
		t.Errorf("ContentText missing transcript user message, got %q", record.ContentText)
	}

	// Verify FTS actually works via raw query
	var found bool
	err = env.DB.Conn().QueryRowContext(context.Background(),
		`SELECT EXISTS(SELECT 1 FROM session_search_index WHERE session_id = $1 AND search_vector @@ to_tsquery('english', 'oauth2'))`,
		sessionID).Scan(&found)
	if err != nil {
		t.Fatalf("FTS query failed: %v", err)
	}
	if !found {
		t.Error("expected FTS to match 'oauth2'")
	}
}

// =============================================================================
// Smart Recap Quota Filtering Integration Tests
// =============================================================================

func TestFindStaleSmartRecapSessions_QuotaExceeded_Excluded(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session with stale smart recap (missing)
	user := testutil.CreateTestUser(t, env, "quotaexceeded@test.com", "QuotaExceeded User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "quotaexceeded-external-id")
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	insertAllCards(t, env, sessionID, 100)
	// No smart recap card → stale

	// Set user's quota to the limit (5 computations with quota=5 → at limit)
	_, err := recapquota.GetOrCreate(context.Background(), env.DB.Conn(), user.ID)
	if err != nil {
		t.Fatalf("failed to create quota: %v", err)
	}
	for range 5 {
		if err := recapquota.Increment(context.Background(), env.DB.Conn(), user.ID); err != nil {
			t.Fatalf("failed to increment quota: %v", err)
		}
	}

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        5, // quota = 5, user has 5 → at limit
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	})

	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions (quota exceeded), got %d", len(sessions))
	}
}

func TestFindStaleSmartRecapSessions_QuotaUnderLimit_Included(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session with stale smart recap (missing)
	user := testutil.CreateTestUser(t, env, "quotaunder@test.com", "QuotaUnder User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "quotaunder-external-id")
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	insertAllCards(t, env, sessionID, 100)
	// No smart recap card → stale

	// Set user's quota to 3 computations (under limit of 5)
	_, err := recapquota.GetOrCreate(context.Background(), env.DB.Conn(), user.ID)
	if err != nil {
		t.Fatalf("failed to create quota: %v", err)
	}
	for range 3 {
		if err := recapquota.Increment(context.Background(), env.DB.Conn(), user.ID); err != nil {
			t.Fatalf("failed to increment quota: %v", err)
		}
	}

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        5, // quota = 5, user has 3 → under limit
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	})

	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (under quota), got %d", len(sessions))
	}
	if sessions[0].SessionID != sessionID {
		t.Errorf("session ID = %s, want %s", sessions[0].SessionID, sessionID)
	}
}

func TestFindStaleSmartRecapSessions_QuotaDisabled_Included(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	// Create a user and session with stale smart recap (missing)
	user := testutil.CreateTestUser(t, env, "quotadisabled@test.com", "QuotaDisabled User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "quotadisabled-external-id")
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 100)
	insertAllCards(t, env, sessionID, 100)
	// No smart recap card → stale

	// Give user a high compute count — should not matter when quota is 0 (unlimited)
	_, err := recapquota.GetOrCreate(context.Background(), env.DB.Conn(), user.ID)
	if err != nil {
		t.Fatalf("failed to create quota: %v", err)
	}
	for range 100 {
		if err := recapquota.Increment(context.Background(), env.DB.Conn(), user.ID); err != nil {
			t.Fatalf("failed to increment quota: %v", err)
		}
	}

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, analytics.PrecomputeConfig{
		SmartRecapEnabled:      true,
		SmartRecapAPIKey:       "test-key",
		SmartRecapModel:        "test-model",
		SmartRecapQuota:        0, // 0 = unlimited
		LockTimeoutSeconds:     60,
		RegularCardsThresholds: analytics.DefaultRegularCardsThresholds(),
		SmartRecapThresholds:   analytics.DefaultSmartRecapThresholds(),
	})

	sessions, err := precomputer.FindStaleSmartRecapSessions(context.Background(), 100)
	if err != nil {
		t.Fatalf("FindStaleSmartRecapSessions failed: %v", err)
	}

	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (quota disabled/unlimited), got %d", len(sessions))
	}
	if sessions[0].SessionID != sessionID {
		t.Errorf("session ID = %s, want %s", sessions[0].SessionID, sessionID)
	}
}

// =============================================================================
// Codex Provider Integration Tests (CF-350)
// =============================================================================

// codexSampleTranscript returns a minimal but realistic Codex rollout that
// exercises the parser/adapter pipeline end-to-end: session_meta, one full
// turn with a user prompt, an assistant final message, and a token_count
// event with non-null info.
func codexSampleTranscript() []byte {
	return []byte(`{"timestamp":"2026-05-13T01:00:00.000Z","type":"session_meta","payload":{"id":"codex-sess-1","cwd":"/repo","model_provider":"openai","model":"gpt-5"}}
{"timestamp":"2026-05-13T01:00:00.200Z","type":"event_msg","payload":{"type":"task_started","turn_id":"t1","started_at":1778634000,"model":"gpt-5"}}
{"timestamp":"2026-05-13T01:00:00.500Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"find the auth bug"}]}}
{"timestamp":"2026-05-13T01:00:01.000Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":500,"cached_input_tokens":100,"output_tokens":80,"reasoning_output_tokens":20,"total_tokens":700},"model_context_window":258400}}}
{"timestamp":"2026-05-13T01:00:11.000Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"The bug is in auth.go line 42."}],"phase":"final"}}
{"timestamp":"2026-05-13T01:00:11.100Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","completed_at":1778634011,"duration_ms":11000,"time_to_first_token_ms":1500}}
`)
}

// TestPrecomputeRegularCards_CodexSession verifies the end-to-end Codex
// precompute path: download → parse → adapter → upsert all 7 cards. Spec: §2c, §8c.
func TestPrecomputeRegularCards_CodexSession(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "codex-precompute@test.com", "Codex User")
	externalID := "codex-precompute-external-id"
	sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, externalID, "codex")

	transcript := codexSampleTranscript()
	totalLines := bytes_NewlineCount(transcript)
	testutil.CreateTestSyncFile(t, env, sessionID, "rollout.jsonl", "transcript", totalLines)
	testutil.UploadTestTranscript(t, env, user.ID, models.ProviderCodex, externalID, "rollout.jsonl", transcript)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	stale := analytics.StaleSession{
		SessionID:  sessionID,
		UserID:     user.ID,
		ExternalID: externalID,
		Provider:   models.ProviderCodex,
		TotalLines: int64(totalLines),
	}
	if err := precomputer.PrecomputeRegularCards(context.Background(), stale); err != nil {
		t.Fatalf("PrecomputeRegularCards (codex): %v", err)
	}

	cards, err := analyticsStore.GetCards(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("GetCards: %v", err)
	}
	if cards == nil {
		t.Fatal("expected cards to be created")
	}
	if cards.TokensV2 == nil {
		t.Fatal("expected TokensV2 card")
	}
	v2 := cards.TokensV2.Data
	// 500 input - 100 cached = 400 uncached billed at full input rate.
	if v2.TotalInput != 400 {
		t.Errorf("TokensV2.TotalInput = %d, want 400 (500 raw - 100 cached)", v2.TotalInput)
	}
	if v2.TotalCacheRead != 100 {
		t.Errorf("TokensV2.TotalCacheRead = %d, want 100", v2.TotalCacheRead)
	}
	// CF-471: reasoning_output_tokens is a subset of output_tokens; wire value
	// passes through unchanged.
	if v2.TotalOutput != 80 {
		t.Errorf("TokensV2.TotalOutput = %d, want 80 (wire output_tokens; reasoning is a subset)", v2.TotalOutput)
	}
	// Cost should be > 0 with gpt-5 pricing in the table.
	if v2.TotalCostUSD == "" || v2.TotalCostUSD == "0" {
		t.Errorf("expected TokensV2.TotalCostUSD > 0 with gpt-5 pricing, got %q", v2.TotalCostUSD)
	}
	if cards.Session == nil {
		t.Fatal("expected Session card")
	}
	if cards.Session.UserMessages == 0 {
		t.Error("expected Session.UserMessages > 0")
	}
	if cards.Tools == nil || cards.CodeActivity == nil || cards.Conversation == nil ||
		cards.AgentsAndSkills == nil || cards.Redactions == nil {
		t.Errorf("missing card(s): tools=%v code=%v conv=%v agents=%v redactions=%v",
			cards.Tools != nil, cards.CodeActivity != nil, cards.Conversation != nil,
			cards.AgentsAndSkills != nil, cards.Redactions != nil)
	}
	// This is a <=0.130.0 rollout, whose exec_command carries no parsed_cmd
	// classification, so FilesRead must stay at 0 (m2ky). >=0.149.1 rollouts do
	// populate it — see analytics/codex_modern_era_test.go.
	if cards.CodeActivity != nil && cards.CodeActivity.FilesRead != 0 {
		t.Errorf("CodeActivity.FilesRead = %d, want 0 (<=0.130.0 rollout: no parsed_cmd)", cards.CodeActivity.FilesRead)
	}
}

// TestBuildSearchIndex_CodexSession verifies the search index path for Codex.
// Spec: §2e, §8c.
func TestBuildSearchIndex_CodexSession(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "codex-search@test.com", "Codex Search User")
	externalID := "codex-search-external-id"
	sessionID := testutil.CreateTestSessionWithProvider(t, env, user.ID, externalID, "codex")

	transcript := codexSampleTranscript()
	totalLines := bytes_NewlineCount(transcript)
	testutil.CreateTestSyncFile(t, env, sessionID, "rollout.jsonl", "transcript", totalLines)
	testutil.UploadTestTranscript(t, env, user.ID, models.ProviderCodex, externalID, "rollout.jsonl", transcript)

	analyticsStore := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, analyticsStore, defaultTestConfig())

	stale := analytics.StaleSession{
		SessionID:  sessionID,
		UserID:     user.ID,
		ExternalID: externalID,
		Provider:   models.ProviderCodex,
		TotalLines: int64(totalLines),
	}
	if err := precomputer.BuildSearchIndexOnly(context.Background(), stale); err != nil {
		t.Fatalf("BuildSearchIndexOnly (codex): %v", err)
	}

	// Verify the row exists with non-empty user-message text.
	var content string
	err := env.DB.Conn().QueryRowContext(context.Background(),
		`SELECT content_text FROM session_search_index WHERE session_id = $1`, sessionID).Scan(&content)
	if err != nil {
		t.Fatalf("read search index: %v", err)
	}
	if !strings.Contains(content, "find the auth bug") {
		t.Errorf("search index content missing user message text: %q", content)
	}
}

// bytes_NewlineCount returns the count of '\n' bytes in b.
func bytes_NewlineCount(b []byte) int {
	n := 0
	for _, c := range b {
		if c == '\n' {
			n++
		}
	}
	return n
}

// TestWorkflowsCard_StoreRoundTrip verifies the workflows card's runs (stored as
// JSONB) survive an upsert→get round-trip with all per-run fields intact.
func TestWorkflowsCard_StoreRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "wf-roundtrip@test.com", "WF User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "wf-roundtrip-external-id")

	store := analytics.NewStore(env.DB.Conn())
	now := time.Now().UTC().Truncate(time.Millisecond)

	want := analytics.WorkflowRun{
		RunID:           "wf-2026-06-05_abc",
		AgentCount:      3,
		InputTokens:     1000,
		OutputTokens:    500,
		CacheCreation:   40,
		CacheRead:       60,
		EstimatedUSD:    "0.1234",
		SucceededAgents: 2,
		HasJournal:      true,
		DurationMs:      1500,
	}
	cards := &analytics.Cards{
		Workflows: &analytics.WorkflowsCardRecord{
			SessionID:  sessionID,
			Version:    analytics.WorkflowsCardVersion,
			ComputedAt: now,
			UpToLine:   42,
			Runs:       []analytics.WorkflowRun{want},
		},
	}
	if err := store.UpsertCards(env.Ctx, cards); err != nil {
		t.Fatalf("UpsertCards: %v", err)
	}

	got, err := store.GetCards(env.Ctx, sessionID)
	if err != nil {
		t.Fatalf("GetCards: %v", err)
	}
	if got.Workflows == nil {
		t.Fatal("Workflows card missing after round-trip")
	}
	if got.Workflows.UpToLine != 42 || got.Workflows.Version != analytics.WorkflowsCardVersion {
		t.Errorf("Workflows meta = {version:%d up_to_line:%d}, want {version:%d up_to_line:42}",
			got.Workflows.Version, got.Workflows.UpToLine, analytics.WorkflowsCardVersion)
	}
	if len(got.Workflows.Runs) != 1 {
		t.Fatalf("len(Runs) = %d, want 1", len(got.Workflows.Runs))
	}
	if got.Workflows.Runs[0] != want {
		t.Errorf("Runs[0] = %+v, want %+v", got.Workflows.Runs[0], want)
	}
}
