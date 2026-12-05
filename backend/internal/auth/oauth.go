package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	htmltemplate "html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/clientip"
	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/db/dbauth"
	dbuser "github.com/ConfabulousDev/confab-web/internal/db/user"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/validation"
)

const (
	SessionCookieName = "confab_session"
	SessionDuration   = 7 * 24 * time.Hour // 7 days, absolute cap
	// DefaultSessionIdleTimeout is the sliding idle window (60j6). A session
	// inactive longer than this is rejected even within the 7-day absolute cap.
	// Overridable via SESSION_IDLE_TIMEOUT (time.ParseDuration format), which
	// cmd/server resolves once at startup into OAuthConfig.SessionIdleTimeout.
	DefaultSessionIdleTimeout = 48 * time.Hour
	// oauthAPITimeout is the timeout for every OAuth/OIDC provider HTTP call
	// (token exchange, user info, OIDC discovery). Protects against hanging
	// indefinitely if a provider API is slow/unresponsive.
	oauthAPITimeout = 30 * time.Second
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

// userCap returns the user cap for new logins: MaxUsers when set, else
// DefaultMaxUsers. A nil config uses the default.
func (c *OAuthConfig) userCap() int {
	if c == nil || c.MaxUsers == nil {
		return DefaultMaxUsers
	}
	return *c.MaxUsers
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

// handleCLIRedirect checks for a cli_redirect cookie and, if valid, redirects to it.
// Returns true if a redirect was performed (caller should return immediately).
// SECURITY: Only allows redirects to /auth/cli/ paths to prevent open redirects.
func (c *OAuthConfig) handleCLIRedirect(w http.ResponseWriter, r *http.Request, statusCode int) bool {
	cliRedirect, err := r.Cookie("cli_redirect")
	if err != nil || cliRedirect.Value == "" {
		return false
	}
	c.clearCookie(w, "cli_redirect")
	if strings.HasPrefix(cliRedirect.Value, "/auth/cli/") {
		http.Redirect(w, r, cliRedirect.Value, statusCode)
		return true
	}
	logger.Ctx(r.Context()).Warn("Blocked invalid cli_redirect", "value", cliRedirect.Value)
	return false
}

// resolvePostLoginRedirect validates an explicit post-login (or post-logout)
// redirect target and returns the absolute-or-backend URL to send the user to.
// It returns ("", false) for an empty or unsafe value; callers fall back to
// their default destination.
//
// SECURITY: this is the single open-redirect gate for every login/logout
// redirect. Rules:
//   - must start with "/" and not "//" (no absolute or protocol-relative URLs);
//   - no "\" anywhere (browsers normalize "/\evil.com" to "//evil.com");
//   - no ASCII control characters (< 0x20, 0x7f);
//   - "/auth", "/auth/..." and "/auth?..." are backend paths, returned as-is;
//   - every other path is a frontend path, prefixed with frontendURL.
func resolvePostLoginRedirect(raw, frontendURL string) (string, bool) {
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "", false
	}
	for i := 0; i < len(raw); i++ {
		if c := raw[i]; c == '\\' || c < 0x20 || c == 0x7f {
			return "", false
		}
	}
	if raw == "/auth" || strings.HasPrefix(raw, "/auth/") || strings.HasPrefix(raw, "/auth?") {
		return raw, true
	}
	return frontendURL + raw, true
}

// checkExpectedEmailMismatch reads the expected_email cookie and checks if the
// user's actual email matches. Returns the expected email and whether there was
// a mismatch. Always clears the cookie.
func (c *OAuthConfig) checkExpectedEmailMismatch(w http.ResponseWriter, r *http.Request, actualEmail, provider string) (expectedEmail string, mismatch bool) {
	cookie, err := r.Cookie("expected_email")
	if err != nil || cookie.Value == "" {
		return "", false
	}
	expectedEmail = cookie.Value
	c.clearCookie(w, "expected_email")
	if !strings.EqualFold(expectedEmail, actualEmail) {
		logger.Ctx(r.Context()).Warn("OAuth email mismatch",
			"expected_email", expectedEmail,
			"actual_email", actualEmail,
			"provider", provider)
		return expectedEmail, true
	}
	return expectedEmail, false
}

// appendEmailMismatchParams appends email mismatch query parameters to a URL if needed.
func appendEmailMismatchParams(baseURL, expectedEmail, actualEmail string) string {
	separator := "?"
	if strings.Contains(baseURL, "?") {
		separator = "&"
	}
	return baseURL + separator + "email_mismatch=1&expected=" + url.QueryEscape(expectedEmail) + "&actual=" + url.QueryEscape(actualEmail)
}

// handlePostLoginRedirect performs the standard post-login redirect sequence:
//  1. CLI redirect cookie
//  2. Post-login redirect cookie (set by the OAuth login start from ?redirect=),
//     validated by resolvePostLoginRedirect
//  3. Default: redirect to frontend (c.FrontendURL)
//
// Handles email mismatch parameters throughout. Returns after writing the redirect.
func (c *OAuthConfig) handlePostLoginRedirect(w http.ResponseWriter, r *http.Request, actualEmail, expectedEmail string, emailMismatch bool) {
	if c.handleCLIRedirect(w, r, http.StatusTemporaryRedirect) {
		return
	}

	frontendURL := c.FrontendURL
	redirectURL := frontendURL
	if cookie, err := r.Cookie("post_login_redirect"); err == nil && cookie.Value != "" {
		c.clearCookie(w, "post_login_redirect")
		if target, ok := resolvePostLoginRedirect(cookie.Value, frontendURL); ok {
			redirectURL = target
		} else {
			logger.Ctx(r.Context()).Warn("Blocked potential open redirect", "redirect_url", cookie.Value)
		}
	}

	if emailMismatch {
		redirectURL = appendEmailMismatchParams(redirectURL, expectedEmail, actualEmail)
	}
	http.Redirect(w, r, redirectURL, http.StatusTemporaryRedirect)
}

// validateOAuthCallback performs the state+PKCE+code validation shared by every
// OAuth callback (GitHub/Google/OIDC). It checks the CSRF state cookie against
// the state query param, requires a non-empty single-use PKCE verifier cookie
// (r9zn), clears both cookies, and returns the authorization code + verifier.
//
// On any validation failure it writes the appropriate 400 response itself
// (matching the historical inline behavior: "Invalid state parameter" for bad
// state or missing verifier, "Missing code parameter" for an absent code) and
// returns a non-nil error so the caller returns immediately without inspecting
// the error.
func (c *OAuthConfig) validateOAuthCallback(w http.ResponseWriter, r *http.Request) (code, verifier string, err error) {
	// Validate state to prevent CSRF
	stateCookie, err := r.Cookie("oauth_state")
	if err != nil || stateCookie.Value != r.URL.Query().Get("state") {
		http.Error(w, "Invalid state parameter", http.StatusBadRequest)
		return "", "", fmt.Errorf("invalid oauth state")
	}

	// Clear state cookie
	c.clearCookie(w, "oauth_state")

	// PKCE: the verifier cookie must be present; it is single-use and binds
	// the auth code to this browser (r9zn). Same 400 shape as invalid state.
	verifierCookie, err := r.Cookie("oauth_verifier")
	if err != nil || verifierCookie.Value == "" {
		http.Error(w, "Invalid state parameter", http.StatusBadRequest)
		return "", "", fmt.Errorf("missing oauth verifier")
	}
	c.clearCookie(w, "oauth_verifier")

	// Get authorization code
	code = r.URL.Query().Get("code")
	if code == "" {
		http.Error(w, "Missing code parameter", http.StatusBadRequest)
		return "", "", fmt.Errorf("missing oauth code")
	}

	return code, verifierCookie.Value, nil
}

// Sentinel errors returned by checkUserEligibility so callbacks can map each
// failure mode to its historical redirect + log shape.
var (
	// errEmailDomainNotPermitted: the email's domain is outside the configured
	// allow-list (or the email itself is invalid). Maps to access_denied.
	errEmailDomainNotPermitted = errors.New("email domain not permitted")
	// errUserCapReached: the user cap (MAX_USERS) blocks this new login.
	// Maps to access_denied.
	errUserCapReached = errors.New("user cap reached")
)

// Sentinel errors returned (wrapped) by the provider user fetchers
// (getGitHubUser, getGoogleUser, getOIDCUser). Each callback maps them to its
// provider's login-page error.
var (
	// errEmailUnverified: the provider does not vouch for the user's email.
	// Maps to email_unverified.
	errEmailUnverified = errors.New("email not verified by provider")
	// errInvalidProviderEmail: the provider's email fails validation. Only the
	// OIDC callback gives it its own description; GitHub and Google fall
	// through to their generic fetch error.
	errInvalidProviderEmail = errors.New("invalid email from provider")
)

// checkUserEligibility performs the email-domain allow-list + user-cap checks
// shared by every OAuth callback (GitHub/Google/OIDC). It returns:
//   - errEmailDomainNotPermitted if the email's domain is not allowed,
//   - errUserCapReached if the user cap blocks a new login,
//   - the underlying error from CanUserLogin if the eligibility check itself
//     fails (caller maps this to a server_error redirect),
//   - nil if the user may proceed.
//
// The domain check (c.AllowedEmailDomains) runs first and short-circuits
// before any DB access; the cap is c.userCap().
func (c *OAuthConfig) checkUserEligibility(ctx context.Context, database *db.DB, email string) error {
	if !validation.IsAllowedEmailDomain(email, c.AllowedEmailDomains) {
		return errEmailDomainNotPermitted
	}

	allowed, err := CanUserLogin(ctx, database, email, c.userCap())
	if err != nil {
		return err
	}
	if !allowed {
		return errUserCapReached
	}
	return nil
}

// redirectLoginError sends the browser to <FrontendURL>/login with the given
// error code and human-readable description (307). Every OAuth-flow failure
// that lands on the login page goes through here, so the query is always
// built by url.Values and the two parameters are always escaped.
func (c *OAuthConfig) redirectLoginError(w http.ResponseWriter, r *http.Request, code, description string) {
	q := url.Values{"error": {code}, "error_description": {description}}
	http.Redirect(w, r, c.FrontendURL+"/login?"+q.Encode(), http.StatusTemporaryRedirect)
}

// redirectUserIneligible maps a checkUserEligibility error to its log line and
// login-page error, then writes the redirect. It is the caller's single
// response path when eligibility fails.
func (c *OAuthConfig) redirectUserIneligible(w http.ResponseWriter, r *http.Request, provider, email string, err error) {
	log := logger.Ctx(r.Context())
	switch {
	case errors.Is(err, errEmailDomainNotPermitted):
		log.Warn("Email domain not permitted", "email", email, "provider", provider)
		c.redirectLoginError(w, r, "access_denied", "Your email domain is not permitted. Contact your administrator.")
	case errors.Is(err, errUserCapReached):
		log.Warn("User cap reached, login denied", "email", email)
		c.redirectLoginError(w, r, "access_denied", "This application has reached its user limit. Please contact the administrator.")
	default:
		log.Error("Failed to check user login eligibility", "error", err, "email", email)
		c.redirectLoginError(w, r, "server_error", "An error occurred. Please try again later.")
	}
}

// redirectInactiveUser sends a deactivated user back to /login with a generic
// "contact support" message (w8tz). completeOAuthLogin calls this after
// FindOrCreateUserByOAuth resolves to a user whose status is inactive, BEFORE
// CreateWebSession — so no session is minted and the app→401→login→app loop can
// never start (re-login no longer silently succeeds for a deactivated account).
//
// The copy is deliberately generic: it does not confirm the account is
// deactivated (the ticket asks not to reveal too much), matching the
// account-state opacity the password path already has via ErrInvalidCredentials.
// Caller must already have logged the rejection.
func (c *OAuthConfig) redirectInactiveUser(w http.ResponseWriter, r *http.Request) {
	c.redirectLoginError(w, r, "account_inactive", "Your account is not active. Please contact support.")
}

// providerErrorCode is the login-page error code for a provider's own
// failures. Mapped explicitly (not built from the provider name) so the codes
// stay stable if a provider constant is ever renamed.
func providerErrorCode(p models.OAuthProvider) string {
	switch p {
	case models.ProviderGitHub:
		return "github_error"
	case models.ProviderGoogle:
		return "google_error"
	case models.ProviderOIDC:
		return "oidc_error"
	default:
		return "server_error"
	}
}

// completeOAuthLogin is the post-fetch tail shared by every OAuth callback.
// info comes from the provider's fetcher, which has already verified the email
// and normalized it to lowercase.
//
// SECURITY: the step order is load-bearing; do not reorder.
//  1. Re-check the fetcher invariants (non-empty provider id, valid lowercase
//     email). This duplicates the fetchers on purpose: defence in depth on the
//     login path. It should never fire; do not delete it as redundant.
//  2. Demo identity rejected (CF-483): before FindOrCreate, which would
//     otherwise link the demo account by email.
//  3. Eligibility (email domain + user cap): before FindOrCreate, so a
//     rejected login never creates a user row.
//  4. FindOrCreateUserByOAuth: ErrAutoLinkDisabled → account_exists redirect;
//     any other error is a text/plain 500.
//  5. Inactive user rejected (w8tz): before a session is minted.
//  6. startWebSession, then the expected-email mismatch check and the
//     post-login redirect.
func (c *OAuthConfig) completeOAuthLogin(w http.ResponseWriter, r *http.Request, database *db.DB, info models.OAuthUserInfo) {
	ctx := r.Context()
	log := logger.Ctx(ctx)
	provider := string(info.Provider)

	if info.ProviderID == "" || info.Email != strings.ToLower(info.Email) || !validation.IsValidEmail(info.Email) {
		log.Error("OAuth fetcher returned a user that breaks the login invariants",
			"provider", provider, "provider_id", info.ProviderID, "email", info.Email)
		c.redirectLoginError(w, r, providerErrorCode(info.Provider), "Failed to retrieve user information. Please try again.")
		return
	}

	log.Info("OAuth user retrieved",
		"provider", provider,
		"provider_id", info.ProviderID,
		"email", info.Email,
		"name", info.Name)

	if isDemoLoginEmail(c.DemoIdentityEmail, info.Email) {
		log.Warn("OAuth login attempt for demo identity rejected", "email", info.Email, "provider", provider)
		// Same copy as a domain rejection: don't reveal that this is the demo identity.
		c.redirectLoginError(w, r, "access_denied", "Your email domain is not permitted. Contact your administrator.")
		return
	}

	if err := c.checkUserEligibility(ctx, database, info.Email); err != nil {
		c.redirectUserIneligible(w, r, provider, info.Email, err)
		return
	}

	authStore := &dbauth.Store{DB: database}
	dbUser, err := authStore.FindOrCreateUserByOAuth(ctx, info, c.AutoLinkEmail)
	if err != nil {
		if errors.Is(err, db.ErrAutoLinkDisabled) {
			log.Warn("OAuth auto-link disabled; refusing to link to existing account", "email", info.Email, "provider", provider)
			c.redirectLoginError(w, r, "account_exists", "An account with this email already exists. Sign in with your original method.")
			return
		}
		log.Error("Failed to create/find user in database", "error", err, "provider", provider, "provider_id", info.ProviderID)
		http.Error(w, "Failed to create user", http.StatusInternalServerError)
		return
	}

	if dbUser.Status == models.UserStatusInactive {
		log.Warn("OAuth login blocked for inactive user", "email", info.Email, "provider", provider)
		c.redirectInactiveUser(w, r)
		return
	}

	if !c.startWebSession(ctx, w, authStore, dbUser.ID) {
		return
	}

	expectedEmail, emailMismatch := c.checkExpectedEmailMismatch(w, r, info.Email, provider)
	c.handlePostLoginRedirect(w, r, info.Email, expectedEmail, emailMismatch)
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

// oauthHTTPClient returns an HTTP client with timeout for OAuth API calls
func oauthHTTPClient() *http.Client {
	return &http.Client{
		Timeout: oauthAPITimeout,
	}
}

// getBearerJSON GETs a provider API endpoint with the user's access token and
// decodes the JSON body into out. accept, when non-empty, is sent as the
// Accept header. A non-2xx status is an error, checked before the body is
// decoded. Used by the GitHub and Google fetchers; OIDC keeps its own stricter
// 200-only check.
func getBearerJSON(endpoint, accessToken, accept string, out any) error {
	req, err := http.NewRequest("GET", endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}

	resp, err := oauthHTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("GET %s returned status %d", endpoint, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// generatePKCE returns an RFC 7636 S256 PKCE pair: a high-entropy code verifier
// (32 random bytes, base64url, no padding) and its challenge
// (base64url(SHA256(verifier)), no padding). RawURLEncoding keeps both inside the
// RFC 7636 unreserved charset so they need no escaping in URLs or form bodies.
func generatePKCE() (verifier, challenge string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

// setOAuthLoginCookies sets the standard pre-login cookies (CSRF state, PKCE
// verifier, post-login redirect, expected email) that all OAuth login handlers
// need. Returns the state token, the PKCE code_challenge to append to the
// auth-init URL, and whether a valid email hint was provided. The verifier
// itself is stored in the HttpOnly `oauth_verifier` cookie (single-use, cleared
// on callback) so a stolen authorization code can't be exchanged without it (r9zn).
func (c *OAuthConfig) setOAuthLoginCookies(w http.ResponseWriter, r *http.Request) (state, challenge string, validEmail bool, expectedEmail string, err error) {
	state, err = generateRandomString(32)
	if err != nil {
		return "", "", false, "", err
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "oauth_state",
		Value:    state,
		Path:     "/",
		MaxAge:   300, // 5 minutes
		HttpOnly: true,
		Secure:   c.cookieSecure(),
		SameSite: http.SameSiteLaxMode,
	})

	verifier, challenge, err := generatePKCE()
	if err != nil {
		return "", "", false, "", err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "oauth_verifier",
		Value:    verifier,
		Path:     "/",
		MaxAge:   300, // 5 minutes, mirrors oauth_state
		HttpOnly: true,
		Secure:   c.cookieSecure(),
		SameSite: http.SameSiteLaxMode,
	})

	if redirectAfter := r.URL.Query().Get("redirect"); redirectAfter != "" {
		http.SetCookie(w, &http.Cookie{
			Name:     "post_login_redirect",
			Value:    redirectAfter,
			Path:     "/",
			MaxAge:   300,
			HttpOnly: true,
			Secure:   c.cookieSecure(),
			SameSite: http.SameSiteLaxMode,
		})
	}

	expectedEmail = r.URL.Query().Get("email")
	validEmail = expectedEmail != "" && validation.IsValidEmail(expectedEmail)
	if validEmail {
		http.SetCookie(w, &http.Cookie{
			Name:     "expected_email",
			Value:    expectedEmail,
			Path:     "/",
			MaxAge:   300,
			HttpOnly: true,
			Secure:   c.cookieSecure(),
			SameSite: http.SameSiteLaxMode,
		})
	}

	return state, challenge, validEmail, expectedEmail, nil
}

// OAuthConfig holds OAuth configuration for all providers
type OAuthConfig struct {
	// Password authentication
	PasswordEnabled bool

	// GitHub OAuth (optional)
	GitHubEnabled      bool
	GitHubClientID     string
	GitHubClientSecret string
	GitHubRedirectURL  string

	// Google OAuth (optional)
	GoogleEnabled      bool
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string

	// Generic OIDC (optional) — works with Okta, Auth0, Azure AD, Keycloak, etc.
	OIDCEnabled      bool
	OIDCClientID     string
	OIDCClientSecret string
	OIDCRedirectURL  string
	OIDCIssuerURL    string // raw issuer URL for lazy discovery
	OIDCDisplayName  string // button text, default "SSO"

	// Email domain restrictions (optional, for on-prem deployments)
	AllowedEmailDomains []string

	// FrontendURL (FRONTEND_URL) is the SPA origin for login/logout redirects
	// and links, trimmed of trailing slashes once at startup. Empty gives
	// relative redirects (tests only; the server requires it).
	FrontendURL string

	// SessionIdleTimeout (SESSION_IDLE_TIMEOUT) is the sliding idle window for
	// web sessions, resolved once at startup. Read it through idleTimeout():
	// zero or negative means DefaultSessionIdleTimeout, never "disabled".
	SessionIdleTimeout time.Duration

	// InsecureDevMode (INSECURE_DEV_MODE=true) drops the Secure flag from every
	// cookie for plain-http local development. The zero value is secure.
	InsecureDevMode bool

	// MaxUsers (MAX_USERS) caps how many users may exist before new logins are
	// refused. nil means DefaultMaxUsers; an explicit 0 (or negative) blocks
	// new registrations. Read it through userCap().
	MaxUsers *int

	// AutoLinkEmail (OAUTH_AUTO_LINK_EMAIL, default false) controls whether a
	// first-time OAuth login whose email matches an existing account is
	// automatically linked to it. Default OFF prevents account takeover when an
	// attacker controls a matching IdP email; when off, the collision errors to
	// the login page instead of linking (cm4f).
	AutoLinkEmail bool

	// CF-483: Demo mode. When DemoIdentityEmail is set, anonymous web
	// visitors on auth-required routes are auto-impersonated as the
	// designated demo user (which is per-user read-only). CSRFSecretKey
	// is reused as the HMAC key for the shared demo session cookie ID.
	// Both fields empty = zero behavior change.
	DemoIdentityEmail string
	CSRFSecretKey     string

	oidcEndpoints *oidcEndpoints // lazily populated, cached on success only
	oidcMu        sync.Mutex     // protects lazy discovery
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

// sessionAuthResult contains the result of session authentication
type sessionAuthResult struct {
	userID       int64
	userEmail    string
	userReadOnly bool // CF-483: stashed in request ctx for enforceReadOnly
}

// trySessionAuth attempts to authenticate using a session cookie, applying the
// idle window from config (resolved once at startup; see idleTimeout).
// Returns the auth result if successful, nil otherwise.
// Does not reject - callers decide whether to require auth.
func trySessionAuth(r *http.Request, database *db.DB, config *OAuthConfig) *sessionAuthResult {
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

	return &sessionAuthResult{userID: session.UserID, userEmail: session.UserEmail, userReadOnly: session.ReadOnly}
}

// RequireSession returns an HTTP middleware that requires session cookie authentication.
// If allowedDomains is non-empty, the user's email domain must match.
// Use trySessionAuth for optional authentication.
//
// CF-483: when config.DemoIdentityEmail is set and no real session is
// present, falls back to AutoImpersonateIfDemo so anonymous browser
// visitors are seen as the read-only demo user. Chains enforceReadOnly
// internally so mutating requests from the demo identity get the
// documented 403. Both are inert when DemoIdentityEmail is empty.
func RequireSession(database *db.DB, config *OAuthConfig) func(http.Handler) http.Handler {
	readOnlyGate := enforceReadOnly()
	return func(next http.Handler) http.Handler {
		next = readOnlyGate(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authResult := trySessionAuth(r, database, config)
			if authResult == nil {
				authResult = AutoImpersonateIfDemo(w, r, database, config)
			}
			if authResult == nil {
				logger.Ctx(r.Context()).Warn("Session auth rejected",
					"reason", "no_valid_session",
					"client_ip", clientip.FromRequest(r).Primary,
					"method", r.Method,
					"path", r.URL.Path)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			// Check email domain restriction
			if !validation.IsAllowedEmailDomain(authResult.userEmail, config.AllowedEmailDomains) {
				logger.Ctx(r.Context()).Warn("Session auth rejected: email domain not permitted",
					"reason", "email_domain_not_permitted",
					"user_id", authResult.userID,
					"client_ip", clientip.FromRequest(r).Primary,
					"method", r.Method,
					"path", r.URL.Path)
				http.Error(w, "Email domain not permitted", http.StatusForbidden)
				return
			}

			serveAuthenticated(w, r, next, authResult.userID, authResult.userReadOnly)
		})
	}
}

// RequireSessionOrAPIKey returns an HTTP middleware that requires either
// session cookie or API key authentication. Tries session first, then API key.
// If allowedDomains is non-empty, the user's email domain must match.
//
// CF-483: when config.DemoIdentityEmail is set and neither real auth path
// succeeds, falls back to auto-impersonate as the read-only demo user.
// Chains enforceReadOnly internally.
func RequireSessionOrAPIKey(database *db.DB, config *OAuthConfig) func(http.Handler) http.Handler {
	readOnlyGate := enforceReadOnly()
	return func(next http.Handler) http.Handler {
		next = readOnlyGate(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var userID int64
			var userEmail string
			var userReadOnly bool

			// Try session cookie first
			if sessionAuth := trySessionAuth(r, database, config); sessionAuth != nil {
				userID = sessionAuth.userID
				userEmail = sessionAuth.userEmail
				userReadOnly = sessionAuth.userReadOnly
			} else if apiKeyAuth := tryAPIKeyAuth(r, database); apiKeyAuth != nil {
				// Fall back to API key
				userID = apiKeyAuth.userID
				userEmail = apiKeyAuth.userEmail
				userReadOnly = apiKeyAuth.userReadOnly
			} else if demoAuth := AutoImpersonateIfDemo(w, r, database, config); demoAuth != nil {
				userID = demoAuth.userID
				userEmail = demoAuth.userEmail
				userReadOnly = demoAuth.userReadOnly
			} else {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			// Check email domain restriction
			if !validation.IsAllowedEmailDomain(userEmail, config.AllowedEmailDomains) {
				http.Error(w, "Email domain not permitted", http.StatusForbidden)
				return
			}

			serveAuthenticated(w, r, next, userID, userReadOnly)
		})
	}
}

// OptionalAuth returns an HTTP middleware that attempts authentication but doesn't require it.
// If authentication succeeds (via session cookie or API key), the user ID is set in context.
// If authentication fails, the request continues without a user ID.
// If allowedDomains is non-empty and a user is authenticated, their email domain must match or they get 403.
// Use auth.GetUserID(ctx) to check if a user is authenticated.
//
// CF-483: when config.DemoIdentityEmail is set, anonymous requests are
// auto-impersonated as the read-only demo user (rather than continuing
// without a user ID). Chains enforceReadOnly internally. This is what
// makes the read-only demo flow work for "canonical access" endpoints
// like GET /sessions/{id}.
func OptionalAuth(database *db.DB, config *OAuthConfig) func(http.Handler) http.Handler {
	readOnlyGate := enforceReadOnly()
	return func(next http.Handler) http.Handler {
		next = readOnlyGate(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var userID int64
			var userEmail string
			var userReadOnly bool

			// Try API key first, then session cookie
			if apiKeyAuth := tryAPIKeyAuth(r, database); apiKeyAuth != nil {
				userID = apiKeyAuth.userID
				userEmail = apiKeyAuth.userEmail
				userReadOnly = apiKeyAuth.userReadOnly
			} else if sessionAuth := trySessionAuth(r, database, config); sessionAuth != nil {
				userID = sessionAuth.userID
				userEmail = sessionAuth.userEmail
				userReadOnly = sessionAuth.userReadOnly
			} else if demoAuth := AutoImpersonateIfDemo(w, r, database, config); demoAuth != nil {
				userID = demoAuth.userID
				userEmail = demoAuth.userEmail
				userReadOnly = demoAuth.userReadOnly
			} else {
				// No auth - when domain restrictions are in place, require authentication
				// to prevent anonymous access to public shares on on-prem instances
				if len(config.AllowedEmailDomains) > 0 {
					http.Error(w, "Authentication required", http.StatusUnauthorized)
					return
				}
				// No auth and no domain restrictions - continue without user ID in context
				next.ServeHTTP(w, r)
				return
			}

			if !validation.IsAllowedEmailDomain(userEmail, config.AllowedEmailDomains) {
				http.Error(w, "Email domain not permitted", http.StatusForbidden)
				return
			}

			serveAuthenticated(w, r, next, userID, userReadOnly)
		})
	}
}

// getOIDCEndpoints lazily discovers OIDC endpoints on first call.
// Thread-safe via mutex. Only caches on success — retries on failure
// so a temporary IdP outage doesn't permanently break OIDC.
func (c *OAuthConfig) getOIDCEndpoints() (*oidcEndpoints, error) {
	c.oidcMu.Lock()
	defer c.oidcMu.Unlock()

	if c.oidcEndpoints != nil {
		return c.oidcEndpoints, nil
	}

	endpoints, err := discoverOIDC(c.OIDCIssuerURL)
	if err != nil {
		return nil, err
	}

	c.oidcEndpoints = endpoints
	return endpoints, nil
}

// generateRandomString generates a random string for sessions/state
func generateRandomString(length int) (string, error) {
	bytes := make([]byte, length)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(bytes)[:length], nil
}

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

// DefaultMaxUsers is the default maximum number of users allowed in the system
const DefaultMaxUsers = 50

// CanUserLogin checks if a user can log in based on the user cap maxUsers
// (MAX_USERS, resolved at startup; see OAuthConfig.MaxUsers).
// Returns true if:
// 1. User already exists (returning users always allowed), OR
// 2. User count is below maxUsers (new users allowed if under cap; a cap of
// 0 or less blocks every new user)
func CanUserLogin(ctx context.Context, database *db.DB, email string, maxUsers int) (bool, error) {
	log := logger.Ctx(ctx)

	if database == nil {
		return false, fmt.Errorf("database is required")
	}

	// Validate email format (also rejects empty and whitespace-only emails)
	if !validation.IsValidEmail(email) {
		return false, nil
	}

	userStore := &dbuser.Store{DB: database}

	// Check if user already exists - returning users always allowed
	exists, err := userStore.UserExistsByEmail(ctx, email)
	if err != nil {
		log.Warn("Failed to check if user exists", "email", email, "error", err)
		return false, err
	}
	if exists {
		return true, nil
	}

	// New user - check the user cap
	currentUsers, err := userStore.CountUsers(ctx)
	if err != nil {
		log.Warn("Failed to count users", "error", err)
		return false, err
	}

	if currentUsers >= maxUsers {
		log.Warn("User cap reached", "current", currentUsers, "max", maxUsers, "email", email)
		return false, nil
	}

	return true, nil
}
