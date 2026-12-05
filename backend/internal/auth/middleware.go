package auth

import (
	"context"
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

// authResult is a resolved identity, whichever credential produced it.
type authResult struct {
	userID       int64
	userEmail    string
	userReadOnly bool  // CF-483: stashed in request ctx for enforceReadOnly
	apiKeyID     int64 // non-zero when an API key authenticated; its last_used is touched on success
}

// BearerToken reports whether r carries "Authorization: Bearer <token>" and
// returns the token (possibly empty). It is the single definition of "this is
// an API-key request": the auth middlewares authenticate such a request by the
// key alone, and the API's csrfWhenSession skips CSRF for it. The match is
// case-sensitive and needs the space; anything else is not Bearer.
func BearerToken(r *http.Request) (token string, ok bool) {
	return strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
}

// authRejection is one way a request fails authentication: the stable log
// reason, the response status and the text/plain body. attrs carries the
// identifying log fields known at the point of rejection (never secrets).
type authRejection struct {
	reason string
	status int
	body   string
	attrs  []any
}

// The rejection table. Every auth rejection goes through rejectAuth with one
// of these, so status, body and log reason stay in step across middlewares.
var (
	rejectMissingHeader = authRejection{reason: "missing_credential", status: http.StatusUnauthorized, body: "Missing Authorization header"}
	rejectAnonymous     = authRejection{reason: "missing_credential", status: http.StatusUnauthorized, body: "Authentication required"}
	rejectMalformed     = authRejection{reason: "malformed_authorization", status: http.StatusUnauthorized, body: "Invalid Authorization header format"}
	rejectInvalidKey    = authRejection{reason: "invalid_api_key", status: http.StatusUnauthorized, body: "Invalid API key"}
	rejectInactive      = authRejection{reason: "user_inactive", status: http.StatusForbidden, body: "Account deactivated"}
	rejectNoSession     = authRejection{reason: "no_valid_session", status: http.StatusUnauthorized, body: "Unauthorized"}
	rejectDomain        = authRejection{reason: "email_domain_not_permitted", status: http.StatusForbidden, body: "Email domain not permitted"}
)

// with returns a copy of rej carrying extra log attributes.
func (rej authRejection) with(attrs ...any) authRejection {
	rej.attrs = attrs
	return rej
}

// rejectAuth writes rej's status and body and logs exactly one WARN for it.
func rejectAuth(w http.ResponseWriter, r *http.Request, rej authRejection) {
	attrs := append([]any{
		"reason", rej.reason,
		"client_ip", clientip.FromRequest(r).Primary,
		"method", r.Method,
		"path", r.URL.Path,
	}, rej.attrs...)
	logger.Ctx(r.Context()).Warn("Auth rejected", attrs...)
	http.Error(w, rej.body, rej.status)
}

// tryAPIKeyAuth authenticates r by its Bearer API key. It returns the result,
// or nil and the rejection to send. It does not log or write a response.
func tryAPIKeyAuth(r *http.Request, database *db.DB) (*authResult, authRejection) {
	rawKey, ok := BearerToken(r)
	if !ok {
		if r.Header.Get("Authorization") == "" {
			return nil, rejectMissingHeader
		}
		return nil, rejectMalformed
	}

	keyHash := HashAPIKey(rawKey)
	authStore := &dbauth.Store{DB: database}
	userID, keyID, userEmail, userStatus, userReadOnly, err := authStore.ValidateAPIKey(r.Context(), keyHash)
	if err != nil {
		return nil, rejectInvalidKey.with("key_hash_prefix", keyHash[:8])
	}
	if userStatus == models.UserStatusInactive {
		return nil, rejectInactive.with("key_hash_prefix", keyHash[:8], "user_id", userID)
	}
	return &authResult{userID: userID, userEmail: userEmail, userReadOnly: userReadOnly, apiKeyID: keyID}, authRejection{}
}

// authMode selects which credentials a middleware accepts.
type authMode struct {
	apiKey   bool // Authorization: Bearer (when present, the only credential considered)
	session  bool // the session cookie, then demo auto-impersonation
	optional bool // no credential continues anonymously (401 when email domains are restricted)
}

// resolveAuth picks the identity for r under mode. It returns the result, or
// nil and a rejection; nil with no rejection means an anonymous optional
// request. A Bearer header on a key-accepting mode is decided by the key
// alone, never falling back to the cookie, anonymous access or demo.
func resolveAuth(w http.ResponseWriter, r *http.Request, database *db.DB, config *OAuthConfig, mode authMode) (*authResult, authRejection) {
	if _, bearer := BearerToken(r); mode.apiKey && (bearer || !mode.session) {
		return tryAPIKeyAuth(r, database)
	}
	if res := trySessionAuth(r, database, config); res != nil {
		return res, authRejection{}
	}
	if res := AutoImpersonateIfDemo(w, r, database, config); res != nil {
		return res, authRejection{}
	}
	switch {
	case !mode.optional:
		return nil, rejectNoSession
	case len(config.AllowedEmailDomains) > 0:
		// Domain-restricted instances admit no anonymous access (e.g. to
		// public shares on an on-prem deployment).
		return nil, rejectAnonymous
	default:
		return nil, authRejection{}
	}
}

// authMiddleware is the one implementation behind RequireAPIKey,
// RequireSession, RequireSessionOrAPIKey and OptionalAuth: resolve the
// identity, enforce the email-domain allow-list, then serve behind the
// chained enforceReadOnly gate (CF-483), which must run after resolution.
func authMiddleware(database *db.DB, config *OAuthConfig, mode authMode) func(http.Handler) http.Handler {
	authStore := &dbauth.Store{DB: database}
	readOnlyGate := enforceReadOnly()
	return func(next http.Handler) http.Handler {
		next = readOnlyGate(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			res, rej := resolveAuth(w, r, database, config, mode)
			if rej.reason != "" {
				rejectAuth(w, r, rej)
				return
			}
			if res == nil {
				next.ServeHTTP(w, r) // anonymous optional request
				return
			}

			if !validation.IsAllowedEmailDomain(res.userEmail, config.AllowedEmailDomains) {
				rejectAuth(w, r, rejectDomain.with("user_id", res.userID))
				return
			}

			if keyID := res.apiKeyID; keyID != 0 {
				// Update last used timestamp (fire and forget)
				go func() {
					if err := authStore.UpdateAPIKeyLastUsed(context.Background(), keyID); err != nil {
						logger.Warn("Failed to update API key last used", "error", err, "key_id", keyID)
					}
				}()
			}

			serveAuthenticated(w, r, next, res.userID, res.userReadOnly)
		})
	}
}

// RequireAPIKey returns an HTTP middleware that requires API key
// authentication (Authorization: Bearer). If allowedDomains is non-empty, the
// user's email domain must match. Chains enforceReadOnly (CF-483).
func RequireAPIKey(database *db.DB, allowedDomains []string) func(http.Handler) http.Handler {
	return authMiddleware(database, &OAuthConfig{AllowedEmailDomains: allowedDomains}, authMode{apiKey: true})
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

// trySessionAuth attempts to authenticate using a session cookie, applying the
// idle window from config (resolved once at startup; see idleTimeout).
// Returns the auth result if successful, nil otherwise.
// Does not reject - callers decide whether to require auth.
func trySessionAuth(r *http.Request, database *db.DB, config *OAuthConfig) *authResult {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil {
		return nil
	}

	authStore := &dbauth.Store{DB: database}
	session, err := authStore.GetWebSession(r.Context(), cookie.Value, config.idleTimeout())
	if err != nil {
		return nil
	}

	// Check if user is inactive. This is the security-relevant case: a session
	// cookie that resolves to a deactivated account. Log it decisively (the
	// other nil returns above are ordinary anonymous/expired traffic and stay
	// silent to avoid spamming on every unauthenticated request).
	if session.UserStatus == models.UserStatusInactive {
		logger.Ctx(r.Context()).Warn("Session auth rejected: user inactive",
			"reason", "user_inactive",
			"user_id", session.UserID,
			"client_ip", clientip.FromRequest(r).Primary,
			"method", r.Method,
			"path", r.URL.Path)
		return nil
	}

	return &authResult{userID: session.UserID, userEmail: session.UserEmail, userReadOnly: session.ReadOnly}
}

// RequireSession returns an HTTP middleware that requires session cookie
// authentication; an Authorization header is ignored. If
// config.AllowedEmailDomains is non-empty, the user's email domain must match.
//
// CF-483: when config.DemoIdentityEmail is set and no real session is
// present, falls back to AutoImpersonateIfDemo so anonymous browser
// visitors are seen as the read-only demo user. Chains enforceReadOnly
// internally so mutating requests from the demo identity get the
// documented 403. Both are inert when DemoIdentityEmail is empty.
func RequireSession(database *db.DB, config *OAuthConfig) func(http.Handler) http.Handler {
	return authMiddleware(database, config, authMode{session: true})
}

// RequireSessionOrAPIKey returns an HTTP middleware that requires either an
// API key or a session cookie. A request carrying Authorization: Bearer is
// authenticated by that key alone (an invalid key is 401, a deactivated
// account's key 403, even with a valid cookie); this matches the API's
// csrfWhenSession, which skips CSRF for exactly those requests (see
// BearerToken). Otherwise the session cookie, then demo auto-impersonation
// (CF-483). If config.AllowedEmailDomains is non-empty, the user's email
// domain must match. Chains enforceReadOnly internally.
func RequireSessionOrAPIKey(database *db.DB, config *OAuthConfig) func(http.Handler) http.Handler {
	return authMiddleware(database, config, authMode{apiKey: true, session: true})
}

// OptionalAuth returns an HTTP middleware that attempts authentication but
// doesn't require it. Credentials resolve as in RequireSessionOrAPIKey: a
// Bearer key alone when present (rejected with 401/403 if invalid or
// deactivated, never ignored), else the session cookie, else demo
// auto-impersonation (CF-483). With no credential the request continues
// without a user ID, unless config.AllowedEmailDomains is non-empty, in which
// case it is 401 "Authentication required"; an authenticated user outside
// those domains is 403. Use auth.GetUserID(ctx) to check for a user. Chains
// enforceReadOnly internally; the demo fallback is what makes the read-only
// demo flow work for "canonical access" endpoints like GET /sessions/{id}.
func OptionalAuth(database *db.DB, config *OAuthConfig) func(http.Handler) http.Handler {
	return authMiddleware(database, config, authMode{apiKey: true, session: true, optional: true})
}
