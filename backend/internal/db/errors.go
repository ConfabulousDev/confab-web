package db

import "errors"

// Sentinel errors for type-safe error checking
// Use errors.Is() instead of string comparison
var (
	// Session errors. ErrForbidden is returned by the db/session ownership
	// checks when the session exists but belongs to another user.
	ErrSessionNotFound = errors.New("session not found")
	ErrForbidden       = errors.New("forbidden")

	// Share errors. ErrShareNotFound is returned by db/access RevokeShare when
	// the share is missing or the caller doesn't own its session (deliberately
	// not distinguished; the API answers 404 for both).
	ErrShareNotFound = errors.New("share not found")

	// File errors
	ErrFileNotFound = errors.New("file not found")

	// User errors
	ErrUserNotFound  = errors.New("user not found")
	ErrOwnerInactive = errors.New("session owner is inactive")

	// API key errors
	ErrAPIKeyNotFound      = errors.New("API key not found")
	ErrAPIKeyLimitExceeded = errors.New("API key limit exceeded")
	ErrAPIKeyNameExists    = errors.New("API key with this name already exists")

	// Device code errors
	ErrDeviceCodeNotFound = errors.New("device code not found or expired")

	// GitHub link errors
	ErrGitHubLinkNotFound = errors.New("github link not found")

	// Password authentication errors
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrAccountLocked      = errors.New("account is temporarily locked")

	// OAuth account-linking errors
	// ErrAutoLinkDisabled is returned when a first-time OAuth login matches an
	// existing account by email but email auto-linking is disabled
	// (OAUTH_AUTO_LINK_EMAIL=false, the default) — prevents account takeover via
	// an attacker-controlled IdP email (cm4f).
	ErrAutoLinkDisabled = errors.New("oauth email auto-linking is disabled")
)
