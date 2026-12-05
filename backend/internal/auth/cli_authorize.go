package auth

import (
	htmltemplate "html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/db/dbauth"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/validation"
)

// redirectCLIToLogin sends a CLI authorize request to the login selector and
// sets the cli_redirect cookie so the post-login hop returns here confirmed.
func (c *OAuthConfig) redirectCLIToLogin(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     "cli_redirect",
		Value:    "/auth/cli/authorize?" + r.URL.RawQuery + "&confirmed=1",
		Path:     "/",
		MaxAge:   300, // 5 minutes
		HttpOnly: true,
		Secure:   c.cookieSecure(), // HTTPS-only unless InsecureDevMode (local dev)
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/login", http.StatusTemporaryRedirect)
}

// HandleCLIAuthorize handles CLI API key generation flow.
//
// The route has no credential middleware (it bootstraps a credential), so it
// rechecks account eligibility itself before minting (dxys): trySessionAuth
// treats an inactive account as logged out, read-only identities are denied,
// and the email domain must pass config.AllowedEmailDomains (empty = no
// restriction).
func HandleCLIAuthorize(database *db.DB, config *OAuthConfig) http.HandlerFunc {
	authStore := &dbauth.Store{DB: database}
	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())
		ctx := r.Context()
		frontendURL := config.FrontendURL

		// Check if user confirmed provider choice (came back from login selector)
		confirmed := r.URL.Query().Get("confirmed") == "1"

		// User must be logged in via web. A missing, expired, idle or inactive
		// session all send the user to the login selector, then back here; a
		// stale cookie is cleared first.
		session := trySessionAuth(r, database, config)
		if session == nil {
			if _, err := r.Cookie(SessionCookieName); err == nil {
				config.clearCookie(w, SessionCookieName)
			}
			config.redirectCLIToLogin(w, r)
			return
		}

		// CF-483 B1: never mint API keys for the demo (read-only) user.
		// Even though the auth/cli/* endpoints are not auto-impersonated,
		// a visitor who first browsed the SPA holds the shared demo
		// cookie and would otherwise mint API keys here.
		if session.userReadOnly {
			log.Warn("CLI authorize blocked for read-only user", "user_id", session.userID)
			config.clearCookie(w, SessionCookieName)
			config.redirectLoginError(w, r, "access_denied", "This identity cannot create API keys. Log in with your own account.")
			return
		}

		// Email domain allow-list (no-op when AllowedEmailDomains is empty).
		if !validation.IsAllowedEmailDomain(session.userEmail, config.AllowedEmailDomains) {
			config.clearCookie(w, SessionCookieName)
			config.redirectUserIneligible(w, r, "cli", session.userEmail, errEmailDomainNotPermitted)
			return
		}

		// If user has session but hasn't confirmed provider choice yet, show selector
		// This allows users to switch accounts/providers during CLI login
		if !confirmed {
			config.redirectCLIToLogin(w, r)
			return
		}

		// Get callback URL and key name from query params
		callback := r.URL.Query().Get("callback")
		keyName := r.URL.Query().Get("name")

		if callback == "" {
			http.Error(w, "Missing callback parameter", http.StatusBadRequest)
			return
		}

		if keyName == "" {
			keyName = "CLI Key"
		}

		// Validate callback is localhost
		if !isLocalhostURL(callback) {
			http.Error(w, "Callback must be localhost", http.StatusBadRequest)
			return
		}

		// Generate API key
		apiKey, keyHash, err := GenerateAPIKey()
		if err != nil {
			http.Error(w, "Failed to generate API key", http.StatusInternalServerError)
			return
		}

		// Replace existing API key with same name, or create new one
		// This prevents unbounded key growth when re-authenticating from the same machine
		keyID, createdAt, err := authStore.ReplaceAPIKey(ctx, session.userID, keyHash, keyName)
		if err != nil {
			if err == db.ErrAPIKeyLimitExceeded {
				log.Warn("API key limit exceeded", "user_id", session.userID)
				// Show a helpful page that then refreshes to the callback with an
				// error the CLI can handle.
				redirectURL, ok := cliCallbackURLOrError(w, log, callback, "error", "api_key_limit_exceeded")
				if !ok {
					return
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusConflict)
				if err := apiKeyLimitPageTmpl.Execute(w, apiKeyLimitPage{
					RedirectURL:   redirectURL,
					ManageKeysURL: frontendURL + "/settings/api-keys",
				}); err != nil {
					log.Error("Failed to render API key limit page", "error", err)
				}
				return
			}
			log.Error("Failed to create API key in database", "error", err, "user_id", session.userID)
			http.Error(w, "Failed to create API key", http.StatusInternalServerError)
			return
		}

		log.Info("API key created successfully",
			"key_id", keyID,
			"name", keyName,
			"user_id", session.userID,
			"created_at", createdAt)

		// Redirect to callback with API key
		redirectURL, ok := cliCallbackURLOrError(w, log, callback, "key", apiKey)
		if !ok {
			return
		}
		http.Redirect(w, r, redirectURL, http.StatusTemporaryRedirect)
	}
}

// cliCallbackURL returns callback with key=val set in its query string,
// keeping any existing params. Re-serializing through net/url percent-encodes
// characters such as " < > in the path and query, so the result is safe to
// place in a Location header or (via html/template) an HTML attribute.
func cliCallbackURL(callback, key, val string) (string, error) {
	u, err := url.Parse(callback)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set(key, val)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// cliCallbackURLOrError wraps cliCallbackURL for HandleCLIAuthorize. The
// callback already passed isLocalhostURL, so a parse failure is unexpected;
// it is logged and answered with 400. ok is false when a response was written.
func cliCallbackURLOrError(w http.ResponseWriter, log *slog.Logger, callback, key, val string) (string, bool) {
	u, err := cliCallbackURL(callback, key, val)
	if err != nil {
		log.Error("Failed to build CLI callback URL", "error", err)
		http.Error(w, "Invalid callback URL", http.StatusBadRequest)
		return "", false
	}
	return u, true
}

// apiKeyLimitPage is the data for apiKeyLimitPageTmpl.
type apiKeyLimitPage struct {
	RedirectURL   string // CLI callback with error=api_key_limit_exceeded
	ManageKeysURL string // frontend API key settings page
}

// apiKeyLimitPageTmpl is the 409 page HandleCLIAuthorize shows when the user is
// at db.MaxAPIKeysPerUser. html/template escapes both URLs contextually: the
// callback is user-controlled (gpdh).
var apiKeyLimitPageTmpl = htmltemplate.Must(htmltemplate.New("api-key-limit").Parse(`<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <meta http-equiv="refresh" content="5;url={{.RedirectURL}}">
    <title>API Key Limit Reached - Confabulous Code</title>
    <style>
        body { font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; display: flex; justify-content: center; align-items: center; min-height: 100vh; margin: 0; background: #fafafa; color: #1a1a1a; }
        .container { background: #fff; padding: 2.5rem; border-radius: 6px; border: 1px solid #e5e5e5; box-shadow: 0 1px 3px rgba(0,0,0,0.08); text-align: center; max-width: 500px; }
        h1 { color: #dc2626; font-size: 1.25rem; font-weight: 600; margin-bottom: 0.75rem; }
        p { color: #666; font-size: 0.875rem; margin-bottom: 1rem; }
        a { color: #0066cc; }
    </style>
</head>
<body>
    <div class="container">
        <h1>API Key Limit Reached</h1>
        <p>You have reached the maximum number of API keys. Please delete some unused keys before creating new ones.</p>
        <p><a href="{{.ManageKeysURL}}">Manage your API keys</a></p>
        <p style="font-size: 0.75rem; color: #999;">Redirecting to CLI in 5 seconds...</p>
    </div>
</body>
</html>`))

// isLocalhostURL reports whether urlStr is a safe HandleCLIAuthorize callback:
// http scheme, host localhost or 127.0.0.1, no userinfo, valid port if any.
// Properly validates URL to prevent open redirect attacks
func isLocalhostURL(urlStr string) bool {
	if urlStr == "" {
		return false
	}

	// Parse URL properly using net/url
	u, err := url.Parse(urlStr)
	if err != nil {
		return false
	}

	// Only allow http scheme (localhost doesn't need https)
	if u.Scheme != "http" {
		return false
	}

	// Get hostname without port
	hostname := u.Hostname()

	// Only allow localhost or 127.0.0.1
	if hostname != "localhost" && hostname != "127.0.0.1" {
		return false
	}

	// Reject URLs with username/password (e.g., http://localhost@evil.com)
	if u.User != nil {
		return false
	}

	// Validate port if present (optional but good practice)
	if port := u.Port(); port != "" {
		portNum, err := strconv.Atoi(port)
		if err != nil {
			return false
		}
		// Port must be in valid range
		if portNum < 1 || portNum > 65535 {
			return false
		}
	}

	return true
}
