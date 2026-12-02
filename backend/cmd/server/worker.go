package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"syscall"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/db/access"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/pricingsource"
	"github.com/ConfabulousDev/confab-web/internal/storage"
)

// WorkerConfig holds configuration for the analytics precompute worker.
type WorkerConfig struct {
	PollInterval           time.Duration
	MaxSessions            int           // Maximum sessions to query per cycle, per bucket (regular cards, smart recap, session title)
	MaxSearchIndexSessions int           // Maximum search index sessions per cycle (loadWorkerConfig defaults it to 200)
	DryRun                 bool          // If true, log what would be done without actually precomputing
	ShareRetention         time.Duration // Expired shares older than this are physically deleted each cycle
}

// precomputerAPI is the narrow surface Worker calls on the precomputer.
// *analytics.Precomputer satisfies this interface in production; tests pass a
// fake to exercise the worker loop without a real DB or S3 backend.
type precomputerAPI interface {
	FindStaleSessions(ctx context.Context, limit int) ([]analytics.StaleSession, error)
	FindStaleSmartRecapSessions(ctx context.Context, limit int) ([]analytics.StaleSession, error)
	FindStaleSearchIndexSessions(ctx context.Context, limit int) ([]analytics.StaleSession, error)
	PrecomputeRegularCards(ctx context.Context, session analytics.StaleSession) error
	PrecomputeSmartRecapOnly(ctx context.Context, session analytics.StaleSession) error
	BuildSearchIndexOnly(ctx context.Context, session analytics.StaleSession) error
	FindTitleRecomputeSessions(ctx context.Context, limit int) ([]analytics.StaleSession, error)
	RecomputeSessionTitle(ctx context.Context, session analytics.StaleSession) error
}

// Worker is the background analytics precompute worker.
type Worker struct {
	db            *db.DB
	precomputer   precomputerAPI
	failures      precomputeFailureTracker
	config        WorkerConfig
	pricingSource *pricingsource.Source // refreshes the active price table each cycle
}

// runWorker is the entry point for the background worker process.
func runWorker() {
	logger.Info("starting analytics precompute worker")

	// Load worker configuration
	workerConfig := loadWorkerConfig()
	logger.Info("worker configuration loaded",
		"poll_interval", workerConfig.PollInterval,
		"max_sessions", workerConfig.MaxSessions,
		"max_search_index_sessions", workerConfig.MaxSearchIndexSessions,
		"dry_run", workerConfig.DryRun,
		"share_retention", workerConfig.ShareRetention,
	)

	if workerConfig.DryRun {
		logger.Info("DRY-RUN MODE ENABLED - no sessions will be precomputed")
	}

	// Load required database/storage configuration
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		logFatal("missing required env var", "var", "DATABASE_URL")
	}

	// Initialize database connection with retry (handles DB not yet ready in containers)
	dbCtx, dbCancel := context.WithTimeout(context.Background(), 5*time.Minute)
	database, err := db.ConnectWithRetry(dbCtx, databaseURL)
	dbCancel()
	if err != nil {
		logFatal("failed to connect to database after retries", "error", err)
	}
	defer database.Close()

	// Initialize S3 storage
	s3Config := loadS3Config()
	store, err := storage.NewS3Storage(s3Config)
	if err != nil {
		logFatal("failed to initialize storage", "error", err)
	}

	// Load smart recap configuration
	precomputeConfig := loadPrecomputeConfig()
	logger.Info("smart recap configuration",
		"enabled", precomputeConfig.SmartRecapEnabled,
		"llm_provider", precomputeConfig.SmartRecapLLMProvider,
		"model", precomputeConfig.SmartRecapModel,
		"quota", precomputeConfig.SmartRecapQuota,
	)

	// Create analytics store and precomputer
	analyticsStore := analytics.NewStore(database.Conn())
	precomputer := analytics.NewPrecomputer(database.Conn(), store, analyticsStore, precomputeConfig, database)

	// Create and run worker. The pricing source pulls the freshest price table
	// from code.confabulous.dev (disabled on the SaaS instance, which is the source).
	worker := &Worker{
		db:            database,
		precomputer:   precomputer,
		failures:      analyticsStore,
		config:        workerConfig,
		pricingSource: pricingsource.NewFromEnv(os.Getenv("ENABLE_SAAS_FOOTER") == "true"),
	}

	// Setup graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-quit
		logger.Info("shutdown signal received, stopping worker")
		cancel()
	}()

	// Count attempts a previous process left unsettled (crash, OOM, hard kill)
	// before the first cycle can pick the same sessions again. Skipped in
	// dry-run, which never claims attempts.
	if !workerConfig.DryRun {
		worker.sweepCrashedAttempts(ctx)
	}

	// Run the worker
	worker.Run(ctx)
	logger.Info("worker stopped")
}

// Run executes the main worker loop.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.config.PollInterval)
	defer ticker.Stop()

	// Run immediately on startup
	w.runOnce(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.runOnce(ctx)
		}
	}
}

// runOnce executes a single precomputation cycle.
// It processes four independent buckets:
// 1. Sessions with stale regular cards (computes regular cards only)
// 2. Sessions with stale smart recap but fresh regular cards (computes smart recap only)
// 3. Sessions with a stale search index
// 4. Sessions marked for session-title recompute by an admin invalidation (nbrd)
func (w *Worker) runOnce(ctx context.Context) {
	logger.Info("starting precomputation cycle")

	// Refresh the active price table (best-effort, lazily cached behind a short
	// timeout) so newly computed cards cost out at the freshest prices without a
	// backend redeploy. Always returns a valid table (embedded floor at worst).
	analytics.SetActivePricing(w.pricingSource.Effective(ctx))

	// Housekeeping: physically delete shares that have been expired longer than
	// the retention window. Runs every tick (before the stale-session buckets,
	// which can early-return), but is skipped in dry-run. Best-effort — a failure
	// here must not abort the precompute cycle. Skipped when retention <= 0.
	if !w.config.DryRun && w.config.ShareRetention > 0 {
		deleted, err := (&access.Store{DB: w.db}).DeleteExpiredShares(ctx, w.config.ShareRetention)
		if err != nil {
			logger.Error("failed to delete expired shares", "error", err)
		} else if deleted > 0 {
			logger.Info("deleted expired shares",
				"count", deleted,
				"retention", w.config.ShareRetention,
			)
		}
	}

	// Bucket 1: Find sessions with stale regular cards
	regularSessions, err := w.precomputer.FindStaleSessions(ctx, w.config.MaxSessions)
	if err != nil {
		logger.Error("failed to find stale sessions", "error", err)
		return
	}

	// Bucket 2: Find sessions with only stale smart recap (regular cards up-to-date)
	smartRecapSessions, err := w.precomputer.FindStaleSmartRecapSessions(ctx, w.config.MaxSessions)
	if err != nil {
		logger.Error("failed to find stale smart recap sessions", "error", err)
		return
	}

	// Bucket 3: Find sessions with stale search index (regular cards up-to-date)
	searchIndexSessions, err := w.precomputer.FindStaleSearchIndexSessions(ctx, w.config.MaxSearchIndexSessions)
	if err != nil {
		logger.Error("failed to find stale search index sessions", "error", err)
		return
	}

	// Bucket 4: Find sessions marked for session-title recompute
	titleSessions, err := w.precomputer.FindTitleRecomputeSessions(ctx, w.config.MaxSessions)
	if err != nil {
		logger.Error("failed to find session title recompute sessions", "error", err)
		return
	}

	totalFound := len(regularSessions) + len(smartRecapSessions) + len(searchIndexSessions) + len(titleSessions)
	if totalFound == 0 {
		logger.Info("no stale sessions found")
		return
	}

	logger.Info("found stale sessions",
		"regular_cards", len(regularSessions),
		"smart_recap_only", len(smartRecapSessions),
		"search_index_only", len(searchIndexSessions),
		"session_title", len(titleSessions),
	)

	// In dry-run mode, just log what would be processed and return
	if w.config.DryRun {
		for _, session := range regularSessions {
			logger.Info("[DRY-RUN] would precompute session (regular cards)",
				"session_id", session.SessionID,
				"user_id", session.UserID,
				"external_id", session.ExternalID,
				"total_lines", session.TotalLines,
			)
		}
		for _, session := range smartRecapSessions {
			logger.Info("[DRY-RUN] would precompute session (smart recap only)",
				"session_id", session.SessionID,
				"user_id", session.UserID,
				"external_id", session.ExternalID,
				"total_lines", session.TotalLines,
			)
		}
		for _, session := range searchIndexSessions {
			logger.Info("[DRY-RUN] would build search index",
				"session_id", session.SessionID,
				"user_id", session.UserID,
				"external_id", session.ExternalID,
				"total_lines", session.TotalLines,
			)
		}
		for _, session := range titleSessions {
			logger.Info("[DRY-RUN] would recompute session title",
				"session_id", session.SessionID,
				"user_id", session.UserID,
				"external_id", session.ExternalID,
				"provider", session.Provider,
			)
		}
		logger.Info("[DRY-RUN] precomputation cycle complete",
			"would_process_regular", len(regularSessions),
			"would_process_smart_recap", len(smartRecapSessions),
			"would_process_search_index", len(searchIndexSessions),
			"would_process_session_title", len(titleSessions),
		)
		return
	}

	// Process Bucket 1: Sessions with stale regular cards
	regularProcessed, regularErrors := w.processRegularSessions(ctx, regularSessions)

	// Process Bucket 2: Sessions with only stale smart recap
	smartRecapProcessed, smartRecapErrors := w.processSmartRecapSessions(ctx, smartRecapSessions)

	// Process Bucket 3: Sessions with stale search index
	searchIndexProcessed, searchIndexErrors := w.processSearchIndexSessions(ctx, searchIndexSessions)

	// Process Bucket 4: Sessions marked for session-title recompute
	titleProcessed, titleErrors := w.processTitleRecomputeSessions(ctx, titleSessions)

	logger.Info("precomputation cycle complete",
		"regular_processed", regularProcessed,
		"regular_errors", regularErrors,
		"smart_recap_processed", smartRecapProcessed,
		"smart_recap_errors", smartRecapErrors,
		"search_index_processed", searchIndexProcessed,
		"search_index_errors", searchIndexErrors,
		"session_title_processed", titleProcessed,
		"session_title_errors", titleErrors,
	)
}

// processRegularSessions processes sessions with stale regular cards.
func (w *Worker) processRegularSessions(ctx context.Context, sessions []analytics.StaleSession) (processed, errors int) {
	return w.processSessions(ctx, sessions, analytics.BucketRegularCards, "session", w.precomputer.PrecomputeRegularCards, 500*time.Millisecond)
}

// processSmartRecapSessions processes sessions with only stale smart recap.
func (w *Worker) processSmartRecapSessions(ctx context.Context, sessions []analytics.StaleSession) (processed, errors int) {
	return w.processSessions(ctx, sessions, analytics.BucketSmartRecap, "smart recap", w.precomputer.PrecomputeSmartRecapOnly, 500*time.Millisecond)
}

// processSearchIndexSessions processes sessions with stale search index.
func (w *Worker) processSearchIndexSessions(ctx context.Context, sessions []analytics.StaleSession) (processed, errors int) {
	return w.processSessions(ctx, sessions, analytics.BucketSearchIndex, "search index", w.precomputer.BuildSearchIndexOnly, 50*time.Millisecond)
}

// processTitleRecomputeSessions re-derives first_user_message for sessions marked
// by a session_title invalidation.
func (w *Worker) processTitleRecomputeSessions(ctx context.Context, sessions []analytics.StaleSession) (processed, errors int) {
	return w.processSessions(ctx, sessions, analytics.BucketSessionTitle, "session title", w.precomputer.RecomputeSessionTitle, 50*time.Millisecond)
}

// processSessions is a generic loop that processes a list of stale sessions with pacing.
// bucket keys the per-session failure tracking (6kbe); label is used for log
// messages (e.g., "session" or "smart recap"). Every attempt is claimed before
// it runs and settled after, so repeated failures quarantine the session from
// this bucket and a crash mid-attempt is counted by the startup sweep.
func (w *Worker) processSessions(
	ctx context.Context,
	sessions []analytics.StaleSession,
	bucket string,
	label string,
	process func(context.Context, analytics.StaleSession) error,
	pacing time.Duration,
) (processed, errCount int) {
	for i, session := range sessions {
		select {
		case <-ctx.Done():
			logger.Info("stopping processing due to shutdown")
			return
		default:
		}

		w.claimAttempt(ctx, session, bucket)
		err := runRecovered(ctx, session, label, process)
		w.settleAttempt(ctx, session, bucket, label, err)
		if err != nil {
			errCount++
		} else {
			logger.Info("precomputed "+label,
				"session_id", session.SessionID,
				"user_id", session.UserID,
				"external_id", session.ExternalID,
				"total_lines", session.TotalLines,
			)
			processed++
		}

		// Brief delay between sessions for steady pacing (skip after last)
		if i < len(sessions)-1 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(pacing):
			}
		}
	}
	return
}

// runRecovered runs one session's process call and turns a panic into an
// error, so a bad session is counted as an ordinary failure (its message lands
// in last_error) and the cycle moves on instead of crashing the worker.
// Goroutines that process spawns are not covered; a panic there still kills
// the process, and the startup crash sweep counts that attempt.
func runRecovered(
	ctx context.Context,
	session analytics.StaleSession,
	label string,
	process func(context.Context, analytics.StaleSession) error,
) (err error) {
	defer func() {
		if p := recover(); p != nil {
			logger.Error("precompute "+label+" panicked",
				"session_id", session.SessionID,
				"panic", p,
				"stack", string(debug.Stack()),
			)
			err = fmt.Errorf("precompute %s panicked: %v", label, p)
		}
	}()
	return process(ctx, session)
}

// precomputeFailureTracker is the failure-tracking surface the worker uses.
// *analytics.Store satisfies it in production; tests pass a fake.
type precomputeFailureTracker interface {
	ClaimAttempt(ctx context.Context, sessionID, bucket string) error
	RecordSuccess(ctx context.Context, sessionID, bucket string) error
	RecordFailure(ctx context.Context, sessionID, bucket, errMsg string) (attempts int, quarantined bool, err error)
	ReleaseAttempt(ctx context.Context, sessionID, bucket string) error
	SweepCrashedAttempts(ctx context.Context) (int, error)
}

// bookkeepingTimeout bounds each failure-tracking write.
const bookkeepingTimeout = 5 * time.Second

// bookkeepingCtx returns a context for a failure-tracking write that survives
// shutdown: the attempt has to be settled even when ctx was just canceled.
func bookkeepingCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), bookkeepingTimeout)
}

// claimAttempt marks the attempt in progress. Best-effort: a failure is logged
// and the session is still processed.
func (w *Worker) claimAttempt(ctx context.Context, session analytics.StaleSession, bucket string) {
	bctx, cancel := bookkeepingCtx(ctx)
	defer cancel()
	if err := w.failures.ClaimAttempt(bctx, session.SessionID, bucket); err != nil {
		logger.Error("failed to claim precompute attempt",
			"session_id", session.SessionID, "bucket", bucket, "error", err)
	}
}

// settleAttempt records the outcome of one attempt and logs it. Quota exceeded
// and shutdown release the claim without counting a failure. Bookkeeping
// errors are logged and never abort the cycle.
func (w *Worker) settleAttempt(ctx context.Context, session analytics.StaleSession, bucket, label string, procErr error) {
	bctx, cancel := bookkeepingCtx(ctx)
	defer cancel()

	var err error
	switch {
	case procErr == nil:
		err = w.failures.RecordSuccess(bctx, session.SessionID, bucket)
	case errors.Is(procErr, analytics.ErrQuotaExceeded):
		logger.Warn("skipped precompute "+label+": quota exceeded",
			"session_id", session.SessionID,
			"user_id", session.UserID,
		)
		err = w.failures.ReleaseAttempt(bctx, session.SessionID, bucket)
	case ctx.Err() != nil || errors.Is(procErr, context.Canceled):
		logger.Info("precompute "+label+" interrupted by shutdown",
			"session_id", session.SessionID,
			"error", procErr,
		)
		err = w.failures.ReleaseAttempt(bctx, session.SessionID, bucket)
	default:
		attempts, quarantined, recErr := w.failures.RecordFailure(bctx, session.SessionID, bucket, procErr.Error())
		err = recErr
		logger.Error("failed to precompute "+label,
			"session_id", session.SessionID,
			"user_id", session.UserID,
			"external_id", session.ExternalID,
			"total_lines", session.TotalLines,
			"attempts", attempts,
			"error", procErr,
		)
		if recErr == nil && quarantined {
			logger.Warn("session quarantined from precompute",
				"session_id", session.SessionID,
				"bucket", bucket,
				"attempts", attempts,
				"last_error", procErr.Error(),
			)
		}
	}
	if err != nil {
		logger.Error("failed to record precompute attempt outcome",
			"session_id", session.SessionID, "bucket", bucket, "error", err)
	}
}

// sweepCrashedAttempts counts attempts a previous worker process never settled
// (it crashed or was killed mid-attempt) as failures. It must run before the
// first cycle and relies on the worker being a single process (fly.toml runs
// one worker machine): with two workers, one's in-flight claims would be
// counted as the other's crashes. Best-effort; a failure is logged.
func (w *Worker) sweepCrashedAttempts(ctx context.Context) {
	n, err := w.failures.SweepCrashedAttempts(ctx)
	if err != nil {
		logger.Error("failed to sweep crashed precompute attempts", "error", err)
		return
	}
	if n > 0 {
		logger.Warn("counted crashed precompute attempts as failures", "count", n)
	}
}

// loadWorkerConfig loads worker configuration from environment variables.
func loadWorkerConfig() WorkerConfig {
	config := WorkerConfig{
		PollInterval:   30 * time.Minute,
		ShareRetention: 30 * 24 * time.Hour,
	}

	if interval := os.Getenv("WORKER_POLL_INTERVAL"); interval != "" {
		if parsed, err := time.ParseDuration(interval); err == nil && parsed > 0 {
			config.PollInterval = parsed
		}
	}

	// WORKER_SHARE_RETENTION: optional, defaults to 30 days. time.ParseDuration
	// only accepts h/m/s units (not "30d"), so express overrides in hours
	// (e.g. "720h" = 30 days).
	if retention := os.Getenv("WORKER_SHARE_RETENTION"); retention != "" {
		if parsed, err := time.ParseDuration(retention); err == nil && parsed > 0 {
			config.ShareRetention = parsed
		}
	}

	// MaxSessions is mandatory
	maxSessions := os.Getenv("WORKER_MAX_SESSIONS")
	if maxSessions == "" {
		logFatal("missing required env var", "var", "WORKER_MAX_SESSIONS")
	}
	parsed, err := strconv.Atoi(maxSessions)
	if err != nil || parsed <= 0 {
		logFatal("invalid WORKER_MAX_SESSIONS", "value", maxSessions)
	}
	config.MaxSessions = parsed

	// MaxSearchIndexSessions: optional, defaults to 200 (search indexing is cheap)
	config.MaxSearchIndexSessions = 200
	if maxSearch := os.Getenv("WORKER_MAX_SEARCH_INDEX_SESSIONS"); maxSearch != "" {
		if n, err := strconv.Atoi(maxSearch); err == nil && n > 0 {
			config.MaxSearchIndexSessions = n
		}
	}

	// Dry-run mode: log what would be done without actually precomputing
	if dryRun := os.Getenv("WORKER_DRY_RUN"); dryRun == "true" || dryRun == "1" {
		config.DryRun = true
	}

	return config
}

// loadS3Config loads S3 configuration from environment variables.
func loadS3Config() storage.S3Config {
	s3Endpoint := os.Getenv("S3_ENDPOINT")
	if s3Endpoint == "" {
		logFatal("missing required env var", "var", "S3_ENDPOINT")
	}

	awsAccessKeyID := os.Getenv("AWS_ACCESS_KEY_ID")
	if awsAccessKeyID == "" {
		logFatal("missing required env var", "var", "AWS_ACCESS_KEY_ID")
	}

	awsSecretAccessKey := os.Getenv("AWS_SECRET_ACCESS_KEY")
	if awsSecretAccessKey == "" {
		logFatal("missing required env var", "var", "AWS_SECRET_ACCESS_KEY")
	}

	bucketName := os.Getenv("BUCKET_NAME")
	if bucketName == "" {
		logFatal("missing required env var", "var", "BUCKET_NAME")
	}

	return storage.S3Config{
		Endpoint:        s3Endpoint,
		AccessKeyID:     awsAccessKeyID,
		SecretAccessKey: awsSecretAccessKey,
		BucketName:      bucketName,
		UseSSL:          os.Getenv("S3_USE_SSL") != "false",
	}
}

// loadPrecomputeConfig loads smart recap configuration from environment variables.
func loadPrecomputeConfig() analytics.PrecomputeConfig {
	llmConfig, err := analytics.ResolveSmartRecapLLMConfig(os.Getenv)
	if err != nil {
		logFatal("invalid smart recap configuration", "error", err)
	}
	config := analytics.PrecomputeConfig{
		SmartRecapEnabled:     os.Getenv("SMART_RECAP_ENABLED") == "true",
		SmartRecapLLMProvider: llmConfig.Provider,
		SmartRecapAPIKey:      llmConfig.APIKey,
		SmartRecapModel:       llmConfig.Model,
		LockTimeoutSeconds:    60,
	}

	// Parse quota limit: positive integer = cap, 0 or omitted = unlimited
	if quotaStr := os.Getenv("SMART_RECAP_QUOTA_LIMIT"); quotaStr != "" {
		quota, err := strconv.Atoi(quotaStr)
		if err != nil || quota < 0 {
			logFatal("invalid SMART_RECAP_QUOTA_LIMIT", "value", quotaStr, "error", "must be a non-negative integer")
		}
		config.SmartRecapQuota = quota
	}

	// Parse max output tokens
	if tokStr := os.Getenv("SMART_RECAP_MAX_OUTPUT_TOKENS"); tokStr != "" {
		if tok, err := strconv.Atoi(tokStr); err == nil && tok > 0 {
			config.MaxOutputTokens = tok
		}
	}

	// Parse max transcript tokens
	if tokStr := os.Getenv("SMART_RECAP_MAX_TRANSCRIPT_TOKENS"); tokStr != "" {
		if tok, err := strconv.Atoi(tokStr); err == nil && tok > 0 {
			config.MaxTranscriptTokens = tok
		}
	}

	// Parse regular cards staleness thresholds
	config.RegularCardsThresholds = loadStalenessThresholds(
		"WORKER_REGULAR",
		analytics.DefaultRegularCardsThresholds(),
	)

	// Parse smart recap staleness thresholds
	config.SmartRecapThresholds = loadStalenessThresholds(
		"WORKER_RECAP",
		analytics.DefaultSmartRecapThresholds(),
	)

	// Disable if required config is missing (quota=0 means unlimited, not disabled)
	if llmConfig.MissingVar != "" {
		if config.SmartRecapEnabled {
			logger.Warn("smart recap disabled: missing env var",
				"var", llmConfig.MissingVar, "llm_provider", llmConfig.Provider)
		}
		config.SmartRecapEnabled = false
	}

	return config
}

// loadStalenessThresholds loads staleness thresholds from environment variables with a prefix.
// For example, with prefix "WORKER_REGULAR", it reads:
// - WORKER_REGULAR_THRESHOLD_PCT (e.g., "0.20")
// - WORKER_REGULAR_BASE_MIN_LINES (e.g., "5")
// - WORKER_REGULAR_BASE_MIN_TIME (e.g., "3m")
// - WORKER_REGULAR_MIN_INITIAL_LINES (e.g., "10")
// - WORKER_REGULAR_MIN_SESSION_AGE (e.g., "10m")
func loadStalenessThresholds(prefix string, defaults analytics.StalenessThresholds) analytics.StalenessThresholds {
	th := defaults

	// Parse threshold percentage (e.g., "0.20" for 20%)
	if pctStr := os.Getenv(prefix + "_THRESHOLD_PCT"); pctStr != "" {
		if pct, err := strconv.ParseFloat(pctStr, 64); err == nil && pct >= 0 && pct <= 1 {
			th.ThresholdPct = pct
		}
	}

	// Parse base minimum lines
	if linesStr := os.Getenv(prefix + "_BASE_MIN_LINES"); linesStr != "" {
		if lines, err := strconv.ParseInt(linesStr, 10, 64); err == nil && lines >= 0 {
			th.BaseMinLines = lines
		}
	}

	// Parse base minimum time (duration string like "3m", "15m")
	if timeStr := os.Getenv(prefix + "_BASE_MIN_TIME"); timeStr != "" {
		if dur, err := time.ParseDuration(timeStr); err == nil && dur >= 0 {
			th.BaseMinTime = dur
		}
	}

	// Parse minimum initial lines
	if linesStr := os.Getenv(prefix + "_MIN_INITIAL_LINES"); linesStr != "" {
		if lines, err := strconv.ParseInt(linesStr, 10, 64); err == nil && lines >= 0 {
			th.MinInitialLines = lines
		}
	}

	// Parse minimum session age (duration string like "10m")
	if ageStr := os.Getenv(prefix + "_MIN_SESSION_AGE"); ageStr != "" {
		if dur, err := time.ParseDuration(ageStr); err == nil && dur >= 0 {
			th.MinSessionAge = dur
		}
	}

	return th
}
