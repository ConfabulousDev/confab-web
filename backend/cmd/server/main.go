package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/admin"
	"github.com/ConfabulousDev/confab-web/internal/api"
	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/email"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/storage"
	"github.com/ConfabulousDev/confab-web/internal/validation"
)

// Build identity, injected via -ldflags at release/deploy time (see Dockerfile,
// release.yml, deploy-to-fly.sh). Empty for `go run` dev builds.
var (
	version   string
	commit    string
	buildTime string
)

// logFatal is a test seam over logger.Fatal so fatal branches are reachable
// without os.Exit(1). Production keeps the real Fatal.
var logFatal = logger.Fatal

func main() {
	// Check for worker mode
	if len(os.Args) > 1 && os.Args[1] == "worker" {
		runWorker()
		return
	}

	// Start pprof debug server if enabled (for memory/CPU profiling)
	// Access via: fly proxy 6060:6060 -a confab-backend
	if os.Getenv("ENABLE_PPROF") == "true" {
		go startPprofServer()
	}

	// Load configuration from environment
	config := loadConfig()

	if config.OAuthConfig.InsecureDevMode {
		logger.Warn("INSECURE_DEV_MODE=true: session/CSRF cookies will not require HTTPS and HSTS is disabled — do NOT use in production")
	}

	// Validate SUPER_ADMIN_EMAILS once at startup and cache the normalized set so
	// a typo is surfaced loudly (a malformed entry silently fails to match
	// otherwise) and the admin check avoids re-parsing on every request (g0bq).
	superAdmins, superAdminWarnings := admin.ParseSuperAdminEmails(os.Getenv("SUPER_ADMIN_EMAILS"))
	for _, w := range superAdminWarnings {
		logger.Warn(w)
	}
	admin.SetSuperAdmins(superAdmins)
	logger.Info("super-admins configured", "count", len(superAdmins), "emails", admin.SuperAdminEmails())

	// Initialize database connection with retry (handles DB not yet ready in containers)
	// Note: Migrations are run separately via CLI before starting the server
	// See: migrate -database "$DATABASE_URL" -path internal/db/migrations up
	dbCtx, dbCancel := context.WithTimeout(context.Background(), 5*time.Minute)
	database, err := db.ConnectWithRetry(dbCtx, config.DatabaseURL)
	dbCancel()
	if err != nil {
		logFatal("failed to connect to database after retries", "error", err)
	}
	defer database.Close()

	// Enable share-all-sessions mode for on-prem deployments
	if os.Getenv("SHARE_ALL_SESSIONS_TO_AUTHENTICATED") == "true" {
		database.ShareAllSessions = true
		logger.Info("share-all-sessions mode enabled: all sessions visible to authenticated users")
	}

	if os.Getenv("ENABLE_SHARE_CREATION") == "true" {
		logger.Info("share creation enabled: ENABLE_SHARE_CREATION=true")
	}
	if os.Getenv("ENABLE_SAAS_FOOTER") == "true" {
		logger.Info("SaaS footer enabled: ENABLE_SAAS_FOOTER=true")
	}

	// Bootstrap admin user if password auth is enabled and no users exist
	if config.OAuthConfig.PasswordEnabled {
		ctx := context.Background()
		if err := auth.BootstrapAdmin(ctx, database, config.OAuthConfig.AllowedEmailDomains); err != nil {
			logFatal("failed to bootstrap admin user", "error", err)
		}
	}

	// CF-483: provision the demo identity and its shared session row.
	// No-op when DEMO_IDENTITY_EMAIL is unset.
	if config.OAuthConfig.DemoIdentityEmail != "" {
		ctx := context.Background()
		if err := auth.BootstrapDemoIdentity(ctx, database,
			config.OAuthConfig.DemoIdentityEmail, config.OAuthConfig.CSRFSecretKey); err != nil {
			logFatal("failed to bootstrap demo identity", "error", err)
		}
	}

	// Initialize S3/MinIO storage
	store, err := storage.NewS3Storage(config.S3Config)
	if err != nil {
		logFatal("failed to initialize storage", "error", err)
	}

	// Initialize email service (optional)
	var emailService *email.RateLimitedService
	if config.EmailConfig.Enabled {
		resendService := email.NewResendService(
			config.EmailConfig.APIKey,
			config.EmailConfig.FromAddress,
			config.EmailConfig.FromName,
			config.OAuthConfig.FrontendURL,
		)
		emailService = email.NewRateLimitedService(resendService, config.EmailConfig.RateLimitPerHour)
		logger.Info("email service configured", "provider", "resend", "rate_limit_per_hour", config.EmailConfig.RateLimitPerHour)
	} else {
		logger.Info("email service disabled (RESEND_API_KEY or EMAIL_FROM_ADDRESS not set)")
	}

	// Create API server
	server := api.NewServer(database, store, config.OAuthConfig, emailService, api.BuildInfo{
		Version:   version,
		Commit:    commit,
		BuildTime: buildTime,
	})
	router := server.SetupRoutes()

	// HTTP server configuration
	httpServer := &http.Server{
		Addr:         fmt.Sprintf(":%d", config.Port),
		Handler:      router,
		ReadTimeout:  config.ReadTimeout,  // Configurable via HTTP_READ_TIMEOUT (default: 30s)
		WriteTimeout: config.WriteTimeout, // Configurable via HTTP_WRITE_TIMEOUT (default: 30s)
		IdleTimeout:  60 * time.Second,
	}

	// Start server in goroutine
	go func() {
		logger.Info("starting server", "port", config.Port, "version", version)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logFatal("server failed", "error", err)
		}
	}()

	// Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("shutting down server")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := httpServer.Shutdown(ctx); err != nil {
		logFatal("server forced to shutdown", "error", err)
	}
	server.Close()

	logger.Info("server stopped")
}

type Config struct {
	Port         int
	DatabaseURL  string
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	S3Config     storage.S3Config
	OAuthConfig  *auth.OAuthConfig
	EmailConfig  EmailConfig
}

type EmailConfig struct {
	Enabled          bool
	APIKey           string
	FromAddress      string
	FromName         string
	RateLimitPerHour int
}

func loadConfig() Config {
	port := 8080
	if p := os.Getenv("PORT"); p != "" {
		fmt.Sscanf(p, "%d", &port)
	}

	// HTTP timeout configuration (defaults to 30s)
	readTimeout := 30 * time.Second
	if rt := os.Getenv("HTTP_READ_TIMEOUT"); rt != "" {
		if parsed, err := time.ParseDuration(rt); err == nil {
			readTimeout = parsed
		}
	}

	writeTimeout := 30 * time.Second
	if wt := os.Getenv("HTTP_WRITE_TIMEOUT"); wt != "" {
		if parsed, err := time.ParseDuration(wt); err == nil {
			writeTimeout = parsed
		}
	}

	// Authentication configuration
	// At least one auth method must be enabled: password, GitHub OAuth, Google OAuth, or OIDC
	var oauthConfig auth.OAuthConfig

	// Resolved once here and carried on the auth config: nothing downstream
	// reads these env vars per request.
	oauthConfig.InsecureDevMode = os.Getenv("INSECURE_DEV_MODE") == "true"
	oauthConfig.SessionIdleTimeout = auth.DefaultSessionIdleTimeout
	if raw := os.Getenv("SESSION_IDLE_TIMEOUT"); raw != "" {
		if parsed, err := time.ParseDuration(raw); err != nil || parsed <= 0 {
			logger.Warn("invalid env var, using default",
				"var", "SESSION_IDLE_TIMEOUT", "value", raw, "default", auth.DefaultSessionIdleTimeout, "error", err)
		} else {
			oauthConfig.SessionIdleTimeout = parsed
		}
	}
	// Normalize FRONTEND_URL once so every "<FRONTEND_URL>/path" join (email
	// links, share URLs, login redirects) avoids a "//path". Required; checked
	// below with the other required vars.
	frontendURL := strings.TrimRight(os.Getenv("FRONTEND_URL"), "/")
	oauthConfig.FrontendURL = frontendURL

	// Password authentication (optional)
	oauthConfig.PasswordEnabled = os.Getenv("AUTH_PASSWORD_ENABLED") == "true"
	if oauthConfig.PasswordEnabled {
		logger.Info("password authentication enabled")
	}

	// OAuth → existing-account email auto-linking. Default OFF (cm4f): a
	// first-time OAuth login whose email matches an existing account is NOT
	// auto-linked unless explicitly enabled, preventing account takeover when an
	// attacker controls a matching IdP email.
	oauthConfig.AutoLinkEmail = os.Getenv("OAUTH_AUTO_LINK_EMAIL") == "true"
	if oauthConfig.AutoLinkEmail {
		logger.Info("OAuth email auto-linking enabled (OAUTH_AUTO_LINK_EMAIL=true)")
	}

	// GitHub OAuth (optional)
	githubClientID := os.Getenv("GITHUB_CLIENT_ID")
	githubClientSecret := os.Getenv("GITHUB_CLIENT_SECRET")
	githubRedirectURL := os.Getenv("GITHUB_REDIRECT_URL")
	if githubClientID != "" && githubClientSecret != "" && githubRedirectURL != "" {
		oauthConfig.GitHubEnabled = true
		oauthConfig.GitHubClientID = githubClientID
		oauthConfig.GitHubClientSecret = githubClientSecret
		oauthConfig.GitHubRedirectURL = githubRedirectURL
		logger.Info("GitHub OAuth enabled")
	}

	// Google OAuth (optional)
	googleClientID := os.Getenv("GOOGLE_CLIENT_ID")
	googleClientSecret := os.Getenv("GOOGLE_CLIENT_SECRET")
	googleRedirectURL := os.Getenv("GOOGLE_REDIRECT_URL")
	if googleClientID != "" && googleClientSecret != "" && googleRedirectURL != "" {
		oauthConfig.GoogleEnabled = true
		oauthConfig.GoogleClientID = googleClientID
		oauthConfig.GoogleClientSecret = googleClientSecret
		oauthConfig.GoogleRedirectURL = googleRedirectURL
		logger.Info("Google OAuth enabled")
	}

	// Generic OIDC (optional) — works with Okta, Auth0, Azure AD, Keycloak, etc.
	oidcIssuerURL := os.Getenv("OIDC_ISSUER_URL")
	oidcClientID := os.Getenv("OIDC_CLIENT_ID")
	oidcClientSecret := os.Getenv("OIDC_CLIENT_SECRET")
	oidcRedirectURL := os.Getenv("OIDC_REDIRECT_URL")
	if oidcIssuerURL != "" && oidcClientID != "" && oidcClientSecret != "" && oidcRedirectURL != "" {
		oauthConfig.OIDCEnabled = true
		oauthConfig.OIDCIssuerURL = oidcIssuerURL
		oauthConfig.OIDCClientID = oidcClientID
		oauthConfig.OIDCClientSecret = oidcClientSecret
		oauthConfig.OIDCRedirectURL = oidcRedirectURL
		oauthConfig.OIDCDisplayName = os.Getenv("OIDC_DISPLAY_NAME")
		if oauthConfig.OIDCDisplayName == "" {
			oauthConfig.OIDCDisplayName = "SSO"
		}
		logger.Info("OIDC enabled (discovery deferred)", "issuer", oidcIssuerURL, "display_name", oauthConfig.OIDCDisplayName)
	}

	// Parse allowed email domains (optional, for on-prem deployments)
	if allowedDomainsEnv := os.Getenv("ALLOWED_EMAIL_DOMAINS"); allowedDomainsEnv != "" {
		var domains []string
		for d := range strings.SplitSeq(allowedDomainsEnv, ",") {
			d = strings.ToLower(strings.TrimSpace(d))
			if d != "" {
				domains = append(domains, d)
			}
		}
		// A set value that parses to nothing (e.g. "," or "   ") would
		// otherwise leave the list empty, which consumers treat as "allow all".
		if len(domains) == 0 {
			logFatal("invalid ALLOWED_EMAIL_DOMAINS", "error", "no domains after parsing; unset the variable to allow all domains")
		}
		if err := validation.ValidateDomainList(domains); err != nil {
			logFatal("invalid ALLOWED_EMAIL_DOMAINS", "error", err)
		}
		oauthConfig.AllowedEmailDomains = domains
		logger.Info("email domain restrictions configured", "allowed_domains", domains)
	}

	// Require at least one authentication method
	if !oauthConfig.PasswordEnabled && !oauthConfig.GitHubEnabled && !oauthConfig.GoogleEnabled && !oauthConfig.OIDCEnabled {
		logFatal("no authentication method configured",
			"hint", "set AUTH_PASSWORD_ENABLED=true, or configure GitHub OAuth (GITHUB_CLIENT_ID, GITHUB_CLIENT_SECRET, GITHUB_REDIRECT_URL), or configure Google OAuth, or configure OIDC (OIDC_ISSUER_URL, OIDC_CLIENT_ID, OIDC_CLIENT_SECRET, OIDC_REDIRECT_URL)")
	}

	// Validate required security configuration
	csrfSecretKey := os.Getenv("CSRF_SECRET_KEY")
	if csrfSecretKey == "" {
		logFatal("missing required env var", "var", "CSRF_SECRET_KEY", "hint", "must be at least 32 characters")
	}
	if len(csrfSecretKey) < 32 {
		logFatal("invalid env var", "var", "CSRF_SECRET_KEY", "error", "must be at least 32 characters")
	}
	// Refuse to run with a public default secret outside local eval. The shipped
	// docker-compose.yml / .env.example defaults are fine for `docker compose up`
	// (INSECURE_DEV_MODE=true), but become a serious hole the moment the instance
	// is exposed. See security_guard.go.
	if reason := insecureDefaultReason(oauthConfig.InsecureDevMode, frontendURL, csrfSecretKey, os.Getenv("ADMIN_BOOTSTRAP_PASSWORD")); reason != "" {
		logFatal("refusing to start: insecure default in production mode",
			"error", reason,
			"hint", "set a unique CSRF_SECRET_KEY (openssl rand -base64 32) and ADMIN_BOOTSTRAP_PASSWORD, or set INSECURE_DEV_MODE=true for local evaluation only")
	}
	oauthConfig.CSRFSecretKey = csrfSecretKey

	// CF-483: optional demo identity. When set, the named user is the
	// per-user read-only "demo identity"; anonymous web visitors are
	// auto-impersonated as them. Unset = zero behavior change.
	if demoEmail := strings.TrimSpace(os.Getenv("DEMO_IDENTITY_EMAIL")); demoEmail != "" {
		demoEmail = validation.NormalizeEmail(demoEmail)
		if !validation.IsValidEmail(demoEmail) {
			logFatal("invalid env var", "var", "DEMO_IDENTITY_EMAIL", "error", "must be a valid email address")
		}
		oauthConfig.DemoIdentityEmail = demoEmail
		logger.Info("demo mode enabled", "demo_identity_email", demoEmail)
	}

	// Validate required database configuration
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		logFatal("missing required env var", "var", "DATABASE_URL")
	}

	// Validate required frontend configuration (normalized above; "/" alone
	// trims to empty).
	if frontendURL == "" {
		logFatal("missing required env var", "var", "FRONTEND_URL")
	}
	allowedOrigins := os.Getenv("ALLOWED_ORIGINS")
	if allowedOrigins == "" {
		logFatal("missing required env var", "var", "ALLOWED_ORIGINS", "hint", "comma-separated list of allowed origins")
	}
	// CORS spec forbids wildcard origin with AllowCredentials=true (which we use
	// for cookie-based sessions). Browsers should refuse this combination, but
	// some lenient clients honor it — fail loudly at startup so an operator
	// can't silently expose authenticated endpoints to every origin.
	for o := range strings.SplitSeq(allowedOrigins, ",") {
		if strings.TrimSpace(o) == "*" {
			logFatal("invalid env var", "var", "ALLOWED_ORIGINS", "error", "wildcard '*' is not allowed: AllowCredentials=true requires an explicit origin list")
		}
	}

	// Email configuration (optional)
	resendAPIKey := os.Getenv("RESEND_API_KEY")
	emailFromAddress := os.Getenv("EMAIL_FROM_ADDRESS")
	emailFromName := os.Getenv("EMAIL_FROM_NAME")
	if emailFromName == "" {
		emailFromName = "Confabulous Code"
	}

	emailRateLimitPerHour := 100 // Default: 100 emails per hour per user
	if rateLimit := os.Getenv("EMAIL_RATE_LIMIT_PER_HOUR"); rateLimit != "" {
		fmt.Sscanf(rateLimit, "%d", &emailRateLimitPerHour)
	}

	// Email is enabled only if both API key and from address are set
	emailEnabled := resendAPIKey != "" && emailFromAddress != ""

	return Config{
		Port:         port,
		DatabaseURL:  databaseURL,
		ReadTimeout:  readTimeout,
		WriteTimeout: writeTimeout,
		S3Config:     loadS3Config(),
		OAuthConfig:  &oauthConfig,
		EmailConfig: EmailConfig{
			Enabled:          emailEnabled,
			APIKey:           resendAPIKey,
			FromAddress:      emailFromAddress,
			FromName:         emailFromName,
			RateLimitPerHour: emailRateLimitPerHour,
		},
	}
}

// buildPprofMux constructs the pprof debug mux. Split out from startPprofServer
// so tests can exercise the handlers without binding a real port.
func buildPprofMux() *http.ServeMux {
	mux := http.NewServeMux()

	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	mux.Handle("/debug/pprof/heap", pprof.Handler("heap"))
	mux.Handle("/debug/pprof/goroutine", pprof.Handler("goroutine"))
	mux.Handle("/debug/pprof/allocs", pprof.Handler("allocs"))
	mux.Handle("/debug/pprof/block", pprof.Handler("block"))
	mux.Handle("/debug/pprof/mutex", pprof.Handler("mutex"))
	mux.Handle("/debug/pprof/threadcreate", pprof.Handler("threadcreate"))

	return mux
}

// startPprofServer starts a pprof debug server on localhost:6060.
// This server is only accessible locally (127.0.0.1) and is intended
// for use with `fly proxy 6060:6060` for remote debugging.
//
// Available endpoints:
//   - /debug/pprof/heap      - heap memory profile
//   - /debug/pprof/goroutine - goroutine stack traces
//   - /debug/pprof/allocs    - allocation profile
//   - /debug/pprof/profile   - CPU profile (30s default)
//   - /debug/pprof/trace     - execution trace
func startPprofServer() {
	addr := "127.0.0.1:6060"
	logger.Info("pprof debug server starting", "addr", addr)

	if err := http.ListenAndServe(addr, buildPprofMux()); err != nil {
		logger.Warn("pprof server failed", "error", err)
	}
}
