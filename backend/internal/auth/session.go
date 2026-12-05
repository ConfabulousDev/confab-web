package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/db/dbauth"
	"github.com/ConfabulousDev/confab-web/internal/logger"
)

// idleTimeout returns the sliding idle window for web sessions. A zero or
// negative SessionIdleTimeout (including a hand-built OAuthConfig{} or a nil
// config) falls back to DefaultSessionIdleTimeout, so a non-positive value never
// reaches GetWebSession, where it would disable the idle gate. Only the explicit
// demo sentinel (0, passed directly by AutoImpersonateIfDemo) disables it.
func (c *OAuthConfig) idleTimeout() time.Duration {
	if c == nil || c.SessionIdleTimeout <= 0 {
		return DefaultSessionIdleTimeout
	}
	return c.SessionIdleTimeout
}

// cookieSecure reports whether cookies get the Secure flag: always, unless the
// startup config enables InsecureDevMode (local development only). A nil config
// is the secure default.
func (c *OAuthConfig) cookieSecure() bool {
	return c == nil || !c.InsecureDevMode
}

// clearCookie clears a cookie by setting it with an empty value and MaxAge -1.
// Includes HttpOnly, Secure, and SameSite flags for defense-in-depth.
func (c *OAuthConfig) clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   c.cookieSecure(),
		SameSite: http.SameSiteLaxMode,
	})
}

// startWebSession mints a web session for userID and sets the session cookie
// (HttpOnly, SameSite=Lax, Secure unless InsecureDevMode, SessionDuration
// expiry). Shared by the password login and the three OAuth callbacks. On
// failure it writes the 500 response itself and returns false.
func (c *OAuthConfig) startWebSession(ctx context.Context, w http.ResponseWriter, authStore *dbauth.Store, userID int64) bool {
	sessionID, err := generateRandomString(32)
	if err != nil {
		http.Error(w, "Failed to create session", http.StatusInternalServerError)
		return false
	}

	expiresAt := time.Now().UTC().Add(SessionDuration)
	if err := authStore.CreateWebSession(ctx, sessionID, userID, expiresAt); err != nil {
		http.Error(w, "Failed to save session", http.StatusInternalServerError)
		return false
	}

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    sessionID,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		Secure:   c.cookieSecure(), // HTTPS-only unless InsecureDevMode (local dev)
		SameSite: http.SameSiteLaxMode,
	})
	return true
}

// HandleLogout logs out the user.
//
// CF-483 B2: when the cookie value is the shared demo session ID, we
// clear the client cookie but skip the DB delete — otherwise the next
// anonymous visitor would briefly fail auto-impersonate until the row
// is re-upserted, and we'd thrash the row on every demo logout.
// DemoSessionCookieID returns "" when DemoIdentityEmail is unset, so
// the comparison is inert in non-demo deployments.
func HandleLogout(database *db.DB, config *OAuthConfig) http.HandlerFunc {
	authStore := &dbauth.Store{DB: database}
	demoSessionID := DemoSessionCookieID(config.CSRFSecretKey, config.DemoIdentityEmail)
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		log := logger.Ctx(ctx)

		cookie, err := r.Cookie(SessionCookieName)

		// Clear cookie first — this always succeeds (Set-Cookie header) and ensures
		// the user is logged out even if the DB cleanup fails.
		config.clearCookie(w, SessionCookieName)

		if err == nil {
			switch {
			case demoSessionID != "" && cookie.Value == demoSessionID:
				log.Info("demo logout: clearing cookie but preserving shared session row")
			default:
				if err := authStore.DeleteWebSession(ctx, cookie.Value); err != nil {
					log.Warn("Failed to delete web session from database", "error", err)
				}
			}
		}

		// Check for redirect URL (e.g., for re-login with different account)
		frontendURL := config.FrontendURL
		redirectURL := frontendURL
		if redirectAfter := r.URL.Query().Get("redirect"); redirectAfter != "" {
			if target, ok := resolvePostLoginRedirect(redirectAfter, frontendURL); ok {
				redirectURL = target
			} else {
				log.Warn("Blocked potential open redirect in logout", "redirect_url", redirectAfter)
			}
		}
		http.Redirect(w, r, redirectURL, http.StatusTemporaryRedirect)
	}
}

// generateRandomString generates a random string for sessions/state
func generateRandomString(length int) (string, error) {
	bytes := make([]byte, length)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(bytes)[:length], nil
}
