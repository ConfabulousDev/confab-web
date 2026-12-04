package ratelimit

import (
	"context"
	"fmt"
	"net/http"

	"github.com/ConfabulousDev/confab-web/internal/clientip"
	"github.com/ConfabulousDev/confab-web/internal/logger"
)

// denyRequest logs and sends a 429 response
func denyRequest(w http.ResponseWriter, r *http.Request, key string) {
	logger.Ctx(r.Context()).Warn("rate limit exceeded", "key", key, "path", r.URL.Path)
	http.Error(w, "Rate limit exceeded. Please try again later.", http.StatusTooManyRequests)
}

// Middleware creates an HTTP middleware that applies rate limiting
// Uses clientip.FromRequest for IP extraction (set by clientip.NewMiddleware)
func Middleware(limiter RateLimiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := clientip.FromRequest(r).RateLimitKey
			if !limiter.Allow(r.Context(), key) {
				denyRequest(w, r, key)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// MiddlewareWithKey creates middleware that uses a custom key extractor
// Example: rate limit by user ID instead of IP
func MiddlewareWithKey(limiter RateLimiter, keyFunc func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := keyFunc(r)
			if key == "" {
				key = clientip.FromRequest(r).RateLimitKey
			}
			if !limiter.Allow(r.Context(), key) {
				denyRequest(w, r, key)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// HandlerFunc wraps a single handler function with IP-keyed rate limiting.
// Shorthand for Middleware(limiter)(handler) at per-route call sites.
func HandlerFunc(limiter RateLimiter, handler http.HandlerFunc) http.HandlerFunc {
	return Middleware(limiter)(handler).ServeHTTP
}

// UserKeyFunc keys rate limiting by the authenticated user ID that getUserID
// reads from the request context (pass auth.GetUserID). Returns "" when no user
// is present, so MiddlewareWithKey falls back to the client IP.
func UserKeyFunc(getUserID func(context.Context) (int64, bool)) func(*http.Request) string {
	return func(r *http.Request) string {
		if userID, ok := getUserID(r.Context()); ok {
			return fmt.Sprintf("user:%d", userID)
		}
		return ""
	}
}
