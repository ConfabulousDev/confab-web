package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/ConfabulousDev/confab-web/internal/db"
	dbgithub "github.com/ConfabulousDev/confab-web/internal/db/github"
	dbsession "github.com/ConfabulousDev/confab-web/internal/db/session"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/go-chi/chi/v5"
)

// CreateGitHubLinkRequest is the request body for creating a GitHub link
type CreateGitHubLinkRequest struct {
	LinkType models.GitHubLinkType   `json:"link_type"`
	URL      string                  `json:"url"`
	Title    *string                 `json:"title,omitempty"`
	Source   models.GitHubLinkSource `json:"source"`
}

// HandleCreateGitHubLink creates a new GitHub link for a session
func HandleCreateGitHubLink(database *db.DB) http.HandlerFunc {
	sessionStore := &dbsession.Store{DB: database}
	githubStore := &dbgithub.Store{DB: database}

	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		// Get user ID from context
		userID, ok := requireUserID(w, r)
		if !ok {
			return
		}

		// Get session ID from URL
		sessionID := chi.URLParam(r, "id")
		if sessionID == "" {
			respondError(w, http.StatusBadRequest, "Invalid session ID")
			return
		}

		// Parse request body
		var req CreateGitHubLinkRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		log.Info("GitHub link create request",
			"session_id", sessionID,
			"url", req.URL,
			"link_type", req.LinkType,
			"source", req.Source)

		// Validate URL
		if req.URL == "" {
			respondError(w, http.StatusBadRequest, "URL is required")
			return
		}

		// Parse GitHub URL to extract owner/repo/ref
		parsed, err := models.ParseGitHubURL(req.URL)
		if err != nil {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}

		// Validate link type matches URL (if provided)
		if req.LinkType != "" && req.LinkType != parsed.LinkType {
			respondError(w, http.StatusBadRequest, fmt.Sprintf("link_type '%s' doesn't match URL type '%s'", req.LinkType, parsed.LinkType))
			return
		}

		// Validate source
		if req.Source != models.GitHubLinkSourceCLIHook && req.Source != models.GitHubLinkSourceManual {
			respondError(w, http.StatusBadRequest, "source must be 'cli_hook' or 'manual'")
			return
		}

		// Create context with timeout
		ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
		defer cancel()

		// Verify user owns the session
		_, err = sessionStore.GetSessionDetail(ctx, sessionID, userID)
		if err != nil {
			if errors.Is(err, db.ErrSessionNotFound) {
				respondError(w, http.StatusNotFound, "Session not found")
				return
			}
			log.Error("Failed to verify session ownership", "error", err, "session_id", sessionID)
			respondError(w, http.StatusInternalServerError, "Failed to verify session")
			return
		}

		// Create the link
		link := &models.GitHubLink{
			SessionID: sessionID,
			LinkType:  parsed.LinkType,
			URL:       req.URL,
			Owner:     parsed.Owner,
			Repo:      parsed.Repo,
			Ref:       parsed.Ref,
			Title:     req.Title,
			Source:    req.Source,
		}

		createdLink, err := githubStore.CreateGitHubLink(ctx, link, true)
		if err != nil {
			log.Error("Failed to create GitHub link", "error", err, "session_id", sessionID)
			respondError(w, http.StatusInternalServerError, "Failed to create GitHub link")
			return
		}

		log.Info("GitHub link created",
			"session_id", sessionID,
			"link_id", createdLink.ID,
			"link_type", createdLink.LinkType,
			"source", createdLink.Source)

		respondJSON(w, http.StatusCreated, createdLink)
	}
}

// HandleListGitHubLinks lists all GitHub links for a session
func HandleListGitHubLinks(database *db.DB) http.HandlerFunc {
	githubStore := &dbgithub.Store{DB: database}

	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		// Get session ID from URL
		sessionID := chi.URLParam(r, "id")
		if sessionID == "" {
			respondError(w, http.StatusBadRequest, "Invalid session ID")
			return
		}

		// Create context with timeout
		ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
		defer cancel()

		// Same canonical access check as every other session read (owner,
		// shared, public, admin; an inactive owner blocks non-admins).
		if requireCanonicalRead(ctx, w, database, sessionID) == nil {
			return
		}

		// Get GitHub links
		links, err := githubStore.GetGitHubLinksForSession(ctx, sessionID)
		if err != nil {
			log.Error("Failed to get GitHub links", "error", err, "session_id", sessionID)
			respondError(w, http.StatusInternalServerError, "Failed to get GitHub links")
			return
		}

		// Return empty array instead of null
		if links == nil {
			links = []models.GitHubLink{}
		}

		respondJSON(w, http.StatusOK, map[string]any{
			"links": links,
		})
	}
}

// HandleDeleteGitHubLink deletes a GitHub link
func HandleDeleteGitHubLink(database *db.DB) http.HandlerFunc {
	sessionStore := &dbsession.Store{DB: database}
	githubStore := &dbgithub.Store{DB: database}

	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		// Get user ID from context (web auth only, no API key)
		userID, ok := requireUserID(w, r)
		if !ok {
			return
		}

		// Get session ID and link ID from URL
		sessionID := chi.URLParam(r, "id")
		if sessionID == "" {
			respondError(w, http.StatusBadRequest, "Invalid session ID")
			return
		}

		linkIDStr := chi.URLParam(r, "linkID")
		linkID, err := strconv.ParseInt(linkIDStr, 10, 64)
		if err != nil || linkID <= 0 {
			respondError(w, http.StatusBadRequest, "Invalid link ID")
			return
		}

		// Create context with timeout
		ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
		defer cancel()

		// Verify user owns the session
		_, err = sessionStore.GetSessionDetail(ctx, sessionID, userID)
		if err != nil {
			if errors.Is(err, db.ErrSessionNotFound) {
				respondError(w, http.StatusNotFound, "Session not found")
				return
			}
			log.Error("Failed to verify session ownership", "error", err, "session_id", sessionID)
			respondError(w, http.StatusInternalServerError, "Failed to verify session")
			return
		}

		// Verify the link belongs to this session
		link, err := githubStore.GetGitHubLinkByID(ctx, linkID)
		if err != nil {
			if errors.Is(err, db.ErrGitHubLinkNotFound) {
				respondError(w, http.StatusNotFound, "GitHub link not found")
				return
			}
			log.Error("Failed to get GitHub link", "error", err, "link_id", linkID)
			respondError(w, http.StatusInternalServerError, "Failed to get GitHub link")
			return
		}

		if link.SessionID != sessionID {
			respondError(w, http.StatusNotFound, "GitHub link not found")
			return
		}

		// Delete the link
		err = githubStore.DeleteGitHubLink(ctx, linkID)
		if err != nil {
			log.Error("Failed to delete GitHub link", "error", err, "link_id", linkID)
			respondError(w, http.StatusInternalServerError, "Failed to delete GitHub link")
			return
		}

		log.Info("GitHub link deleted",
			"session_id", sessionID,
			"link_id", linkID)

		w.WriteHeader(http.StatusNoContent)
	}
}
