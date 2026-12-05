package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	csrf "filippo.io/csrf/gorilla"
	"github.com/ConfabulousDev/confab-web/internal/admin"
	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/clientip"
	"github.com/ConfabulousDev/confab-web/internal/db"
	dbuser "github.com/ConfabulousDev/confab-web/internal/db/user"
	"github.com/ConfabulousDev/confab-web/internal/email"
	"github.com/ConfabulousDev/confab-web/internal/httputil"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/pricingsource"
	"github.com/ConfabulousDev/confab-web/internal/ratelimit"
	"github.com/ConfabulousDev/confab-web/internal/storage"
	"github.com/ConfabulousDev/confab-web/internal/updatecheck"
	"github.com/andybalholm/brotli"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
)

// Operation timeout constants
const (
	// DatabaseTimeout is the maximum duration for database operations
	// Prevents slow queries from holding connections indefinitely
	DatabaseTimeout = 5 * time.Second

	// StorageTimeout is the maximum duration for storage operations (uploads/downloads)
	// Longer timeout to accommodate large file transfers (up to 50MB per file)
	StorageTimeout = 30 * time.Second
)

// Request body size limits (t-shirt sizes)
const (
	MaxBodyXS = 2 * 1024         // 2KB - GET/DELETE safety buffer
	MaxBodyS  = 16 * 1024        // 16KB - auth tokens, simple metadata
	MaxBodyM  = 128 * 1024       // 128KB - API keys, shares, session updates
	MaxBodyL  = 2 * 1024 * 1024  // 2MB - batch operations
	MaxBodyXL = 16 * 1024 * 1024 // 16MB - sync chunk uploads
)

// withMaxBody wraps a handler with a request body size limit
func withMaxBody(limit int64, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		h(w, r)
	}
}

// Server holds dependencies for API handlers
type Server struct {
	db                  *db.DB
	storage             *storage.S3Storage
	oauthConfig         *auth.OAuthConfig
	cfg                 Config                     // Startup config (allowed origins, proxy headers, static dir, backend URL, dev mode)
	emailService        *email.RateLimitedService  // Email service for share invitations (may be nil)
	frontendURL         string                     // Base URL for the frontend (for building session URLs)
	supportEmail        string                     // Support contact email address
	sharesEnabled       bool                       // When true, share creation is enabled (ENABLE_SHARE_CREATION=true)
	shareDailyQuota     int                        // Per-user rolling-24h cap on share creation (SHARE_DAILY_QUOTA, default 100; <=0 disables)
	saasFooterEnabled   bool                       // When true, SaaS footer is shown (ENABLE_SAAS_FOOTER=true)
	orgAnalyticsEnabled bool                       // When true, org-wide analytics view is enabled (ENABLE_ORG_ANALYTICS=true)
	smartRecap          analytics.SmartRecapConfig // Loaded once; Enabled is the effective state (flag + key + model)
	globalLimiter       ratelimit.RateLimiter      // Global rate limiter for all requests
	authLimiter         ratelimit.RateLimiter      // Stricter limiter for auth endpoints
	uploadLimiter       ratelimit.RateLimiter      // Stricter limiter for uploads
	validationLimiter   ratelimit.RateLimiter      // Moderate limiter for API key validation
	clientErrorLimiter  ratelimit.RateLimiter      // Limiter for client error reporting
	externalReadLimiter ratelimit.RateLimiter      // Limiter for external API read endpoints
	updateChecker       updateStatusChecker        // Reports whether a newer backend release is available (nil → treated as disabled)
	pricingSource       *pricingsource.Source      // Serves the effective model price table on /api/v1/pricing
	buildInfo           BuildInfo                  // Compile-time build identity served on /api/v1/version
}

// Config is everything NewServer needs from the environment, resolved once at
// startup by cmd/server (the api package reads no env vars). The zero value is
// safe for tests: no smart recap, shares off with no daily cap, no CORS
// origins, HSTS on, the embedded price table with no remote fetch.
type Config struct {
	// OAuth is the shared auth configuration (required; never nil).
	OAuth *auth.OAuthConfig
	// SmartRecap is analytics.LoadSmartRecapConfig's result; Enabled is the
	// effective state (flag + key + model).
	SmartRecap analytics.SmartRecapConfig

	SupportEmail    string // SUPPORT_EMAIL; "" means support@example.com
	SharesEnabled   bool   // ENABLE_SHARE_CREATION
	ShareDailyQuota int    // SHARE_DAILY_QUOTA (DefaultShareDailyQuota when unset); <= 0 disables the cap
	SaaSFooter      bool   // ENABLE_SAAS_FOOTER; also disables the update check and the pricing fetch
	OrgAnalytics    bool   // ENABLE_ORG_ANALYTICS
	// UpdateCheckDisabled (DISABLE_UPDATE_CHECK) suppresses the release check.
	// SaaSFooter suppresses it too, since SaaS users can't self-upgrade.
	UpdateCheckDisabled bool
	// InsecureDevMode (INSECURE_DEV_MODE) disables HSTS and lets the www
	// redirect keep plain http. cmd/server sets it from the same value as
	// OAuth.InsecureDevMode.
	InsecureDevMode bool

	// AllowedOrigins (ALLOWED_ORIGINS, normalized by ParseAllowedOrigins and
	// with "*" rejected at startup) feeds CORS, the CSRF trusted origins and
	// crossOriginGuard.
	AllowedOrigins []string
	// TrustedProxyHeaders (TRUSTED_PROXY_HEADERS, see ParseTrustedProxyHeaders)
	// restricts which proxy headers yield the client IP; nil trusts all.
	TrustedProxyHeaders []string
	StaticFilesDir      string // STATIC_FILES_DIR; "" means API-only mode
	BackendURL          string // BACKEND_URL for device-flow links; "" means http://localhost:8080
	// Pricing configures the /api/v1/pricing source (pricingsource.LoadConfig).
	Pricing pricingsource.Config
}

// NewServer creates a new API server from cfg. build carries the running
// backend build identity (set via -ldflags at release/deploy time, empty in
// dev); its version drives both the /api/v1/version endpoint and the update
// check.
func NewServer(database *db.DB, store *storage.S3Storage, cfg Config, emailService *email.RateLimitedService, build BuildInfo) *Server {
	supportEmail := cfg.SupportEmail
	if supportEmail == "" {
		supportEmail = "support@example.com"
	}
	return &Server{
		db:                  database,
		storage:             store,
		oauthConfig:         cfg.OAuth,
		cfg:                 cfg,
		emailService:        emailService,
		frontendURL:         cfg.OAuth.FrontendURL,
		supportEmail:        supportEmail,
		sharesEnabled:       cfg.SharesEnabled,
		shareDailyQuota:     cfg.ShareDailyQuota,
		saasFooterEnabled:   cfg.SaaSFooter,
		orgAnalyticsEnabled: cfg.OrgAnalytics,
		smartRecap:          cfg.SmartRecap,
		// Global rate limiter: 100 requests per second, burst of 200
		// Generous limit to allow normal usage while preventing DoS.
		// Keyed by client IP, so the bucket cap is sized for the widest fan-out.
		globalLimiter: ratelimit.NewInMemoryRateLimiter(100, 200, 100_000),
		// Auth endpoints: 60 requests per minute = 1 req/sec, burst of 30
		// Reasonable limit to prevent brute force while allowing normal dev usage
		authLimiter: ratelimit.NewInMemoryRateLimiter(1, 30, 5_000),
		// Upload endpoints: 10000 requests per hour = 2.78 req/sec, burst of 2000
		// Keyed by user ID (not IP) to allow backfill of many sessions
		uploadLimiter: ratelimit.NewInMemoryRateLimiter(2.78, 2000, 50_000),
		// Validation endpoint: 30 requests per minute = 0.5 req/sec, burst of 10
		// Moderate limit for CLI validation checks while preventing abuse
		validationLimiter: ratelimit.NewInMemoryRateLimiter(0.5, 10, 5_000),
		// Client error reporting: 0.5 req/sec, burst of 5
		// Low limit for fire-and-forget error reports from frontend
		clientErrorLimiter: ratelimit.NewInMemoryRateLimiter(0.5, 5, 5_000),
		// External API: 30 req/sec, burst of 60 per user
		// Generous read-only limit for machine consumers (agents, CLI, scripts)
		externalReadLimiter: ratelimit.NewInMemoryRateLimiter(30, 60, 20_000),
		updateChecker:       updatecheck.NewChecker(build.Version, cfg.UpdateCheckDisabled || cfg.SaaSFooter),
		// cfg.Pricing comes from pricingsource.LoadConfig, which blanks the URL
		// for SaaS so the canonical instance never fetches from itself.
		pricingSource: pricingsource.New(cfg.Pricing),
		buildInfo:     build,
	}
}

// Close stops the rate limiters' background cleanup goroutines. Call it after
// the HTTP server has shut down. Safe to call more than once.
func (s *Server) Close() {
	for _, l := range []ratelimit.RateLimiter{
		s.globalLimiter, s.authLimiter, s.uploadLimiter,
		s.validationLimiter, s.clientErrorLimiter, s.externalReadLimiter,
	} {
		l.Stop()
	}
}

// ParseAllowedOrigins parses an ALLOWED_ORIGINS value into one list of
// normalized serialized origins ("scheme://host[:port]"), the exact form a
// browser sends in the Origin header. The same list feeds the CORS middleware,
// the CSRF library's TrustedOrigins (which needs the scheme: its gorilla shim
// re-prefixes a schemeless entry with "https://") and crossOriginGuard (h25b).
// Entries that are not origins are skipped with a warning. A "*" entry is
// dropped because the CORS spec forbids a wildcard with AllowCredentials=true
// (which this server uses for cookie auth). cmd/server rejects "*" at startup
// and calls this once; this is defense-in-depth.
func ParseAllowedOrigins(raw string) []string {
	var origins []string
	for entry := range strings.SplitSeq(raw, ",") {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" || trimmed == "*" {
			continue
		}
		origin, ok := normalizeOrigin(trimmed)
		if !ok {
			logger.Warn("ignoring invalid ALLOWED_ORIGINS entry: want scheme://host[:port]", "entry", trimmed)
			continue
		}
		origins = append(origins, origin)
	}
	return origins
}

// normalizeOrigin reduces a URL to its serialized origin as browsers send it:
// lower-cased scheme and host, no path, and no port when it is the scheme's
// default (443 for https, 80 for http). It reports false when raw has no
// scheme or host.
func normalizeOrigin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Hostname() == "" {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]" // IPv6 literal
	}
	return scheme + "://" + host, true
}

// ParseTrustedProxyHeaders parses a TRUSTED_PROXY_HEADERS value into the
// list of proxy header names the client-IP middleware is allowed to honor.
// Returns nil when unset/empty, which clientip.NewMiddleware treats as "trust
// all headers" (the backward-compatible default). Operators behind a single
// known proxy (e.g. Fly.io) should set this to that proxy's header so spoofed
// headers from other sources are ignored.
func ParseTrustedProxyHeaders(raw string) []string {
	return parseCommaSeparated(raw)
}

// SetupRoutes configures HTTP routes
func (s *Server) SetupRoutes() http.Handler {
	r := chi.NewRouter()

	// Middleware - order matters!
	// 1. Recoverer: catch panics first
	r.Use(middleware.Recoverer)
	// 2. ClientIP: extract real client IP early (replaces chi's RealIP)
	//    Sets r.RemoteAddr and stores IP info in context for rate limiter, logger.
	//    TRUSTED_PROXY_HEADERS restricts which proxy headers are honored; unset
	//    means trust all known headers (default).
	r.Use(clientip.NewMiddleware(s.cfg.TrustedProxyHeaders))
	// 3. Rate limiter: reject abusive requests early, before expensive work
	//    Intentionally before RequestID - rejected requests don't need IDs allocated
	r.Use(ratelimit.Middleware(s.globalLimiter))
	// 4. RequestID: assign unique ID for request tracing (used by flyLogger)
	r.Use(middleware.RequestID)
	// 5. Request-scoped logger: adds req_id to all logs within the request
	r.Use(logger.Middleware)
	// 6. Redirects and security headers
	r.Use(wwwRedirectMiddleware(s.cfg.InsecureDevMode))
	r.Use(securityHeadersMiddleware(s.cfg.InsecureDevMode))

	// 7. Compression: Brotli (preferred) + gzip (fallback)
	// Brotli provides 15-25% better compression than gzip for JSON
	// Serves Brotli to modern clients (95%+), gzip to legacy clients
	compressor := middleware.NewCompressor(5) // gzip level 5 (baseline)
	compressor.SetEncoder("br", func(w io.Writer, level int) io.Writer {
		// Brotli level 5: balanced speed/compression, ~85% size reduction vs gzip's ~80%
		return brotli.NewWriterLevel(w, 5)
	})
	r.Use(compressor.Handler)

	// 8. flyLogger: AFTER compressor so it captures uncompressed response bodies
	r.Use(flyLogger)

	// CORS configuration - CRITICAL SECURITY FIX
	// ALLOWED_ORIGINS is parsed and validated once at startup (cmd/server).
	allowedOrigins := s.cfg.AllowedOrigins
	logger.Info("CORS configured", "allowed_origins", allowedOrigins)

	r.Use(cors.Handler(cors.Options{
		// AllowedOrigins: Only requests from these domains are allowed
		AllowedOrigins: allowedOrigins,
		// AllowedMethods: HTTP methods that can be used
		AllowedMethods: []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		// AllowedHeaders: Headers that can be sent by the client
		AllowedHeaders: []string{"Accept", "Authorization", "Content-Type"},
		// ExposedHeaders: Headers that can be accessed by the client
		ExposedHeaders: []string{"Link"},
		// AllowCredentials: Allow cookies and auth headers
		AllowCredentials: true,
		// MaxAge: How long the browser can cache CORS responses (5 minutes)
		MaxAge: 300,
	}))

	// CSRF protection - CRITICAL SECURITY FIX
	// Protects against Cross-Site Request Forgery attacks. Protection is
	// Fetch-Metadata/Origin based: the filippo.io/csrf gorilla shim ignores the
	// auth key, so the CSRF_SECRET_KEY passed here (validated at startup) is
	// only for API compatibility.
	//
	// Only enforce CSRF on session-based routes (not API key routes)
	// This is important because CLI uses API keys, not sessions
	csrfMiddleware := csrf.Protect(
		[]byte(s.oauthConfig.CSRFSecretKey),
		csrf.TrustedOrigins(allowedOrigins), // Trust the frontend origin(s)
		csrf.ErrorHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			log := logger.Ctx(r.Context())
			log.Warn("CSRF validation failed",
				"method", r.Method,
				"path", r.URL.Path,
				"remote_addr", r.RemoteAddr,
				"origin", r.Header.Get("Origin"),
				"referer", r.Header.Get("Referer"),
				"sec_fetch_site", r.Header.Get("Sec-Fetch-Site"),
			)
			respondError(w, http.StatusForbidden, "CSRF validation failed")
		})),
	)

	// Health check (no additional rate limiting needed)
	r.Get("/health", withMaxBody(MaxBodyXS, s.handleHealth))

	// Public help pages
	r.Get("/help/delete-account", withMaxBody(MaxBodyXS, s.handleDeleteAccountHelp))

	// Root endpoint - only serve API info if not serving static frontend
	staticDir := s.cfg.StaticFilesDir
	if staticDir == "" {
		r.Get("/", withMaxBody(MaxBodyXS, s.handleRoot))
	}

	// Auth routes (public) - Apply stricter auth rate limiting
	// Password authentication (if enabled)
	if s.oauthConfig.PasswordEnabled {
		r.Post("/auth/password/login", withMaxBody(MaxBodyS, ratelimit.HandlerFunc(s.authLimiter, auth.HandlePasswordLogin(s.db, s.oauthConfig))))
	}

	// OAuth providers (GitHub, Google, OIDC): login + callback for each enabled one.
	for _, p := range auth.EnabledOAuthProviders(s.oauthConfig) {
		r.Get(p.LoginPath, withMaxBody(MaxBodyXS, ratelimit.HandlerFunc(s.authLimiter, p.Login(s.oauthConfig))))
		r.Get(p.CallbackPath, withMaxBody(MaxBodyXS, ratelimit.HandlerFunc(s.authLimiter, p.Callback(s.oauthConfig, s.db))))
	}

	// Logout (always available)
	r.Get("/auth/logout", withMaxBody(MaxBodyXS, ratelimit.HandlerFunc(s.authLimiter, auth.HandleLogout(s.db, s.oauthConfig))))

	// CLI authorize (requires web session) - Apply auth rate limiting
	// 56mw: these two routes are state-changing and session-cookie-authenticated
	// but sit OUTSIDE the CSRF group below; guard them with the Fetch-Metadata
	// cross-origin check (covers the state-changing GET that the CSRF library
	// skips). Reuses allowedOrigins.
	r.Get("/auth/cli/authorize", withMaxBody(MaxBodyXS, crossOriginGuard(allowedOrigins, ratelimit.HandlerFunc(s.authLimiter, auth.HandleCLIAuthorize(s.db, s.oauthConfig)))))

	// Device code flow (for CLI on headless/remote machines)
	backendURL := s.cfg.BackendURL
	if backendURL == "" {
		backendURL = "http://localhost:8080" // Default for local dev
	}
	r.Post("/auth/device/code", withMaxBody(MaxBodyS, ratelimit.HandlerFunc(s.authLimiter, auth.HandleDeviceCode(s.db, backendURL))))
	r.Post("/auth/device/token", withMaxBody(MaxBodyS, ratelimit.HandlerFunc(s.authLimiter, auth.HandleDeviceToken(s.db, s.oauthConfig.AllowedEmailDomains))))
	r.Get("/auth/device", withMaxBody(MaxBodyXS, auth.HandleDevicePage(s.db, s.oauthConfig)))
	r.Post("/auth/device/verify", withMaxBody(MaxBodyS, crossOriginGuard(allowedOrigins, ratelimit.HandlerFunc(s.authLimiter, auth.HandleDeviceVerify(s.db, s.oauthConfig)))))

	// Admin handlers (shared across API routes)
	adminHandlers := admin.NewHandlers(s.db, s.storage, s.frontendURL, s.oauthConfig.AllowedEmailDomains, s.sharesEnabled)

	// API v1 routes
	r.Route("/api/v1", func(r chi.Router) {
		// Validate Content-Type for POST/PUT/PATCH requests
		r.Use(validateContentType)

		// CF-483 D1: read-only enforcement is chained internally by
		// each auth middleware (see RequireAPIKey/RequireSession/etc.
		// in internal/auth) so it always runs AFTER the user has been
		// resolved. A future contributor adding a write route still
		// can't forget it — the enforcement travels with auth.

		// Public auth config endpoint (no auth required)
		r.Get("/auth/config", withMaxBody(MaxBodyXS, s.handleAuthConfig))

		// Public build-info endpoint (no auth, no external deps): reports what
		// build this server is. "Is there a newer release?" stays in /auth/config.
		r.Get("/version", withMaxBody(MaxBodyXS, s.handleVersion))

		// Public model price table (no auth): the frontend reads it at bootstrap
		// and downstream self-hosted backends pull it from code.confabulous.dev.
		r.Get("/pricing", withMaxBody(MaxBodyXS, s.handlePricing))

		// Public capability probe (no auth, no external deps): advertises optional
		// workflow-file support so a newer CLI can gate uploads on this backend
		// (CF-532). Absent on older backends → CLI treats it as unsupported.
		r.Get("/capabilities", withMaxBody(MaxBodyXS, s.handleCapabilities))

		// Protected routes require API key authentication (for CLI)
		// No CSRF protection for API key routes (CLI doesn't use cookies)
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireAPIKey(s.db, s.oauthConfig.AllowedEmailDomains))

			// API key validation endpoint with rate limiting to prevent abuse
			r.Get("/auth/validate", withMaxBody(MaxBodyXS, ratelimit.HandlerFunc(s.validationLimiter, s.handleValidateAPIKey)))

			// Sync endpoints with user-based rate limiting and zstd decompression
			r.Group(func(r chi.Router) {
				// Rate limit by user ID (not IP) to allow backfill of many sessions
				r.Use(ratelimit.MiddlewareWithKey(s.uploadLimiter, ratelimit.UserKeyFunc(auth.GetUserID)))
				// Decompress zstd-compressed request bodies
				r.Use(decompressMiddleware())

				// Incremental sync endpoints (for daemon-based uploads)
				r.Post("/sync/init", withMaxBody(MaxBodyM, s.handleSyncInit))
				r.Post("/sync/chunk", withMaxBody(MaxBodyXL, s.handleSyncChunk))
				r.Post("/sync/event", withMaxBody(MaxBodyM, s.handleSyncEvent))
			})

			// Session metadata update (by external_id for CLI convenience)
			r.Patch("/sessions/{external_id}/summary", withMaxBody(MaxBodyM, s.handleUpdateSessionSummary))

		})

		// Protected routes for web dashboard (require web session)
		// CSRF protection applied here to prevent forged requests
		r.Group(func(r chi.Router) {
			r.Use(csrfMiddleware)
			r.Use(auth.RequireSession(s.db, s.oauthConfig))

			r.Get("/me", withMaxBody(MaxBodyXS, s.handleGetMe))

			// Trends - aggregated analytics across sessions
			r.Get("/trends", withMaxBody(MaxBodyXS, HandleGetTrends(s.db)))

			// Organization analytics (requires ENABLE_ORG_ANALYTICS=true).
			// WARNING: exposes all users' names, emails, session counts, and costs
			// to any authenticated user. Only enable for trusted-team deployments.
			if s.orgAnalyticsEnabled {
				r.Get("/org/analytics", withMaxBody(MaxBodyXS, HandleGetOrgAnalytics(s.db)))
				r.Get("/org/repos", withMaxBody(MaxBodyXS, HandleGetOrgRepos(s.db)))
			}

			// API key management
			r.Post("/keys", withMaxBody(MaxBodyM, HandleCreateAPIKey(s.db)))
			r.Get("/keys", withMaxBody(MaxBodyXS, HandleListAPIKeys(s.db)))
			r.Delete("/keys/{id}", withMaxBody(MaxBodyXS, HandleDeleteAPIKey(s.db)))

			// Session listing (requires auth)
			r.Get("/sessions", withMaxBody(MaxBodyXS, HandleListSessions(s.db)))
			// Session title update (requires auth + ownership)
			r.Patch("/sessions/{id}/title", withMaxBody(MaxBodyS, HandleUpdateSessionTitle(s.db)))

			// Session deletion
			r.Delete("/sessions/{id}", withMaxBody(MaxBodyXS, HandleDeleteSession(s.db, s.storage)))

			// Session sharing
			// Note: FRONTEND_URL is validated at startup in main.go
			r.Post("/sessions/{id}/share", withMaxBody(MaxBodyM, HandleCreateShare(s.db, s.frontendURL, s.emailService, s.sharesEnabled, s.shareDailyQuota)))
			r.Get("/sessions/{id}/shares", withMaxBody(MaxBodyXS, HandleListShares(s.db)))
			r.Get("/shares", withMaxBody(MaxBodyXS, HandleListAllUserShares(s.db)))
			r.Delete("/shares/{shareID}", withMaxBody(MaxBodyXS, HandleRevokeShare(s.db)))

			// GitHub links - delete (owner-only)
			r.Delete("/sessions/{id}/github-links/{linkID}", withMaxBody(MaxBodyXS, HandleDeleteGitHubLink(s.db)))

			// Smart recap regeneration (owner-only)
			r.Post("/sessions/{id}/analytics/smart-recap/regenerate", withMaxBody(MaxBodyXS, HandleRegenerateSmartRecap(s.db, s.storage, s.smartRecap)))

			// Client error reporting (for frontend observability)
			r.Post("/client-errors", withMaxBody(MaxBodyM, ratelimit.HandlerFunc(s.clientErrorLimiter, HandleReportClientErrors())))

			// Admin API routes (JSON) — inherits CSRF + RequireSession from parent group
			r.Route("/admin", func(r chi.Router) {
				r.Use(admin.Middleware(s.db))

				r.Get("/users", withMaxBody(MaxBodyXS, adminHandlers.HandleListUsersAPI))
				if s.oauthConfig.PasswordEnabled {
					r.Post("/users", withMaxBody(MaxBodyS, adminHandlers.HandleCreateUserAPI))
				}
				r.Post("/users/{id}/deactivate", withMaxBody(MaxBodyXS, adminHandlers.HandleDeactivateUserAPI))
				r.Post("/users/{id}/activate", withMaxBody(MaxBodyXS, adminHandlers.HandleActivateUserAPI))
				r.Post("/users/{id}/grant-admin", withMaxBody(MaxBodyXS, adminHandlers.HandleGrantAdminAPI))
				r.Post("/users/{id}/revoke-admin", withMaxBody(MaxBodyXS, adminHandlers.HandleRevokeAdminAPI))
				r.Delete("/users/{id}", withMaxBody(MaxBodyXS, adminHandlers.HandleDeleteUserAPI))
				r.Get("/system-shares", withMaxBody(MaxBodyXS, adminHandlers.HandleListSystemSharesAPI))
				r.Post("/system-shares", withMaxBody(MaxBodyXS, adminHandlers.HandleCreateSystemShareAPI))

				// Admin settings routes
				r.Route("/settings", func(r chi.Router) {
					r.Get("/smart-recap-prompt", withMaxBody(MaxBodyXS, adminHandlers.HandleGetSmartRecapPrompt))
					r.Get("/smart-recap-prompt/default", withMaxBody(MaxBodyXS, adminHandlers.HandleGetSmartRecapPromptDefault))
					r.Put("/smart-recap-prompt", withMaxBody(MaxBodyL, adminHandlers.HandleSetSmartRecapPrompt))
					r.Delete("/smart-recap-prompt", withMaxBody(MaxBodyXS, adminHandlers.HandleDeleteSmartRecapPrompt))
					r.Get("/smart-recap-prompt/regenerate-count", withMaxBody(MaxBodyXS, adminHandlers.HandleGetSmartRecapRegenerateCount))
					r.Post("/smart-recap-prompt/regenerate-all", withMaxBody(MaxBodyXS, adminHandlers.HandleRegenerateAllSmartRecaps))
				})

				// Admin card invalidations (CF-343): delete session_card_* rows by date range
				// so the precompute worker repopulates them with current logic/pricing.
				r.Post("/cards/invalidate", withMaxBody(MaxBodyS, adminHandlers.HandleInvalidateCards))
				r.Get("/cards/invalidations", withMaxBody(MaxBodyXS, adminHandlers.HandleListCardInvalidations))
				// vd31: serve the canonical card table names so the admin UI's
				// checkboxes can't drift from analytics.AllCardTableNames.
				r.Get("/cards/types", withMaxBody(MaxBodyXS, adminHandlers.HandleGetCardTypes))

				// axk2: model families seen in session data but absent from the
				// active pricing table — surfaces a newly-released unpriced model
				// without grepping the "unknown model for pricing" WARN logs.
				r.Get("/unpriced-models", withMaxBody(MaxBodyXS, adminHandlers.HandleUnpricedModels))

				// c3ts: instance-wide session metadata for the Session Insights tab
				// (provider share over time + one point per session for the size scatter).
				r.Get("/session-insights/provider-share", withMaxBody(MaxBodyXS, adminHandlers.HandleSessionInsightsProviderShare))
				r.Get("/session-insights/points", withMaxBody(MaxBodyXS, adminHandlers.HandleSessionInsightsPoints))

				// 6kbe: sessions the worker quarantined after repeated precompute
				// failures, with per-row and bulk release.
				r.Get("/precompute-failures", withMaxBody(MaxBodyXS, adminHandlers.HandleListPrecomputeFailures))
				r.Post("/precompute-failures/release", withMaxBody(MaxBodyXS, adminHandlers.HandleReleasePrecomputeFailure))
				r.Post("/precompute-failures/release-all", withMaxBody(MaxBodyXS, adminHandlers.HandleReleaseAllPrecomputeFailures))
			})
		})

		// Session lookup by external_id - requires auth (session cookie OR API key)
		// CSRF applied conditionally: enforced for session cookie auth, skipped for API key auth
		r.Group(func(r chi.Router) {
			r.Use(csrfWhenSession(csrfMiddleware))
			r.Use(auth.RequireSessionOrAPIKey(s.db, s.oauthConfig))
			r.Get("/sessions/by-external-id/{external_id}", withMaxBody(MaxBodyXS, HandleLookupSessionByExternalID(s.db)))
			// GitHub links - create (CLI or web)
			r.Post("/sessions/{id}/github-links", withMaxBody(MaxBodyM, HandleCreateGitHubLink(s.db)))
		})

		// Canonical session access (CF-132) - supports optional authentication
		// Works for: owner access, public shares, system shares, recipient shares
		r.Group(func(r chi.Router) {
			r.Use(auth.OptionalAuth(s.db, s.oauthConfig))
			r.Get("/sessions/{id}", withMaxBody(MaxBodyXS, HandleGetSession(s.db)))
			// Canonical shared sync file access endpoint (CF-132)
			// Uses same session access logic as /sessions/{id}
			r.Get("/sessions/{id}/sync/file", withMaxBody(MaxBodyXS, s.handleCanonicalSyncFileRead))
			// Session analytics (computed from JSONL, cached in DB)
			r.Get("/sessions/{id}/analytics", withMaxBody(MaxBodyXS, HandleGetSessionAnalytics(s.db, s.storage, s.smartRecap)))
			// GitHub links - list (viewable by anyone with session access)
			r.Get("/sessions/{id}/github-links", withMaxBody(MaxBodyXS, HandleListGitHubLinks(s.db)))
		})

		// External API routes (API key auth, dedicated rate limiter)
		// For machine consumers: AI agents, CLI, REST clients
		// Uses canonical access model (CF-132) for session access control
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireAPIKey(s.db, s.oauthConfig.AllowedEmailDomains))
			r.Use(ratelimit.MiddlewareWithKey(s.externalReadLimiter, ratelimit.UserKeyFunc(auth.GetUserID)))

			// e6e0: the caller's own sessions for `confab list` (static
			// segment, so chi matches it ahead of /sessions/{id}).
			r.Get("/sessions/owned", withMaxBody(MaxBodyXS, HandleListOwnedSessions(s.db)))
			r.Get("/sessions/{id}/condensed-transcript", withMaxBody(MaxBodyXS, s.handleCondensedTranscript))
			r.Get("/sessions/{id}/files", withMaxBody(MaxBodyXS, s.handleListSessionFiles))
			r.Get("/sessions/{id}/files/download", withMaxBody(MaxBodyXS, s.handleDownloadSessionFile))
		})

	})

	// Redirect /install to canonical GitHub raw URL (backwards compat for old install commands)
	r.Get("/install", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://raw.githubusercontent.com/ConfabulousDev/confab/main/install.sh", http.StatusMovedPermanently)
	})

	// Static file serving (production mode when frontend is bundled with backend)
	if staticDir != "" {
		logger.Info("serving static files", "dir", staticDir)
		// Serve static assets (JS, CSS, images, etc.)
		r.Get("/*", s.serveSPA(staticDir))
	}

	return r
}

// csrfWhenSession applies CSRF protection only when the request uses session cookie auth.
// Requests with an API key (Authorization: Bearer ...) skip CSRF validation since
// the Authorization header cannot be set cross-origin without CORS approval.
// The skip uses auth.BearerToken, the same predicate by which the auth
// middlewares authenticate a request by its API key alone (never the cookie),
// so a CSRF-exempt request can never act with the session's authority.
func csrfWhenSession(csrfHandler func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		withCSRF := csrfHandler(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, bearer := auth.BearerToken(r); bearer {
				next.ServeHTTP(w, r)
				return
			}
			withCSRF.ServeHTTP(w, r)
		})
	}
}

// handleHealth returns server health status
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleDeleteAccountHelp serves a help page explaining how to request account deletion
func (s *Server) handleDeleteAccountHelp(w http.ResponseWriter, r *http.Request) {
	html := fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>Delete Your Account - Confabulous Code</title>
    <style>
        * { box-sizing: border-box; }
        body {
            font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif;
            display: flex;
            justify-content: center;
            align-items: center;
            min-height: 100vh;
            margin: 0;
            padding: 2rem;
            background: #fafafa;
            color: #1a1a1a;
        }
        .container {
            background: #fff;
            padding: 2.5rem;
            border-radius: 6px;
            border: 1px solid #e5e5e5;
            box-shadow: 0 1px 3px rgba(0,0,0,0.08);
            max-width: 600px;
            width: 100%%;
        }
        h1 {
            margin: 0 0 0.5rem 0;
            font-size: 1.5rem;
            font-weight: 600;
            color: #1a1a1a;
        }
        .subtitle {
            color: #666;
            margin: 0 0 2rem 0;
            font-size: 0.875rem;
        }
        h2 {
            font-size: 1rem;
            font-weight: 600;
            margin: 1.5rem 0 0.75rem 0;
            color: #1a1a1a;
        }
        p {
            color: #444;
            line-height: 1.6;
            margin: 0 0 1rem 0;
            font-size: 0.9375rem;
        }
        ul {
            margin: 0 0 1rem 0;
            padding-left: 1.25rem;
            color: #444;
        }
        li {
            margin-bottom: 0.5rem;
            line-height: 1.5;
            font-size: 0.9375rem;
        }
        .email-link {
            color: #007bff;
            text-decoration: none;
            font-weight: 500;
        }
        .email-link:hover {
            text-decoration: underline;
        }
        .warning {
            background: #fff3cd;
            border: 1px solid #ffc107;
            border-radius: 4px;
            padding: 1rem;
            margin: 1.5rem 0;
        }
        .warning p {
            margin: 0;
            color: #856404;
        }
        .back-link {
            display: inline-block;
            margin-top: 1.5rem;
            color: #666;
            text-decoration: none;
            font-size: 0.875rem;
        }
        .back-link:hover {
            color: #333;
        }
    </style>
</head>
<body>
    <div class="container">
        <h1>Delete Your Account</h1>
        <p class="subtitle">Request permanent deletion of your Confabulous Code account</p>

        <h2>How to Request Account Deletion</h2>
        <p>To delete your account and all associated data, please send an email to:</p>
        <p><a href="mailto:%s?subject=Account%%20Deletion%%20Request" class="email-link">%s</a></p>
        <p>Include the email address associated with your Confabulous Code account in your request.</p>

        <h2>What Will Be Deleted</h2>
        <p>When your account is deleted, the following data will be permanently removed:</p>
        <ul>
            <li>Your user account and profile information</li>
            <li>All session transcripts you've uploaded</li>
            <li>All API keys associated with your account</li>
            <li>All session shares you've created</li>
            <li>Any web sessions (you'll be logged out everywhere)</li>
        </ul>

        <div class="warning">
            <p><strong>Warning:</strong> Account deletion is permanent and cannot be undone. Make sure to download any session transcripts you want to keep before requesting deletion.</p>
        </div>

        <h2>Processing Time</h2>
        <p>We typically process account deletion requests within 7 business days. You'll receive a confirmation email once your account has been deleted.</p>

        <a href="/" class="back-link">&larr; Back to Confabulous Code</a>
    </div>
</body>
</html>`, s.supportEmail, s.supportEmail)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(html))
}

// handleValidateAPIKey validates the API key and returns user info
func (s *Server) handleValidateAPIKey(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get authenticated user ID (already validated by auth.RequireAPIKey)
	userID, ok := auth.GetUserID(ctx)
	if !ok {
		respondError(w, http.StatusUnauthorized, "User not authenticated")
		return
	}

	// Get user details
	userStore := &dbuser.Store{DB: s.db}
	user, err := userStore.GetUserByID(ctx, userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to get user details")
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"valid":   true,
		"user_id": user.ID,
		"email":   user.Email,
		"name":    user.Name,
	})
}

// handleRoot returns API info
func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, map[string]string{
		"service": "confab-backend",
		"version": "v1",
	})
}

// serveSPA serves the static frontend files with SPA fallback
func (s *Server) serveSPA(staticDir string) http.HandlerFunc {
	fileServer := http.FileServer(http.Dir(staticDir))
	// Clean staticDir once during initialization for security check
	cleanStaticDir := filepath.Clean(staticDir)

	// Pre-process index.html at startup: make the link-preview image URL
	// absolute and inject the demo identity meta tag before </head> if
	// enabled. Done once at boot so per-request serving is just a Write.
	indexPath := filepath.Join(cleanStaticDir, "index.html")
	var processedIndex []byte
	if raw, err := os.ReadFile(indexPath); err == nil {
		processed := string(raw)
		// og:image / twitter:image must be absolute for link-preview crawlers;
		// index.html ships the relative path, so prefix it with FRONTEND_URL.
		// FRONTEND_URL arrives without a trailing slash (loadConfig normalizes it).
		if s.frontendURL != "" {
			processed = strings.ReplaceAll(processed, `content="/og-image.png"`, `content="`+html.EscapeString(s.frontendURL)+`/og-image.png"`)
		}
		// CF-483: RenderDemoIdentityMetaTag returns "" when DemoIdentityEmail
		// is unset, so this is a no-op in non-demo deployments. A meta tag,
		// not an inline script: the CSP is script-src 'self' (vnh4).
		if demoMeta := auth.RenderDemoIdentityMetaTag(s.oauthConfig.DemoIdentityEmail); demoMeta != "" {
			processed = strings.Replace(processed, "</head>", "    "+demoMeta+"\n  </head>", 1)
		}
		processedIndex = []byte(processed)
	}

	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		if processedIndex != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(processedIndex)
		} else {
			http.ServeFile(w, r, indexPath)
		}
	}

	return func(w http.ResponseWriter, r *http.Request) {
		// Clean the requested path to prevent path traversal attacks
		// This resolves .. sequences and removes redundant separators
		requestPath := filepath.Clean(r.URL.Path)

		// Join with staticDir to get the full path
		fullPath := filepath.Join(cleanStaticDir, requestPath)

		// CRITICAL SECURITY CHECK: Ensure resolved path is still under staticDir
		// This prevents path traversal attacks like /../../../etc/passwd
		if !strings.HasPrefix(fullPath, cleanStaticDir) {
			// Path escapes static directory, serve index.html instead
			serveIndex(w, r)
			return
		}

		// Check if file exists
		if _, err := os.Stat(fullPath); os.IsNotExist(err) {
			// File doesn't exist, serve index.html for SPA routing
			serveIndex(w, r)
			return
		}

		// Set cache headers based on file type
		// Vite adds content hashes to asset filenames, so they can be cached forever
		// index.html must never be cached so browsers get fresh asset references
		if strings.HasPrefix(requestPath, "/assets/") {
			// Hashed assets - cache for 1 year (immutable)
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else if requestPath == "/" || requestPath == "/index.html" {
			// Always serve processed index.html (may have the demo hook injected)
			serveIndex(w, r)
			return
		} else if requestPath == "/theme-init.js" {
			// The theme bootstrap must stay a classic blocking script, so Vite
			// can't fingerprint it into /assets/. Revalidate on every load so a
			// change ships immediately.
			w.Header().Set("Cache-Control", "no-cache")
		}

		// File exists, serve it
		fileServer.ServeHTTP(w, r)
	}
}

// respondJSON writes a JSON response
func respondJSON(w http.ResponseWriter, status int, data any) {
	httputil.RespondJSON(w, status, data)
}

// respondError writes an error JSON response
func respondError(w http.ResponseWriter, status int, message string) {
	httputil.RespondError(w, status, message)
}

// respondStorageError returns an appropriate error response based on the storage error type
func respondStorageError(w http.ResponseWriter, err error, defaultMsg string) {
	if errors.Is(err, storage.ErrObjectNotFound) {
		respondError(w, http.StatusNotFound, "File not found in storage")
		return
	}
	if errors.Is(err, storage.ErrAccessDenied) {
		respondError(w, http.StatusForbidden, "Storage access denied")
		return
	}
	if errors.Is(err, storage.ErrNetworkError) {
		respondError(w, http.StatusServiceUnavailable, "Storage temporarily unavailable")
		return
	}
	// Generic error
	respondError(w, http.StatusInternalServerError, defaultMsg)
}

// respondOwnershipError writes the response for the two sentinels an owner-only
// session lookup returns (db.ErrSessionNotFound → 404, db.ErrForbidden → 403)
// and reports whether it wrote one. Any other error is left to the caller,
// which logs it and picks its own 500 message.
func respondOwnershipError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, db.ErrSessionNotFound):
		respondError(w, http.StatusNotFound, "Session not found")
	case errors.Is(err, db.ErrForbidden):
		respondError(w, http.StatusForbidden, "Access denied")
	default:
		return false
	}
	return true
}

// requireUserID extracts the authenticated user ID from the request context.
// If the user is not authenticated, it writes a 401 response and returns false.
func requireUserID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	userID, ok := auth.GetUserID(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Unauthorized")
	}
	return userID, ok
}

// sessionIDParam returns the {id} URL param of a /sessions/{id}/... route.
// An empty value gets a 400 "Invalid session ID" and false. The format is not
// checked: a malformed id reaches the store and becomes a 404, as before.
func sessionIDParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	sessionID := chi.URLParam(r, "id")
	if sessionID == "" {
		respondError(w, http.StatusBadRequest, "Invalid session ID")
		return "", false
	}
	return sessionID, true
}

// decodeJSON decodes the request body into v. On any decode error it writes
// a 400 "Invalid request body" and returns false.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return false
	}
	return true
}

// contentSecurityPolicy is sent on every response, in static-files and
// API-only mode alike. There is no inline script anywhere (vnh4): the theme
// bootstrap is /theme-init.js and the demo identity is a <meta> tag, so
// script-src is 'self' only. style-src still allows inline styles (the
// server-rendered OAuth/device/account-deletion pages use them).
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'"

// securityHeadersMiddleware creates middleware that adds appropriate security headers
func securityHeadersMiddleware(insecureDevMode bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Content-Security-Policy: Prevents XSS attacks
			w.Header().Set("Content-Security-Policy", contentSecurityPolicy)

			// X-Frame-Options: Prevents clickjacking attacks
			// DENY: Page cannot be embedded in any iframe
			w.Header().Set("X-Frame-Options", "DENY")

			// X-Content-Type-Options: Prevents MIME sniffing attacks
			// nosniff: Browser must respect Content-Type header, not try to guess
			w.Header().Set("X-Content-Type-Options", "nosniff")

			// Strict-Transport-Security (HSTS): Forces HTTPS
			// max-age=31536000: Remember for 1 year
			// includeSubDomains: Apply to all subdomains
			// Only set in production (when cookies are secure)
			if !insecureDevMode {
				w.Header().Set("Strict-Transport-Security",
					"max-age=31536000; includeSubDomains")
			}

			// Referrer-Policy: Controls referrer information leakage
			// strict-origin-when-cross-origin: Send full URL for same-origin, only origin for cross-origin
			w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")

			// X-Permitted-Cross-Domain-Policies: Restricts Flash/PDF cross-domain access
			w.Header().Set("X-Permitted-Cross-Domain-Policies", "none")

			next.ServeHTTP(w, r)
		})
	}
}

// wwwRedirectMiddleware redirects www subdomain requests to the apex domain
func wwwRedirectMiddleware(insecureDevMode bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host := r.Host
			// Strip port if present for comparison
			if colonIdx := strings.LastIndex(host, ":"); colonIdx != -1 {
				host = host[:colonIdx]
			}

			if after, ok := strings.CutPrefix(host, "www."); ok {
				// Build redirect URL with apex domain
				newHost := after
				// Preserve port if original request had one
				if colonIdx := strings.LastIndex(r.Host, ":"); colonIdx != -1 {
					newHost += r.Host[colonIdx:]
				}

				scheme := "https"
				if r.TLS == nil && insecureDevMode {
					scheme = "http"
				}

				newURL := scheme + "://" + newHost + r.URL.RequestURI()
				http.Redirect(w, r, newURL, http.StatusMovedPermanently)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
