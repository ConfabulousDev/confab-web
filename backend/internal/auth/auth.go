package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"github.com/ConfabulousDev/confab-web/internal/clientip"
	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/db/dbauth"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/validation"
)

type contextKey string

const userIDContextKey contextKey = "userID"

// GetUserIDContextKey returns the context key for user ID
func GetUserIDContextKey() contextKey {
	return userIDContextKey
}

// GenerateAPIKey generates a new random API key with cfb_ prefix
// Returns both the raw key (to give to user) and the hash (to store in DB)
func GenerateAPIKey() (string, string, error) {
	// Generate 32 random bytes
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", "", fmt.Errorf("failed to generate random bytes: %w", err)
	}

	// Encode as base64 and add cfb_ prefix
	rawKey := "cfb_" + base64.URLEncoding.EncodeToString(bytes)[:40]

	// Hash the key for storage (same primitive as web sessions / device codes)
	keyHash := db.HashToken(rawKey)

	return rawKey, keyHash, nil
}

// HashAPIKey hashes an API key for validation
func HashAPIKey(rawKey string) string {
	return db.HashToken(rawKey)
}

// apiKeyAuthResult contains the result of API key authentication
type apiKeyAuthResult struct {
	userID       int64
	userEmail    string
	userReadOnly bool // CF-483: stashed in request ctx for enforceReadOnly
}

// tryAPIKeyAuth attempts to authenticate using an API key from the Authorization header.
// Returns the auth result if successful, nil otherwise.
// Does not reject - callers decide whether to require auth.
func tryAPIKeyAuth(r *http.Request, database *db.DB) *apiKeyAuthResult {
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		return nil
	}

	// Expected format: "Bearer <api-key>"
	parts := strings.SplitN(authHeader, " ", 2)
	if len(parts) != 2 || parts[0] != "Bearer" {
		return nil
	}

	rawKey := parts[1]
	keyHash := HashAPIKey(rawKey)

	authStore := &dbauth.Store{DB: database}

	// Validate key in database
	userID, keyID, userEmail, userStatus, userReadOnly, err := authStore.ValidateAPIKey(r.Context(), keyHash)
	if err != nil {
		log := logger.Ctx(r.Context())
		log.Warn("API key validation failed",
			"key_hash_prefix", keyHash[:8],
			"client_ip", clientip.FromRequest(r).Primary)
		return nil
	}

	// Check if user is inactive
	if userStatus == models.UserStatusInactive {
		log := logger.Ctx(r.Context())
		log.Warn("API key rejected: user inactive",
			"key_hash_prefix", keyHash[:8],
			"user_id", userID,
			"client_ip", clientip.FromRequest(r).Primary)
		return nil
	}

	// Update last used timestamp (fire and forget)
	go func() {
		if err := authStore.UpdateAPIKeyLastUsed(context.Background(), keyID); err != nil {
			logger.Warn("Failed to update API key last used", "error", err, "key_id", keyID)
		}
	}()

	return &apiKeyAuthResult{userID: userID, userEmail: userEmail, userReadOnly: userReadOnly}
}

// RequireAPIKey returns an HTTP middleware that requires API key authentication.
// If allowedDomains is non-empty, the user's email domain must match.
// Use tryAPIKeyAuth for optional authentication.
//
// CF-483: chains enforceReadOnly internally so mutating requests from a
// demo identity using an API key (vanishingly rare but possible if B1
// is bypassed) still return the documented 403 structured body.
func RequireAPIKey(database *db.DB, allowedDomains []string) func(http.Handler) http.Handler {
	authStore := &dbauth.Store{DB: database}
	readOnlyGate := enforceReadOnly(database)
	return func(next http.Handler) http.Handler {
		next = readOnlyGate(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				http.Error(w, "Missing Authorization header", http.StatusUnauthorized)
				return
			}

			// Expected format: "Bearer <api-key>"
			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) != 2 || parts[0] != "Bearer" {
				http.Error(w, "Invalid Authorization header format", http.StatusUnauthorized)
				return
			}

			rawKey := parts[1]
			keyHash := HashAPIKey(rawKey)

			// Validate key in database
			userID, keyID, userEmail, userStatus, userReadOnly, err := authStore.ValidateAPIKey(r.Context(), keyHash)
			if err != nil {
				log := logger.Ctx(r.Context())
				log.Warn("API key validation failed",
					"key_hash_prefix", keyHash[:8],
					"client_ip", clientip.FromRequest(r).Primary)
				http.Error(w, "Invalid API key", http.StatusUnauthorized)
				return
			}

			// Check if user is inactive
			if userStatus == models.UserStatusInactive {
				log := logger.Ctx(r.Context())
				log.Warn("API key rejected: user inactive",
					"key_hash_prefix", keyHash[:8],
					"user_id", userID,
					"client_ip", clientip.FromRequest(r).Primary)
				http.Error(w, "Account deactivated", http.StatusForbidden)
				return
			}

			// Check email domain restriction
			if !validation.IsAllowedEmailDomain(userEmail, allowedDomains) {
				http.Error(w, "Email domain not permitted", http.StatusForbidden)
				return
			}

			// Update last used timestamp (fire and forget)
			go func() {
				if err := authStore.UpdateAPIKeyLastUsed(context.Background(), keyID); err != nil {
					logger.Warn("Failed to update API key last used", "error", err, "key_id", keyID)
				}
			}()

			serveAuthenticated(w, r, next, userID, userReadOnly)
		})
	}
}

// GetUserID extracts the user ID from request context
func GetUserID(ctx context.Context) (int64, bool) {
	userID, ok := ctx.Value(userIDContextKey).(int64)
	return userID, ok
}

// setLogUserID sets the user ID on the logger's response writer.
// It unwraps the ResponseWriter chain to find a writer with a SetLogUserID
// method (the api package's access-log writer).
func setLogUserID(w http.ResponseWriter, userID int64) {
	for {
		if setter, ok := w.(interface{ SetLogUserID(int64) }); ok {
			setter.SetLogUserID(userID)
			return
		}
		// Try to unwrap
		if unwrapper, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok {
			w = unwrapper.Unwrap()
		} else {
			return // No more wrappers, give up
		}
	}
}

// serveAuthenticated is the shared success path of every auth middleware: it
// records userID on the access-log response writer, enriches the
// request-scoped logger with user_id, stores the user ID and read-only flag
// (CF-483) in the request context, and calls next.
func serveAuthenticated(w http.ResponseWriter, r *http.Request, next http.Handler, userID int64, readOnly bool) {
	setLogUserID(w, userID)
	log := logger.Ctx(r.Context()).With("user_id", userID)
	ctx := logger.WithLogger(r.Context(), log)
	ctx = context.WithValue(ctx, userIDContextKey, userID)
	ctx = withReadOnly(ctx, readOnly)
	next.ServeHTTP(w, r.WithContext(ctx))
}

// SetUserIDForTest is a test helper to set user ID in context.
// This allows tests to bypass middleware and directly set the authenticated user.
func SetUserIDForTest(ctx context.Context, userID int64) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, userIDContextKey, userID)
}
