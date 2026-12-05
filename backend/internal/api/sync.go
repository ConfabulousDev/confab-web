package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/codex"
	"github.com/ConfabulousDev/confab-web/internal/db"
	dbcodex "github.com/ConfabulousDev/confab-web/internal/db/codex"
	dbcursor "github.com/ConfabulousDev/confab-web/internal/db/cursor"
	dbevents "github.com/ConfabulousDev/confab-web/internal/db/events"
	dbgithub "github.com/ConfabulousDev/confab-web/internal/db/github"
	dbsession "github.com/ConfabulousDev/confab-web/internal/db/session"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/storage"
	"github.com/ConfabulousDev/confab-web/internal/validation"
	"github.com/go-chi/chi/v5"
)

// ============================================================================
// Request/Response Types
// ============================================================================

// SyncInitMetadata contains optional metadata for session initialization.
// This groups session metadata consistently with the chunk API's metadata field.
type SyncInitMetadata struct {
	CWD      string          `json:"cwd,omitempty"`
	GitInfo  json.RawMessage `json:"git_info,omitempty"`
	Hostname string          `json:"hostname,omitempty"`
	Username string          `json:"username,omitempty"`
}

// SyncInitRequest is the request body for POST /api/v1/sync/init
type SyncInitRequest struct {
	ExternalID     string            `json:"external_id"`
	TranscriptPath string            `json:"transcript_path"`
	Metadata       *SyncInitMetadata `json:"metadata,omitempty"`

	// Provider identifies which agent produced the session. Pointer
	// distinguishes "field omitted" (nil → defaulted to "claude-code")
	// from "explicit empty string" (rejected with 400). Accepted explicit
	// values are the canonical providers in models.CanonicalProviders
	// ("claude-code", "codex", "opencode", "cursor").
	Provider *string `json:"provider,omitempty"`

	// ===========================================================================
	// DEPRECATED: The following top-level fields are deprecated.
	// Use the nested Metadata struct instead for consistency with the chunk API.
	// These fields are kept for backward compatibility with older CLI versions.
	// When both are provided, Metadata takes precedence.
	// ===========================================================================

	// Deprecated: Use Metadata.CWD instead.
	CWD string `json:"cwd,omitempty"`
	// Deprecated: Use Metadata.GitInfo instead.
	GitInfo json.RawMessage `json:"git_info,omitempty"`
}

// SyncInitResponse is the response for POST /api/v1/sync/init
type SyncInitResponse struct {
	SessionID string `json:"session_id"`
	// Provider echoes the resolved provider for this session, so clients
	// can verify which agent identity the backend recorded. One of the
	// canonical providers in models.CanonicalProviders.
	Provider string                       `json:"provider"`
	Files    map[string]SyncFileStateResp `json:"files"`
}

// SyncFileStateResp represents the sync state for a single file in API responses
type SyncFileStateResp struct {
	LastSyncedLine int `json:"last_synced_line"`
}

// SyncChunkMetadata contains optional mutable metadata that can be updated with each chunk
// This allows metadata like git info to be updated throughout the session lifecycle,
// rather than only at init time.
type SyncChunkMetadata struct {
	GitInfo          json.RawMessage           `json:"git_info,omitempty"`           // Git metadata (repo_url, branch, etc.)
	Summary          *string                   `json:"summary,omitempty"`            // First summary from transcript
	FirstUserMessage *string                   `json:"first_user_message,omitempty"` // First user message
	CodexRollout     *SyncCodexRolloutMetadata `json:"codex_rollout,omitempty"`      // Codex rollout sidecar metadata (codex provider only)

	// LatestMessageAt carries an explicit session timestamp for providers whose
	// transcript lines have no per-line timestamp (cursor). When set on a
	// transcript chunk, it feeds session.last_message_at the same way per-line
	// timestamp extraction does for Claude/Codex/OpenCode. The Cursor CLI sets
	// this from ~/.cursor/chats/<workspace-hash>/<session-id>/meta.json's
	// updatedAtMs (ms → RFC3339); omit it when meta.json is absent and
	// last_message_at stays NULL until a later chunk carries one. Ignored for
	// providers that already extract per-line timestamps.
	LatestMessageAt *time.Time `json:"latest_message_at,omitempty"`

	// CreatedAt carries the session's creation time, the start anchor for
	// estimating a Cursor session's duration (5w7r). Cursor JSONL lines have no
	// per-line timestamp, so duration is the span between this start and
	// last_message_at. The Cursor CLI sets it from the same meta.json's
	// createdAtMs (ms → RFC3339). When present and earlier than the session's
	// current first_seen (the init-time fallback start anchor), it LOWERS
	// first_seen to refine the start; a later value never raises first_seen, and
	// far-future values are clamped/dropped (same guard as LatestMessageAt).
	// Omit when meta.json is absent — first_seen stays the start anchor.
	// Ignored for providers that already extract per-line timestamps.
	CreatedAt *time.Time `json:"created_at,omitempty"`

	// Model names the model that produced this Cursor session, sourced by the
	// CLI from ~/.cursor/.../state.vscdb (composerData.modelConfig.modelName,
	// joined by composerId == session-uuid). Cursor JSONL carries no model
	// field, so this is the only model signal. Best-effort: omit when the CLI
	// cannot recover it. On a cursor transcript chunk a non-empty value is
	// persisted into the cursor_session_meta sidecar (zsr6), where the analytics
	// step reads it back to populate the session card's ModelsUsed.
	Model *string `json:"model,omitempty"`
}

// SyncCodexRolloutMetadata registers a Codex thread (root or child subagent)
// against its hosted session+file. The chunk endpoint upserts this into
// codex_rollouts after the S3 chunk and sync_files state writes succeed.
//
// ParentThreadUUID is a pointer so omission (nil) is distinguishable from
// explicit empty (rejected). First-write-wins applies on the parent at the
// DB layer; non-empty values for other fields are preserved across re-upserts.
type SyncCodexRolloutMetadata struct {
	ThreadUUID       string  `json:"thread_uuid"`
	ParentThreadUUID *string `json:"parent_thread_uuid,omitempty"`
	RolloutPath      string  `json:"rollout_path"`
	CWD              string  `json:"cwd,omitempty"`
	Model            string  `json:"model,omitempty"`
	Source           string  `json:"source,omitempty"`
	ThreadSource     string  `json:"thread_source,omitempty"`
	AgentPath        string  `json:"agent_path,omitempty"`
	AgentRole        string  `json:"agent_role,omitempty"`
	AgentNickname    string  `json:"agent_nickname,omitempty"`
}

// SyncChunkRequest is the request body for POST /api/v1/sync/chunk
type SyncChunkRequest struct {
	SessionID string             `json:"session_id"`
	FileName  string             `json:"file_name"`
	FileType  string             `json:"file_type"`
	FirstLine int                `json:"first_line"`
	Lines     []string           `json:"lines"`
	Metadata  *SyncChunkMetadata `json:"metadata,omitempty"` // Optional: mutable session metadata (git_info, summary, first_user_message)
}

// SyncChunkResponse is the response for POST /api/v1/sync/chunk
type SyncChunkResponse struct {
	LastSyncedLine int `json:"last_synced_line"`
}

// SyncEventRequest is the request body for POST /api/v1/sync/event
type SyncEventRequest struct {
	SessionID string          `json:"session_id"`
	EventType string          `json:"event_type"` // "session_end"
	Timestamp time.Time       `json:"timestamp"`  // When the event occurred
	Payload   json.RawMessage `json:"payload"`    // Full event payload (e.g., HookInput)
}

// SyncEventResponse is the response for POST /api/v1/sync/event
type SyncEventResponse struct {
	Success bool `json:"success"`
}

// UpdateSummaryRequest is the request body for PATCH /api/v1/sessions/{external_id}/summary
type UpdateSummaryRequest struct {
	Summary string `json:"summary"`
}

// ============================================================================
// Handlers
// ============================================================================

// handleSyncInit initializes or resumes a sync session
// POST /api/v1/sync/init
func (s *Server) handleSyncInit(w http.ResponseWriter, r *http.Request) {
	log := logger.Ctx(r.Context())

	// Get authenticated user
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	// Parse request
	var req SyncInitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	// Validate required fields
	if req.ExternalID == "" {
		respondError(w, http.StatusBadRequest, "external_id is required")
		return
	}
	if req.TranscriptPath == "" {
		respondError(w, http.StatusBadRequest, "transcript_path is required")
		return
	}

	// Validate field lengths
	if err := validation.ValidateExternalID(req.ExternalID); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validation.ValidateTranscriptPath(req.TranscriptPath); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Resolve provider. A missing field (nil pointer) is defaulted to
	// claude-code for backward compatibility with existing CLI clients.
	// An explicit empty string flows through to ValidateProvider and is
	// rejected — distinct from "field omitted entirely".
	var provider string
	if req.Provider == nil {
		provider = models.ProviderClaudeCode
	} else {
		provider = *req.Provider
	}
	if err := validation.ValidateProvider(provider); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Extract metadata, preferring new nested format over deprecated top-level fields
	cwd := req.CWD
	gitInfo := req.GitInfo
	var hostname, username string
	if req.Metadata != nil {
		if req.Metadata.CWD != "" {
			cwd = req.Metadata.CWD
		}
		if req.Metadata.GitInfo != nil {
			gitInfo = req.Metadata.GitInfo
		}
		hostname = req.Metadata.Hostname
		username = req.Metadata.Username
	}

	// Validate cwd regardless of which field it came from
	if err := validation.ValidateCWD(cwd); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Validate hostname and username
	if err := validation.ValidateHostname(hostname); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validation.ValidateUsername(username); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	// CF-494: validate git_info shape (new remotes/tracking_remote fields).
	// Old-shape payloads pass through untouched; tolerant to malformed JSON.
	if err := validation.ValidateGitInfo(gitInfo); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Find or create session
	ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
	defer cancel()

	params := db.SyncSessionParams{
		ExternalID:     req.ExternalID,
		TranscriptPath: req.TranscriptPath,
		CWD:            cwd,
		GitInfo:        gitInfo,
		Hostname:       hostname,
		Username:       username,
		Provider:       provider,
	}
	sessionStore := &dbsession.Store{DB: s.db}
	sessionID, files, err := sessionStore.FindOrCreateSyncSession(ctx, userID, params)
	if err != nil {
		log.Error("Failed to find/create sync session", "error", err, "user_id", userID, "external_id", req.ExternalID)
		respondError(w, http.StatusInternalServerError, "Failed to initialize sync session")
		return
	}

	// Convert to response format
	respFiles := make(map[string]SyncFileStateResp)
	for fileName, state := range files {
		respFiles[fileName] = SyncFileStateResp{
			LastSyncedLine: state.LastSyncedLine,
		}
	}

	log.Info("Sync session initialized",
		"session_id", sessionID,
		"external_id", req.ExternalID,
		"provider", provider,
		"file_count", len(files))

	respondJSON(w, http.StatusOK, SyncInitResponse{
		SessionID: sessionID,
		Provider:  provider,
		Files:     respFiles,
	})
}

// handleSyncChunk uploads a chunk of lines for a file
// POST /api/v1/sync/chunk
func (s *Server) handleSyncChunk(w http.ResponseWriter, r *http.Request) {
	log := logger.Ctx(r.Context())

	// Get authenticated user
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	// Parse request
	var req SyncChunkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if err := validateSyncChunk(&req); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Verify session ownership and get external_id (needed for S3 key)
	dbCtx, dbCancel := context.WithTimeout(r.Context(), DatabaseTimeout)
	defer dbCancel()

	sessionStore := &dbsession.Store{DB: s.db}
	externalID, provider, err := sessionStore.VerifySessionOwnership(dbCtx, req.SessionID, userID)
	if err != nil {
		if respondOwnershipError(w, err) {
			return
		}
		log.Error("Failed to verify session ownership", "error", err, "session_id", req.SessionID)
		respondError(w, http.StatusInternalServerError, "Failed to verify session")
		return
	}

	intake := intakeFor(provider, &req)

	// codex_rollout metadata is only meaningful for codex sessions. Check
	// after VerifySessionOwnership so we don't leak the existence of someone
	// else's claude-code session via this validation path.
	if req.Metadata != nil && req.Metadata.CodexRollout != nil && !intake.acceptsCodexRollout {
		respondError(w, http.StatusBadRequest,
			"codex_rollout metadata is only supported for codex sessions")
		return
	}

	if !checkChunkContinuity(dbCtx, w, sessionStore, &req) {
		return
	}

	scan := scanChunkLines(intake, req.Lines)
	lastLine := req.FirstLine + len(req.Lines) - 1

	// Upload chunk to S3
	storageCtx, storageCancel := context.WithTimeout(r.Context(), StorageTimeout)
	defer storageCancel()

	s3Key, err := s.storage.UploadChunk(storageCtx, userID, provider, externalID, req.FileName, req.FirstLine, lastLine, scan.content)
	if err != nil {
		log.Error("Failed to upload chunk",
			"error", err,
			"session_id", req.SessionID,
			"file_name", req.FileName,
			"first_line", req.FirstLine,
			"last_line", lastLine)
		respondStorageError(w, err, "Failed to upload chunk")
		return
	}

	// Update sync state in DB (includes session's last_message_at if we found timestamps)
	updateCtx, updateCancel := context.WithTimeout(r.Context(), DatabaseTimeout)
	defer updateCancel()

	u := chunkMetadataUpdate(intake, &req, scan)
	if err := sessionStore.UpdateSyncFileState(updateCtx, req.SessionID, req.FileName, req.FileType, lastLine, u.latestTimestamp, u.createdAt, u.summary, u.firstUserMessage, u.gitInfo); err != nil {
		log.Error("Failed to update sync state",
			"error", err,
			"session_id", req.SessionID,
			"file_name", req.FileName,
			"last_line", lastLine)
		// Note: S3 chunk was already uploaded - consider this a partial success
		// The next sync will detect the mismatch and can retry
		respondError(w, http.StatusInternalServerError, "Failed to update sync state")
		return
	}

	if !s.persistChunkSidecars(updateCtx, w, userID, &req, intake, scan.prLinks) {
		return
	}

	log.Debug("Chunk uploaded",
		"session_id", req.SessionID,
		"file_name", req.FileName,
		"first_line", req.FirstLine,
		"last_line", lastLine,
		"s3_key", s3Key)

	respondJSON(w, http.StatusOK, SyncChunkResponse{
		LastSyncedLine: lastLine,
	})
}

// handleSyncEvent records a session lifecycle event
// POST /api/v1/sync/event
func (s *Server) handleSyncEvent(w http.ResponseWriter, r *http.Request) {
	log := logger.Ctx(r.Context())

	// Get authenticated user
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	// Parse request
	var req SyncEventRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}

	// Validate required fields
	if req.SessionID == "" {
		respondError(w, http.StatusBadRequest, "session_id is required")
		return
	}
	if req.EventType == "" {
		respondError(w, http.StatusBadRequest, "event_type is required")
		return
	}
	if req.EventType != "session_end" {
		respondError(w, http.StatusBadRequest, "invalid event_type: must be 'session_end'")
		return
	}
	if req.Timestamp.IsZero() {
		respondError(w, http.StatusBadRequest, "timestamp is required")
		return
	}

	// Verify session ownership
	dbCtx, dbCancel := context.WithTimeout(r.Context(), DatabaseTimeout)
	defer dbCancel()

	sessionStore := &dbsession.Store{DB: s.db}
	_, _, err := sessionStore.VerifySessionOwnership(dbCtx, req.SessionID, userID)
	if err != nil {
		if respondOwnershipError(w, err) {
			return
		}
		log.Error("Failed to verify session ownership", "error", err, "session_id", req.SessionID)
		respondError(w, http.StatusInternalServerError, "Failed to verify session")
		return
	}

	// Insert event
	eventsStore := &dbevents.Store{DB: s.db}
	err = eventsStore.InsertSessionEvent(dbCtx, db.SessionEventParams{
		SessionID:      req.SessionID,
		EventType:      req.EventType,
		EventTimestamp: req.Timestamp,
		Payload:        req.Payload,
	})
	if err != nil {
		log.Error("Failed to insert session event", "error", err, "session_id", req.SessionID, "event_type", req.EventType)
		respondError(w, http.StatusInternalServerError, "Failed to record event")
		return
	}

	log.Info("Session event recorded",
		"session_id", req.SessionID,
		"event_type", req.EventType,
		"timestamp", req.Timestamp)

	respondJSON(w, http.StatusOK, SyncEventResponse{Success: true})
}

// handleUpdateSessionSummary updates the summary for a session by external_id
// PATCH /api/v1/sessions/{external_id}/summary
func (s *Server) handleUpdateSessionSummary(w http.ResponseWriter, r *http.Request) {
	log := logger.Ctx(r.Context())

	// Get authenticated user
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	// Get external_id from URL
	externalID := chi.URLParam(r, "external_id")
	if externalID == "" {
		respondError(w, http.StatusBadRequest, "external_id is required")
		return
	}

	// Parse request body
	var req UpdateSummaryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	// Validate summary length
	if err := validation.ValidateSummary(req.Summary); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Update summary in database
	ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
	defer cancel()

	sessionStore := &dbsession.Store{DB: s.db}
	err := sessionStore.UpdateSessionSummary(ctx, externalID, userID, req.Summary)
	if err != nil {
		if respondOwnershipError(w, err) {
			return
		}
		log.Error("Failed to update session summary", "error", err, "external_id", externalID)
		respondError(w, http.StatusInternalServerError, "Failed to update summary")
		return
	}

	log.Info("Session summary updated", "external_id", externalID)
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ============================================================================
// Chunk intake helpers (handleSyncChunk)
// ============================================================================

// validateSyncChunk checks the request shape and field lengths before any DB
// access. The returned error's text is the 400 response message.
func validateSyncChunk(req *SyncChunkRequest) error {
	switch {
	case req.SessionID == "":
		return errors.New("session_id is required")
	case req.FileName == "":
		return errors.New("file_name is required")
	case req.FileType == "":
		return errors.New("file_type is required")
	case req.FileType == "todo":
		return errors.New("todo file sync is no longer supported")
	case req.FirstLine < 1:
		return errors.New("first_line must be >= 1")
	case len(req.Lines) == 0:
		return errors.New("lines array cannot be empty")
	}

	if err := validation.ValidateSyncFileName(req.FileName); err != nil {
		return err
	}
	m := req.Metadata
	if m == nil {
		return nil
	}
	if m.Summary != nil {
		if err := validation.ValidateSummary(*m.Summary); err != nil {
			return err
		}
	}
	if m.FirstUserMessage != nil {
		if err := validation.ValidateFirstUserMessage(*m.FirstUserMessage); err != nil {
			return err
		}
	}
	if cr := m.CodexRollout; cr != nil {
		if err := validation.ValidateCodexRolloutMetadata(
			cr.ThreadUUID, cr.ParentThreadUUID,
			cr.RolloutPath, cr.CWD, cr.Model, cr.Source, cr.ThreadSource,
			cr.AgentPath, cr.AgentRole, cr.AgentNickname,
		); err != nil {
			return err
		}
	}
	// zsr6: validate the Cursor metadata.model length (persisted into the
	// cursor_session_meta sidecar). Empty/absent is valid (skipped).
	if m.Model != nil {
		if err := validation.ValidateCursorModel(*m.Model); err != nil {
			return err
		}
	}
	// CF-494: validate git_info shape (new remotes/tracking_remote fields).
	// Only transcript chunks read git_info, so only they validate it.
	if m.GitInfo != nil && req.FileType == "transcript" {
		if err := validation.ValidateGitInfo(m.GitInfo); err != nil {
			return err
		}
	}
	return nil
}

// checkChunkContinuity enforces that the chunk continues exactly where the
// file's sync state left off (no gaps, no overlaps) and that the file is under
// the soft chunk-count cap. It writes the error response and returns false on
// failure.
func checkChunkContinuity(ctx context.Context, w http.ResponseWriter, store *dbsession.Store, req *SyncChunkRequest) bool {
	log := logger.Ctx(ctx)

	// ErrFileNotFound is fine - it's a new file, expectedFirstLine stays 1
	syncState, err := store.GetSyncFileState(ctx, req.SessionID, req.FileName)
	expectedFirstLine := 1
	if err == nil {
		expectedFirstLine = syncState.LastSyncedLine + 1
	} else if !errors.Is(err, db.ErrFileNotFound) {
		log.Error("Failed to get sync state", "error", err, "session_id", req.SessionID, "file_name", req.FileName)
		respondError(w, http.StatusInternalServerError, "Failed to get sync state")
		return false
	}

	if req.FirstLine != expectedFirstLine {
		log.Warn("Chunk continuity error",
			"session_id", req.SessionID,
			"file_name", req.FileName,
			"expected_first_line", expectedFirstLine,
			"actual_first_line", req.FirstLine)
		respondError(w, http.StatusBadRequest,
			fmt.Sprintf("first_line must be %d (got %d) - chunks must be contiguous", expectedFirstLine, req.FirstLine))
		return false
	}

	// Soft limit check on chunk count (if known)
	// This is a soft limit - races may allow slightly exceeding it, but reads will self-heal
	if syncState != nil && syncState.ChunkCount != nil && *syncState.ChunkCount >= storage.MaxChunksPerFile {
		log.Warn("Chunk limit exceeded",
			"session_id", req.SessionID,
			"file_name", req.FileName,
			"chunk_count", *syncState.ChunkCount,
			"limit", storage.MaxChunksPerFile)
		respondError(w, http.StatusBadRequest,
			fmt.Sprintf("File has too many chunks (limit: %d). Consider starting a new session.", storage.MaxChunksPerFile))
		return false
	}
	return true
}

// chunkIntake is one chunk's provider-specific intake behaviour, with the
// protocol gates already applied: a nil hook or a false flag means "skip".
type chunkIntake struct {
	// Per-line hooks, run by scanChunkLines on transcript chunks only, so
	// agent and other files never touch the session row.

	// lineTimestamp feeds sessions.last_message_at. CF-355 keeps it
	// independent of PR-link extraction so every provider whose lines carry a
	// time populates the activity column.
	lineTimestamp func(line string) *time.Time
	// firstUserMessage derives first_user_message from the first chunk when
	// the client sent none.
	firstUserMessage func(line string) string
	// prLink extracts a GitHub PR link from one line.
	prLink func(line string) *models.GitHubLink

	// normalizeFirstUserMessage cleans the client-sent first_user_message; an
	// empty result drops the field.
	normalizeFirstUserMessage func(string) string
	// acceptsCodexRollout allows metadata.codex_rollout on this session.
	acceptsCodexRollout bool
	// persistsModelSidecar stores metadata.model in cursor_session_meta.
	persistsModelSidecar bool
}

// intakeFor resolves the chunk's intake hooks for the session's provider.
//
//   - Timestamps: Claude Code and Codex lines carry a top-level ISO-8601
//     "timestamp"; OpenCode carries info.time.created (epoch ms). Cursor lines
//     carry none, so cursor relies on metadata.latest_message_at instead.
//   - PR links: Claude-Code-specific (the pr-link transcript event).
//   - First user message: codex only. Codex sessions never carry a summary,
//     so their list visibility rests entirely on first_user_message: a NULL
//     column drops the session out of the session list AND out of Trends /
//     cost-by-model (db.ListableSessionPredicate). Deriving it here rather than
//     trusting the client keeps visibility independent of CLI parser
//     correctness (tgxn). First chunk only: in every rollout inspected the
//     first user message lands by line 10. Sessions whose chunk 1 predates
//     this are repaired by a separate backfill, not by re-deriving later.
//   - Cursor's client-sent first_user_message arrives wrapped in the
//     <user_query> envelope; unwrap it so the title shows the human prompt
//     (nfbe).
func intakeFor(provider string, req *SyncChunkRequest) chunkIntake {
	transcript := req.FileType == "transcript"
	var in chunkIntake

	lineTimestamp := extractTimestampFromLine
	switch provider {
	case models.ProviderClaudeCode:
		if transcript {
			in.prLink = extractPRLinkFromLine
		}
	case models.ProviderCodex:
		in.acceptsCodexRollout = true
		if transcript && req.FirstLine == 1 && (req.Metadata == nil || req.Metadata.FirstUserMessage == nil) {
			in.firstUserMessage = codex.UserMessageFromLine
		}
	case models.ProviderOpencode:
		lineTimestamp = extractOpenCodeTimestampFromLine
	case models.ProviderCursor:
		lineTimestamp = nil
		in.normalizeFirstUserMessage = analytics.ExtractCursorUserPrompt
		in.persistsModelSidecar = transcript
	}
	if transcript {
		in.lineTimestamp = lineTimestamp
	}
	return in
}

// chunkScan is what one pass over a chunk's lines produces.
type chunkScan struct {
	content                 []byte // lines joined by newlines, with a trailing newline
	latestTimestamp         *time.Time
	derivedFirstUserMessage string
	prLinks                 []*models.GitHubLink // deduplicated by owner/repo/ref
}

// scanChunkLines builds the chunk content and runs the intake's per-line hooks.
func scanChunkLines(intake chunkIntake, lines []string) chunkScan {
	var scan chunkScan
	var content bytes.Buffer
	prLinkSeen := make(map[string]struct{})
	for _, line := range lines {
		content.WriteString(line)
		content.WriteString("\n")

		if intake.lineTimestamp != nil {
			if ts := intake.lineTimestamp(line); ts != nil {
				if scan.latestTimestamp == nil || ts.After(*scan.latestTimestamp) {
					scan.latestTimestamp = ts
				}
			}
		}

		if intake.firstUserMessage != nil && scan.derivedFirstUserMessage == "" {
			scan.derivedFirstUserMessage = intake.firstUserMessage(line)
		}

		if intake.prLink != nil {
			if link := intake.prLink(line); link != nil {
				dedupKey := link.Owner + "/" + link.Repo + "/" + link.Ref
				if _, exists := prLinkSeen[dedupKey]; !exists {
					prLinkSeen[dedupKey] = struct{}{}
					scan.prLinks = append(scan.prLinks, link)
				}
			}
		}
	}
	scan.content = content.Bytes()
	return scan
}

// syncStateUpdate holds the session fields one chunk writes through
// UpdateSyncFileState. A nil field leaves the column unchanged.
type syncStateUpdate struct {
	latestTimestamp  *time.Time
	createdAt        *time.Time
	summary          *string
	firstUserMessage *string
	gitInfo          json.RawMessage
}

// chunkMetadataUpdate combines the client metadata with the scan. Metadata is
// read from transcript chunks only, not agent files.
func chunkMetadataUpdate(intake chunkIntake, req *SyncChunkRequest, scan chunkScan) syncStateUpdate {
	u := syncStateUpdate{latestTimestamp: scan.latestTimestamp}
	if m := req.Metadata; m != nil && req.FileType == "transcript" {
		u.gitInfo = m.GitInfo
		u.summary = m.Summary
		u.firstUserMessage = m.FirstUserMessage

		// Normalization only shrinks the value (or returns it unchanged), so
		// the length validated on the raw input still holds. If it yields
		// nothing, drop the field rather than write an empty title (the store
		// COALESCEs NULL, not "").
		if intake.normalizeFirstUserMessage != nil && u.firstUserMessage != nil {
			if cleaned := intake.normalizeFirstUserMessage(*u.firstUserMessage); cleaned != "" {
				u.firstUserMessage = &cleaned
			} else {
				u.firstUserMessage = nil
			}
		}

		// Cursor has no per-line timestamps, so the CLI supplies the session's
		// latest message time as metadata. Feed it into the same last_message_at
		// sink the per-line extractors use. Only adopt it when it advances the
		// high-water mark (a later chunk shouldn't regress the timestamp). Clamp
		// out-of-range-future values first — this client-supplied field is the
		// easiest sort-order-abuse vector of all the providers' timestamp inputs.
		if clamped := clampFutureTimestamp(m.LatestMessageAt); clamped != nil {
			if u.latestTimestamp == nil || clamped.After(*u.latestTimestamp) {
				u.latestTimestamp = clamped
			}
		}

		// created_at is the session's start anchor (Cursor meta.json createdAtMs).
		// UpdateSyncFileState lowers first_seen to it when it is earlier; clamp
		// far-future values first (same sort-order-abuse guard as above).
		u.createdAt = clampFutureTimestamp(m.CreatedAt)
	}

	// Adopt the value derived from the chunk's own lines. Derivation is gated
	// on the client having supplied nothing, so a client-supplied message
	// always wins verbatim, and an empty derivation leaves the column NULL
	// rather than writing an empty-string title. This sits outside the metadata
	// block because a chunk may carry no metadata at all.
	//
	// Unlike the client-supplied value (length-validated on the way in), a
	// derived one has never been bounded, so clamp it rather than reject it: a
	// pasted log as the first message must not fail the write and leave the
	// session invisible.
	if scan.derivedFirstUserMessage != "" {
		derived := validation.TruncateToByteLimit(scan.derivedFirstUserMessage, validation.MaxFirstUserMessageLength)
		u.firstUserMessage = &derived
	}
	return u
}

// persistChunkSidecars writes the chunk's side tables. It runs after S3 and
// sync state are committed, so a failure here leaves no orphan content, only a
// delayed registration that the next chunk's idempotent upsert reconciles.
// PR-link inserts are best-effort; a failed codex rollout or cursor model
// upsert writes a 500 and returns false.
func (s *Server) persistChunkSidecars(ctx context.Context, w http.ResponseWriter, userID int64, req *SyncChunkRequest, intake chunkIntake, prLinks []*models.GitHubLink) bool {
	log := logger.Ctx(ctx)

	// GitHub links extracted from pr-link transcript lines. Errors here must
	// not fail the chunk upload.
	githubStore := &dbgithub.Store{DB: s.db}
	for _, link := range prLinks {
		link.SessionID = req.SessionID
		if _, err := githubStore.CreateGitHubLink(ctx, link, false); err != nil {
			log.Warn("Failed to create transcript pr-link",
				"error", err,
				"session_id", req.SessionID,
				"owner", link.Owner,
				"repo", link.Repo,
				"ref", link.Ref)
		}
	}

	// Codex rollout sidecar (CF-385). Upsert is idempotent (first-write-wins
	// on parent, COALESCE/NULLIF on the rest), so retries are safe. The
	// handler already rejected codex_rollout on sessions that don't accept it.
	if req.Metadata != nil && req.Metadata.CodexRollout != nil {
		cr := req.Metadata.CodexRollout
		codexStore := &dbcodex.Store{DB: s.db}
		if err := codexStore.UpsertRollout(ctx, userID, dbcodex.UpsertRolloutParams{
			ThreadUUID:       cr.ThreadUUID,
			ParentThreadUUID: cr.ParentThreadUUID,
			HostedSessionID:  req.SessionID,
			HostedFileName:   req.FileName,
			RolloutPath:      cr.RolloutPath,
			CWD:              cr.CWD,
			Model:            cr.Model,
			Source:           cr.Source,
			ThreadSource:     cr.ThreadSource,
			AgentPath:        cr.AgentPath,
			AgentRole:        cr.AgentRole,
			AgentNickname:    cr.AgentNickname,
		}); err != nil {
			log.Error("Failed to upsert codex rollout",
				"error", err,
				"session_id", req.SessionID,
				"thread_uuid", cr.ThreadUUID)
			respondError(w, http.StatusInternalServerError, "Failed to record codex rollout")
			return false
		}
	}

	// Cursor session model sidecar (zsr6). Cursor JSONL carries no model field,
	// so the CLI sends the model it recovered from state.vscdb as metadata.model.
	// Persist it into cursor_session_meta so the analytics step can populate the
	// session card's models_used. The upsert is first-non-empty-wins, so
	// retries and later chunks never clobber the first recovered name.
	if intake.persistsModelSidecar && req.Metadata != nil && req.Metadata.Model != nil && *req.Metadata.Model != "" {
		cursorStore := &dbcursor.Store{DB: s.db}
		if err := cursorStore.UpsertModel(ctx, req.SessionID, *req.Metadata.Model); err != nil {
			log.Error("Failed to upsert cursor session model",
				"error", err,
				"session_id", req.SessionID)
			respondError(w, http.StatusInternalServerError, "Failed to record cursor session model")
			return false
		}
	}
	return true
}

// ============================================================================
// Line helpers
// ============================================================================

// clampFutureTimestamp returns ts unless it is more than 48h in the future, in
// which case it returns nil. Out-of-range-future timestamps (hostile or clock-
// skewed) would otherwise sort a session to the top of every most-recent ordering
// (sessions.last_message_at; see internal/db/session/session.go). Upper bound only —
// a past timestamp sorts a session down, which is not an abuse vector.
func clampFutureTimestamp(ts *time.Time) *time.Time {
	if ts == nil || ts.After(time.Now().Add(48*time.Hour)) {
		return nil
	}
	return ts
}

// extractTimestampFromLine parses a JSONL line and extracts the timestamp field if present
// Returns nil if no timestamp found or parsing fails
func extractTimestampFromLine(line string) *time.Time {
	// Quick check to avoid parsing lines without timestamp
	if !strings.Contains(line, `"timestamp"`) {
		return nil
	}

	// Parse just enough to get the timestamp
	var entry struct {
		Timestamp string `json:"timestamp"`
	}
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		return nil
	}

	if entry.Timestamp == "" {
		return nil
	}

	// Parse ISO 8601 timestamp
	ts, err := time.Parse(time.RFC3339Nano, entry.Timestamp)
	if err != nil {
		// Try alternative formats
		ts, err = time.Parse(time.RFC3339, entry.Timestamp)
		if err != nil {
			return nil
		}
	}

	return clampFutureTimestamp(&ts)
}

// extractOpenCodeTimestampFromLine pulls the message creation time from an
// OpenCode transcript line. OpenCode messages carry info.time.created as epoch
// milliseconds (not a top-level ISO-8601 "timestamp" like Claude/Codex), so it
// needs its own extractor. Returns nil for lines without a positive created time.
func extractOpenCodeTimestampFromLine(line string) *time.Time {
	// Quick check to avoid parsing lines without a created time.
	if !strings.Contains(line, `"created"`) {
		return nil
	}

	var entry struct {
		Info struct {
			Time struct {
				Created int64 `json:"created"`
			} `json:"time"`
		} `json:"info"`
	}
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		return nil
	}
	if entry.Info.Time.Created <= 0 {
		return nil
	}
	ts := time.UnixMilli(entry.Info.Time.Created).UTC()
	return clampFutureTimestamp(&ts)
}
