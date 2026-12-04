package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/db/dbauth"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/validation"
	"github.com/go-chi/chi/v5"
)

// CreateAPIKeyRequest is the request body for creating an API key
type CreateAPIKeyRequest struct {
	Name string `json:"name"`
}

// CreateAPIKeyResponse is the response for creating an API key
type CreateAPIKeyResponse struct {
	ID        int64  `json:"id"`
	Key       string `json:"key"` // Only returned once
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

// HandleCreateAPIKey creates a new API key for the authenticated user
func HandleCreateAPIKey(database *db.DB) http.HandlerFunc {
	authStore := &dbauth.Store{DB: database}

	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		// Get user ID from context (set by auth.RequireSession)
		userID, ok := requireUserID(w, r)
		if !ok {
			return
		}

		// Parse request body
		var req CreateAPIKeyRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if req.Name == "" {
			req.Name = "API Key"
		}

		// Validate key name length
		if err := validation.ValidateAPIKeyName(req.Name); err != nil {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}

		// Generate API key
		apiKey, keyHash, err := auth.GenerateAPIKey()
		if err != nil {
			respondError(w, http.StatusInternalServerError, "Failed to generate API key")
			return
		}

		// Create context with timeout for database operation
		ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
		defer cancel()

		// Store in database
		keyID, createdAt, err := authStore.CreateAPIKeyWithReturn(ctx, userID, keyHash, req.Name)
		if err != nil {
			if errors.Is(err, db.ErrAPIKeyLimitExceeded) {
				respondError(w, http.StatusConflict, fmt.Sprintf("API key limit reached. You have reached the maximum of %d API keys. Please delete some existing keys before creating new ones.", db.MaxAPIKeysPerUser))
				return
			}
			if errors.Is(err, db.ErrAPIKeyNameExists) {
				respondError(w, http.StatusConflict, "An API key with this name already exists. Please choose a different name.")
				return
			}
			log.Error("Failed to create API key in database", "error", err, "name", req.Name)
			respondError(w, http.StatusInternalServerError, "Failed to create API key")
			return
		}

		// Audit log: API key created
		log.Info("API key created", "key_id", keyID, "name", req.Name)

		// Return response (key is only shown once)
		respondJSON(w, http.StatusOK, CreateAPIKeyResponse{
			ID:        keyID,
			Key:       apiKey,
			Name:      req.Name,
			CreatedAt: createdAt.Format("2006-01-02 15:04:05"),
		})
	}
}

// HandleListAPIKeys lists all API keys for the authenticated user
func HandleListAPIKeys(database *db.DB) http.HandlerFunc {
	authStore := &dbauth.Store{DB: database}

	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		// Get user ID from context
		userID, ok := requireUserID(w, r)
		if !ok {
			return
		}

		// Create context with timeout for database operation
		ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
		defer cancel()

		// Get keys from database
		keys, err := authStore.ListAPIKeys(ctx, userID)
		if err != nil {
			log.Error("Failed to list API keys", "error", err)
			respondError(w, http.StatusInternalServerError, "Failed to list API keys")
			return
		}

		// Success log
		log.Info("API keys listed", "count", len(keys))

		// Ensure non-nil slice for JSON encoding
		if keys == nil {
			keys = make([]models.APIKey, 0)
		}

		respondJSON(w, http.StatusOK, keys)
	}
}

// HandleDeleteAPIKey deletes an API key
func HandleDeleteAPIKey(database *db.DB) http.HandlerFunc {
	authStore := &dbauth.Store{DB: database}

	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		// Get user ID from context
		userID, ok := requireUserID(w, r)
		if !ok {
			return
		}

		// Get key ID from URL
		keyIDStr := chi.URLParam(r, "id")
		keyID, err := strconv.ParseInt(keyIDStr, 10, 64)
		if err != nil {
			respondError(w, http.StatusBadRequest, "Invalid key ID")
			return
		}

		// Create context with timeout for database operation
		ctx, cancel := context.WithTimeout(r.Context(), DatabaseTimeout)
		defer cancel()

		// Delete key
		if err := authStore.DeleteAPIKey(ctx, userID, keyID); err != nil {
			if errors.Is(err, db.ErrAPIKeyNotFound) {
				respondError(w, http.StatusNotFound, "API key not found")
				return
			}
			log.Error("Failed to delete API key", "error", err, "key_id", keyID)
			respondError(w, http.StatusInternalServerError, "Failed to delete API key")
			return
		}

		// Audit log: API key deleted
		log.Info("API key deleted", "key_id", keyID)

		w.WriteHeader(http.StatusNoContent)
	}
}
