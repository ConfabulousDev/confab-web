package analytics_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// PrecomputeSmartRecapOnly paths that must return before any LLM call. The
// precomputer is built WITHOUT the wrapped *db.DB, so it has no smart recap
// generator: a test that wrongly reached generation would panic on the nil
// generator instead of silently calling a vendor API.

// setupSmartRecapPrecompute seeds a Claude session with an uploaded 3-line
// transcript and all regular cards current, and returns the stale-session
// handle the worker would pass to PrecomputeSmartRecapOnly.
func setupSmartRecapPrecompute(t *testing.T, env *testutil.TestEnvironment, email, externalID string) analytics.StaleSession {
	t.Helper()
	user := testutil.CreateTestUser(t, env, email, "Recap Precompute User")
	sessionID := testutil.CreateTestSession(t, env, user.ID, externalID)
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 3)
	testutil.UploadTestTranscript(t, env, user.ID, models.ProviderClaudeCode, externalID, "transcript.jsonl", testutil.MinimalTranscript())
	insertAllCards(t, env, sessionID, 3)
	return analytics.StaleSession{
		SessionID:  sessionID,
		UserID:     user.ID,
		ExternalID: externalID,
		Provider:   models.ProviderClaudeCode,
		TotalLines: 3,
	}
}

func TestPrecomputeSmartRecapOnly_DisabledIsNoOp(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	stale := setupSmartRecapPrecompute(t, env, "recap-disabled@test.com", "recap-disabled")

	store := analytics.NewStore(env.DB.Conn())
	cfg := bypassTestConfig(5)
	cfg.SmartRecapEnabled = false
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, store, cfg)

	if err := precomputer.PrecomputeSmartRecapOnly(context.Background(), stale); err != nil {
		t.Fatalf("PrecomputeSmartRecapOnly: %v", err)
	}
	card, err := store.GetSmartRecapCard(context.Background(), stale.SessionID)
	if err != nil {
		t.Fatalf("GetSmartRecapCard: %v", err)
	}
	if card != nil {
		t.Errorf("expected no smart recap card when disabled, got %+v", card)
	}
}

func TestPrecomputeSmartRecapOnly_EmptyTranscriptIsNoOp(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	user := testutil.CreateTestUser(t, env, "recap-empty@test.com", "Recap Empty")
	sessionID := testutil.CreateTestSession(t, env, user.ID, "recap-empty")
	// Sync row but no uploaded chunks: Parse returns a nil rollout.
	testutil.CreateTestSyncFile(t, env, sessionID, "transcript.jsonl", "transcript", 0)

	store := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, store, bypassTestConfig(5))

	err := precomputer.PrecomputeSmartRecapOnly(context.Background(), analytics.StaleSession{
		SessionID:  sessionID,
		UserID:     user.ID,
		ExternalID: "recap-empty",
		Provider:   models.ProviderClaudeCode,
	})
	if err != nil {
		t.Fatalf("PrecomputeSmartRecapOnly on empty transcript: %v", err)
	}
}

func TestPrecomputeSmartRecapOnly_UpToDateCardSkipped(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	stale := setupSmartRecapPrecompute(t, env, "recap-fresh@test.com", "recap-fresh")
	computedAt := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	insertSmartRecapCard(t, env, stale.SessionID, analytics.SmartRecapCardVersion, stale.TotalLines, computedAt)

	store := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, store, bypassTestConfig(5))

	if err := precomputer.PrecomputeSmartRecapOnly(context.Background(), stale); err != nil {
		t.Fatalf("PrecomputeSmartRecapOnly: %v", err)
	}
	card, err := store.GetSmartRecapCard(context.Background(), stale.SessionID)
	if err != nil {
		t.Fatalf("GetSmartRecapCard: %v", err)
	}
	if card == nil || !card.ComputedAt.Equal(computedAt) {
		t.Errorf("up-to-date card should be left untouched; got %+v", card)
	}
}

// TestPrecomputeSmartRecapOnly_AdminRegenBeforeComputeSkipped: an admin regen
// request that predates the card's computed_at is already satisfied, so an
// up-to-date card is still skipped.
func TestPrecomputeSmartRecapOnly_AdminRegenBeforeComputeSkipped(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	stale := setupSmartRecapPrecompute(t, env, "recap-regen-old@test.com", "recap-regen-old")
	computedAt := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	insertSmartRecapCard(t, env, stale.SessionID, analytics.SmartRecapCardVersion, stale.TotalLines, computedAt)
	requestedAt := computedAt.Add(-time.Minute)
	stale.RegenRequestedAt = &requestedAt

	store := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, store, bypassTestConfig(5))

	if err := precomputer.PrecomputeSmartRecapOnly(context.Background(), stale); err != nil {
		t.Fatalf("PrecomputeSmartRecapOnly: %v", err)
	}
}

func TestPrecomputeSmartRecapOnly_QuotaExceeded(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	stale := setupSmartRecapPrecompute(t, env, "recap-quota@test.com", "recap-quota")
	seedFullQuotaForUser(t, env, stale.UserID, 5)

	store := analytics.NewStore(env.DB.Conn())
	precomputer := analytics.NewPrecomputer(env.DB.Conn(), env.Storage, store, bypassTestConfig(5))

	err := precomputer.PrecomputeSmartRecapOnly(context.Background(), stale)
	if !errors.Is(err, analytics.ErrQuotaExceeded) {
		t.Fatalf("err = %v, want ErrQuotaExceeded", err)
	}
	card, err := store.GetSmartRecapCard(context.Background(), stale.SessionID)
	if err != nil {
		t.Fatalf("GetSmartRecapCard: %v", err)
	}
	if card != nil {
		t.Errorf("expected no card when over quota, got %+v", card)
	}
}
