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

// googleUser represents Google user info from OAuth
type googleUser struct {
	ID            string `json:"id"`
	Email         string `json:"email"`
	VerifiedEmail bool   `json:"verified_email"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

// Google OAuth endpoints. Package-level vars (not consts) only so in-package
// tests can point them at httptest servers; production never reassigns them.
var (
	googleTokenURL    = "https://oauth2.googleapis.com/token"
	googleUserinfoURL = "https://www.googleapis.com/oauth2/v2/userinfo"
)

// HandleGoogleLogin initiates Google OAuth flow
func HandleGoogleLogin(config *OAuthConfig) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		state, challenge, validEmail, expectedEmail, err := config.setOAuthLoginCookies(w, r)
		if err != nil {
			http.Error(w, "Failed to generate state", http.StatusInternalServerError)
			return
		}

		authURL := fmt.Sprintf(
			"https://accounts.google.com/o/oauth2/v2/auth?client_id=%s&redirect_uri=%s&response_type=code&state=%s&scope=%s",
			url.QueryEscape(config.GoogleClientID),
			url.QueryEscape(config.GoogleRedirectURL),
			url.QueryEscape(state),
			url.QueryEscape("openid email profile"),
		)

		// PKCE (S256): bind the auth code to this browser's verifier cookie (r9zn).
		authURL += "&code_challenge=" + url.QueryEscape(challenge) + "&code_challenge_method=S256"

		if validEmail {
			authURL += "&login_hint=" + url.QueryEscape(expectedEmail)
		}

		http.Redirect(w, r, authURL, http.StatusTemporaryRedirect)
	}
}

// HandleGoogleCallback handles the OAuth callback from Google: shared
// state+PKCE validation, the Google code exchange and user fetch, then the
// shared post-login tail (completeOAuthLogin).
func HandleGoogleCallback(config *OAuthConfig, database *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		log := logger.Ctx(r.Context())

		code, codeVerifier, err := config.validateOAuthCallback(w, r)
		if err != nil {
			return
		}

		accessToken, err := exchangeGoogleCode(code, codeVerifier, config)
		if err != nil {
			log.Error("Failed to exchange Google code", "error", err)
			config.redirectLoginError(w, r, "google_error", "Failed to complete Google authentication. Please try again.")
			return
		}

		info, err := getGoogleUser(accessToken)
		if errors.Is(err, errEmailUnverified) {
			log.Warn("Google email not verified", "error", err)
			config.redirectLoginError(w, r, "email_unverified", "Your Google email is not verified. Please verify your email and try again.")
			return
		}
		if err != nil {
			log.Error("Failed to get Google user", "error", err)
			config.redirectLoginError(w, r, "google_error", "Failed to retrieve user information from Google. Please try again.")
			return
		}

		config.completeOAuthLogin(w, r, database, info)
	}
}

// exchangeGoogleCode exchanges authorization code for access token
func exchangeGoogleCode(code, codeVerifier string, config *OAuthConfig) (string, error) {
	data := url.Values{
		"client_id":     {config.GoogleClientID},
		"client_secret": {config.GoogleClientSecret},
		"code":          {code},
		"redirect_uri":  {config.GoogleRedirectURL},
		"grant_type":    {"authorization_code"},
		"code_verifier": {codeVerifier}, // PKCE (r9zn)
	}

	resp, err := oauthHTTPClient().PostForm(googleTokenURL, data)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("reading Google token response: %w", err)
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
		return "", fmt.Errorf("google oauth error: %s - %s", result.Error, result.ErrorDesc)
	}

	if result.AccessToken == "" {
		return "", fmt.Errorf("no access token in response")
	}

	return result.AccessToken, nil
}

// getGoogleUser fetches the Google profile as a normalized OAuthUserInfo
// (lowercased, validated email). An invalid email is errInvalidProviderEmail;
// an unverified one is errEmailUnverified (both wrapped).
func getGoogleUser(accessToken string) (models.OAuthUserInfo, error) {
	var user googleUser
	if err := getBearerJSON(googleUserinfoURL, accessToken, "", &user); err != nil {
		return models.OAuthUserInfo{}, err
	}

	// Normalize email to lowercase - emails are case-insensitive by convention (RFC 5321)
	email := strings.ToLower(user.Email)
	if !validation.IsValidEmail(email) {
		return models.OAuthUserInfo{}, fmt.Errorf("invalid email format from Google: %q: %w", email, errInvalidProviderEmail)
	}
	// SECURITY: Reject unverified emails
	if !user.VerifiedEmail {
		return models.OAuthUserInfo{}, fmt.Errorf("google email %q: %w", email, errEmailUnverified)
	}

	return models.OAuthUserInfo{
		Provider:   models.ProviderGoogle,
		ProviderID: user.ID,
		Email:      email,
		Name:       user.Name,
		AvatarURL:  user.Picture,
	}, nil
}
