package analytics_test

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
	"github.com/shopspring/decimal"
)

func TestGetTrends_EmptyResults(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-empty@test.com", "Trends Empty User")
	ctx := context.Background()

	store := analytics.NewStore(env.DB.Conn())

	// Get trends with no sessions
	now := time.Now().UTC()
	req := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}

	response, err := store.GetTrends(ctx, user.ID, req)
	if err != nil {
		t.Fatalf("GetTrends failed: %v", err)
	}

	if response.SessionCount != 0 {
		t.Errorf("SessionCount = %d, want 0", response.SessionCount)
	}

	// Cards should be non-nil but with zero values
	if response.Cards.Overview == nil {
		t.Error("expected Overview card to be non-nil")
	} else if response.Cards.Overview.SessionCount != 0 {
		t.Errorf("Overview.SessionCount = %d, want 0", response.Cards.Overview.SessionCount)
	}

	if response.Cards.Tokens == nil {
		t.Error("expected Tokens card to be non-nil")
	}

	if response.Cards.Activity == nil {
		t.Error("expected Activity card to be non-nil")
	}

	if response.Cards.Tools == nil {
		t.Error("expected Tools card to be non-nil")
	}

	if response.Cards.AgentsAndSkills == nil {
		t.Error("expected AgentsAndSkills card to be non-nil")
	} else if response.Cards.AgentsAndSkills.TotalAgentInvocations != 0 {
		t.Errorf("AgentsAndSkills.TotalAgentInvocations = %d, want 0", response.Cards.AgentsAndSkills.TotalAgentInvocations)
	}

	if response.Cards.TopSessions == nil {
		t.Error("expected TopSessions card to be non-nil")
	} else if len(response.Cards.TopSessions.Sessions) != 0 {
		t.Errorf("TopSessions.Sessions length = %d, want 0", len(response.Cards.TopSessions.Sessions))
	}
}

func TestGetTrends_WithSessions(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-sessions@test.com", "Trends Sessions User")
	ctx := context.Background()

	// Create two sessions
	sessionID1 := testutil.CreateTestSession(t, env, user.ID, "test-session-trends-1")
	sessionID2 := testutil.CreateTestSession(t, env, user.ID, "test-session-trends-2")

	store := analytics.NewStore(env.DB.Conn())

	// Insert tokens card for session 1
	err := store.UpsertCards(ctx, &analytics.Cards{TokensV2: v2TokensCard(sessionID1, 1000, 500, 100, 200, 0.50)})
	if err != nil {
		t.Fatalf("UpsertCards (session 1) failed: %v", err)
	}

	// Insert tokens card for session 2
	err = store.UpsertCards(ctx, &analytics.Cards{TokensV2: v2TokensCard(sessionID2, 2000, 1000, 200, 400, 1.00)})
	if err != nil {
		t.Fatalf("UpsertCards (session 2) failed: %v", err)
	}

	// Insert code activity for session 1
	codeActivityCard := &analytics.CodeActivityCardRecord{
		SessionID: sessionID1, Version: analytics.CodeActivityCardVersion, ComputedAt: time.Now().UTC(), UpToLine: 100,
		Data: analytics.CodeActivityCardData{
			FilesRead:         10,
			FilesModified:     5,
			LinesAdded:        100,
			LinesRemoved:      50,
			SearchCount:       3,
			LanguageBreakdown: map[string]int{"go": 8, "ts": 2},
		},
	}
	err = store.UpsertCards(ctx, &analytics.Cards{CodeActivity: codeActivityCard})
	if err != nil {
		t.Fatalf("UpsertCards (code activity) failed: %v", err)
	}

	// Insert tools card for session 1
	toolsCard := &analytics.ToolsCardRecord{
		SessionID: sessionID1, Version: analytics.ToolsCardVersion, ComputedAt: time.Now().UTC(), UpToLine: 100,
		Data: analytics.ToolsCardData{
			TotalToolCalls: 20,
			ToolStats: map[string]*analytics.ToolStats{
				"Read":  {Success: 10, Errors: 0},
				"Write": {Success: 8, Errors: 2},
			},
			ToolErrorCount: 2,
		},
	}
	err = store.UpsertCards(ctx, &analytics.Cards{Tools: toolsCard})
	if err != nil {
		t.Fatalf("UpsertCards (tools) failed: %v", err)
	}

	// Insert agents and skills card for session 1
	agentsCard1 := &analytics.AgentsAndSkillsCardRecord{
		SessionID: sessionID1, Version: analytics.AgentsAndSkillsCardVersion, ComputedAt: time.Now().UTC(), UpToLine: 100,
		Data: analytics.AgentsAndSkillsCardData{
			TotalAgentInvocations: 5,
			TotalSkillInvocations: 3,
			AgentStats: map[string]*analytics.AgentStats{
				"Explore": {Success: 3, Errors: 0},
				"Plan":    {Success: 2, Errors: 0},
			},
			SkillStats: map[string]*analytics.SkillStats{
				"commit": {Success: 2, Errors: 1},
			},
		},
	}
	err = store.UpsertCards(ctx, &analytics.Cards{AgentsAndSkills: agentsCard1})
	if err != nil {
		t.Fatalf("UpsertCards (agents session 1) failed: %v", err)
	}

	// Get trends
	now := time.Now().UTC()
	req := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}

	response, err := store.GetTrends(ctx, user.ID, req)
	if err != nil {
		t.Fatalf("GetTrends failed: %v", err)
	}

	if response.SessionCount != 2 {
		t.Errorf("SessionCount = %d, want 2", response.SessionCount)
	}

	// Check tokens aggregation
	if response.Cards.Tokens.TotalInputTokens != 3000 {
		t.Errorf("TotalInputTokens = %d, want 3000", response.Cards.Tokens.TotalInputTokens)
	}
	if response.Cards.Tokens.TotalOutputTokens != 1500 {
		t.Errorf("TotalOutputTokens = %d, want 1500", response.Cards.Tokens.TotalOutputTokens)
	}
	if response.Cards.Tokens.TotalCostUSD != "1.5" {
		t.Errorf("TotalCostUSD = %s, want 1.5", response.Cards.Tokens.TotalCostUSD)
	}

	// Check activity aggregation
	if response.Cards.Activity.TotalFilesRead != 10 {
		t.Errorf("TotalFilesRead = %d, want 10", response.Cards.Activity.TotalFilesRead)
	}
	if response.Cards.Activity.TotalLinesAdded != 100 {
		t.Errorf("TotalLinesAdded = %d, want 100", response.Cards.Activity.TotalLinesAdded)
	}

	// Check tools aggregation
	if response.Cards.Tools.TotalCalls != 20 {
		t.Errorf("TotalCalls = %d, want 20", response.Cards.Tools.TotalCalls)
	}
	if response.Cards.Tools.TotalErrors != 2 {
		t.Errorf("TotalErrors = %d, want 2", response.Cards.Tools.TotalErrors)
	}

	// Check top sessions — both sessions have cost > 0, ordered descending
	if response.Cards.TopSessions == nil {
		t.Fatal("expected TopSessions card to be non-nil")
	}
	if len(response.Cards.TopSessions.Sessions) != 2 {
		t.Fatalf("TopSessions.Sessions length = %d, want 2", len(response.Cards.TopSessions.Sessions))
	}
	// Session 2 ($1.00) should be first, session 1 ($0.50) second
	if response.Cards.TopSessions.Sessions[0].EstimatedCostUSD != "1" {
		t.Errorf("TopSessions[0].EstimatedCostUSD = %s, want 1", response.Cards.TopSessions.Sessions[0].EstimatedCostUSD)
	}
	if response.Cards.TopSessions.Sessions[1].EstimatedCostUSD != "0.5" {
		t.Errorf("TopSessions[1].EstimatedCostUSD = %s, want 0.5", response.Cards.TopSessions.Sessions[1].EstimatedCostUSD)
	}

	// Check agents and skills aggregation
	if response.Cards.AgentsAndSkills == nil {
		t.Fatal("expected AgentsAndSkills card to be non-nil")
	}
	if response.Cards.AgentsAndSkills.TotalAgentInvocations != 5 {
		t.Errorf("TotalAgentInvocations = %d, want 5", response.Cards.AgentsAndSkills.TotalAgentInvocations)
	}
	if response.Cards.AgentsAndSkills.TotalSkillInvocations != 3 {
		t.Errorf("TotalSkillInvocations = %d, want 3", response.Cards.AgentsAndSkills.TotalSkillInvocations)
	}
	if explore, ok := response.Cards.AgentsAndSkills.AgentStats["Explore"]; !ok {
		t.Error("expected AgentStats to contain 'Explore'")
	} else if explore.Success != 3 {
		t.Errorf("Explore.Success = %d, want 3", explore.Success)
	}
	if commit, ok := response.Cards.AgentsAndSkills.SkillStats["commit"]; !ok {
		t.Error("expected SkillStats to contain 'commit'")
	} else if commit.Errors != 1 {
		t.Errorf("commit.Errors = %d, want 1", commit.Errors)
	}
}

// TestGetTrends_DailyTimeSeries_ReadsV2 is the pjnz contract: the daily
// time-series tokens aggregation reads the four token-count sums AND cost from
// session_card_tokens_v2's top-level scalars (total_input/total_output/
// total_cache_creation/total_cache_read/total_cost_usd). Two sessions with v2
// cards drive the totals; a third session with no tokens card contributes
// nothing.
func TestGetTrends_DailyTimeSeries_ReadsV2(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	ctx := context.Background()
	store := analytics.NewStore(env.DB.Conn())

	user := testutil.CreateTestUser(t, env, "v2-daily@test.com", "V2 Daily User")
	s1 := testutil.CreateTestSession(t, env, user.ID, "v2-daily-1")
	s2 := testutil.CreateTestSession(t, env, user.ID, "v2-daily-2")
	testutil.CreateTestSession(t, env, user.ID, "no-card-daily")

	// v2 cards carrying the four token counts + cost.
	if err := store.UpsertCards(ctx, &analytics.Cards{
		TokensV2: v2TokensCard(s1, 1000, 500, 100, 200, 0.50),
	}); err != nil {
		t.Fatalf("UpsertCards (s1) failed: %v", err)
	}
	if err := store.UpsertCards(ctx, &analytics.Cards{
		TokensV2: v2TokensCard(s2, 2000, 1000, 200, 400, 1.00),
	}); err != nil {
		t.Fatalf("UpsertCards (s2) failed: %v", err)
	}

	now := time.Now().UTC()
	req := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}

	response, err := store.GetTrends(ctx, user.ID, req)
	if err != nil {
		t.Fatalf("GetTrends failed: %v", err)
	}
	tok := response.Cards.Tokens
	if tok == nil {
		t.Fatal("expected Tokens card to be non-nil")
	}

	// Sums across the two v2 sessions.
	if tok.TotalInputTokens != 3000 {
		t.Errorf("TotalInputTokens = %d, want 3000 (v2 sums)", tok.TotalInputTokens)
	}
	if tok.TotalOutputTokens != 1500 {
		t.Errorf("TotalOutputTokens = %d, want 1500", tok.TotalOutputTokens)
	}
	if tok.TotalCacheCreationTokens != 300 {
		t.Errorf("TotalCacheCreationTokens = %d, want 300 (from v2 total_cache_creation)", tok.TotalCacheCreationTokens)
	}
	if tok.TotalCacheReadTokens != 600 {
		t.Errorf("TotalCacheReadTokens = %d, want 600 (from v2 total_cache_read)", tok.TotalCacheReadTokens)
	}
	if tok.TotalCostUSD != "1.5" {
		t.Errorf("TotalCostUSD = %s, want 1.5", tok.TotalCostUSD)
	}
}

// TestGetTrends_TopSessions_ReadsV2 pins 37cg: the costliest-sessions card
// ranks on session_card_tokens_v2 (data->>'total_cost_usd'). Two sessions with
// v2 cards rank by their v2 cost; a third session with no tokens card is
// absent.
func TestGetTrends_TopSessions_ReadsV2(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	ctx := context.Background()
	store := analytics.NewStore(env.DB.Conn())

	user := testutil.CreateTestUser(t, env, "v2-top@test.com", "V2 Top User")
	cheap := testutil.CreateTestSession(t, env, user.ID, "v2-cheap")
	pricey := testutil.CreateTestSession(t, env, user.ID, "v2-pricey")
	testutil.CreateTestSession(t, env, user.ID, "no-card-top")

	if err := store.UpsertCards(ctx, &analytics.Cards{TokensV2: v2CostCard(cheap, 0.50)}); err != nil {
		t.Fatalf("UpsertCards (cheap) failed: %v", err)
	}
	if err := store.UpsertCards(ctx, &analytics.Cards{TokensV2: v2CostCard(pricey, 1.00)}); err != nil {
		t.Fatalf("UpsertCards (pricey) failed: %v", err)
	}

	now := time.Now().UTC()
	req := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}

	response, err := store.GetTrends(ctx, user.ID, req)
	if err != nil {
		t.Fatalf("GetTrends failed: %v", err)
	}
	if response.Cards.TopSessions == nil {
		t.Fatal("expected TopSessions card to be non-nil")
	}
	got := response.Cards.TopSessions.Sessions
	if len(got) != 2 {
		t.Fatalf("TopSessions length = %d, want 2 (card-less session excluded)", len(got))
	}
	if got[0].EstimatedCostUSD != "1" {
		t.Errorf("TopSessions[0].EstimatedCostUSD = %s, want 1 (from v2)", got[0].EstimatedCostUSD)
	}
	if got[1].EstimatedCostUSD != "0.5" {
		t.Errorf("TopSessions[1].EstimatedCostUSD = %s, want 0.5 (from v2)", got[1].EstimatedCostUSD)
	}
}

func TestGetTrends_RepoFilter(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-repo@test.com", "Trends Repo User")
	ctx := context.Background()

	// Create session with git info
	sessionID := testutil.CreateTestSessionWithGitInfo(t, env, user.ID, "test-session-repo", "org/repo1")

	store := analytics.NewStore(env.DB.Conn())

	// Insert tokens card
	err := store.UpsertCards(ctx, &analytics.Cards{TokensV2: v2TokensCard(sessionID, 1000, 500, 0, 0, 0.50)})
	if err != nil {
		t.Fatalf("UpsertCards failed: %v", err)
	}

	now := time.Now().UTC()

	// Filter by matching repo
	req := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{"org/repo1"},
		IncludeNoRepo: false,
	}

	response, err := store.GetTrends(ctx, user.ID, req)
	if err != nil {
		t.Fatalf("GetTrends (matching repo) failed: %v", err)
	}

	if response.SessionCount != 1 {
		t.Errorf("SessionCount (matching repo) = %d, want 1", response.SessionCount)
	}

	// Filter by non-matching repo
	req2 := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{"org/other-repo"},
		IncludeNoRepo: false,
	}

	response2, err := store.GetTrends(ctx, user.ID, req2)
	if err != nil {
		t.Fatalf("GetTrends (non-matching repo) failed: %v", err)
	}

	if response2.SessionCount != 0 {
		t.Errorf("SessionCount (non-matching repo) = %d, want 0", response2.SessionCount)
	}
}

func TestGetTrends_DateRange(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-dates@test.com", "Trends Dates User")
	ctx := context.Background()

	// Create sessions with different dates (we'll use the default first_seen = NOW())
	_ = testutil.CreateTestSession(t, env, user.ID, "test-session-today")

	store := analytics.NewStore(env.DB.Conn())

	now := time.Now().UTC()

	// Query for today only (UTC midnight to midnight)
	todayMidnight := now.Truncate(24 * time.Hour)
	req := analytics.TrendsRequest{
		StartTS:       todayMidnight.Unix(),
		EndTS:         todayMidnight.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}

	response, err := store.GetTrends(ctx, user.ID, req)
	if err != nil {
		t.Fatalf("GetTrends (today) failed: %v", err)
	}

	if response.SessionCount != 1 {
		t.Errorf("SessionCount = %d, want 1", response.SessionCount)
	}

	// Query for yesterday (should be empty)
	yesterdayMidnight := todayMidnight.Add(-24 * time.Hour)
	req2 := analytics.TrendsRequest{
		StartTS:       yesterdayMidnight.Unix(),
		EndTS:         todayMidnight.Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}

	response2, err := store.GetTrends(ctx, user.ID, req2)
	if err != nil {
		t.Fatalf("GetTrends (yesterday) failed: %v", err)
	}

	if response2.SessionCount != 0 {
		t.Errorf("SessionCount (yesterday) = %d, want 0", response2.SessionCount)
	}
}

func TestGetTrends_RepoFilterScenarios(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-repo-scenarios@test.com", "Trends Repo Scenarios User")
	ctx := context.Background()

	// Create session WITH repo (repo1)
	sessionWithRepo1 := testutil.CreateTestSessionWithGitInfo(t, env, user.ID, "session-with-repo1", "org/repo1")
	// Create session WITH different repo (repo2)
	sessionWithRepo2 := testutil.CreateTestSessionWithGitInfo(t, env, user.ID, "session-with-repo2", "org/repo2")
	// Create session WITHOUT repo
	sessionNoRepo := testutil.CreateTestSession(t, env, user.ID, "session-no-repo")

	store := analytics.NewStore(env.DB.Conn())

	// Insert tokens cards for all sessions so we can verify aggregation
	for i, sid := range []string{sessionWithRepo1, sessionWithRepo2, sessionNoRepo} {
		err := store.UpsertCards(ctx, &analytics.Cards{TokensV2: v2TokensCard(sid, int64(1000*(i+1)), int64(500*(i+1)), 0, 0, 0.50*float64(i+1))})
		if err != nil {
			t.Fatalf("UpsertCards failed: %v", err)
		}
	}

	now := time.Now().UTC()
	startTS := now.Add(-7 * 24 * time.Hour).Unix()
	endTS := now.Add(24 * time.Hour).Unix()

	t.Run("explicit all repos + includeNoRepo=true should return ALL sessions", func(t *testing.T) {
		req := analytics.TrendsRequest{
			StartTS:       startTS,
			EndTS:         endTS,
			TZOffset:      0,
			Repos:         []string{"org/repo1", "org/repo2"},
			IncludeNoRepo: true,
		}
		response, err := store.GetTrends(ctx, user.ID, req)
		if err != nil {
			t.Fatalf("GetTrends failed: %v", err)
		}
		if response.SessionCount != 3 {
			t.Errorf("SessionCount = %d, want 3", response.SessionCount)
		}
		// Total tokens: 1000+2000+3000 = 6000
		if response.Cards.Tokens.TotalInputTokens != 6000 {
			t.Errorf("TotalInputTokens = %d, want 6000", response.Cards.Tokens.TotalInputTokens)
		}
	})

	t.Run("explicit all repos + includeNoRepo=false should return only sessions WITH repos", func(t *testing.T) {
		req := analytics.TrendsRequest{
			StartTS:       startTS,
			EndTS:         endTS,
			TZOffset:      0,
			Repos:         []string{"org/repo1", "org/repo2"},
			IncludeNoRepo: false,
		}
		response, err := store.GetTrends(ctx, user.ID, req)
		if err != nil {
			t.Fatalf("GetTrends failed: %v", err)
		}
		if response.SessionCount != 2 {
			t.Errorf("SessionCount = %d, want 2 (sessions with repos only)", response.SessionCount)
		}
		// Total tokens: 1000+2000 = 3000 (repo1 + repo2, excluding no-repo)
		if response.Cards.Tokens.TotalInputTokens != 3000 {
			t.Errorf("TotalInputTokens = %d, want 3000", response.Cards.Tokens.TotalInputTokens)
		}
	})

	t.Run("empty repos + includeNoRepo=true returns ALL sessions (CF-506)", func(t *testing.T) {
		req := analytics.TrendsRequest{
			StartTS:       startTS,
			EndTS:         endTS,
			TZOffset:      0,
			Repos:         []string{},
			IncludeNoRepo: true,
		}
		response, err := store.GetTrends(ctx, user.ID, req)
		if err != nil {
			t.Fatalf("GetTrends failed: %v", err)
		}
		if response.SessionCount != 3 {
			t.Errorf("SessionCount = %d, want 3 (all sessions — empty repos means no repo filter)", response.SessionCount)
		}
		// Total tokens: 1000+2000+3000 = 6000 (repo1 + repo2 + no-repo)
		if response.Cards.Tokens.TotalInputTokens != 6000 {
			t.Errorf("TotalInputTokens = %d, want 6000", response.Cards.Tokens.TotalInputTokens)
		}
	})

	t.Run("empty repos + includeNoRepo=false returns all sessions WITH a repo (CF-506)", func(t *testing.T) {
		req := analytics.TrendsRequest{
			StartTS:       startTS,
			EndTS:         endTS,
			TZOffset:      0,
			Repos:         []string{},
			IncludeNoRepo: false,
		}
		response, err := store.GetTrends(ctx, user.ID, req)
		if err != nil {
			t.Fatalf("GetTrends failed: %v", err)
		}
		if response.SessionCount != 2 {
			t.Errorf("SessionCount = %d, want 2 (every repo-tagged session)", response.SessionCount)
		}
		// Total tokens: 1000+2000 = 3000 (repo1 + repo2)
		if response.Cards.Tokens.TotalInputTokens != 3000 {
			t.Errorf("TotalInputTokens = %d, want 3000", response.Cards.Tokens.TotalInputTokens)
		}
	})

	t.Run("specific repo + includeNoRepo=true should return matching repo AND no-repo sessions", func(t *testing.T) {
		req := analytics.TrendsRequest{
			StartTS:       startTS,
			EndTS:         endTS,
			TZOffset:      0,
			Repos:         []string{"org/repo1"},
			IncludeNoRepo: true,
		}
		response, err := store.GetTrends(ctx, user.ID, req)
		if err != nil {
			t.Fatalf("GetTrends failed: %v", err)
		}
		if response.SessionCount != 2 {
			t.Errorf("SessionCount = %d, want 2 (repo1 + no-repo)", response.SessionCount)
		}
		// Total tokens: 1000+3000 = 4000 (repo1 + no-repo)
		if response.Cards.Tokens.TotalInputTokens != 4000 {
			t.Errorf("TotalInputTokens = %d, want 4000", response.Cards.Tokens.TotalInputTokens)
		}
	})

	t.Run("specific repo + includeNoRepo=false should return only matching repo", func(t *testing.T) {
		req := analytics.TrendsRequest{
			StartTS:       startTS,
			EndTS:         endTS,
			TZOffset:      0,
			Repos:         []string{"org/repo1"},
			IncludeNoRepo: false,
		}
		response, err := store.GetTrends(ctx, user.ID, req)
		if err != nil {
			t.Fatalf("GetTrends failed: %v", err)
		}
		if response.SessionCount != 1 {
			t.Errorf("SessionCount = %d, want 1 (repo1 only)", response.SessionCount)
		}
		// Total tokens: 1000 (repo1 only)
		if response.Cards.Tokens.TotalInputTokens != 1000 {
			t.Errorf("TotalInputTokens = %d, want 1000", response.Cards.Tokens.TotalInputTokens)
		}
	})

	t.Run("multiple repos should return sessions matching any of them", func(t *testing.T) {
		req := analytics.TrendsRequest{
			StartTS:       startTS,
			EndTS:         endTS,
			TZOffset:      0,
			Repos:         []string{"org/repo1", "org/repo2"},
			IncludeNoRepo: false,
		}
		response, err := store.GetTrends(ctx, user.ID, req)
		if err != nil {
			t.Fatalf("GetTrends failed: %v", err)
		}
		if response.SessionCount != 2 {
			t.Errorf("SessionCount = %d, want 2 (repo1 + repo2)", response.SessionCount)
		}
		// Total tokens: 1000+2000 = 3000
		if response.Cards.Tokens.TotalInputTokens != 3000 {
			t.Errorf("TotalInputTokens = %d, want 3000", response.Cards.Tokens.TotalInputTokens)
		}
	})

	t.Run("non-matching repo should return no sessions", func(t *testing.T) {
		req := analytics.TrendsRequest{
			StartTS:       startTS,
			EndTS:         endTS,
			TZOffset:      0,
			Repos:         []string{"org/nonexistent"},
			IncludeNoRepo: false,
		}
		response, err := store.GetTrends(ctx, user.ID, req)
		if err != nil {
			t.Fatalf("GetTrends failed: %v", err)
		}
		if response.SessionCount != 0 {
			t.Errorf("SessionCount = %d, want 0", response.SessionCount)
		}
	})
}

func TestGetTrends_DifferentUsers(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user1 := testutil.CreateTestUser(t, env, "trends-user1@test.com", "User 1")
	user2 := testutil.CreateTestUser(t, env, "trends-user2@test.com", "User 2")
	ctx := context.Background()

	// Create session for user 1 only
	_ = testutil.CreateTestSession(t, env, user1.ID, "test-session-user1")

	store := analytics.NewStore(env.DB.Conn())

	now := time.Now().UTC()
	req := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}

	// User 1 should see the session
	response1, err := store.GetTrends(ctx, user1.ID, req)
	if err != nil {
		t.Fatalf("GetTrends (user 1) failed: %v", err)
	}
	if response1.SessionCount != 1 {
		t.Errorf("User 1 SessionCount = %d, want 1", response1.SessionCount)
	}

	// User 2 should not see the session
	response2, err := store.GetTrends(ctx, user2.ID, req)
	if err != nil {
		t.Fatalf("GetTrends (user 2) failed: %v", err)
	}
	if response2.SessionCount != 0 {
		t.Errorf("User 2 SessionCount = %d, want 0", response2.SessionCount)
	}
}

func TestGetTrends_AgentsAndSkillsAggregation(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-agents@test.com", "Trends Agents User")
	ctx := context.Background()

	sessionID1 := testutil.CreateTestSession(t, env, user.ID, "test-session-agents-1")
	sessionID2 := testutil.CreateTestSession(t, env, user.ID, "test-session-agents-2")
	sessionID3 := testutil.CreateTestSession(t, env, user.ID, "test-session-agents-3")

	store := analytics.NewStore(env.DB.Conn())

	// Session 1: agents and skills
	err := store.UpsertCards(ctx, &analytics.Cards{
		AgentsAndSkills: &analytics.AgentsAndSkillsCardRecord{
			SessionID: sessionID1, Version: analytics.AgentsAndSkillsCardVersion, ComputedAt: time.Now().UTC(), UpToLine: 100,
			Data: analytics.AgentsAndSkillsCardData{
				TotalAgentInvocations: 5,
				TotalSkillInvocations: 3,
				AgentStats: map[string]*analytics.AgentStats{
					"Explore": {Success: 3, Errors: 1},
					"Plan":    {Success: 1, Errors: 0},
				},
				SkillStats: map[string]*analytics.SkillStats{
					"commit":    {Success: 2, Errors: 0},
					"review-pr": {Success: 1, Errors: 0},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("UpsertCards (session 1) failed: %v", err)
	}

	// Session 2: same agent names should merge
	err = store.UpsertCards(ctx, &analytics.Cards{
		AgentsAndSkills: &analytics.AgentsAndSkillsCardRecord{
			SessionID: sessionID2, Version: analytics.AgentsAndSkillsCardVersion, ComputedAt: time.Now().UTC(), UpToLine: 50,
			Data: analytics.AgentsAndSkillsCardData{
				TotalAgentInvocations: 8,
				TotalSkillInvocations: 2,
				AgentStats: map[string]*analytics.AgentStats{
					"Explore": {Success: 5, Errors: 0},
					"Bash":    {Success: 3, Errors: 0},
				},
				SkillStats: map[string]*analytics.SkillStats{
					"commit": {Success: 1, Errors: 1},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("UpsertCards (session 2) failed: %v", err)
	}

	// Session 3: no agents and skills card (should not affect totals)
	_ = sessionID3

	now := time.Now().UTC()
	req := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}

	response, err := store.GetTrends(ctx, user.ID, req)
	if err != nil {
		t.Fatalf("GetTrends failed: %v", err)
	}

	if response.Cards.AgentsAndSkills == nil {
		t.Fatal("expected AgentsAndSkills card to be non-nil")
	}

	card := response.Cards.AgentsAndSkills

	// Check totals: 5+8 = 13 agents, 3+2 = 5 skills
	if card.TotalAgentInvocations != 13 {
		t.Errorf("TotalAgentInvocations = %d, want 13", card.TotalAgentInvocations)
	}
	if card.TotalSkillInvocations != 5 {
		t.Errorf("TotalSkillInvocations = %d, want 5", card.TotalSkillInvocations)
	}

	// Check agent stats merging: Explore = (3+1) + (5+0) = 8 success, 1 error
	if explore, ok := card.AgentStats["Explore"]; !ok {
		t.Error("expected AgentStats to contain 'Explore'")
	} else {
		if explore.Success != 8 {
			t.Errorf("Explore.Success = %d, want 8", explore.Success)
		}
		if explore.Errors != 1 {
			t.Errorf("Explore.Errors = %d, want 1", explore.Errors)
		}
	}

	// Check Plan only from session 1
	if plan, ok := card.AgentStats["Plan"]; !ok {
		t.Error("expected AgentStats to contain 'Plan'")
	} else if plan.Success != 1 {
		t.Errorf("Plan.Success = %d, want 1", plan.Success)
	}

	// Check Bash only from session 2
	if bash, ok := card.AgentStats["Bash"]; !ok {
		t.Error("expected AgentStats to contain 'Bash'")
	} else if bash.Success != 3 {
		t.Errorf("Bash.Success = %d, want 3", bash.Success)
	}

	// Check skill stats merging: commit = (2+0) + (1+1) = 3 success, 1 error
	if commit, ok := card.SkillStats["commit"]; !ok {
		t.Error("expected SkillStats to contain 'commit'")
	} else {
		if commit.Success != 3 {
			t.Errorf("commit.Success = %d, want 3", commit.Success)
		}
		if commit.Errors != 1 {
			t.Errorf("commit.Errors = %d, want 1", commit.Errors)
		}
	}

	// Check review-pr only from session 1
	if reviewPR, ok := card.SkillStats["review-pr"]; !ok {
		t.Error("expected SkillStats to contain 'review-pr'")
	} else if reviewPR.Success != 1 {
		t.Errorf("review-pr.Success = %d, want 1", reviewPR.Success)
	}
}

func TestGetTrends_AgentsAndSkillsEmpty(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-agents-empty@test.com", "Trends Agents Empty User")
	ctx := context.Background()

	// Create a session with no agents_and_skills card
	_ = testutil.CreateTestSession(t, env, user.ID, "test-session-no-agents")

	store := analytics.NewStore(env.DB.Conn())

	now := time.Now().UTC()
	req := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}

	response, err := store.GetTrends(ctx, user.ID, req)
	if err != nil {
		t.Fatalf("GetTrends failed: %v", err)
	}

	// AgentsAndSkills should be non-nil but with zero totals and empty maps
	if response.Cards.AgentsAndSkills == nil {
		t.Fatal("expected AgentsAndSkills card to be non-nil")
	}
	if response.Cards.AgentsAndSkills.TotalAgentInvocations != 0 {
		t.Errorf("TotalAgentInvocations = %d, want 0", response.Cards.AgentsAndSkills.TotalAgentInvocations)
	}
	if response.Cards.AgentsAndSkills.TotalSkillInvocations != 0 {
		t.Errorf("TotalSkillInvocations = %d, want 0", response.Cards.AgentsAndSkills.TotalSkillInvocations)
	}
	if len(response.Cards.AgentsAndSkills.AgentStats) != 0 {
		t.Errorf("AgentStats length = %d, want 0", len(response.Cards.AgentsAndSkills.AgentStats))
	}
	if len(response.Cards.AgentsAndSkills.SkillStats) != 0 {
		t.Errorf("SkillStats length = %d, want 0", len(response.Cards.AgentsAndSkills.SkillStats))
	}
}

func TestGetTrends_TimezoneOffset(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-tz@test.com", "Trends TZ User")
	ctx := context.Background()

	store := analytics.NewStore(env.DB.Conn())

	// Create a session at a known UTC time
	sessionID := testutil.CreateTestSession(t, env, user.ID, "test-session-tz")

	// Insert a tokens card so we have data to aggregate
	err := store.UpsertCards(ctx, &analytics.Cards{
		TokensV2: v2TokensCard(sessionID, 100, 50, 0, 0, 0.01),
	})
	if err != nil {
		t.Fatalf("UpsertCards failed: %v", err)
	}

	now := time.Now().UTC()

	// Query with UTC offset (tz_offset=0) — should find the session
	req := analytics.TrendsRequest{
		StartTS:       now.Add(-24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}
	response, err := store.GetTrends(ctx, user.ID, req)
	if err != nil {
		t.Fatalf("GetTrends (UTC) failed: %v", err)
	}
	if response.SessionCount != 1 {
		t.Errorf("SessionCount (UTC) = %d, want 1", response.SessionCount)
	}

	// Query with PST offset (tz_offset=480, UTC-8) — wide range should still find it
	req2 := analytics.TrendsRequest{
		StartTS:       now.Add(-24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      480,
		Repos:         []string{},
		IncludeNoRepo: true,
	}
	response2, err := store.GetTrends(ctx, user.ID, req2)
	if err != nil {
		t.Fatalf("GetTrends (PST) failed: %v", err)
	}
	if response2.SessionCount != 1 {
		t.Errorf("SessionCount (PST) = %d, want 1", response2.SessionCount)
	}

	// Query with JST offset (tz_offset=-540, UTC+9) — wide range should still find it
	req3 := analytics.TrendsRequest{
		StartTS:       now.Add(-24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      -540,
		Repos:         []string{},
		IncludeNoRepo: true,
	}
	response3, err := store.GetTrends(ctx, user.ID, req3)
	if err != nil {
		t.Fatalf("GetTrends (JST) failed: %v", err)
	}
	if response3.SessionCount != 1 {
		t.Errorf("SessionCount (JST) = %d, want 1", response3.SessionCount)
	}
}

func TestGetTrends_TopSessions(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-top-sessions@test.com", "Trends TopSessions User")
	ctx := context.Background()

	store := analytics.NewStore(env.DB.Conn())

	// Session 1: has summary as title, with repo, cost $5.00
	session1 := testutil.CreateTestSessionFull(t, env, user.ID, "top-session-1", testutil.TestSessionFullOpts{
		RepoURL:          "https://github.com/org/expensive-repo.git",
		Summary:          "Implement dark mode",
		FirstUserMessage: "Add dark mode to settings",
	})
	err := store.UpsertCards(ctx, &analytics.Cards{
		TokensV2: v2TokensCard(session1, 50000, 25000, 0, 0, 5.00),
		Session: &analytics.SessionCardRecord{
			SessionID: session1, Version: analytics.SessionCardVersion, ComputedAt: time.Now().UTC(), UpToLine: 100,
			Data: analytics.SessionCardData{
				DurationMs: new(int64(3600000)),
			},
		},
	})
	if err != nil {
		t.Fatalf("UpsertCards (session 1) failed: %v", err)
	}

	// Session 2: has first_user_message only (no summary), no repo, cost $10.00 (most expensive)
	session2 := testutil.CreateTestSession(t, env, user.ID, "top-session-2")
	// Set first_user_message directly
	_, err = env.DB.Exec(env.Ctx, `UPDATE sessions SET first_user_message = $1 WHERE id = $2`, "Debug auth flow", session2)
	if err != nil {
		t.Fatalf("failed to set first_user_message: %v", err)
	}
	err = store.UpsertCards(ctx, &analytics.Cards{
		TokensV2: v2TokensCard(session2, 100000, 50000, 0, 0, 10.00),
	})
	if err != nil {
		t.Fatalf("UpsertCards (session 2) failed: %v", err)
	}

	// Session 3: no title fields at all, cost $2.50
	session3 := testutil.CreateTestSession(t, env, user.ID, "top-session-3")
	err = store.UpsertCards(ctx, &analytics.Cards{
		TokensV2: v2TokensCard(session3, 25000, 12500, 0, 0, 2.50),
	})
	if err != nil {
		t.Fatalf("UpsertCards (session 3) failed: %v", err)
	}

	// Session 4: cost $0.00 (should be excluded)
	session4 := testutil.CreateTestSession(t, env, user.ID, "top-session-4")
	err = store.UpsertCards(ctx, &analytics.Cards{
		TokensV2: v2TokensCard(session4, 100, 50, 0, 0, 0.00),
	})
	if err != nil {
		t.Fatalf("UpsertCards (session 4) failed: %v", err)
	}

	now := time.Now().UTC()
	req := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{"org/expensive-repo"},
		IncludeNoRepo: true,
	}

	response, err := store.GetTrends(ctx, user.ID, req)
	if err != nil {
		t.Fatalf("GetTrends failed: %v", err)
	}

	if response.Cards.TopSessions == nil {
		t.Fatal("expected TopSessions card to be non-nil")
	}

	sessions := response.Cards.TopSessions.Sessions

	// Should have 3 sessions (session 4 with $0 cost excluded)
	if len(sessions) != 3 {
		t.Fatalf("TopSessions length = %d, want 3", len(sessions))
	}

	// Verify descending cost order: $10, $5, $2.50
	if sessions[0].EstimatedCostUSD != "10" {
		t.Errorf("sessions[0].EstimatedCostUSD = %s, want 10", sessions[0].EstimatedCostUSD)
	}
	if sessions[1].EstimatedCostUSD != "5" {
		t.Errorf("sessions[1].EstimatedCostUSD = %s, want 5", sessions[1].EstimatedCostUSD)
	}
	if sessions[2].EstimatedCostUSD != "2.5" {
		t.Errorf("sessions[2].EstimatedCostUSD = %s, want 2.5", sessions[2].EstimatedCostUSD)
	}

	// Verify title resolution
	// Session 2 ($10): first_user_message = "Debug auth flow"
	if sessions[0].Title != "Debug auth flow" {
		t.Errorf("sessions[0].Title = %q, want %q", sessions[0].Title, "Debug auth flow")
	}
	// Session 1 ($5): summary = "Implement dark mode" (takes precedence over first_user_message)
	if sessions[1].Title != "Implement dark mode" {
		t.Errorf("sessions[1].Title = %q, want %q", sessions[1].Title, "Implement dark mode")
	}
	// Session 3 ($2.50): no title fields, should fallback
	if sessions[2].Title != "Untitled session - top-sess" {
		t.Errorf("sessions[2].Title = %q, want %q", sessions[2].Title, "Untitled session - top-sess")
	}

	// Verify git_repo populated for session 1, nil for session 2
	if sessions[1].GitRepo == nil || *sessions[1].GitRepo != "org/expensive-repo" {
		t.Errorf("sessions[1].GitRepo = %v, want 'org/expensive-repo'", sessions[1].GitRepo)
	}
	if sessions[0].GitRepo != nil {
		t.Errorf("sessions[0].GitRepo = %v, want nil", sessions[0].GitRepo)
	}

	// Verify duration populated for session 1, nil for session 2
	if sessions[1].DurationMs == nil || *sessions[1].DurationMs != 3600000 {
		t.Errorf("sessions[1].DurationMs = %v, want 3600000", sessions[1].DurationMs)
	}
	if sessions[0].DurationMs != nil {
		t.Errorf("sessions[0].DurationMs = %v, want nil", sessions[0].DurationMs)
	}

	// Verify IDs are UUIDs
	if sessions[0].ID != session2 {
		t.Errorf("sessions[0].ID = %s, want %s", sessions[0].ID, session2)
	}
	if sessions[1].ID != session1 {
		t.Errorf("sessions[1].ID = %s, want %s", sessions[1].ID, session1)
	}
}

// h5c5 — the Costliest Sessions git_repo is the session's own owner/repo,
// extracted by the shared SQL fragment (db.RepoExtractExpr): trailing slashes
// and scp-style SSH remotes must yield owner/repo, never the full URL.
func TestGetTrends_TopSessions_GitRepoUsesSharedExtractor(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-top-repo@test.com", "Trends TopRepo User")
	ctx := context.Background()
	store := analytics.NewStore(env.DB.Conn())

	cases := []struct {
		externalID string
		repoURL    string
		cost       float64
		want       string
	}{
		{"top-repo-slash", "https://github.com/org/slash-repo/", 3.00, "org/slash-repo"},
		{"top-repo-gitslash", "https://github.com/org/gitslash-repo.git/", 2.00, "org/gitslash-repo"},
		{"top-repo-ssh", "git@github.com:org/ssh-repo/", 1.00, "org/ssh-repo"},
	}
	for _, c := range cases {
		id := testutil.CreateTestSessionFull(t, env, user.ID, c.externalID, testutil.TestSessionFullOpts{
			RepoURL: c.repoURL,
			Summary: c.externalID,
		})
		if err := store.UpsertCards(ctx, &analytics.Cards{
			TokensV2: v2TokensCard(id, 1000, 500, 0, 0, c.cost),
		}); err != nil {
			t.Fatalf("UpsertCards (%s) failed: %v", c.externalID, err)
		}
	}

	now := time.Now().UTC()
	response, err := store.GetTrends(ctx, user.ID, analytics.TrendsRequest{
		StartTS: now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:   now.Add(24 * time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("GetTrends failed: %v", err)
	}
	if response.Cards.TopSessions == nil {
		t.Fatal("expected TopSessions card to be non-nil")
	}
	sessions := response.Cards.TopSessions.Sessions
	if len(sessions) != len(cases) {
		t.Fatalf("TopSessions length = %d, want %d", len(sessions), len(cases))
	}
	// Cases are listed in descending cost order, matching the card's order.
	for i, c := range cases {
		if sessions[i].GitRepo == nil {
			t.Errorf("%s: GitRepo = nil, want %q", c.repoURL, c.want)
		} else if *sessions[i].GitRepo != c.want {
			t.Errorf("%s: GitRepo = %q, want %q", c.repoURL, *sessions[i].GitRepo, c.want)
		}
	}
}

func TestGetTrends_TopSessionsEmpty(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-top-empty@test.com", "Trends TopEmpty User")
	ctx := context.Background()

	// Create a session with no tokens card
	_ = testutil.CreateTestSession(t, env, user.ID, "session-no-tokens")

	store := analytics.NewStore(env.DB.Conn())

	now := time.Now().UTC()
	req := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}

	response, err := store.GetTrends(ctx, user.ID, req)
	if err != nil {
		t.Fatalf("GetTrends failed: %v", err)
	}

	if response.Cards.TopSessions == nil {
		t.Fatal("expected TopSessions card to be non-nil")
	}
	if len(response.Cards.TopSessions.Sessions) != 0 {
		t.Errorf("TopSessions.Sessions length = %d, want 0", len(response.Cards.TopSessions.Sessions))
	}
}

// TestGetTrends_TopSessions_PerProvider pins that the /trends top_sessions
// response carries a canonical `provider` value per row, regardless of which
// session_type variant exists in the database. Legacy 'Claude Code' rows
// must surface as 'claude-code' — models.NormalizeProvider runs at the Scan site
// per CLAUDE.md.
func TestGetTrends_TopSessions_PerProvider(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-top-providers@test.com", "Trends Providers User")
	ctx := context.Background()
	store := analytics.NewStore(env.DB.Conn())

	// Three sessions, distinct costs (descending: $9, $6, $3) so the top_sessions
	// order is deterministic and we can index by row.
	codexSession := testutil.CreateTestSessionWithProvider(t, env, user.ID, "top-prov-codex", "codex")
	claudeSession := testutil.CreateTestSessionWithProvider(t, env, user.ID, "top-prov-claude", "claude-code")
	legacySession := testutil.CreateTestSessionLegacyClaudeCode(t, env, user.ID, "top-prov-legacy")

	seed := func(t *testing.T, sessionID string, cost float64) {
		t.Helper()
		err := store.UpsertCards(ctx, &analytics.Cards{
			TokensV2: v2TokensCard(sessionID, 0, 0, 0, 0, cost),
		})
		if err != nil {
			t.Fatalf("UpsertCards (%s) failed: %v", sessionID, err)
		}
	}
	seed(t, codexSession, 9.00)
	seed(t, claudeSession, 6.00)
	seed(t, legacySession, 3.00)

	now := time.Now().UTC()
	req := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}

	response, err := store.GetTrends(ctx, user.ID, req)
	if err != nil {
		t.Fatalf("GetTrends failed: %v", err)
	}
	if response.Cards.TopSessions == nil {
		t.Fatal("expected TopSessions card to be non-nil")
	}
	sessions := response.Cards.TopSessions.Sessions
	if len(sessions) != 3 {
		t.Fatalf("TopSessions length = %d, want 3", len(sessions))
	}

	// Expected order by descending cost: codex ($9), claude-code ($6), legacy → claude-code ($3).
	cases := []struct {
		index            int
		wantProvider     string
		wantSessionID    string
		seededWithLegacy bool
	}{
		{0, "codex", codexSession, false},
		{1, "claude-code", claudeSession, false},
		{2, "claude-code", legacySession, true},
	}
	for _, c := range cases {
		got := sessions[c.index]
		if got.ID != c.wantSessionID {
			t.Errorf("sessions[%d].ID = %s, want %s", c.index, got.ID, c.wantSessionID)
		}
		if got.Provider != c.wantProvider {
			label := c.wantProvider
			if c.seededWithLegacy {
				label = "normalized from 'Claude Code' → 'claude-code'"
			}
			t.Errorf("sessions[%d].Provider = %q, want %q (%s)", c.index, got.Provider, c.wantProvider, label)
		}
	}
}

// TestGetTrends_ProviderFilter (CF-424) covers the wire and SQL semantics
// of TrendsRequest.Providers across the five card aggregations and the
// new top-level ProvidersPresent field.
//
// Scenarios:
//  1. nil filter, mixed dataset → all sessions, ProvidersPresent = ["claude-code","codex"].
//  2. ["claude-code"] → only claude-code; ProvidersPresent = ["claude-code"].
//  3. ["codex"] → only codex; ProvidersPresent = ["codex"].
//  4. ["claude-code"] with a legacy 'Claude Code' row → expansion includes it; deduped to "claude-code".
//  5. ["claude-code","codex"] → same result as nil (full set).
func TestGetTrends_ProviderFilter(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-provider-filter@test.com", "Trends Provider User")
	ctx := context.Background()
	store := analytics.NewStore(env.DB.Conn())

	// Three sessions: one Claude (canonical), one Claude (legacy form), one Codex.
	// Distinct costs make TopSessions order deterministic.
	claudeSession := testutil.CreateTestSessionWithProvider(t, env, user.ID, "trends-pf-claude", "claude-code")
	legacySession := testutil.CreateTestSessionLegacyClaudeCode(t, env, user.ID, "trends-pf-legacy")
	codexSession := testutil.CreateTestSessionWithProvider(t, env, user.ID, "trends-pf-codex", "codex")

	seedTokens := func(t *testing.T, sessionID string, input, output int64, cost float64) {
		t.Helper()
		err := store.UpsertCards(ctx, &analytics.Cards{
			TokensV2: v2TokensCard(sessionID, input, output, 0, 0, cost),
		})
		if err != nil {
			t.Fatalf("UpsertCards (%s): %v", sessionID, err)
		}
	}
	// Costs are distinct and sorted so we can assert ordering by indexing.
	seedTokens(t, codexSession, 3000, 1500, 9.00)  // Codex: cost #1
	seedTokens(t, claudeSession, 2000, 1000, 6.00) // Claude canonical: cost #2
	seedTokens(t, legacySession, 1000, 500, 3.00)  // Claude legacy: cost #3

	now := time.Now().UTC()
	baseReq := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}

	// wantPerProviderEntry captures the expected aggregated values for a single
	// canonical provider in Tokens.PerProvider. Cost is a decimal string for
	// parity with the wire format (decimal.String()). CF-435.
	type wantPerProviderEntry struct {
		input         int64
		output        int64
		cacheCreation int64
		cacheRead     int64
		costUSD       string
	}

	cases := []struct {
		name                 string
		providers            []string
		wantSessionCount     int
		wantInputTokens      int64
		wantProvidersPresent []string
		// wantTopProviders is the expected Provider values on TopSessions rows,
		// in descending cost order (after normalization).
		wantTopProviders []string
		// wantPerProvider is the expected Tokens.PerProvider map (CF-435).
		// Keys are canonical provider ids; legacy 'Claude Code' rows fold into
		// the 'claude-code' entry server-side.
		wantPerProvider map[string]wantPerProviderEntry
	}{
		{
			name:                 "nil filter — all sessions",
			providers:            nil,
			wantSessionCount:     3,
			wantInputTokens:      6000,
			wantProvidersPresent: []string{"claude-code", "codex"},
			wantTopProviders:     []string{"codex", "claude-code", "claude-code"},
			wantPerProvider: map[string]wantPerProviderEntry{
				"claude-code": {input: 3000, output: 1500, costUSD: "9"}, // canonical 2000+1000 + legacy 1000+500
				"codex":       {input: 3000, output: 1500, costUSD: "9"},
			},
		},
		{
			name:                 "claude-code only — excludes codex, includes legacy",
			providers:            []string{"claude-code"},
			wantSessionCount:     2,
			wantInputTokens:      3000,
			wantProvidersPresent: []string{"claude-code"},
			wantTopProviders:     []string{"claude-code", "claude-code"},
			wantPerProvider: map[string]wantPerProviderEntry{
				"claude-code": {input: 3000, output: 1500, costUSD: "9"},
			},
		},
		{
			name:                 "codex only — excludes claude-code and legacy",
			providers:            []string{"codex"},
			wantSessionCount:     1,
			wantInputTokens:      3000,
			wantProvidersPresent: []string{"codex"},
			wantTopProviders:     []string{"codex"},
			wantPerProvider: map[string]wantPerProviderEntry{
				"codex": {input: 3000, output: 1500, costUSD: "9"},
			},
		},
		{
			name:                 "both providers selected — same as nil filter",
			providers:            []string{"claude-code", "codex"},
			wantSessionCount:     3,
			wantInputTokens:      6000,
			wantProvidersPresent: []string{"claude-code", "codex"},
			wantTopProviders:     []string{"codex", "claude-code", "claude-code"},
			wantPerProvider: map[string]wantPerProviderEntry{
				"claude-code": {input: 3000, output: 1500, costUSD: "9"},
				"codex":       {input: 3000, output: 1500, costUSD: "9"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := baseReq
			req.Providers = tc.providers

			resp, err := store.GetTrends(ctx, user.ID, req)
			if err != nil {
				t.Fatalf("GetTrends: %v", err)
			}

			if resp.SessionCount != tc.wantSessionCount {
				t.Errorf("SessionCount = %d, want %d", resp.SessionCount, tc.wantSessionCount)
			}

			if resp.Cards.Overview == nil {
				t.Fatal("expected Overview card")
			}
			if resp.Cards.Overview.SessionCount != tc.wantSessionCount {
				t.Errorf("Overview.SessionCount = %d, want %d", resp.Cards.Overview.SessionCount, tc.wantSessionCount)
			}

			if resp.Cards.Tokens == nil {
				t.Fatal("expected Tokens card")
			}
			if resp.Cards.Tokens.TotalInputTokens != tc.wantInputTokens {
				t.Errorf("Tokens.TotalInputTokens = %d, want %d", resp.Cards.Tokens.TotalInputTokens, tc.wantInputTokens)
			}

			if !equalStringSlices(resp.ProvidersPresent, tc.wantProvidersPresent) {
				t.Errorf("ProvidersPresent = %v, want %v", resp.ProvidersPresent, tc.wantProvidersPresent)
			}

			if resp.Cards.TopSessions == nil {
				t.Fatal("expected TopSessions card")
			}
			gotTopProviders := make([]string, 0, len(resp.Cards.TopSessions.Sessions))
			for _, s := range resp.Cards.TopSessions.Sessions {
				gotTopProviders = append(gotTopProviders, s.Provider)
			}
			if !equalStringSlices(gotTopProviders, tc.wantTopProviders) {
				t.Errorf("TopSessions providers = %v, want %v", gotTopProviders, tc.wantTopProviders)
			}

			// CF-435: Tokens.PerProvider must mirror the filtered, normalized
			// session_type set. Legacy 'Claude Code' rows fold into 'claude-code'
			// server-side via models.NormalizeProvider at the Scan site.
			if resp.Cards.Tokens.PerProvider == nil {
				t.Fatal("Tokens.PerProvider must be non-nil (empty map, not nil)")
			}
			gotKeys := make([]string, 0, len(resp.Cards.Tokens.PerProvider))
			for k := range resp.Cards.Tokens.PerProvider {
				gotKeys = append(gotKeys, k)
			}
			sort.Strings(gotKeys)
			wantKeys := make([]string, 0, len(tc.wantPerProvider))
			for k := range tc.wantPerProvider {
				wantKeys = append(wantKeys, k)
			}
			sort.Strings(wantKeys)
			if !equalStringSlices(gotKeys, wantKeys) {
				t.Errorf("Tokens.PerProvider keys = %v, want %v", gotKeys, wantKeys)
			}
			for provider, want := range tc.wantPerProvider {
				got, ok := resp.Cards.Tokens.PerProvider[provider]
				if !ok {
					t.Errorf("Tokens.PerProvider[%q] missing", provider)
					continue
				}
				if got.TotalInputTokens != want.input {
					t.Errorf("Tokens.PerProvider[%q].TotalInputTokens = %d, want %d", provider, got.TotalInputTokens, want.input)
				}
				if got.TotalOutputTokens != want.output {
					t.Errorf("Tokens.PerProvider[%q].TotalOutputTokens = %d, want %d", provider, got.TotalOutputTokens, want.output)
				}
				if got.TotalCacheCreationTokens != want.cacheCreation {
					t.Errorf("Tokens.PerProvider[%q].TotalCacheCreationTokens = %d, want %d", provider, got.TotalCacheCreationTokens, want.cacheCreation)
				}
				if got.TotalCacheReadTokens != want.cacheRead {
					t.Errorf("Tokens.PerProvider[%q].TotalCacheReadTokens = %d, want %d", provider, got.TotalCacheReadTokens, want.cacheRead)
				}
				if got.TotalCostUSD != want.costUSD {
					t.Errorf("Tokens.PerProvider[%q].TotalCostUSD = %q, want %q", provider, got.TotalCostUSD, want.costUSD)
				}
			}
		})
	}
}

// TestGetTrends_ProvidersPresent_EmptyRange pins that ProvidersPresent is a
// non-nil empty slice (not nil) when the filtered range contains zero sessions,
// so JSON serialization yields `[]` rather than `null`.
func TestGetTrends_ProvidersPresent_EmptyRange(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-pp-empty@test.com", "Trends PP Empty User")
	ctx := context.Background()
	store := analytics.NewStore(env.DB.Conn())

	now := time.Now().UTC()
	req := analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	}

	resp, err := store.GetTrends(ctx, user.ID, req)
	if err != nil {
		t.Fatalf("GetTrends: %v", err)
	}

	if resp.ProvidersPresent == nil {
		t.Fatal("ProvidersPresent must be non-nil even when empty (JSON []) ")
	}
	if len(resp.ProvidersPresent) != 0 {
		t.Errorf("ProvidersPresent = %v, want empty slice", resp.ProvidersPresent)
	}

	// CF-435: Tokens.PerProvider must also be a non-nil empty map (not nil)
	// so JSON serialization yields `{}` rather than `null` in the empty case.
	if resp.Cards.Tokens == nil {
		t.Fatal("Tokens card must be non-nil")
	}
	if resp.Cards.Tokens.PerProvider == nil {
		t.Fatal("Tokens.PerProvider must be non-nil even when empty (JSON {})")
	}
	if len(resp.Cards.Tokens.PerProvider) != 0 {
		t.Errorf("Tokens.PerProvider = %v, want empty map", resp.Cards.Tokens.PerProvider)
	}
}

// TestGetTrends_TokensPerProvider_LegacyAliasFold (CF-435) pins that the
// per-provider tokens breakdown folds legacy 'Claude Code' session_type rows
// into the canonical 'claude-code' key server-side. The Scan site applies
// models.NormalizeProvider; both legacy and canonical Claude rows accumulate
// into one entry so the wire surface only exposes canonical provider ids.
func TestGetTrends_TokensPerProvider_LegacyAliasFold(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-tpp-alias-fold@test.com", "Trends PerProvider Alias Fold User")
	ctx := context.Background()
	store := analytics.NewStore(env.DB.Conn())

	claudeSession := testutil.CreateTestSessionWithProvider(t, env, user.ID, "tpp-claude", "claude-code")
	legacySession := testutil.CreateTestSessionLegacyClaudeCode(t, env, user.ID, "tpp-legacy")
	codexSession := testutil.CreateTestSessionWithProvider(t, env, user.ID, "tpp-codex", "codex")

	seed := func(t *testing.T, sessionID string, input, output, cacheCreation, cacheRead int64, cost float64) {
		t.Helper()
		err := store.UpsertCards(ctx, &analytics.Cards{
			TokensV2: v2TokensCard(sessionID, input, output, cacheCreation, cacheRead, cost),
		})
		if err != nil {
			t.Fatalf("UpsertCards (%s): %v", sessionID, err)
		}
	}
	seed(t, claudeSession, 2000, 1000, 500, 1000, 6.00)
	seed(t, legacySession, 1000, 500, 250, 500, 3.00)
	seed(t, codexSession, 3000, 1500, 0, 2000, 9.00) // Codex has no cache-write by design.

	now := time.Now().UTC()
	resp, err := store.GetTrends(ctx, user.ID, analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	})
	if err != nil {
		t.Fatalf("GetTrends: %v", err)
	}

	if resp.Cards.Tokens == nil {
		t.Fatal("Tokens card must be non-nil")
	}
	pp := resp.Cards.Tokens.PerProvider
	if pp == nil {
		t.Fatal("Tokens.PerProvider must be non-nil")
	}

	// Exactly two canonical keys; legacy 'Claude Code' must NOT appear.
	if _, hasLegacyKey := pp["Claude Code"]; hasLegacyKey {
		t.Error("Tokens.PerProvider must not expose legacy 'Claude Code' key — should fold into 'claude-code'")
	}
	wantKeys := []string{"claude-code", "codex"}
	gotKeys := make([]string, 0, len(pp))
	for k := range pp {
		gotKeys = append(gotKeys, k)
	}
	sort.Strings(gotKeys)
	if !equalStringSlices(gotKeys, wantKeys) {
		t.Fatalf("Tokens.PerProvider keys = %v, want %v", gotKeys, wantKeys)
	}

	// claude-code entry = canonical + legacy sums.
	claudeEntry := pp["claude-code"]
	if claudeEntry == nil {
		t.Fatal("Tokens.PerProvider['claude-code'] is nil")
	}
	if claudeEntry.TotalInputTokens != 3000 {
		t.Errorf("claude-code.TotalInputTokens = %d, want 3000 (2000+1000)", claudeEntry.TotalInputTokens)
	}
	if claudeEntry.TotalOutputTokens != 1500 {
		t.Errorf("claude-code.TotalOutputTokens = %d, want 1500 (1000+500)", claudeEntry.TotalOutputTokens)
	}
	if claudeEntry.TotalCacheCreationTokens != 750 {
		t.Errorf("claude-code.TotalCacheCreationTokens = %d, want 750 (500+250)", claudeEntry.TotalCacheCreationTokens)
	}
	if claudeEntry.TotalCacheReadTokens != 1500 {
		t.Errorf("claude-code.TotalCacheReadTokens = %d, want 1500 (1000+500)", claudeEntry.TotalCacheReadTokens)
	}
	if claudeEntry.TotalCostUSD != "9" {
		t.Errorf("claude-code.TotalCostUSD = %q, want %q (6.00+3.00)", claudeEntry.TotalCostUSD, "9")
	}

	// codex entry = codex session alone.
	codexEntry := pp["codex"]
	if codexEntry == nil {
		t.Fatal("Tokens.PerProvider['codex'] is nil")
	}
	if codexEntry.TotalInputTokens != 3000 {
		t.Errorf("codex.TotalInputTokens = %d, want 3000", codexEntry.TotalInputTokens)
	}
	if codexEntry.TotalOutputTokens != 1500 {
		t.Errorf("codex.TotalOutputTokens = %d, want 1500", codexEntry.TotalOutputTokens)
	}
	if codexEntry.TotalCacheCreationTokens != 0 {
		t.Errorf("codex.TotalCacheCreationTokens = %d, want 0", codexEntry.TotalCacheCreationTokens)
	}
	if codexEntry.TotalCacheReadTokens != 2000 {
		t.Errorf("codex.TotalCacheReadTokens = %d, want 2000", codexEntry.TotalCacheReadTokens)
	}
	if codexEntry.TotalCostUSD != "9" {
		t.Errorf("codex.TotalCostUSD = %q, want %q", codexEntry.TotalCostUSD, "9")
	}
}

// TestGetTrends_CodexCodeActivityAggregation (CF-444) pins the cross-provider
// behavior of the Activity card when a mixed Claude + Codex window is in play:
//
//   - Files Modified / Lines Added / Lines Removed accumulate from BOTH providers.
//   - Files Read accumulates from Claude only here, because this fixture's
//     Codex rows are <=0.130.0 sessions, which record no parsed_cmd and so
//     carry FilesRead=0. >=0.149.1 Codex sessions do contribute reads (m2ky).
//   - DailySessionCounts[i].PerProvider exposes a canonical-id-keyed map per day
//     so the frontend can render stacked bars (mirrors DailyCostPoint.PerProvider
//     from the Tokens card).
//   - ProvidersPresent enumerates the canonical providers in the window.
func TestGetTrends_CodexCodeActivityAggregation(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-cf444-mixed@test.com", "Trends CF-444 Mixed User")
	ctx := context.Background()
	store := analytics.NewStore(env.DB.Conn())

	claudeSession := testutil.CreateTestSessionWithProvider(t, env, user.ID, "cf444-claude", "claude-code")
	codexSession := testutil.CreateTestSessionWithProvider(t, env, user.ID, "cf444-codex", "codex")

	seedActivity := func(t *testing.T, sessionID string, read, modified, added, removed int) {
		t.Helper()
		err := store.UpsertCards(ctx, &analytics.Cards{
			CodeActivity: &analytics.CodeActivityCardRecord{
				SessionID: sessionID, Version: analytics.CodeActivityCardVersion, ComputedAt: time.Now().UTC(), UpToLine: 100,
				Data: analytics.CodeActivityCardData{
					FilesRead:     read,
					FilesModified: modified,
					LinesAdded:    added,
					LinesRemoved:  removed,
				},
			},
		})
		if err != nil {
			t.Fatalf("UpsertCards (%s): %v", sessionID, err)
		}
	}
	seedActivity(t, claudeSession, 10, 5, 100, 50)
	seedActivity(t, codexSession, 0, 3, 80, 30)

	now := time.Now().UTC()
	resp, err := store.GetTrends(ctx, user.ID, analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	})
	if err != nil {
		t.Fatalf("GetTrends: %v", err)
	}

	if resp.Cards.Activity == nil {
		t.Fatal("Activity card must be non-nil")
	}
	if got, want := resp.Cards.Activity.TotalFilesRead, 10; got != want {
		t.Errorf("TotalFilesRead = %d, want %d (Claude-only)", got, want)
	}
	if got, want := resp.Cards.Activity.TotalFilesModified, 8; got != want {
		t.Errorf("TotalFilesModified = %d, want %d (5 Claude + 3 Codex)", got, want)
	}
	if got, want := resp.Cards.Activity.TotalLinesAdded, 180; got != want {
		t.Errorf("TotalLinesAdded = %d, want %d (100 Claude + 80 Codex)", got, want)
	}
	if got, want := resp.Cards.Activity.TotalLinesRemoved, 80; got != want {
		t.Errorf("TotalLinesRemoved = %d, want %d (50 Claude + 30 Codex)", got, want)
	}

	wantProviders := []string{"claude-code", "codex"}
	if !equalStringSlices(resp.ProvidersPresent, wantProviders) {
		t.Errorf("ProvidersPresent = %v, want %v", resp.ProvidersPresent, wantProviders)
	}

	// Locate today's daily entry (the only day with sessions) and assert per_provider.
	today := time.Now().UTC().Format("2006-01-02")
	var todayEntry *analytics.DailySessionCount
	for i := range resp.Cards.Activity.DailySessionCounts {
		if resp.Cards.Activity.DailySessionCounts[i].Date == today {
			todayEntry = &resp.Cards.Activity.DailySessionCounts[i]
			break
		}
	}
	if todayEntry == nil {
		t.Fatalf("DailySessionCounts has no entry for %s (got %v)", today, resp.Cards.Activity.DailySessionCounts)
	}
	if todayEntry.SessionCount != 2 {
		t.Errorf("DailySessionCounts[%s].SessionCount = %d, want 2", today, todayEntry.SessionCount)
	}
	if todayEntry.PerProvider == nil {
		t.Fatalf("DailySessionCounts[%s].PerProvider must be non-nil even when empty (JSON {})", today)
	}
	if got, want := todayEntry.PerProvider["claude-code"], 1; got != want {
		t.Errorf("PerProvider[claude-code] = %d, want %d", got, want)
	}
	if got, want := todayEntry.PerProvider["codex"], 1; got != want {
		t.Errorf("PerProvider[codex] = %d, want %d", got, want)
	}

	// Empty days must still carry a non-nil PerProvider map so JSON yields `{}`
	// rather than `null` — mirrors the Tokens card's DailyCostPoint contract.
	for _, d := range resp.Cards.Activity.DailySessionCounts {
		if d.PerProvider == nil {
			t.Errorf("DailySessionCounts[%s].PerProvider is nil, want non-nil (even for empty days)", d.Date)
		}
	}
}

// TestGetTrends_CodexOnlyFilesReadZero (CF-444) pins that a Codex-only window
// produces TotalFilesRead == 0 (Codex contributes 0 by design), ProvidersPresent
// == ["codex"], and the daily per_provider map carries a 'codex' entry.
func TestGetTrends_CodexOnlyFilesReadZero(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-cf444-codex-only@test.com", "Trends CF-444 Codex Only User")
	ctx := context.Background()
	store := analytics.NewStore(env.DB.Conn())

	codexSession := testutil.CreateTestSessionWithProvider(t, env, user.ID, "cf444-codex-only", "codex")

	err := store.UpsertCards(ctx, &analytics.Cards{
		CodeActivity: &analytics.CodeActivityCardRecord{
			SessionID: codexSession, Version: analytics.CodeActivityCardVersion, ComputedAt: time.Now().UTC(), UpToLine: 100,
			Data: analytics.CodeActivityCardData{
				FilesRead:     0,
				FilesModified: 3,
				LinesAdded:    80,
				LinesRemoved:  30,
			},
		},
	})
	if err != nil {
		t.Fatalf("UpsertCards: %v", err)
	}

	now := time.Now().UTC()
	resp, err := store.GetTrends(ctx, user.ID, analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		TZOffset:      0,
		Repos:         []string{},
		IncludeNoRepo: true,
	})
	if err != nil {
		t.Fatalf("GetTrends: %v", err)
	}

	if resp.Cards.Activity == nil {
		t.Fatal("Activity card must be non-nil")
	}
	if got := resp.Cards.Activity.TotalFilesRead; got != 0 {
		t.Errorf("TotalFilesRead = %d, want 0 (<=0.130.0 Codex rollouts report no reads)", got)
	}
	if got, want := resp.Cards.Activity.TotalFilesModified, 3; got != want {
		t.Errorf("TotalFilesModified = %d, want %d", got, want)
	}
	if got, want := resp.Cards.Activity.TotalLinesAdded, 80; got != want {
		t.Errorf("TotalLinesAdded = %d, want %d", got, want)
	}
	if got, want := resp.Cards.Activity.TotalLinesRemoved, 30; got != want {
		t.Errorf("TotalLinesRemoved = %d, want %d", got, want)
	}

	wantProviders := []string{"codex"}
	if !equalStringSlices(resp.ProvidersPresent, wantProviders) {
		t.Errorf("ProvidersPresent = %v, want %v", resp.ProvidersPresent, wantProviders)
	}

	today := time.Now().UTC().Format("2006-01-02")
	var todayEntry *analytics.DailySessionCount
	for i := range resp.Cards.Activity.DailySessionCounts {
		if resp.Cards.Activity.DailySessionCounts[i].Date == today {
			todayEntry = &resp.Cards.Activity.DailySessionCounts[i]
			break
		}
	}
	if todayEntry == nil {
		t.Fatalf("DailySessionCounts has no entry for %s", today)
	}
	if todayEntry.SessionCount != 1 {
		t.Errorf("DailySessionCounts[%s].SessionCount = %d, want 1", today, todayEntry.SessionCount)
	}
	if got, want := todayEntry.PerProvider["codex"], 1; got != want {
		t.Errorf("PerProvider[codex] = %d, want %d", got, want)
	}
	if _, hasClaude := todayEntry.PerProvider["claude-code"]; hasClaude {
		t.Errorf("PerProvider must not contain claude-code in a Codex-only window: %v", todayEntry.PerProvider)
	}
}

// =============================================================================
// CF-495: Owner filter + filter_options tests.
//
// Privacy invariant: ?owner=X narrows within the visible set; if the viewer
// can't already see X's sessions via the visibility CTE, owner=X yields zero
// rows (never broadens). All tests below exercise this property.
// =============================================================================

// shareAllScope flips env.DB.ShareAllSessions on/off around fn.
func withShareAll(env *testutil.TestEnvironment, fn func()) {
	prev := env.DB.ShareAllSessions
	env.DB.ShareAllSessions = true
	defer func() { env.DB.ShareAllSessions = prev }()
	fn()
}

// trendsReqAllTime returns a TrendsRequest spanning the last 7 days +
// today, with no filters. ShareAllSessions is plumbed from env.DB so
// withShareAll helpers don't need to set it twice.
func trendsReqAllTime(env *testutil.TestEnvironment) analytics.TrendsRequest {
	now := time.Now().UTC()
	return analytics.TrendsRequest{
		StartTS:          now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:            now.Add(24 * time.Hour).Unix(),
		TZOffset:         0,
		Repos:            []string{},
		IncludeNoRepo:    true,
		ShareAllSessions: env.DB.ShareAllSessions,
	}
}

func TestGetTrends_OwnerNarrowsToSingleOwner(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	alice := testutil.CreateTestUser(t, env, "alice@trends.test", "Alice")
	bob := testutil.CreateTestUser(t, env, "bob@trends.test", "Bob")

	withShareAll(env, func() {
		ctx := context.Background()
		_ = testutil.CreateTestSessionFull(t, env, alice.ID, "alice-1", testutil.TestSessionFullOpts{Summary: "x"})
		_ = testutil.CreateTestSessionFull(t, env, bob.ID, "bob-1", testutil.TestSessionFullOpts{Summary: "x"})

		store := analytics.NewStore(env.DB.Conn())

		// Aggregate-all (no owner filter) sees both sessions.
		full, err := store.GetTrends(ctx, alice.ID, trendsReqAllTime(env))
		if err != nil {
			t.Fatalf("GetTrends (no owner): %v", err)
		}
		if full.SessionCount != 2 {
			t.Fatalf("full SessionCount = %d, want 2", full.SessionCount)
		}

		// owner=alice narrows to only alice's session.
		narrowed := trendsReqAllTime(env)
		narrowed.Owners = []string{"alice@trends.test"}
		narr, err := store.GetTrends(ctx, alice.ID, narrowed)
		if err != nil {
			t.Fatalf("GetTrends (owner=alice): %v", err)
		}
		if narr.SessionCount != 1 {
			t.Errorf("owner=alice SessionCount = %d, want 1", narr.SessionCount)
		}

		// owner=bob narrows to only bob's session.
		narrowed.Owners = []string{"bob@trends.test"}
		narr2, err := store.GetTrends(ctx, alice.ID, narrowed)
		if err != nil {
			t.Fatalf("GetTrends (owner=bob): %v", err)
		}
		if narr2.SessionCount != 1 {
			t.Errorf("owner=bob SessionCount = %d, want 1", narr2.SessionCount)
		}
	})
}

func TestGetTrends_OwnerCaseInsensitive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	alice := testutil.CreateTestUser(t, env, "alice@trends.test", "Alice")
	_ = testutil.CreateTestSessionFull(t, env, alice.ID, "alice-case", testutil.TestSessionFullOpts{Summary: "x"})

	store := analytics.NewStore(env.DB.Conn())
	req := trendsReqAllTime(env)
	req.Owners = []string{"ALICE@TRENDS.TEST"}
	resp, err := store.GetTrends(context.Background(), alice.ID, req)
	if err != nil {
		t.Fatalf("GetTrends: %v", err)
	}
	if resp.SessionCount != 1 {
		t.Errorf("case-insensitive owner SessionCount = %d, want 1", resp.SessionCount)
	}
}

func TestGetTrends_UnknownOwnerReturnsZero(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	alice := testutil.CreateTestUser(t, env, "alice@trends.test", "Alice")
	_ = testutil.CreateTestSessionFull(t, env, alice.ID, "alice-unknown", testutil.TestSessionFullOpts{Summary: "x"})

	store := analytics.NewStore(env.DB.Conn())
	req := trendsReqAllTime(env)
	req.Owners = []string{"nobody@nowhere.test"}
	resp, err := store.GetTrends(context.Background(), alice.ID, req)
	if err != nil {
		t.Fatalf("GetTrends: %v", err)
	}
	if resp.SessionCount != 0 {
		t.Errorf("unknown owner SessionCount = %d, want 0", resp.SessionCount)
	}
}

func TestGetTrends_OwnerCannotBroadenAccess(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	alice := testutil.CreateTestUser(t, env, "alice@trends.test", "Alice")
	bob := testutil.CreateTestUser(t, env, "bob@trends.test", "Bob")

	// Bob has no share to alice's session. With share-all OFF, alice's data
	// must not appear in bob's trends even when bob requests ?owner=alice.
	_ = testutil.CreateTestSessionFull(t, env, alice.ID, "alice-private", testutil.TestSessionFullOpts{Summary: "x"})

	store := analytics.NewStore(env.DB.Conn())
	req := trendsReqAllTime(env)
	req.Owners = []string{"alice@trends.test"}
	resp, err := store.GetTrends(context.Background(), bob.ID, req)
	if err != nil {
		t.Fatalf("GetTrends: %v", err)
	}
	if resp.SessionCount != 0 {
		t.Errorf("privacy invariant violated: bob saw %d rows for owner=alice, want 0", resp.SessionCount)
	}
}

func TestGetTrends_FilterOptionsOwnersMirrorVisibleSet(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	alice := testutil.CreateTestUser(t, env, "alice@trends.test", "Alice")
	bob := testutil.CreateTestUser(t, env, "bob@trends.test", "Bob")
	charlie := testutil.CreateTestUser(t, env, "charlie@trends.test", "Charlie")

	withShareAll(env, func() {
		_ = testutil.CreateTestSessionFull(t, env, alice.ID, "fopt-alice", testutil.TestSessionFullOpts{Summary: "x"})
		_ = testutil.CreateTestSessionFull(t, env, bob.ID, "fopt-bob", testutil.TestSessionFullOpts{Summary: "x"})
		_ = testutil.CreateTestSessionFull(t, env, charlie.ID, "fopt-charlie", testutil.TestSessionFullOpts{Summary: "x"})

		store := analytics.NewStore(env.DB.Conn())
		resp, err := store.GetTrends(context.Background(), alice.ID, trendsReqAllTime(env))
		if err != nil {
			t.Fatalf("GetTrends: %v", err)
		}

		want := []string{"alice@trends.test", "bob@trends.test", "charlie@trends.test"}
		got := resp.FilterOptions.Owners
		gotSorted := append([]string{}, got...)
		sort.Strings(gotSorted)
		if !equalStringSlices(gotSorted, want) {
			t.Errorf("FilterOptions.Owners = %v, want %v (sorted)", got, want)
		}
	})
}

func TestGetTrends_FilterOptionsStaticAcrossActiveFilters(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	alice := testutil.CreateTestUser(t, env, "alice@trends.test", "Alice")
	bob := testutil.CreateTestUser(t, env, "bob@trends.test", "Bob")

	withShareAll(env, func() {
		_ = testutil.CreateTestSessionFull(t, env, alice.ID, "static-alice", testutil.TestSessionFullOpts{Summary: "x"})
		_ = testutil.CreateTestSessionFull(t, env, bob.ID, "static-bob", testutil.TestSessionFullOpts{Summary: "x"})

		store := analytics.NewStore(env.DB.Conn())

		// Narrow to alice — filter_options.owners must still contain both
		// (it's the visible-set view, not the post-filter view).
		req := trendsReqAllTime(env)
		req.Owners = []string{"alice@trends.test"}
		resp, err := store.GetTrends(context.Background(), alice.ID, req)
		if err != nil {
			t.Fatalf("GetTrends: %v", err)
		}
		gotSorted := append([]string{}, resp.FilterOptions.Owners...)
		sort.Strings(gotSorted)
		want := []string{"alice@trends.test", "bob@trends.test"}
		if !equalStringSlices(gotSorted, want) {
			t.Errorf("FilterOptions.Owners shrank under active owner filter: got %v, want %v", resp.FilterOptions.Owners, want)
		}
	})
}

func TestGetTrends_OwnerNarrowsProvidersPresent(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	alice := testutil.CreateTestUser(t, env, "alice@trends.test", "Alice")
	bob := testutil.CreateTestUser(t, env, "bob@trends.test", "Bob")

	withShareAll(env, func() {
		ctx := context.Background()
		// Alice owns a claude-code session.
		_ = testutil.CreateTestSessionFull(t, env, alice.ID, "p-alice", testutil.TestSessionFullOpts{Summary: "x"})
		// Bob owns a codex session — flip the session_type so the providers diverge.
		bobSess := testutil.CreateTestSessionFull(t, env, bob.ID, "p-bob", testutil.TestSessionFullOpts{Summary: "x"})
		if _, err := env.DB.Exec(ctx, `UPDATE sessions SET session_type = 'codex' WHERE id = $1`, bobSess); err != nil {
			t.Fatalf("flip session_type: %v", err)
		}

		store := analytics.NewStore(env.DB.Conn())

		// Aggregate-all sees both providers.
		full, err := store.GetTrends(ctx, alice.ID, trendsReqAllTime(env))
		if err != nil {
			t.Fatalf("GetTrends (no owner): %v", err)
		}
		fullSorted := append([]string{}, full.ProvidersPresent...)
		sort.Strings(fullSorted)
		if !equalStringSlices(fullSorted, []string{"claude-code", "codex"}) {
			t.Fatalf("aggregate providers_present = %v, want [claude-code codex]", full.ProvidersPresent)
		}

		// Narrowing to alice removes codex from providers_present (her session is claude-code).
		narrowed := trendsReqAllTime(env)
		narrowed.Owners = []string{"alice@trends.test"}
		narr, err := store.GetTrends(ctx, alice.ID, narrowed)
		if err != nil {
			t.Fatalf("GetTrends (owner=alice): %v", err)
		}
		if !equalStringSlices(narr.ProvidersPresent, []string{"claude-code"}) {
			t.Errorf("owner-narrowed providers_present = %v, want [claude-code]", narr.ProvidersPresent)
		}
	})
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestGetTrends_TopSessionsLimit verifies the configurable-N behavior of the
// Costliest Sessions card (h7xe / ?top_n=): the limit is honored for the
// {10,25,50} allowlist, ordering stays cost-descending, and any value outside
// the allowlist — including the int zero-value — is normalized to 10.
func TestGetTrends_TopSessionsLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-topn@test.com", "Trends TopN User")
	ctx := context.Background()
	store := analytics.NewStore(env.DB.Conn())

	// Seed 30 priced sessions with strictly descending costs so ordering and
	// limit boundaries are unambiguous. Session i has cost (30 - i).
	const seeded = 30
	for i := range seeded {
		name := "topn-session-" + decimal.NewFromInt(int64(i)).String()
		sid := testutil.CreateTestSession(t, env, user.ID, name)
		if err := store.UpsertCards(ctx, &analytics.Cards{TokensV2: v2TokensCard(sid, 1000, 500, 0, 0, float64(seeded-i))}); err != nil {
			t.Fatalf("UpsertCards (session %d) failed: %v", i, err)
		}
	}

	now := time.Now().UTC()
	baseReq := func(limit int) analytics.TrendsRequest {
		return analytics.TrendsRequest{
			StartTS:          now.Add(-7 * 24 * time.Hour).Unix(),
			EndTS:            now.Add(24 * time.Hour).Unix(),
			TZOffset:         0,
			Repos:            []string{},
			IncludeNoRepo:    true,
			TopSessionsLimit: limit,
		}
	}

	cases := []struct {
		name      string
		limit     int
		wantCount int
	}{
		{"limit 10", 10, 10},
		{"limit 25", 25, 25},
		{"limit 50 capped by seeded count", 50, seeded},
		{"zero-value normalizes to 10", 0, 10},
		{"off-allowlist 15 normalizes to 10", 15, 10},
		{"oversized 999 normalizes to 10", 999, 10},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := store.GetTrends(ctx, user.ID, baseReq(tc.limit))
			if err != nil {
				t.Fatalf("GetTrends failed: %v", err)
			}
			if resp.Cards.TopSessions == nil {
				t.Fatal("expected TopSessions card to be non-nil")
			}
			got := len(resp.Cards.TopSessions.Sessions)
			if got != tc.wantCount {
				t.Fatalf("TopSessions length = %d, want %d", got, tc.wantCount)
			}

			// Costs must be in descending order; the top row is the max cost.
			sessions := resp.Cards.TopSessions.Sessions
			for i := 1; i < len(sessions); i++ {
				prev, _ := decimal.NewFromString(sessions[i-1].EstimatedCostUSD)
				cur, _ := decimal.NewFromString(sessions[i].EstimatedCostUSD)
				if prev.LessThan(cur) {
					t.Fatalf("sessions not cost-descending at index %d: %s < %s",
						i, sessions[i-1].EstimatedCostUSD, sessions[i].EstimatedCostUSD)
				}
			}
			if top, _ := decimal.NewFromString(sessions[0].EstimatedCostUSD); !top.Equal(decimal.NewFromInt(seeded)) {
				t.Errorf("top session cost = %s, want %d", sessions[0].EstimatedCostUSD, seeded)
			}
		})
	}
}

func trendsContainsStr(haystack []string, needle string) bool {
	return slices.Contains(haystack, needle)
}

// TestGetTrends_FilterOptions_ExcludesNonListable (0407) asserts the Trends
// repo + owner dropdowns apply the same listability gate as session-list: a
// repo/owner whose only sessions are non-listable (no synced lines, or no
// summary/first_user_message) is absent, while a listable one is present.
func TestGetTrends_FilterOptions_ExcludesNonListable(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	listable := testutil.CreateTestUser(t, env, "listable@trends.test", "Listable")
	noLines := testutil.CreateTestUser(t, env, "nolines@trends.test", "NoLines")
	noSummary := testutil.CreateTestUser(t, env, "nosummary@trends.test", "NoSummary")

	withShareAll(env, func() {
		testutil.CreateTestSessionFull(t, env, listable.ID, "tr-listable", testutil.TestSessionFullOpts{
			RepoURL: "https://github.com/org/listable-repo.git",
			Summary: "real",
		})
		testutil.CreateTestSessionFull(t, env, noLines.ID, "tr-nolines", testutil.TestSessionFullOpts{
			RepoURL:   "https://github.com/org/nolines-repo.git",
			Summary:   "has summary, no lines",
			SyncLines: -1,
		})
		testutil.CreateTestSessionFull(t, env, noSummary.ID, "tr-nosummary", testutil.TestSessionFullOpts{
			RepoURL: "https://github.com/org/nosummary-repo.git",
		})

		store := analytics.NewStore(env.DB.Conn())
		resp, err := store.GetTrends(context.Background(), listable.ID, trendsReqAllTime(env))
		if err != nil {
			t.Fatalf("GetTrends: %v", err)
		}
		opts := resp.FilterOptions

		if !trendsContainsStr(opts.Repos, "org/listable-repo") {
			t.Errorf("listable repo missing from trends options: %v", opts.Repos)
		}
		if !trendsContainsStr(opts.Owners, "listable@trends.test") {
			t.Errorf("listable owner missing from trends options: %v", opts.Owners)
		}
		if trendsContainsStr(opts.Repos, "org/nolines-repo") {
			t.Errorf("no-lines repo should be absent from trends options: %v", opts.Repos)
		}
		if trendsContainsStr(opts.Repos, "org/nosummary-repo") {
			t.Errorf("no-summary repo should be absent from trends options: %v", opts.Repos)
		}
		if trendsContainsStr(opts.Owners, "nolines@trends.test") {
			t.Errorf("no-lines owner should be absent from trends options: %v", opts.Owners)
		}
		if trendsContainsStr(opts.Owners, "nosummary@trends.test") {
			t.Errorf("no-summary owner should be absent from trends options: %v", opts.Owners)
		}
	})
}

// TestGetTrends_ModelFilterOptions_ExcludesNonListable (0407) asserts the
// Trends model dropdown applies the listability gate: a model whose only
// session is non-listable is absent, while a model on a listable session
// remains present.
func TestGetTrends_ModelFilterOptions_ExcludesNonListable(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	user := testutil.CreateTestUser(t, env, "modelgate@trends.test", "Model Gate")

	withShareAll(env, func() {
		// Listable session carrying opus-4-5.
		listableID := testutil.CreateTestSessionFull(t, env, user.ID, "mg-listable", testutil.TestSessionFullOpts{
			Summary: "real",
		})
		testutil.SeedTokensV2Card(t, env, listableID, analytics.TokensV2Data{
			TotalCostUSD: "1.00", TotalInput: 1000, TotalOutput: 500,
			ByProvider: map[string]analytics.TokensV2Provider{
				models.ProviderClaudeCode: {CostUSD: "1.00", Models: map[string]analytics.TokensV2Model{
					"opus-4-5": {Input: 1000, Output: 500, CostUSD: "1.00"},
				}},
			},
		})

		// Non-listable session (no summary, no sync lines) carrying gpt-5 only.
		nonListableID := testutil.CreateTestSessionWithProvider(t, env, user.ID, "mg-nonlistable", models.ProviderCodex)
		testutil.SeedTokensV2Card(t, env, nonListableID, analytics.TokensV2Data{
			TotalCostUSD: "2.00", TotalInput: 2000, TotalOutput: 800,
			ByProvider: map[string]analytics.TokensV2Provider{
				models.ProviderCodex: {CostUSD: "2.00", Models: map[string]analytics.TokensV2Model{
					"gpt-5": {Input: 2000, Output: 800, CostUSD: "2.00"},
				}},
			},
		})

		store := analytics.NewStore(env.DB.Conn())
		resp, err := store.GetTrends(context.Background(), user.ID, trendsReqAllTime(env))
		if err != nil {
			t.Fatalf("GetTrends: %v", err)
		}
		got := resp.FilterOptions.Models
		if !trendsContainsStr(got, "opus-4-5") {
			t.Errorf("listable model opus-4-5 missing from model options: %v", got)
		}
		if trendsContainsStr(got, "gpt-5") {
			t.Errorf("non-listable-only model gpt-5 should be absent from model options: %v", got)
		}
	})
}

// TestGetTrends_InactiveOwnerExcluded pins wadh: Trends follows the session
// list, so under share-all a deactivated owner's session is excluded from the
// totals, the costliest-sessions card and the owner dropdown. The viewer's
// own sessions are unaffected.
func TestGetTrends_InactiveOwnerExcluded(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	ctx := context.Background()
	store := analytics.NewStore(env.DB.Conn())

	gone := testutil.CreateTestUser(t, env, "trends-gone@test.com", "Gone")
	viewer := testutil.CreateTestUser(t, env, "trends-viewer@test.com", "Viewer")

	goneSession := testutil.CreateTestSessionFull(t, env, gone.ID, "trends-gone-session", testutil.TestSessionFullOpts{Summary: "gone"})
	viewerSession := testutil.CreateTestSessionFull(t, env, viewer.ID, "trends-viewer-session", testutil.TestSessionFullOpts{Summary: "mine"})
	if err := store.UpsertCards(ctx, &analytics.Cards{TokensV2: v2CostCard(goneSession, 9.00)}); err != nil {
		t.Fatalf("UpsertCards (gone) failed: %v", err)
	}
	if err := store.UpsertCards(ctx, &analytics.Cards{TokensV2: v2CostCard(viewerSession, 1.00)}); err != nil {
		t.Fatalf("UpsertCards (viewer) failed: %v", err)
	}
	if _, err := env.DB.Exec(env.Ctx, `UPDATE users SET status = 'inactive' WHERE id = $1`, gone.ID); err != nil {
		t.Fatalf("deactivate owner: %v", err)
	}

	now := time.Now().UTC()
	req := analytics.TrendsRequest{
		StartTS:          now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:            now.Add(24 * time.Hour).Unix(),
		Repos:            []string{},
		IncludeNoRepo:    true,
		ShareAllSessions: true,
	}
	response, err := store.GetTrends(ctx, viewer.ID, req)
	if err != nil {
		t.Fatalf("GetTrends failed: %v", err)
	}

	if response.SessionCount != 1 {
		t.Errorf("SessionCount = %d, want 1 (deactivated owner's session excluded)", response.SessionCount)
	}
	if response.Cards.TopSessions == nil {
		t.Fatal("expected TopSessions card to be non-nil")
	}
	for _, s := range response.Cards.TopSessions.Sessions {
		if s.ID == goneSession {
			t.Error("deactivated owner's session must not appear in TopSessions")
		}
	}
	if len(response.Cards.TopSessions.Sessions) != 1 {
		t.Errorf("TopSessions length = %d, want 1 (viewer's own session only)", len(response.Cards.TopSessions.Sessions))
	}
	if slices.Contains(response.FilterOptions.Owners, gone.Email) {
		t.Errorf("owner dropdown must omit the deactivated owner, got %v", response.FilterOptions.Owners)
	}
	if !slices.Contains(response.FilterOptions.Owners, viewer.Email) {
		t.Errorf("owner dropdown must still list the viewer, got %v", response.FilterOptions.Owners)
	}
}

// TestGetTrends_OneAggregationFails_ReturnsItsErrorWithoutTimeoutWarn pins the
// fan-out's failure contract: when one card aggregation fails with an ordinary
// (non-timeout) error, GetTrends returns that error and no response, and no
// card logs the "timed out — report upstream" WARN for it.
func TestGetTrends_OneAggregationFails_ReturnsItsErrorWithoutTimeoutWarn(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	user := testutil.CreateTestUser(t, env, "trends-onefail@test.com", "Trends OneFail User")
	ctx := context.Background()
	store := analytics.NewStore(env.DB.Conn())

	sid := testutil.CreateTestSession(t, env, user.ID, "onefail-session")
	if err := store.UpsertCards(ctx, &analytics.Cards{TokensV2: v2TokensCard(sid, 1000, 500, 0, 0, 1.5)}); err != nil {
		t.Fatalf("UpsertCards failed: %v", err)
	}

	// Only the agents-and-skills aggregation reads this table, so hiding it fails
	// exactly one aggregation with a non-timeout error. Each test owns its
	// container, so the rename cannot leak into other tests.
	if _, err := env.DB.Conn().ExecContext(ctx, `ALTER TABLE session_card_agents_and_skills RENAME TO session_card_agents_and_skills_hidden`); err != nil {
		t.Fatalf("hide table: %v", err)
	}
	t.Cleanup(func() {
		_, _ = env.DB.Conn().ExecContext(context.Background(), `ALTER TABLE session_card_agents_and_skills_hidden RENAME TO session_card_agents_and_skills`)
	})

	var logs bytes.Buffer
	logCtx := logger.WithLogger(ctx, slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))

	now := time.Now().UTC()
	resp, err := store.GetTrends(logCtx, user.ID, analytics.TrendsRequest{
		StartTS:       now.Add(-7 * 24 * time.Hour).Unix(),
		EndTS:         now.Add(24 * time.Hour).Unix(),
		Repos:         []string{},
		IncludeNoRepo: true,
	})
	if err == nil {
		t.Fatalf("GetTrends with a failing aggregation returned nil error (response %+v), want the aggregation's error", resp)
	}
	if resp != nil {
		t.Errorf("GetTrends returned a non-nil response alongside error %v", err)
	}
	if !strings.Contains(err.Error(), "session_card_agents_and_skills") {
		t.Errorf("GetTrends error = %v, want the failing agents-and-skills aggregation's error", err)
	}
	if strings.Contains(logs.String(), "timed out") {
		t.Errorf("a non-timeout aggregation failure logged a timeout WARN:\n%s", logs.String())
	}
}
