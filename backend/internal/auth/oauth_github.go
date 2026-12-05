package auth

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/validation"
)

// githubUser represents GitHub user info from OAuth
type githubUser struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
}

// githubEmail represents email from GitHub API
type githubEmail struct {
	Email    string `json:"email"`
	Primary  bool   `json:"primary"`
	Verified bool   `json:"verified"`
}

// GitHub OAuth/API endpoints. Package-level vars (not consts) only so in-package
// tests can point them at httptest servers; production never reassigns them.
var (
	githubAuthorizeURL = "https://github.com/login/oauth/authorize"
	githubTokenURL     = "https://github.com/login/oauth/access_token"
	githubUserURL      = "https://api.github.com/user"
	githubEmailsURL    = "https://api.github.com/user/emails"
)

// githubAcceptHeader pins the GitHub REST API version for the user/emails calls.
const githubAcceptHeader = "application/vnd.github.v3+json"

// HandleGitHubLogin initiates GitHub OAuth flow
func HandleGitHubLogin(config *OAuthConfig) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		state, challenge, validEmail, expectedEmail, err := config.setOAuthLoginCookies(w, r)
		if err != nil {
			http.Error(w, "Failed to generate state", http.StatusInternalServerError)
			return
		}

		q := url.Values{
			"client_id":    {config.GitHubClientID},
			"redirect_uri": {config.GitHubRedirectURL},
			"state":        {state},
			// read:user gets profile info, user:email gets email
			"scope": {"read:user user:email"},
			// PKCE (S256): bind the auth code to this browser's verifier cookie (r9zn).
			"code_challenge":        {challenge},
			"code_challenge_method": {"S256"},
		}
		if validEmail {
			q.Set("login", expectedEmail)
		}

		http.Redirect(w, r, githubAuthorizeURL+"?"+q.Encode(), http.StatusTemporaryRedirect)
	}
}

// HandleGitHubCallback handles the OAuth callback from GitHub: shared
// state+PKCE validation, the GitHub code exchange and user fetch, then the
// shared post-login tail (completeOAuthLogin).
func HandleGitHubCallback(config *OAuthConfig, database *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		code, codeVerifier, err := config.validateOAuthCallback(w, r)
		if err != nil {
			return
		}

		accessToken, err := exchangeGitHubCode(code, codeVerifier, config)
		if err != nil {
			log.Error("Failed to exchange GitHub code", "error", err)
			config.redirectLoginError(w, r, "github_error", "Failed to complete GitHub authentication. Please try again.")
			return
		}

		info, err := getGitHubUser(accessToken)
		if errors.Is(err, errEmailUnverified) {
			log.Warn("GitHub account has no primary verified email", "error", err)
			config.redirectLoginError(w, r, "email_unverified", "Your GitHub email is not verified. Please verify your email and try again.")
			return
		}
		if err != nil {
			log.Error("Failed to get GitHub user", "error", err)
			config.redirectLoginError(w, r, "github_error", "Failed to retrieve user information from GitHub. Please try again.")
			return
		}

		config.completeOAuthLogin(w, r, database, info)
	}
}

// exchangeGitHubCode exchanges authorization code for access token
func exchangeGitHubCode(code, codeVerifier string, config *OAuthConfig) (string, error) {
	data := url.Values{
		"client_id":     {config.GitHubClientID},
		"client_secret": {config.GitHubClientSecret},
		"code":          {code},
		"redirect_uri":  {config.GitHubRedirectURL},
		"code_verifier": {codeVerifier}, // PKCE (r9zn)
	}

	req, err := http.NewRequest("POST", githubTokenURL+"?"+data.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := oauthHTTPClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("reading GitHub token response: %w", err)
	}

	var result struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", err
	}

	if result.AccessToken == "" {
		return "", fmt.Errorf("no access token in response")
	}

	return result.AccessToken, nil
}

// getGitHubUser fetches the GitHub profile and its primary verified email,
// returning them as a normalized OAuthUserInfo (lowercased, validated email;
// Name falls back to the login). A missing id (0) yields an empty ProviderID,
// which completeOAuthLogin rejects.
func getGitHubUser(accessToken string) (models.OAuthUserInfo, error) {
	var user githubUser
	if err := getBearerJSON(githubUserURL, accessToken, githubAcceptHeader, &user); err != nil {
		return models.OAuthUserInfo{}, err
	}

	// Always fetch verified email from GitHub
	// Don't trust the public email from /user endpoint (may not be verified)
	email, err := getGitHubPrimaryEmail(accessToken)
	if err != nil {
		return models.OAuthUserInfo{}, fmt.Errorf("failed to get verified email: %w", err)
	}
	// Normalize email to lowercase - emails are case-insensitive by convention (RFC 5321)
	email = strings.ToLower(email)
	if !validation.IsValidEmail(email) {
		return models.OAuthUserInfo{}, fmt.Errorf("invalid email format from GitHub: %q: %w", email, errInvalidProviderEmail)
	}

	info := models.OAuthUserInfo{
		Provider:         models.ProviderGitHub,
		ProviderUsername: user.Login,
		Email:            email,
		Name:             cmp.Or(user.Name, user.Login),
		AvatarURL:        user.AvatarURL,
	}
	if user.ID != 0 {
		info.ProviderID = strconv.FormatInt(user.ID, 10)
	}
	return info, nil
}

// getGitHubPrimaryEmail fetches the user's primary email from GitHub. It
// returns errEmailUnverified (wrapped) unless an address is BOTH primary and
// verified.
func getGitHubPrimaryEmail(accessToken string) (string, error) {
	var emails []githubEmail
	if err := getBearerJSON(githubEmailsURL, accessToken, githubAcceptHeader, &emails); err != nil {
		return "", err
	}

	// SECURITY: Only return PRIMARY + VERIFIED email
	// Never return unverified emails (user-controlled, not trustworthy)
	for _, email := range emails {
		if email.Primary && email.Verified {
			return email.Email, nil
		}
	}

	return "", fmt.Errorf("no verified email found on GitHub: %w", errEmailUnverified)
}
