package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/db"
	dbsession "github.com/ConfabulousDev/confab-web/internal/db/session"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/recapquota"
	"github.com/ConfabulousDev/confab-web/internal/storage"
	"github.com/go-chi/chi/v5"
	"golang.org/x/sync/singleflight"
)

// Analytics cache-miss compute policy (5m68).
const (
	// analyticsComputeTimeout bounds one detached cards compute (download +
	// parse + compute + persist). Matches the sync/file download cap.
	analyticsComputeTimeout = 5 * time.Minute
	// defaultAnalyticsRefreshCooldown is the minimum age of cached cards
	// before a request for a grown session starts a background refresh.
	defaultAnalyticsRefreshCooldown = 2 * time.Minute
)

var (
	// analyticsComputeGroup dedupes concurrent cards computes per session ID,
	// so N pollers / tabs / viewers of one session cost one compute.
	analyticsComputeGroup singleflight.Group

	analyticsRefreshCooldown atomic.Int64 // time.Duration; see defaultAnalyticsRefreshCooldown
	analyticsComputeHook     atomic.Pointer[func()]
)

func init() {
	analyticsRefreshCooldown.Store(int64(defaultAnalyticsRefreshCooldown))
}

// SetAnalyticsComputeHookForTest installs a hook that runs inside every
// analytics cards compute, after the cards are computed and before they are
// persisted. Integration tests use it to count, delay or block computes.
// Returns a function that restores the previous hook.
func SetAnalyticsComputeHookForTest(hook func()) (restore func()) {
	prev := analyticsComputeHook.Swap(&hook)
	return func() { analyticsComputeHook.Store(prev) }
}

// SetAnalyticsRefreshCooldownForTest overrides the stale-cards refresh
// cooldown. Returns a function that restores the previous value.
func SetAnalyticsRefreshCooldownForTest(d time.Duration) (restore func()) {
	prev := analyticsRefreshCooldown.Swap(int64(d))
	return func() { analyticsRefreshCooldown.Store(prev) }
}

// quotaEnabled returns true if a per-user quota cap is configured (QuotaLimit > 0).
// When false, usage is still tracked but no cap is enforced.
func quotaEnabled(c analytics.SmartRecapConfig) bool {
	return c.QuotaLimit > 0
}

// totalTranscriptAndAgentLines sums LastSyncedLine across transcript + agent
// files in a session. Used as the cache-validation line count: when a session
// grows (new lines synced), cached cards become stale at the same count.
func totalTranscriptAndAgentLines(files []db.SyncFileDetail) int64 {
	var total int64
	for _, f := range files {
		if f.FileType == "transcript" || f.FileType == "agent" {
			total += int64(f.LastSyncedLine)
		}
	}
	return total
}

// providerParseInput builds the analytics.ParseInput passed to provider
// methods. Centralized so all dispatch sites populate it identically.
func providerParseInput(database *db.DB, store *storage.S3Storage, sessionID string, sessionUserID int64, sessionProvider, externalID string) analytics.ParseInput {
	return analytics.ParseInput{
		DB:         database.Conn(),
		Store:      store,
		SessionID:  sessionID,
		UserID:     sessionUserID,
		Provider:   sessionProvider,
		ExternalID: externalID,
	}
}

// recapDeps are a handler's dependencies for smart recap generation.
type recapDeps struct {
	database       *db.DB
	analyticsStore *analytics.Store
	store          *storage.S3Storage
	generator      *analytics.SmartRecapGenerator
	config         analytics.SmartRecapConfig
}

// newRecapDeps builds a handler's smart recap dependencies, including its generator.
func newRecapDeps(database *db.DB, analyticsStore *analytics.Store, store *storage.S3Storage, config analytics.SmartRecapConfig) recapDeps {
	return recapDeps{
		database:       database,
		analyticsStore: analyticsStore,
		store:          store,
		generator:      analytics.NewSmartRecapGenerator(analyticsStore, database, config.GeneratorConfig()),
		config:         config,
	}
}

// recapSession is the session a smart recap is generated for, plus the
// computed cards the LLM sees as context.
type recapSession struct {
	id         string
	userID     int64 // the owner; generation is charged to their quota
	provider   string
	externalID string
	lineCount  int64
	cardStats  map[string]any
}

// buildRecapInput walks the session's provider through Parse →
// PrepareTranscript and returns the generator input, with ClearMessageIDs
// taken from the provider. Returns false on any error or an empty transcript.
func buildRecapInput(ctx context.Context, d recapDeps, s recapSession, log *slog.Logger) (analytics.GenerateInput, bool) {
	sp, err := analytics.ProviderFor(s.provider)
	if err != nil {
		log.Error("provider lookup failed for smart recap transcript", "error", err, "session_id", s.id)
		return analytics.GenerateInput{}, false
	}
	rollout, err := sp.Parse(ctx, providerParseInput(d.database, d.store, s.id, s.userID, s.provider, s.externalID))
	if err != nil {
		log.Error("Failed to parse session for smart recap", "error", err, "session_id", s.id)
		return analytics.GenerateInput{}, false
	}
	if rollout == nil {
		return analytics.GenerateInput{}, false
	}
	transcript, idMap, err := sp.PrepareTranscript(ctx, rollout)
	if err != nil {
		log.Error("Failed to prepare transcript for smart recap", "error", err, "session_id", s.id)
		return analytics.GenerateInput{}, false
	}
	if transcript == "" {
		return analytics.GenerateInput{}, false
	}
	return analytics.GenerateInput{
		SessionID:       s.id,
		UserID:          s.userID,
		LineCount:       s.lineCount,
		Transcript:      transcript,
		IDMap:           idMap,
		CardStats:       s.cardStats,
		ClearMessageIDs: sp.ClearMessageIDs(),
	}, true
}

// quotaInfo is the owner-only quota summary for used computes against limit.
func quotaInfo(used, limit int) *analytics.SmartRecapQuotaInfo {
	return &analytics.SmartRecapQuotaInfo{
		Used:     used,
		Limit:    limit,
		Exceeded: (&recapquota.Quota{ComputeCount: used}).Exceeded(limit),
	}
}

// HandleGetSessionAnalytics returns computed analytics for a session.
// Uses the same canonical access model as HandleGetSession (CF-132):
// - Owner access: authenticated user who owns the session
// - Public share: anyone (no auth required)
// - System share: any authenticated user
// - Recipient share: authenticated user who is a share recipient
//
// Analytics are cached in the database (5m68):
//   - cards valid at the current line count are served as-is;
//   - current-version cards that only lag the line count are served stale,
//     with a background refresh at most once per analyticsRefreshCooldown;
//   - otherwise the request waits on a detached, per-session deduped compute
//     that persists its cards even if the client leaves.
//
// CF-403 unified the dispatch: all provider-specific behavior is reached
// through analytics.ProviderFor + the SessionProvider interface.
func HandleGetSessionAnalytics(database *db.DB, store *storage.S3Storage, recapConfig analytics.SmartRecapConfig) http.HandlerFunc {
	analyticsStore := analytics.NewStore(database.Conn())
	sessionStore := &dbsession.Store{DB: database}
	recap := newRecapDeps(database, analyticsStore, store, recapConfig)
	computer := &analyticsComputer{database: database, store: store, analyticsStore: analyticsStore, sessionStore: sessionStore}

	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		sessionID := chi.URLParam(r, "id")
		if sessionID == "" {
			respondError(w, http.StatusBadRequest, "Invalid session ID")
			return
		}

		dbCtx, dbCancel := context.WithTimeout(r.Context(), DatabaseTimeout)
		defer dbCancel()

		result := requireCanonicalRead(dbCtx, w, database, sessionID)
		if result == nil {
			return
		}

		session := result.Session

		// Empty session (no transcript file yet) → empty response.
		totalLineCount := totalTranscriptAndAgentLines(session.Files)
		if totalLineCount == 0 {
			respondJSON(w, http.StatusOK, &analytics.AnalyticsResponse{})
			return
		}

		// Parse optional as_of_line query parameter for conditional requests
		// If client already has analytics up to the current line count, return 304
		if asOfLineStr := r.URL.Query().Get("as_of_line"); asOfLineStr != "" {
			asOfLine, err := strconv.ParseInt(asOfLineStr, 10, 64)
			if err != nil {
				respondError(w, http.StatusBadRequest, "as_of_line must be a valid integer")
				return
			}
			if asOfLine < 0 {
				respondError(w, http.StatusBadRequest, "as_of_line must be non-negative")
				return
			}
			if asOfLine >= totalLineCount {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}

		cached, err := analyticsStore.GetCards(dbCtx, sessionID)
		if err != nil {
			log.Error("Failed to get cached cards", "error", err, "session_id", sessionID)
			// Continue to compute fresh analytics
		}

		var response *analytics.AnalyticsResponse
		if cached.AllValid(totalLineCount) {
			response = cached.ToResponse()
		} else if oldest, ok := cached.ServableStale(); ok {
			// Current-version cards that only lag the line count: serve them now
			// (computed_lines stays at their UpToLine, so the client keeps
			// polling) and refresh in the background at most once per cooldown.
			response = cached.ToResponse()
			if time.Since(oldest) > time.Duration(analyticsRefreshCooldown.Load()) {
				computer.start(r.Context(), sessionID, totalLineCount)
			}
		} else {
			// No servable cards (first view, card version bump, missing card):
			// wait on the deduped compute. A departing client stops waiting, but
			// the detached compute still finishes and persists the cards.
			select {
			case res := <-computer.start(r.Context(), sessionID, totalLineCount):
				computed, _ := res.Val.(*computedCards)
				if res.Err != nil || computed == nil {
					respondJSON(w, http.StatusOK, &analytics.AnalyticsResponse{})
					return
				}
				response = computed.cards.ToResponse()
				response.ValidationErrorCount = computed.validationErrorCount
			case <-r.Context().Done():
				return
			}
		}

		// Smart recap (if enabled). The recap transcript is built lazily inside
		// attachOrGenerateSmartRecap, only when a first-time generation runs.
		if recapConfig.Enabled {
			ownerCtx, ownerCancel := context.WithTimeout(r.Context(), DatabaseTimeout)
			sessionUserID, externalID, sessionProvider, err := sessionStore.GetSessionOwnerExternalIDAndProvider(ownerCtx, sessionID)
			ownerCancel()
			if err != nil {
				log.Error("Failed to get session info for smart recap", "error", err, "session_id", sessionID)
			} else {
				attachOrGenerateSmartRecap(r.Context(), &smartRecapContext{
					deps: recap,
					session: recapSession{
						id:         sessionID,
						userID:     sessionUserID,
						provider:   sessionProvider,
						externalID: externalID,
						lineCount:  totalLineCount,
						cardStats:  response.Cards,
					},
					response: response,
					log:      log,
					isOwner:  result.AccessInfo.AccessType == db.SessionAccessOwner,
				})
			}
		}

		attachSuggestedTitle(database, sessionID, response)
		respondJSON(w, http.StatusOK, response)
	}
}

// computedCards is the shared result of one analytics cards compute.
type computedCards struct {
	cards                *analytics.Cards
	validationErrorCount int
}

// analyticsComputer runs the analytics cache-miss path: owner lookup, provider
// Parse, ComputeCards, persist. Computes are detached from the request,
// bounded by analyticsComputeTimeout, and deduped per session ID through
// analyticsComputeGroup.
type analyticsComputer struct {
	database       *db.DB
	store          *storage.S3Storage
	analyticsStore *analytics.Store
	sessionStore   *dbsession.Store
}

// start joins (or starts) the in-flight compute for sessionID and returns its
// result channel. The channel is buffered, so callers that don't wait (the
// background refresh) leak nothing. parent supplies the logger; its
// cancellation is ignored.
func (c *analyticsComputer) start(parent context.Context, sessionID string, lineCount int64) <-chan singleflight.Result {
	return analyticsComputeGroup.DoChan(sessionID, func() (val any, err error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), analyticsComputeTimeout)
		defer cancel()
		log := logger.Ctx(ctx).With("session_id", sessionID)
		// DoChan re-panics in a fresh goroutine, which would crash the
		// process; turn a compute panic into an error instead.
		defer func() {
			if p := recover(); p != nil {
				log.Error("Analytics compute panicked", "panic", p, "stack", string(debug.Stack()))
				val, err = nil, fmt.Errorf("analytics compute panicked: %v", p)
			}
		}()
		return c.compute(logger.WithLogger(ctx, log), sessionID, lineCount)
	})
}

// compute parses the session, computes its cards and persists them. It logs
// its own failures. A nil result with nil error means there is nothing to
// compute (unknown provider, no transcript).
func (c *analyticsComputer) compute(ctx context.Context, sessionID string, lineCount int64) (*computedCards, error) {
	log := logger.Ctx(ctx)

	ownerCtx, ownerCancel := context.WithTimeout(ctx, DatabaseTimeout)
	sessionUserID, externalID, sessionProvider, err := c.sessionStore.GetSessionOwnerExternalIDAndProvider(ownerCtx, sessionID)
	ownerCancel()
	if err != nil {
		log.Error("Failed to get session info", "error", err)
		return nil, err
	}

	sp, err := analytics.ProviderFor(sessionProvider)
	if err != nil {
		log.Error("provider lookup failed for analytics", "error", err, "provider", sessionProvider)
		return nil, nil
	}

	rollout, err := sp.Parse(ctx, providerParseInput(c.database, c.store, sessionID, sessionUserID, sessionProvider, externalID))
	if err != nil {
		log.Error("Failed to parse session for analytics", "error", err)
		return nil, err
	}
	if rollout == nil {
		return nil, nil
	}

	// Enrich the ctx logger so any unknown-model pricing warning emitted deep
	// in the compute path is traceable to this session.
	computed := sp.ComputeCards(logger.WithLogger(ctx, log.With("provider", sessionProvider)), rollout)
	if computed.ValidationErrorCount > 0 {
		log.Warn("Transcript validation errors detected", "validation_error_count", computed.ValidationErrorCount)
	}
	if hook := analyticsComputeHook.Load(); hook != nil && *hook != nil {
		(*hook)()
	}
	// Agent downloads that fail are skipped, so a compute that ran out of time
	// may be partial: never cache it as valid for lineCount.
	if err := ctx.Err(); err != nil {
		log.Error("Analytics compute did not finish in time; not caching cards", "error", err, "timeout", analyticsComputeTimeout)
		return nil, err
	}

	cards := computed.ToCards(sessionID, lineCount)
	// Fresh DB deadline, created after the (possibly long) compute.
	upsertCtx, upsertCancel := context.WithTimeout(context.WithoutCancel(ctx), DatabaseTimeout)
	defer upsertCancel()
	if err := c.analyticsStore.UpsertCards(upsertCtx, cards); err != nil {
		log.Error("Failed to cache cards", "error", err)
	} else {
		releasePrecomputeQuarantine(upsertCtx, c.analyticsStore, sessionID, analytics.BucketRegularCards, log)
	}
	return &computedCards{cards: cards, validationErrorCount: computed.ValidationErrorCount}, nil
}

// releasePrecomputeQuarantine clears the worker's failure tracking for one
// bucket after an on-view compute for it succeeded (6kbe), so a session the
// worker quarantined resumes background refreshes. Best-effort: an error is
// logged and never fails the request.
func releasePrecomputeQuarantine(ctx context.Context, store *analytics.Store, sessionID, bucket string, log *slog.Logger) {
	if err := store.RecordSuccess(ctx, sessionID, bucket); err != nil {
		log.Warn("Failed to release precompute quarantine", "error", err, "session_id", sessionID, "bucket", bucket)
	}
}

// smartRecapContext groups the parameters needed for smart recap attachment/generation.
type smartRecapContext struct {
	deps     recapDeps
	session  recapSession
	response *analytics.AnalyticsResponse
	log      *slog.Logger
	isOwner  bool
}

var (
	// errRecapLockHeld: another generation holds the session's recap lock.
	errRecapLockHeld = errors.New("smart recap lock held")
	// errRecapNoTranscript: the transcript could not be built (logged by buildRecapInput).
	errRecapNoTranscript = errors.New("smart recap transcript unavailable")
)

// generateSmartRecap runs the lock precheck, input build, generation and
// quarantine release shared by the first-view attach path and the owner
// regenerate endpoint. Callers do their own auth and quota gating and map the
// returned error to their response. existing is the stored card, or nil.
func generateSmartRecap(ctx context.Context, d recapDeps, s recapSession, existing *analytics.SmartRecapCardRecord, log *slog.Logger) (*analytics.GenerateResult, error) {
	if existing != nil && !existing.CanAcquireLock(d.config.LockTimeoutSeconds) {
		return nil, errRecapLockHeld
	}
	input, ok := buildRecapInput(ctx, d, s, log)
	if !ok {
		return nil, errRecapNoTranscript
	}
	result := d.generator.Generate(ctx, input, d.config.LockTimeoutSeconds, false)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.Skipped {
		return nil, errRecapLockHeld
	}
	releaseCtx, releaseCancel := context.WithTimeout(context.WithoutCancel(ctx), DatabaseTimeout)
	releasePrecomputeQuarantine(releaseCtx, d.analyticsStore, s.id, analytics.BucketSmartRecap, log)
	releaseCancel()
	return result, nil
}

// attachOrGenerateSmartRecap adds smart recap to the analytics response.
// - If a cached smart recap exists: return it (regardless of staleness)
// - If no smart recap exists: generate synchronously (first-time only)
// Staleness-based regeneration is handled by background worker and manual regenerate endpoint.
// The transcript is downloaded and built via streaming only when generation is needed.
// isOwner controls whether quota info is included in the response (private to owner).
// session.cardStats contains the computed analytics cards to include in the LLM prompt for context.
// If smart recap generation fails, an error is added to response.CardErrors for graceful degradation.
func attachOrGenerateSmartRecap(ctx context.Context, sc *smartRecapContext) {
	addCardError := func(errMsg string) {
		if sc.response.CardErrors == nil {
			sc.response.CardErrors = make(map[string]string)
		}
		sc.response.CardErrors["smart_recap"] = errMsg
	}
	cfg := sc.deps.config

	dbCtx, cancel := context.WithTimeout(ctx, DatabaseTimeout)
	defer cancel()

	smartCard, err := sc.deps.analyticsStore.GetSmartRecapCard(dbCtx, sc.session.id)
	if err != nil {
		sc.log.Error("Failed to get smart recap card", "error", err, "session_id", sc.session.id)
		addCardError("Failed to load smart recap")
		return
	}

	// Get quota info — needed for generation decisions, but only expose to owner.
	// Quota is tracked against the session owner, not the viewer.
	// GetOrCreate atomically resets count if month is stale.
	quota, err := recapquota.GetOrCreate(dbCtx, sc.deps.database.Conn(), sc.session.userID)
	if err != nil {
		sc.log.Error("Failed to get smart recap quota", "error", err, "user_id", sc.session.userID)
	} else if quotaEnabled(cfg) && sc.isOwner {
		sc.response.SmartRecapQuota = quotaInfo(quota.ComputeCount, cfg.QuotaLimit)
	}

	if smartCard.HasValidVersion() {
		addSmartRecapToResponse(sc.response, smartCard)
		return
	}

	// No valid card exists — generate first-time if quota allows. A nil quota
	// (lookup failed above) is never exceeded, so generation still runs.
	if quota.Exceeded(cfg.QuotaLimit) {
		if smartCard != nil {
			addSmartRecapToResponse(sc.response, smartCard)
		} else {
			reason := "unavailable"
			if sc.isOwner {
				reason = "quota_exceeded"
			}
			sc.response.SmartRecapMissingReason = &reason
		}
		return
	}

	genResult, err := generateSmartRecap(ctx, sc.deps, sc.session, smartCard, sc.log)
	switch {
	case errors.Is(err, errRecapLockHeld):
		return
	case errors.Is(err, errRecapNoTranscript):
		addCardError("Failed to download transcript for smart recap")
		return
	case err != nil:
		sc.log.Error("Failed to generate smart recap", "error", err, "session_id", sc.session.id)
		addCardError("Failed to generate smart recap")
		return
	}
	addGeneratedRecapToResponse(sc.response, genResult)
}

// attachSuggestedTitle fetches and attaches the suggested session title to the response.
// Uses context.Background() to ensure the query succeeds even if the request context
// is near its deadline (e.g., after a long smart recap generation).
// Skips the query if the title is already set on the response (e.g., from fresh generation).
func attachSuggestedTitle(database *db.DB, sessionID string, response *analytics.AnalyticsResponse) {
	if response.SuggestedSessionTitle != nil {
		return
	}
	titleCtx, titleCancel := context.WithTimeout(context.Background(), DatabaseTimeout)
	defer titleCancel()
	var suggestedTitle sql.NullString
	if err := database.Conn().QueryRowContext(titleCtx,
		`SELECT suggested_session_title FROM sessions WHERE id = $1`, sessionID,
	).Scan(&suggestedTitle); err == nil && suggestedTitle.Valid {
		response.SuggestedSessionTitle = &suggestedTitle.String
	}
}

// addGeneratedRecapToResponse adds a freshly generated recap and its
// suggested title (if the LLM produced one) to the response.
func addGeneratedRecapToResponse(response *analytics.AnalyticsResponse, result *analytics.GenerateResult) {
	addSmartRecapToResponse(response, result.Card)
	if result.SuggestedTitle != "" {
		response.SuggestedSessionTitle = &result.SuggestedTitle
	}
}

// addSmartRecapToResponse adds the smart recap card data to the response.
func addSmartRecapToResponse(response *analytics.AnalyticsResponse, card *analytics.SmartRecapCardRecord) {
	response.Cards["smart_recap"] = analytics.SmartRecapCardData{
		Recap:                     card.Recap,
		WentWell:                  card.WentWell,
		WentBad:                   card.WentBad,
		HumanSuggestions:          card.HumanSuggestions,
		EnvironmentSuggestions:    card.EnvironmentSuggestions,
		DefaultContextSuggestions: card.DefaultContextSuggestions,
		ComputedAt:                card.ComputedAt.Format(time.RFC3339),
		ModelUsed:                 card.ModelUsed,
		LLMProvider:               card.LLMProvider,
	}
}

// HandleRegenerateSmartRecap forces regeneration of the smart recap for a session.
// This endpoint is owner-only and bypasses the staleness check.
// Generation is synchronous - the request blocks until the LLM completes.
// Returns 409 Conflict if generation is already in progress (lock held).
func HandleRegenerateSmartRecap(database *db.DB, store *storage.S3Storage, recapConfig analytics.SmartRecapConfig) http.HandlerFunc {
	analyticsStore := analytics.NewStore(database.Conn())
	sessionStore := &dbsession.Store{DB: database}
	recap := newRecapDeps(database, analyticsStore, store, recapConfig)

	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		if !recapConfig.Enabled {
			respondError(w, http.StatusNotFound, "Smart recap not available")
			return
		}

		sessionID := chi.URLParam(r, "id")
		if sessionID == "" {
			respondError(w, http.StatusBadRequest, "Invalid session ID")
			return
		}

		userID, ok := requireUserID(w, r)
		if !ok {
			return
		}

		dbCtx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
		defer cancel()

		sessionUserID, externalID, sessionProvider, err := sessionStore.GetSessionOwnerExternalIDAndProvider(dbCtx, sessionID)
		if err != nil {
			log.Error("Failed to get session", "error", err, "session_id", sessionID)
			respondError(w, http.StatusNotFound, "Session not found")
			return
		}

		if sessionUserID != userID {
			respondError(w, http.StatusForbidden, "Only the session owner can regenerate the recap")
			return
		}

		session, err := sessionStore.GetSessionDetail(dbCtx, sessionID, userID)
		if err != nil {
			log.Error("Failed to get session detail", "error", err, "session_id", sessionID)
			respondError(w, http.StatusInternalServerError, "Failed to get session")
			return
		}

		totalLineCount := totalTranscriptAndAgentLines(session.Files)
		if totalLineCount == 0 {
			respondError(w, http.StatusBadRequest, "No transcript available")
			return
		}

		// Check quota
		quota, err := recapquota.GetOrCreate(dbCtx, database.Conn(), userID)
		if err != nil {
			log.Error("Failed to get quota", "error", err, "user_id", userID)
			respondError(w, http.StatusInternalServerError, "Failed to check quota")
			return
		}

		if quota.Exceeded(recapConfig.QuotaLimit) {
			respondError(w, http.StatusForbidden, "Recap generation limit reached")
			return
		}

		smartCard, err := analyticsStore.GetSmartRecapCard(dbCtx, sessionID)
		if err != nil {
			log.Error("Failed to get smart recap card", "error", err, "session_id", sessionID)
		}

		cached, err := analyticsStore.GetCards(dbCtx, sessionID)
		if err != nil {
			log.Error("Failed to get cached cards", "error", err, "session_id", sessionID)
		}
		var cardStats map[string]any
		if cached != nil {
			cardStats = cached.ToResponse().Cards
		}

		genResult, err := generateSmartRecap(r.Context(), recap, recapSession{
			id:         sessionID,
			userID:     sessionUserID,
			provider:   sessionProvider,
			externalID: externalID,
			lineCount:  totalLineCount,
			cardStats:  cardStats,
		}, smartCard, log)
		switch {
		case errors.Is(err, errRecapLockHeld):
			respondError(w, http.StatusConflict, "Generation already in progress")
			return
		case errors.Is(err, errRecapNoTranscript):
			respondError(w, http.StatusInternalServerError, "Failed to download transcript")
			return
		case err != nil:
			log.Error("Failed to generate smart recap", "error", err, "session_id", sessionID)
			respondError(w, http.StatusInternalServerError, "Failed to generate smart recap")
			return
		}

		response := &analytics.AnalyticsResponse{
			Cards: make(map[string]any),
		}
		if quotaEnabled(recapConfig) {
			// This generation spent one compute after quota was read.
			response.SmartRecapQuota = quotaInfo(quota.ComputeCount+1, recapConfig.QuotaLimit)
		}
		addGeneratedRecapToResponse(response, genResult)
		respondJSON(w, http.StatusOK, response)
	}
}
