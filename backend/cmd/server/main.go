package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/admin"
	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/api"
	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/email"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/pricingsource"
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
	config := loadConfig(os.LookupEnv)

	if config.OAuthConfig.InsecureDevMode {
		logger.Warn("INSECURE_DEV_MODE=true: session/CSRF cookies will not require HTTPS and HSTS is disabled — do NOT use in production")
	}

	// Validate SUPER_ADMIN_EMAILS once at startup and cache the normalized set so
	// a typo is surfaced loudly (a malformed entry silently fails to match
	// otherwise) and the admin check avoids re-parsing on every request (g0bq).
	superAdmins, superAdminWarnings := admin.ParseSuperAdminEmails(config.SuperAdminEmails)
	for _, w := range superAdminWarnings {
		logger.Warn(w)
	}
	admin.SetSuperAdmins(superAdmins)
	logger.Info("super-admins configured", "count", len(superAdmins), "emails", admin.SuperAdminEmails())

	// Initialize database connection with retry (handles DB not yet ready in containers)
	// Note: Migrations are run separately via CLI before starting the server
	// See: migrate -database "$DATABASE_URL" -path internal/db/migrations up
	dbCtx, dbCancel := context.WithTimeout(context.Background(), 5*time.Minute)
	database, err := db.ConnectWithRetry(dbCtx, config.DatabaseURL, config.DB)
	dbCancel()
	if err != nil {
		logFatal("failed to connect to database after retries", "error", err)
	}
	defer database.Close()

	// Enable share-all-sessions mode for on-prem deployments
	if config.ShareAllSessions {
		database.ShareAllSessions = true
		logger.Info("share-all-sessions mode enabled: all sessions visible to authenticated users")
	}

	if config.API.SharesEnabled {
		logger.Info("share creation enabled: ENABLE_SHARE_CREATION=true")
	}
	if config.API.SaaSFooter {
		logger.Info("SaaS footer enabled: ENABLE_SAAS_FOOTER=true")
	}

	// Bootstrap admin user if password auth is enabled and no users exist
	if config.OAuthConfig.PasswordEnabled {
		ctx := context.Background()
		if err := auth.BootstrapAdmin(ctx, database, config.OAuthConfig.AllowedEmailDomains,
			config.AdminBootstrapEmail, config.AdminBootstrapPassword); err != nil {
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
	server := api.NewServer(database, store, config.API, emailService, api.BuildInfo{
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

// Config is the server configuration, read once from the environment by
// loadConfig and handed to every package as typed values.
type Config struct {
	Port         int
	DatabaseURL  string
	DB           db.Options
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	S3Config     storage.S3Config
	OAuthConfig  *auth.OAuthConfig
	EmailConfig  EmailConfig
	// API is api.NewServer's config; API.OAuth is OAuthConfig.
	API api.Config
	// SuperAdminEmails is the raw SUPER_ADMIN_EMAILS list; main validates and
	// caches it via admin.SetSuperAdmins.
	SuperAdminEmails string
	// ShareAllSessions (SHARE_ALL_SESSIONS_TO_AUTHENTICATED) makes every session
	// visible to every authenticated user (on-prem).
	ShareAllSessions bool
	// AdminBootstrapEmail/Password seed the first user when password auth is
	// on and no users exist (auth.BootstrapAdmin).
	AdminBootstrapEmail    string
	AdminBootstrapPassword string
}

type EmailConfig struct {
	Enabled          bool
	APIKey           string
	FromAddress      string
	FromName         string
	RateLimitPerHour int
}

// lookupFunc reads one env var: os.LookupEnv in production, a map in tests.
// cmd/server is the only place that reads the environment; packages under
// internal/ take typed config (caxj, enforced by internal/envguard_test.go).
type lookupFunc func(string) (string, bool)

// get returns key's value, or "" when unset.
func (l lookupFunc) get(key string) string {
	v, _ := l(key)
	return v
}

// loadDBOptions resolves the connection-pool options shared by the server and
// the worker. An unset or unparseable DB_CONN_MAX_IDLE_TIME leaves the pool
// default (idle connections are never closed).
func loadDBOptions(lookup lookupFunc) db.Options {
	var opts db.Options
	if v := lookup.get("DB_CONN_MAX_IDLE_TIME"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			opts.ConnMaxIdleTime = d
		}
	}
	return opts
}

// loadConfig reads the server configuration through lookup.
func loadConfig(lookup lookupFunc) Config {
	port := 8080
	if p := lookup.get("PORT"); p != "" {
		fmt.Sscanf(p, "%d", &port)
	}

	// HTTP timeout configuration (defaults to 30s)
	readTimeout := 30 * time.Second
	if rt := lookup.get("HTTP_READ_TIMEOUT"); rt != "" {
		if parsed, err := time.ParseDuration(rt); err == nil {
			readTimeout = parsed
		}
	}

	writeTimeout := 30 * time.Second
	if wt := lookup.get("HTTP_WRITE_TIMEOUT"); wt != "" {
		if parsed, err := time.ParseDuration(wt); err == nil {
			writeTimeout = parsed
		}
	}

	// Authentication configuration
	// At least one auth method must be enabled: password, GitHub OAuth, Google OAuth, or OIDC
	var oauthConfig auth.OAuthConfig

	// Resolved once here and carried on the auth config: nothing downstream
	// reads these env vars per request.
	oauthConfig.InsecureDevMode = lookup.get("INSECURE_DEV_MODE") == "true"
	oauthConfig.SessionIdleTimeout = auth.DefaultSessionIdleTimeout
	if raw := lookup.get("SESSION_IDLE_TIMEOUT"); raw != "" {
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
	frontendURL := strings.TrimRight(lookup.get("FRONTEND_URL"), "/")
	oauthConfig.FrontendURL = frontendURL

	// Password authentication (optional)
	oauthConfig.PasswordEnabled = lookup.get("AUTH_PASSWORD_ENABLED") == "true"
	if oauthConfig.PasswordEnabled {
		logger.Info("password authentication enabled")
	}

	// OAuth → existing-account email auto-linking. Default OFF (cm4f): a
	// first-time OAuth login whose email matches an existing account is NOT
	// auto-linked unless explicitly enabled, preventing account takeover when an
	// attacker controls a matching IdP email.
	oauthConfig.AutoLinkEmail = lookup.get("OAUTH_AUTO_LINK_EMAIL") == "true"
	if oauthConfig.AutoLinkEmail {
		logger.Info("OAuth email auto-linking enabled (OAUTH_AUTO_LINK_EMAIL=true)")
	}

	// GitHub OAuth (optional)
	githubClientID := lookup.get("GITHUB_CLIENT_ID")
	githubClientSecret := lookup.get("GITHUB_CLIENT_SECRET")
	githubRedirectURL := lookup.get("GITHUB_REDIRECT_URL")
	if githubClientID != "" && githubClientSecret != "" && githubRedirectURL != "" {
		oauthConfig.GitHubEnabled = true
		oauthConfig.GitHubClientID = githubClientID
		oauthConfig.GitHubClientSecret = githubClientSecret
		oauthConfig.GitHubRedirectURL = githubRedirectURL
		logger.Info("GitHub OAuth enabled")
	}

	// Google OAuth (optional)
	googleClientID := lookup.get("GOOGLE_CLIENT_ID")
	googleClientSecret := lookup.get("GOOGLE_CLIENT_SECRET")
	googleRedirectURL := lookup.get("GOOGLE_REDIRECT_URL")
	if googleClientID != "" && googleClientSecret != "" && googleRedirectURL != "" {
		oauthConfig.GoogleEnabled = true
		oauthConfig.GoogleClientID = googleClientID
		oauthConfig.GoogleClientSecret = googleClientSecret
		oauthConfig.GoogleRedirectURL = googleRedirectURL
		logger.Info("Google OAuth enabled")
	}

	// Generic OIDC (optional) — works with Okta, Auth0, Azure AD, Keycloak, etc.
	oidcIssuerURL := lookup.get("OIDC_ISSUER_URL")
	oidcClientID := lookup.get("OIDC_CLIENT_ID")
	oidcClientSecret := lookup.get("OIDC_CLIENT_SECRET")
	oidcRedirectURL := lookup.get("OIDC_REDIRECT_URL")
	if oidcIssuerURL != "" && oidcClientID != "" && oidcClientSecret != "" && oidcRedirectURL != "" {
		oauthConfig.OIDCEnabled = true
		oauthConfig.OIDCIssuerURL = oidcIssuerURL
		oauthConfig.OIDCClientID = oidcClientID
		oauthConfig.OIDCClientSecret = oidcClientSecret
		oauthConfig.OIDCRedirectURL = oidcRedirectURL
		oauthConfig.OIDCDisplayName = lookup.get("OIDC_DISPLAY_NAME")
		if oauthConfig.OIDCDisplayName == "" {
			oauthConfig.OIDCDisplayName = "SSO"
		}
		logger.Info("OIDC enabled (discovery deferred)", "issuer", oidcIssuerURL, "display_name", oauthConfig.OIDCDisplayName)
	}

	// Parse allowed email domains (optional, for on-prem deployments)
	if allowedDomainsEnv := lookup.get("ALLOWED_EMAIL_DOMAINS"); allowedDomainsEnv != "" {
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

	// MAX_USERS: nil keeps auth.DefaultMaxUsers; 0 blocks new registrations.
	if raw := lookup.get("MAX_USERS"); raw != "" {
		if n, err := strconv.Atoi(raw); err != nil {
			logger.Warn("invalid env var, using default",
				"var", "MAX_USERS", "value", raw, "default", auth.DefaultMaxUsers, "error", err)
		} else {
			oauthConfig.MaxUsers = &n
		}
	}

	// Validate required security configuration
	csrfSecretKey := lookup.get("CSRF_SECRET_KEY")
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
	adminBootstrapPassword := lookup.get("ADMIN_BOOTSTRAP_PASSWORD")
	if reason := insecureDefaultReason(oauthConfig.InsecureDevMode, frontendURL, csrfSecretKey, adminBootstrapPassword); reason != "" {
		logFatal("refusing to start: insecure default in production mode",
			"error", reason,
			"hint", "set a unique CSRF_SECRET_KEY (openssl rand -base64 32) and ADMIN_BOOTSTRAP_PASSWORD, or set INSECURE_DEV_MODE=true for local evaluation only")
	}
	oauthConfig.CSRFSecretKey = csrfSecretKey

	// CF-483: optional demo identity. When set, the named user is the
	// per-user read-only "demo identity"; anonymous web visitors are
	// auto-impersonated as them. Unset = zero behavior change.
	if demoEmail := strings.TrimSpace(lookup.get("DEMO_IDENTITY_EMAIL")); demoEmail != "" {
		demoEmail = validation.NormalizeEmail(demoEmail)
		if !validation.IsValidEmail(demoEmail) {
			logFatal("invalid env var", "var", "DEMO_IDENTITY_EMAIL", "error", "must be a valid email address")
		}
		oauthConfig.DemoIdentityEmail = demoEmail
		logger.Info("demo mode enabled", "demo_identity_email", demoEmail)
	}

	// Validate required database configuration
	databaseURL := lookup.get("DATABASE_URL")
	if databaseURL == "" {
		logFatal("missing required env var", "var", "DATABASE_URL")
	}

	// Validate required frontend configuration (normalized above; "/" alone
	// trims to empty).
	if frontendURL == "" {
		logFatal("missing required env var", "var", "FRONTEND_URL")
	}
	rawAllowedOrigins := lookup.get("ALLOWED_ORIGINS")
	if rawAllowedOrigins == "" {
		logFatal("missing required env var", "var", "ALLOWED_ORIGINS", "hint", "comma-separated list of allowed origins")
	}
	// CORS spec forbids wildcard origin with AllowCredentials=true (which we use
	// for cookie-based sessions). Browsers should refuse this combination, but
	// some lenient clients honor it — fail loudly at startup so an operator
	// can't silently expose authenticated endpoints to every origin.
	for o := range strings.SplitSeq(rawAllowedOrigins, ",") {
		if strings.TrimSpace(o) == "*" {
			logFatal("invalid env var", "var", "ALLOWED_ORIGINS", "error", "wildcard '*' is not allowed: AllowCredentials=true requires an explicit origin list")
		}
	}

	// Parse once into normalized origins for CORS, CSRF and crossOriginGuard.
	allowedOrigins := api.ParseAllowedOrigins(rawAllowedOrigins)

	smartRecap, err := analytics.LoadSmartRecapConfig(lookup.get)
	if err != nil {
		logFatal("invalid smart recap configuration", "error", err)
	}

	// SHARE_DAILY_QUOTA: 0 disables the cap; a negative or non-numeric value
	// fails startup so a typo can't silently disable the guard.
	shareDailyQuota := api.DefaultShareDailyQuota
	if raw := lookup.get("SHARE_DAILY_QUOTA"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			logFatal("invalid env var", "var", "SHARE_DAILY_QUOTA", "value", raw, "error", "must be an integer >= 0")
		}
		shareDailyQuota = n
	}

	saasFooter := lookup.get("ENABLE_SAAS_FOOTER") == "true"

	// Email configuration (optional)
	resendAPIKey := lookup.get("RESEND_API_KEY")
	emailFromAddress := lookup.get("EMAIL_FROM_ADDRESS")
	emailFromName := lookup.get("EMAIL_FROM_NAME")
	if emailFromName == "" {
		emailFromName = "Confabulous Code"
	}

	emailRateLimitPerHour := 100 // Default: 100 emails per hour per user
	if rateLimit := lookup.get("EMAIL_RATE_LIMIT_PER_HOUR"); rateLimit != "" {
		fmt.Sscanf(rateLimit, "%d", &emailRateLimitPerHour)
	}

	// Email is enabled only if both API key and from address are set
	emailEnabled := resendAPIKey != "" && emailFromAddress != ""

	return Config{
		Port:         port,
		DatabaseURL:  databaseURL,
		DB:           loadDBOptions(lookup),
		ReadTimeout:  readTimeout,
		WriteTimeout: writeTimeout,
		S3Config:     loadS3Config(lookup),
		OAuthConfig:  &oauthConfig,
		API: api.Config{
			OAuth:               &oauthConfig,
			SmartRecap:          smartRecap,
			SupportEmail:        lookup.get("SUPPORT_EMAIL"),
			SharesEnabled:       lookup.get("ENABLE_SHARE_CREATION") == "true",
			ShareDailyQuota:     shareDailyQuota,
			SaaSFooter:          saasFooter,
			OrgAnalytics:        lookup.get("ENABLE_ORG_ANALYTICS") == "true",
			UpdateCheckDisabled: lookup.get("DISABLE_UPDATE_CHECK") == "true",
			InsecureDevMode:     oauthConfig.InsecureDevMode,
			AllowedOrigins:      allowedOrigins,
			TrustedProxyHeaders: api.ParseTrustedProxyHeaders(lookup.get("TRUSTED_PROXY_HEADERS")),
			StaticFilesDir:      lookup.get("STATIC_FILES_DIR"),
			BackendURL:          lookup.get("BACKEND_URL"),
			// SaaS serves its embedded table; self-host fetches updates.
			Pricing: pricingsource.LoadConfig(lookup, saasFooter),
		},
		SuperAdminEmails:       lookup.get("SUPER_ADMIN_EMAILS"),
		ShareAllSessions:       lookup.get("SHARE_ALL_SESSIONS_TO_AUTHENTICATED") == "true",
		AdminBootstrapEmail:    lookup.get("ADMIN_BOOTSTRAP_EMAIL"),
		AdminBootstrapPassword: adminBootstrapPassword,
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
