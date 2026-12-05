package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/validation"
)

// oidcEndpoints holds the endpoints discovered from the OIDC provider
type oidcEndpoints struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
	Issuer                string `json:"issuer"`
}

// oidcUser represents user info from the OIDC userinfo endpoint
type oidcUser struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified any    `json:"email_verified"` // bool or string "true"
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

// IsEmailVerified returns true if email_verified is explicitly true.
// Handles both bool and string "true" representations.
// Missing/null email_verified is treated as unverified (strict mode).
func (u *oidcUser) IsEmailVerified() bool {
	switch v := u.EmailVerified.(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	default:
		return false
	}
}

// discoverOIDC fetches the OIDC discovery document from the issuer URL and
// validates the required endpoints and the issuer match.
func discoverOIDC(issuerURL string) (*oidcEndpoints, error) {
	discoveryURL := strings.TrimRight(issuerURL, "/") + "/.well-known/openid-configuration"

	req, err := http.NewRequest("GET", discoveryURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create discovery request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := oauthHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch OIDC discovery document: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OIDC discovery returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read discovery response: %w", err)
	}

	var endpoints oidcEndpoints
	if err := json.Unmarshal(body, &endpoints); err != nil {
		return nil, fmt.Errorf("failed to parse OIDC discovery document: %w", err)
	}

	// Validate required endpoints
	if endpoints.AuthorizationEndpoint == "" {
		return nil, fmt.Errorf("OIDC discovery: missing authorization_endpoint")
	}
	if endpoints.TokenEndpoint == "" {
		return nil, fmt.Errorf("OIDC discovery: missing token_endpoint")
	}
	if endpoints.UserinfoEndpoint == "" {
		return nil, fmt.Errorf("OIDC discovery: missing userinfo_endpoint")
	}

	// Validate issuer match (prevents confused deputy attacks)
	expectedIssuer := strings.TrimRight(issuerURL, "/")
	actualIssuer := strings.TrimRight(endpoints.Issuer, "/")
	if actualIssuer != expectedIssuer {
		return nil, fmt.Errorf("OIDC discovery: issuer mismatch: expected %q, got %q", expectedIssuer, actualIssuer)
	}

	return &endpoints, nil
}

// oidcAuthorizeQuery is the OpenID Connect authorization-code request shared by
// the Google and generic OIDC logins: openid/email/profile scopes plus the
// PKCE S256 challenge that binds the code to this browser's verifier cookie
// (r9zn). Callers add login_hint.
func oidcAuthorizeQuery(clientID, redirectURL, state, challenge string) url.Values {
	return url.Values{
		"client_id":             {clientID},
		"redirect_uri":          {redirectURL},
		"response_type":         {"code"},
		"state":                 {state},
		"scope":                 {"openid email profile"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
}

// HandleOIDCLogin initiates the generic OIDC OAuth flow
func HandleOIDCLogin(config *OAuthConfig) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Lazy discovery — if IdP is down, fail gracefully
		endpoints, err := config.getOIDCEndpoints()
		if err != nil {
			logger.Ctx(r.Context()).Error("OIDC discovery failed", "error", err)
			config.redirectLoginError(w, r, "oidc_error", oidcUnavailableDesc)
			return
		}

		state, challenge, validEmail, expectedEmail, err := config.setOAuthLoginCookies(w, r)
		if err != nil {
			http.Error(w, "Failed to generate state", http.StatusInternalServerError)
			return
		}

		q := oidcAuthorizeQuery(config.OIDCClientID, config.OIDCRedirectURL, state, challenge)
		if validEmail {
			q.Set("login_hint", expectedEmail)
		}

		http.Redirect(w, r, endpoints.AuthorizationEndpoint+"?"+q.Encode(), http.StatusTemporaryRedirect)
	}
}

// oidcUnavailableDesc is the login-page description when OIDC discovery fails.
const oidcUnavailableDesc = "SSO provider is temporarily unavailable. Please try again later."

// HandleOIDCCallback handles the OAuth callback from the OIDC provider: shared
// state+PKCE validation, discovery, the code exchange and userinfo fetch, then
// the shared post-login tail (completeOAuthLogin).
func HandleOIDCCallback(config *OAuthConfig, database *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		code, codeVerifier, err := config.validateOAuthCallback(w, r)
		if err != nil {
			return
		}

		endpoints, err := config.getOIDCEndpoints()
		if err != nil {
			log.Error("OIDC discovery failed during callback", "error", err)
			config.redirectLoginError(w, r, "oidc_error", oidcUnavailableDesc)
			return
		}

		accessToken, err := exchangeOIDCCode(code, codeVerifier, config, endpoints)
		if err != nil {
			log.Error("Failed to exchange OIDC code", "error", err)
			config.redirectLoginError(w, r, "oidc_error", "Failed to complete SSO authentication. Please try again.")
			return
		}

		info, err := getOIDCUser(accessToken, endpoints)
		switch {
		case errors.Is(err, errEmailUnverified):
			log.Warn("OIDC email not verified", "error", err)
			config.redirectLoginError(w, r, "email_unverified", "Your email is not verified by the SSO provider. Please verify your email and try again.")
			return
		case errors.Is(err, errInvalidProviderEmail):
			log.Error("Invalid email from OIDC provider", "error", err)
			config.redirectLoginError(w, r, "oidc_error", "Invalid email received from SSO provider.")
			return
		case err != nil:
			log.Error("Failed to get OIDC user", "error", err)
			config.redirectLoginError(w, r, "oidc_error", "Failed to retrieve user information from SSO provider. Please try again.")
			return
		}

		config.completeOAuthLogin(w, r, database, info)
	}
}

// exchangeOIDCCode exchanges an authorization code for an access token
func exchangeOIDCCode(code, codeVerifier string, config *OAuthConfig, endpoints *oidcEndpoints) (string, error) {
	data := url.Values{
		"client_id":     {config.OIDCClientID},
		"client_secret": {config.OIDCClientSecret},
		"code":          {code},
		"redirect_uri":  {config.OIDCRedirectURL},
		"grant_type":    {"authorization_code"},
		"code_verifier": {codeVerifier}, // PKCE (r9zn)
	}

	resp, err := oauthHTTPClient().PostForm(endpoints.TokenEndpoint, data)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("reading OIDC token response: %w", err)
	}

	var result struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", err
	}

	if result.Error != "" {
		return "", fmt.Errorf("OIDC token error: %s - %s", result.Error, result.ErrorDesc)
	}

	if result.AccessToken == "" {
		return "", fmt.Errorf("no access token in OIDC token response")
	}

	return result.AccessToken, nil
}

// getOIDCUser fetches the userinfo claims as a normalized OAuthUserInfo.
// Checks run in this order: sub and email present, then email_verified
// (errEmailUnverified; missing counts as unverified), then the lowercased
// email must be valid (errInvalidProviderEmail). Sentinels are wrapped.
func getOIDCUser(accessToken string, endpoints *oidcEndpoints) (models.OAuthUserInfo, error) {
	req, err := http.NewRequest("GET", endpoints.UserinfoEndpoint, nil)
	if err != nil {
		return models.OAuthUserInfo{}, err
	}

	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := oauthHTTPClient().Do(req)
	if err != nil {
		return models.OAuthUserInfo{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return models.OAuthUserInfo{}, fmt.Errorf("OIDC userinfo returned status %d", resp.StatusCode)
	}

	var user oidcUser
	if err := json.NewDecoder(resp.Body).Decode(&user); err != nil {
		return models.OAuthUserInfo{}, err
	}

	if user.Sub == "" {
		return models.OAuthUserInfo{}, fmt.Errorf("OIDC userinfo: missing sub claim")
	}
	if user.Email == "" {
		return models.OAuthUserInfo{}, fmt.Errorf("OIDC userinfo: missing email claim")
	}

	// SECURITY: Strict email_verified check — missing = rejected
	if !user.IsEmailVerified() {
		return models.OAuthUserInfo{}, fmt.Errorf("OIDC sub %q email %q: %w", user.Sub, user.Email, errEmailUnverified)
	}

	// Normalize email to lowercase - emails are case-insensitive by convention (RFC 5321)
	email := strings.ToLower(user.Email)
	if !validation.IsValidEmail(email) {
		return models.OAuthUserInfo{}, fmt.Errorf("OIDC sub %q email %q: %w", user.Sub, email, errInvalidProviderEmail)
	}

	return models.OAuthUserInfo{
		Provider:   models.ProviderOIDC,
		ProviderID: user.Sub,
		Email:      email,
		Name:       user.Name,
		AvatarURL:  user.Picture,
	}, nil
}
