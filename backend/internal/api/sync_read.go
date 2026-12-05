package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/db"
	dbsession "github.com/ConfabulousDev/confab-web/internal/db/session"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/storage"
	"github.com/go-chi/chi/v5"
)

// handleCanonicalSyncFileRead reads and concatenates all chunks for a file via canonical access (CF-132)
// GET /api/v1/sessions/{id}/sync/file?file_name=...&line_offset=...
// Supports: owner access, public shares, system shares, recipient shares
//
// The optional line_offset parameter enables incremental fetching:
// - If line_offset is 0 or omitted, returns all lines
// - If line_offset > 0, returns only lines after line_offset (lines N+1 onwards)
//
// Optimizations:
// - DB short-circuit: if line_offset >= last_synced_line, returns empty without S3 access
// - Chunk filtering: only downloads chunks containing lines > line_offset
// - Self-healing: corrects DB chunk_count if it differs from actual S3 count (owner only)
func (s *Server) handleCanonicalSyncFileRead(w http.ResponseWriter, r *http.Request) {
	log := logger.Ctx(r.Context())

	// Get params from URL
	sessionID := chi.URLParam(r, "id")
	fileName := r.URL.Query().Get("file_name")
	lineOffsetStr := r.URL.Query().Get("line_offset")

	if sessionID == "" {
		respondError(w, http.StatusBadRequest, "session_id is required")
		return
	}
	if fileName == "" {
		respondError(w, http.StatusBadRequest, "file_name is required")
		return
	}

	// Parse line_offset (default 0 for backward compatibility)
	var lineOffset int
	if lineOffsetStr != "" {
		var err error
		lineOffset, err = strconv.Atoi(lineOffsetStr)
		if err != nil {
			respondError(w, http.StatusBadRequest, "line_offset must be a valid integer")
			return
		}
		if lineOffset < 0 {
			respondError(w, http.StatusBadRequest, "line_offset must be non-negative")
			return
		}
	}

	// Check canonical access (CF-132 unified access model)
	dbCtx, dbCancel := context.WithTimeout(r.Context(), DatabaseTimeout)
	defer dbCancel()

	result, err := checkCanonicalAccess(dbCtx, s.db, sessionID)
	if respondCanonicalAccessError(dbCtx, w, err, sessionID) {
		return
	}

	// Handle no access - sync endpoint always returns 404 (no AuthMayHelp prompt)
	if result.AccessInfo.AccessType == db.SessionAccessNone {
		respondError(w, http.StatusNotFound, "Session not found")
		return
	}

	session := result.Session
	isOwner := result.AccessInfo.AccessType == db.SessionAccessOwner

	// Get the session's user_id, external_id, and provider for the S3 path
	sessionStore := &dbsession.Store{DB: s.db}
	sessionUserID, externalID, provider, err := sessionStore.GetSessionOwnerExternalIDAndProvider(dbCtx, sessionID)
	if err != nil {
		log.Error("Failed to get session info", "error", err, "session_id", sessionID)
		respondError(w, http.StatusInternalServerError, "Failed to get session info")
		return
	}

	// Find file in session and get last_synced_line for short-circuit optimization
	var fileInfo *db.SyncFileDetail
	for i := range session.Files {
		if session.Files[i].FileName == fileName {
			fileInfo = &session.Files[i]
			break
		}
	}
	if fileInfo == nil {
		respondError(w, http.StatusNotFound, "File not found")
		return
	}

	// Short-circuit: if line_offset >= last_synced_line, no new lines exist
	// Return empty response without touching S3
	if lineOffset >= fileInfo.LastSyncedLine {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		return
	}

	// List all chunks for this file
	listCtx, listCancel := context.WithTimeout(r.Context(), StorageTimeout)
	defer listCancel()

	chunkKeys, err := s.storage.ListChunks(listCtx, sessionUserID, provider, externalID, fileName)
	if err != nil {
		log.Error("Failed to list chunks", "error", err, "session_id", sessionID, "file_name", fileName)
		respondStorageError(w, err, "Failed to list chunks")
		return
	}

	if len(chunkKeys) == 0 {
		respondError(w, http.StatusNotFound, "File not found")
		return
	}

	// Self-healing: update DB chunk_count if it differs from actual S3 count (owner only)
	// This corrects any drift from races or failed uploads
	// Only do this when lineOffset == 0 (full read) to avoid extra DB calls on incremental fetches
	if isOwner && lineOffset == 0 {
		// Get current chunk_count from DB for comparison
		syncState, err := sessionStore.GetSyncFileState(dbCtx, sessionID, fileName)
		if err == nil {
			actualChunkCount := len(chunkKeys)
			if syncState.ChunkCount == nil || *syncState.ChunkCount != actualChunkCount {
				if err := sessionStore.UpdateSyncFileChunkCount(dbCtx, sessionID, fileName, actualChunkCount); err != nil {
					// Log but don't fail the read - this is best-effort healing
					log.Warn("Failed to self-heal chunk count",
						"error", err,
						"session_id", sessionID,
						"file_name", fileName,
						"actual_count", actualChunkCount)
				} else {
					log.Debug("Self-healed chunk count",
						"session_id", sessionID,
						"file_name", fileName,
						"old_count", syncState.ChunkCount,
						"new_count", actualChunkCount)
				}
			}
		}
	}

	// Filter chunks to only those containing lines > lineOffset
	// A chunk with range [firstLine, lastLine] is relevant if lastLine > lineOffset
	if lineOffset > 0 {
		var relevantKeys []string
		for _, key := range chunkKeys {
			_, lastLine, ok := storage.ParseChunkKey(key)
			if !ok {
				// Include unparseable keys - they'll be skipped during download
				relevantKeys = append(relevantKeys, key)
				continue
			}
			// Only include chunks that have lines after lineOffset
			if lastLine > lineOffset {
				relevantKeys = append(relevantKeys, key)
			}
		}
		chunkKeys = relevantKeys
	}

	// If no relevant chunks after filtering, return empty response
	if len(chunkKeys) == 0 {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		return
	}

	chunks, err := s.downloadChunksScaled(w, r, chunkKeys)
	if err != nil {
		respondStorageError(w, err, "Failed to download file chunk")
		return
	}

	if len(chunks) == 0 {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		return
	}

	// Reject an oversized merge while a 500 can still be sent: after the
	// headers below, the body is streamed and only write errors remain.
	if err := storage.ValidateMerge(chunks); err != nil {
		log.Error("Failed to merge chunks", "error", err, "session_id", sessionID)
		respondError(w, http.StatusInternalServerError, "Failed to process session data")
		return
	}

	log.Info("Canonical sync file read",
		"session_id", sessionID,
		"file_name", fileName,
		"chunk_count", len(chunks),
		"line_offset", lineOffset,
		"access_type", result.AccessInfo.AccessType,
		"viewer_user_id", result.ViewerUserID)

	// Stream the merged lines after lineOffset (overlaps resolved, last write
	// wins) instead of materializing the merged transcript (x4ry).
	// Use text/plain for JSONL files (multiple JSON objects, one per line)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, err := storage.WriteMergedLines(newFlushWriter(w), chunks, lineOffset); err != nil {
		log.Warn("Failed to write sync file response", "error", err, "session_id", sessionID, "file_name", fileName)
	}
}

// scaledDownloadTimeout is the storage budget for downloading nChunks chunks:
// 10 parallel downloads at ~100ms each amortize to ~100ms per chunk, so allow
// 500ms per chunk for headroom on top of StorageTimeout, capped at 5 minutes (#103).
func scaledDownloadTimeout(nChunks int) time.Duration {
	return min(StorageTimeout+time.Duration(nChunks)*500*time.Millisecond, 5*time.Minute)
}

// downloadChunksScaled downloads keys under scaledDownloadTimeout(len(keys)) and
// extends the response write deadline to match, so HTTP_WRITE_TIMEOUT doesn't
// cut a large session's download+merge+write short. Shared by sync/file and the
// external files/download endpoint.
func (s *Server) downloadChunksScaled(w http.ResponseWriter, r *http.Request, keys []string) ([]storage.ChunkInfo, error) {
	timeout := scaledDownloadTimeout(len(keys))
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		logger.Ctx(r.Context()).Warn("Failed to extend write deadline", "error", err)
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	return s.storage.DownloadChunks(ctx, keys)
}
