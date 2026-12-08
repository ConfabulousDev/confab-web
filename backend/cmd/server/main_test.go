package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/api"
	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/logger"
)

func TestLoadConfig_DefaultsWhenOnlyRequiredEnvSet(t *testing.T) {
	env := testEnv{}
	env.setRequired()

	cfg := loadConfig(env.lookup)

	if cfg.Port != 8080 {
		t.Errorf("Port: want 8080, got %d", cfg.Port)
	}
	if cfg.ReadTimeout != 30*time.Second {
		t.Errorf("ReadTimeout: want 30s, got %s", cfg.ReadTimeout)
	}
	if cfg.WriteTimeout != 30*time.Second {
		t.Errorf("WriteTimeout: want 30s, got %s", cfg.WriteTimeout)
	}
	if cfg.DatabaseURL != "postgres://test" {
		t.Errorf("DatabaseURL: want postgres://test, got %q", cfg.DatabaseURL)
	}
	if !cfg.OAuthConfig.PasswordEnabled {
		t.Error("PasswordEnabled: want true")
	}
	if cfg.OAuthConfig.GitHubEnabled || cfg.OAuthConfig.GoogleEnabled || cfg.OAuthConfig.OIDCEnabled {
		t.Errorf("only password should be enabled; oauth=%+v", cfg.OAuthConfig)
	}
	if cfg.EmailConfig.Enabled {
		t.Error("EmailConfig.Enabled: want false")
	}
	if cfg.EmailConfig.FromName != "Confabulous Code" {
		t.Errorf("EmailConfig.FromName default: want Confabulous Code, got %q", cfg.EmailConfig.FromName)
	}
	if cfg.EmailConfig.RateLimitPerHour != 100 {
		t.Errorf("EmailConfig.RateLimitPerHour default: want 100, got %d", cfg.EmailConfig.RateLimitPerHour)
	}
}

func TestLoadConfig_ParsesCustomPortAndTimeouts(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("PORT", "9090")
	env.Setenv("HTTP_READ_TIMEOUT", "15s")
	env.Setenv("HTTP_WRITE_TIMEOUT", "45s")

	cfg := loadConfig(env.lookup)

	if cfg.Port != 9090 {
		t.Errorf("Port: want 9090, got %d", cfg.Port)
	}
	if cfg.ReadTimeout != 15*time.Second {
		t.Errorf("ReadTimeout: want 15s, got %s", cfg.ReadTimeout)
	}
	if cfg.WriteTimeout != 45*time.Second {
		t.Errorf("WriteTimeout: want 45s, got %s", cfg.WriteTimeout)
	}
}

func TestLoadConfig_EnablesGitHubOAuthWhenAllEnvSet(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("GITHUB_CLIENT_ID", "gh-client")
	env.Setenv("GITHUB_CLIENT_SECRET", "gh-secret")
	env.Setenv("GITHUB_REDIRECT_URL", "http://localhost/gh/cb")

	cfg := loadConfig(env.lookup)

	if !cfg.OAuthConfig.GitHubEnabled {
		t.Fatal("GitHubEnabled: want true")
	}
	if cfg.OAuthConfig.GitHubClientID != "gh-client" {
		t.Errorf("GitHubClientID: want gh-client, got %q", cfg.OAuthConfig.GitHubClientID)
	}
	if cfg.OAuthConfig.GitHubClientSecret != "gh-secret" {
		t.Errorf("GitHubClientSecret: want gh-secret, got %q", cfg.OAuthConfig.GitHubClientSecret)
	}
	if cfg.OAuthConfig.GitHubRedirectURL != "http://localhost/gh/cb" {
		t.Errorf("GitHubRedirectURL: got %q", cfg.OAuthConfig.GitHubRedirectURL)
	}
}

func TestLoadConfig_EnablesGoogleOAuthWhenAllEnvSet(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("GOOGLE_CLIENT_ID", "g-client")
	env.Setenv("GOOGLE_CLIENT_SECRET", "g-secret")
	env.Setenv("GOOGLE_REDIRECT_URL", "http://localhost/google/cb")

	cfg := loadConfig(env.lookup)

	if !cfg.OAuthConfig.GoogleEnabled {
		t.Fatal("GoogleEnabled: want true")
	}
	if cfg.OAuthConfig.GoogleClientID != "g-client" ||
		cfg.OAuthConfig.GoogleClientSecret != "g-secret" ||
		cfg.OAuthConfig.GoogleRedirectURL != "http://localhost/google/cb" {
		t.Errorf("Google fields not populated correctly: %+v", cfg.OAuthConfig)
	}
}

func TestLoadConfig_EnablesOIDCWhenAllEnvSet(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("OIDC_ISSUER_URL", "https://issuer.example.com")
	env.Setenv("OIDC_CLIENT_ID", "oidc-client")
	env.Setenv("OIDC_CLIENT_SECRET", "oidc-secret")
	env.Setenv("OIDC_REDIRECT_URL", "http://localhost/oidc/cb")

	cfg := loadConfig(env.lookup)

	if !cfg.OAuthConfig.OIDCEnabled {
		t.Fatal("OIDCEnabled: want true")
	}
	// The "SSO" default lives only in auth.EnabledOAuthProviders.
	providers := auth.EnabledOAuthProviders(cfg.OAuthConfig)
	if len(providers) != 1 || providers[0].DisplayName != "SSO" {
		t.Errorf("OIDC provider display name default: want one entry named SSO, got %+v", providers)
	}
}

func TestLoadConfig_PreservesCustomOIDCDisplayName(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("OIDC_ISSUER_URL", "https://issuer.example.com")
	env.Setenv("OIDC_CLIENT_ID", "oidc-client")
	env.Setenv("OIDC_CLIENT_SECRET", "oidc-secret")
	env.Setenv("OIDC_REDIRECT_URL", "http://localhost/oidc/cb")
	env.Setenv("OIDC_DISPLAY_NAME", "Okta")

	cfg := loadConfig(env.lookup)

	if cfg.OAuthConfig.OIDCDisplayName != "Okta" {
		t.Errorf("OIDCDisplayName: want Okta, got %q", cfg.OAuthConfig.OIDCDisplayName)
	}
}

func TestLoadConfig_ParsesAllowedEmailDomainsWithWhitespaceAndCase(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("ALLOWED_EMAIL_DOMAINS", "  Example.com , ACME.co.uk ,, foo.IO ")

	cfg := loadConfig(env.lookup)

	want := []string{"example.com", "acme.co.uk", "foo.io"}
	if !reflect.DeepEqual(cfg.OAuthConfig.AllowedEmailDomains, want) {
		t.Errorf("AllowedEmailDomains: want %v, got %v", want, cfg.OAuthConfig.AllowedEmailDomains)
	}
}

func TestLoadConfig_EnablesEmailWhenAPIKeyAndFromAddressSet(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("RESEND_API_KEY", "re_test_key")
	env.Setenv("EMAIL_FROM_ADDRESS", "noreply@example.com")
	env.Setenv("EMAIL_FROM_NAME", "Custom Sender")

	cfg := loadConfig(env.lookup)

	if !cfg.EmailConfig.Enabled {
		t.Fatal("EmailConfig.Enabled: want true")
	}
	if cfg.EmailConfig.APIKey != "re_test_key" {
		t.Errorf("APIKey: got %q", cfg.EmailConfig.APIKey)
	}
	if cfg.EmailConfig.FromAddress != "noreply@example.com" {
		t.Errorf("FromAddress: got %q", cfg.EmailConfig.FromAddress)
	}
	if cfg.EmailConfig.FromName != "Custom Sender" {
		t.Errorf("FromName: got %q", cfg.EmailConfig.FromName)
	}
}

func TestLoadConfig_DoesNotEnableEmailWithOnlyAPIKey(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("RESEND_API_KEY", "re_test_key")
	// EMAIL_FROM_ADDRESS not set
	cfg := loadConfig(env.lookup)
	if cfg.EmailConfig.Enabled {
		t.Error("EmailConfig.Enabled: want false when from-address missing")
	}
}

func TestLoadConfig_DoesNotEnableEmailWithOnlyFromAddress(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("EMAIL_FROM_ADDRESS", "noreply@example.com")
	// RESEND_API_KEY not set
	cfg := loadConfig(env.lookup)
	if cfg.EmailConfig.Enabled {
		t.Error("EmailConfig.Enabled: want false when API key missing")
	}
}

func TestLoadConfig_ParsesEmailRateLimitPerHour(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("EMAIL_RATE_LIMIT_PER_HOUR", "250")

	cfg := loadConfig(env.lookup)

	if cfg.EmailConfig.RateLimitPerHour != 250 {
		t.Errorf("RateLimitPerHour: want 250, got %d", cfg.EmailConfig.RateLimitPerHour)
	}
}

func TestLoadConfig_FatalsWhenNoAuthMethodConfigured(t *testing.T) {
	env := testEnv{}
	env.Setenv("CSRF_SECRET_KEY", "this-is-a-32-character-long-secret-key")
	env.Setenv("DATABASE_URL", "postgres://test")
	env.Setenv("FRONTEND_URL", "http://localhost:5173")
	env.Setenv("ALLOWED_ORIGINS", "http://localhost:5173")
	// no auth method enabled

	got := withFatalRecover(t, func() { loadConfig(env.lookup) })
	if got == nil {
		t.Fatal("expected logFatal to be called")
	}
	if !strings.Contains(got.msg, "no authentication method configured") {
		t.Errorf("fatal msg: got %q", got.msg)
	}
}

func TestLoadConfig_FatalsWhenCSRFSecretKeyMissing(t *testing.T) {
	env := testEnv{}
	env.Setenv("AUTH_PASSWORD_ENABLED", "true")
	env.Setenv("DATABASE_URL", "postgres://test")
	env.Setenv("FRONTEND_URL", "http://localhost:5173")
	env.Setenv("ALLOWED_ORIGINS", "http://localhost:5173")
	// CSRF_SECRET_KEY missing

	got := withFatalRecover(t, func() { loadConfig(env.lookup) })
	requireFatalVar(t, got, "CSRF_SECRET_KEY")
	if !strings.Contains(got.msg, "missing required env var") {
		t.Errorf("fatal msg: got %q", got.msg)
	}
}

func TestLoadConfig_FatalsWhenCSRFSecretKeyTooShort(t *testing.T) {
	env := testEnv{}
	env.Setenv("AUTH_PASSWORD_ENABLED", "true")
	env.Setenv("CSRF_SECRET_KEY", "short-key-only-thirty-one-chars") // 31 chars
	env.Setenv("DATABASE_URL", "postgres://test")
	env.Setenv("FRONTEND_URL", "http://localhost:5173")
	env.Setenv("ALLOWED_ORIGINS", "http://localhost:5173")

	got := withFatalRecover(t, func() { loadConfig(env.lookup) })
	requireFatalVar(t, got, "CSRF_SECRET_KEY")
	if !strings.Contains(got.msg, "invalid env var") {
		t.Errorf("fatal msg: got %q", got.msg)
	}
}

func TestLoadConfig_FatalsWhenDatabaseURLMissing(t *testing.T) {
	env := testEnv{}
	env.Setenv("AUTH_PASSWORD_ENABLED", "true")
	env.Setenv("CSRF_SECRET_KEY", "this-is-a-32-character-long-secret-key")
	env.Setenv("FRONTEND_URL", "http://localhost:5173")
	env.Setenv("ALLOWED_ORIGINS", "http://localhost:5173")
	// DATABASE_URL missing

	got := withFatalRecover(t, func() { loadConfig(env.lookup) })
	requireFatalVar(t, got, "DATABASE_URL")
}

func TestLoadConfig_FatalsWhenFrontendURLMissing(t *testing.T) {
	env := testEnv{}
	env.Setenv("AUTH_PASSWORD_ENABLED", "true")
	env.Setenv("CSRF_SECRET_KEY", "this-is-a-32-character-long-secret-key")
	env.Setenv("DATABASE_URL", "postgres://test")
	env.Setenv("ALLOWED_ORIGINS", "http://localhost:5173")
	// FRONTEND_URL missing

	got := withFatalRecover(t, func() { loadConfig(env.lookup) })
	requireFatalVar(t, got, "FRONTEND_URL")
}

func TestLoadConfig_FatalsWhenAllowedOriginsMissing(t *testing.T) {
	env := testEnv{}
	env.Setenv("AUTH_PASSWORD_ENABLED", "true")
	env.Setenv("CSRF_SECRET_KEY", "this-is-a-32-character-long-secret-key")
	env.Setenv("DATABASE_URL", "postgres://test")
	env.Setenv("FRONTEND_URL", "http://localhost:5173")
	// ALLOWED_ORIGINS missing

	got := withFatalRecover(t, func() { loadConfig(env.lookup) })
	requireFatalVar(t, got, "ALLOWED_ORIGINS")
}

func TestLoadConfig_FatalsWhenAllowedEmailDomainsInvalid(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("ALLOWED_EMAIL_DOMAINS", "nodot") // fails ValidateDomainList (no TLD)

	got := withFatalRecover(t, func() { loadConfig(env.lookup) })
	if got == nil {
		t.Fatal("expected logFatal")
	}
	if !strings.Contains(got.msg, "invalid ALLOWED_EMAIL_DOMAINS") {
		t.Errorf("fatal msg: got %q", got.msg)
	}
}

// A set value that parses to zero domains must not silently mean "allow all".
func TestLoadConfig_FatalsWhenAllowedEmailDomainsHasNoDomains(t *testing.T) {
	for _, value := range []string{",", " , ,", "   "} {
		t.Run(fmt.Sprintf("%q", value), func(t *testing.T) {
			env := testEnv{}
			env.setRequired()
			env.Setenv("ALLOWED_EMAIL_DOMAINS", value)

			got := withFatalRecover(t, func() { loadConfig(env.lookup) })
			if got == nil {
				t.Fatalf("ALLOWED_EMAIL_DOMAINS=%q with no domains must fail startup, but loadConfig returned", value)
			}
			if !strings.Contains(got.msg, "invalid ALLOWED_EMAIL_DOMAINS") {
				t.Errorf("fatal msg: want it to contain %q, got %q", "invalid ALLOWED_EMAIL_DOMAINS", got.msg)
			}
		})
	}
}

func TestLoadConfig_EmptyAllowedEmailDomainsMeansUnrestricted(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("ALLOWED_EMAIL_DOMAINS", "")

	var cfg Config
	if got := withFatalRecover(t, func() { cfg = loadConfig(env.lookup) }); got != nil {
		t.Fatalf("empty ALLOWED_EMAIL_DOMAINS must be treated as unset, got fatal %q", got.msg)
	}
	if cfg.OAuthConfig.AllowedEmailDomains != nil {
		t.Errorf("AllowedEmailDomains: want nil (unrestricted), got %v", cfg.OAuthConfig.AllowedEmailDomains)
	}
}

// FRONTEND_URL is normalized once at startup so every "<FRONTEND_URL>/path"
// join (email links, share URLs, login redirects) avoids a "//path" (q0nt).
func TestLoadConfig_TrimsFrontendURLTrailingSlash(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"https://x.com/", "https://x.com"},
		{"https://x.com//", "https://x.com"},
		{"https://x.com/confab/", "https://x.com/confab"},
		{"https://x.com", "https://x.com"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			env := testEnv{}
			env.setRequired()
			env.Setenv("FRONTEND_URL", tt.in)

			var cfg Config
			if got := withFatalRecover(t, func() { cfg = loadConfig(env.lookup) }); got != nil {
				t.Fatalf("FRONTEND_URL=%q must be accepted, got fatal %q", tt.in, got.msg)
			}
			if got := cfg.OAuthConfig.FrontendURL; got != tt.want {
				t.Errorf("OAuthConfig.FrontendURL: want %q, got %q", tt.want, got)
			}
		})
	}
}

// SESSION_IDLE_TIMEOUT is resolved once at startup into the auth config:
// unset keeps the 48h default; an invalid, zero or negative value is fatal
// (see TestLoadConfig_FatalsOnInvalidNumbersAndDurations).
func TestLoadConfig_ResolvesSessionIdleTimeoutOnce(t *testing.T) {
	for _, c := range []struct {
		val  string
		want time.Duration
	}{{"", auth.DefaultSessionIdleTimeout}, {"1h", time.Hour}, {"30m", 30 * time.Minute}} {
		t.Run(c.val, func(t *testing.T) {
			env := testEnv{}
			env.setRequired()
			env.Setenv("SESSION_IDLE_TIMEOUT", c.val)
			if got := loadConfig(env.lookup).OAuthConfig.SessionIdleTimeout; got != c.want {
				t.Errorf("SessionIdleTimeout = %v, want %v", got, c.want)
			}
		})
	}
	env := testEnv{}
	env.setRequired()
	env.Setenv("SESSION_IDLE_TIMEOUT", "-5m")
	requireFatalVar(t, withFatalRecover(t, func() { loadConfig(env.lookup) }), "SESSION_IDLE_TIMEOUT")
}

// INSECURE_DEV_MODE is resolved once into the auth config; anything but "true"
// keeps the secure default.
func TestLoadConfig_ResolvesInsecureDevMode(t *testing.T) {
	for _, c := range []struct {
		val  string
		want bool
	}{{"", false}, {"false", false}, {"1", false}, {"true", true}} {
		t.Run(c.val, func(t *testing.T) {
			env := testEnv{}
			env.setRequired()
			env.Setenv("INSECURE_DEV_MODE", c.val)
			if got := loadConfig(env.lookup).OAuthConfig.InsecureDevMode; got != c.want {
				t.Errorf("InsecureDevMode = %v, want %v (INSECURE_DEV_MODE=%q)", got, c.want, c.val)
			}
		})
	}
}

func TestLoadConfig_FatalsWhenFrontendURLIsOnlySlashes(t *testing.T) {
	for _, value := range []string{"/", "///"} {
		t.Run(value, func(t *testing.T) {
			env := testEnv{}
			env.setRequired()
			env.Setenv("FRONTEND_URL", value)

			got := withFatalRecover(t, func() { loadConfig(env.lookup) })
			if got == nil {
				t.Fatalf("FRONTEND_URL=%q is empty once trimmed and must fail startup, but loadConfig returned", value)
			}
			if !strings.Contains(got.msg, "missing required env var") {
				t.Errorf("fatal msg: want it to contain %q, got %q", "missing required env var", got.msg)
			}
		})
	}
}

// ENABLE_PPROF is read by loadConfig like every other server bool: only the
// literal "true" enables it.
func TestLoadConfig_PprofEnabledOnlyForLiteralTrue(t *testing.T) {
	for _, c := range []struct {
		val  string
		want bool
	}{{"", false}, {"false", false}, {"1", false}, {"TRUE", false}, {"true", true}} {
		t.Run(c.val, func(t *testing.T) {
			env := testEnv{}
			env.setRequired()
			env.Setenv("ENABLE_PPROF", c.val)
			if got := loadConfig(env.lookup).PprofEnabled; got != c.want {
				t.Errorf("PprofEnabled = %v, want %v (ENABLE_PPROF=%q)", got, c.want, c.val)
			}
		})
	}
}

func TestBuildPprofMux_RoutesEachRegisteredEndpoint(t *testing.T) {
	// /debug/pprof/profile (30s CPU profile) and /debug/pprof/trace are
	// intentionally excluded: they are long-running, and their registration
	// pattern is structurally identical to the other handlers below.
	paths := []string{
		"/debug/pprof/",
		"/debug/pprof/cmdline",
		"/debug/pprof/symbol",
		"/debug/pprof/heap",
		"/debug/pprof/goroutine",
		"/debug/pprof/allocs",
		"/debug/pprof/block",
		"/debug/pprof/mutex",
		"/debug/pprof/threadcreate",
	}

	mux := buildPprofMux()

	for _, p := range paths {
		t.Run(p, func(t *testing.T) {
			req := httptest.NewRequest("GET", p, nil)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Errorf("path %s: status = %d, want 200; body=%s", p, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestLoadConfig_PopulatesCSRFKeyAndS3Config(t *testing.T) {
	env := testEnv{}
	env.setRequired()

	cfg := loadConfig(env.lookup)

	if cfg.OAuthConfig.CSRFSecretKey != "this-is-a-32-character-long-secret-key" {
		t.Errorf("CSRFSecretKey: got %q", cfg.OAuthConfig.CSRFSecretKey)
	}
	if cfg.S3Config.Endpoint != "s3.example.com" || cfg.S3Config.BucketName != "test-bucket" || !cfg.S3Config.UseSSL {
		t.Errorf("S3Config not loaded from env: %+v", cfg.S3Config)
	}
}

// One strict parse rule (caxj D1): a set-but-invalid numeric or duration value
// is fatal at startup and the fatal names the variable. Durations need a unit.
func TestLoadConfig_FatalsOnInvalidNumbersAndDurations(t *testing.T) {
	for _, c := range []struct{ key, val string }{
		{"PORT", "not-a-port"},
		{"PORT", "80abc"},
		{"PORT", "0"},
		{"HTTP_READ_TIMEOUT", "soon"},
		{"HTTP_READ_TIMEOUT", "0s"},
		{"HTTP_WRITE_TIMEOUT", "30"},
		{"HTTP_WRITE_TIMEOUT", "-5s"},
		{"EMAIL_RATE_LIMIT_PER_HOUR", "lots"},
		{"EMAIL_RATE_LIMIT_PER_HOUR", "-1"},
		{"SESSION_IDLE_TIMEOUT", "soon"},
		{"SESSION_IDLE_TIMEOUT", "0s"},
		{"MAX_USERS", "many"},
		{"MAX_USERS", "-5"},
		{"DB_CONN_MAX_IDLE_TIME", "soon"},
		{"DB_CONN_MAX_IDLE_TIME", "-1m"},
		{"PRICING_REFRESH_INTERVAL", "soon"},
		{"PRICING_REFRESH_INTERVAL", "0s"},
		{"SHARE_DAILY_QUOTA", "-1"},
	} {
		t.Run(c.key+"="+c.val, func(t *testing.T) {
			env := testEnv{}
			env.setRequired()
			env.Setenv(c.key, c.val)
			fc := withFatalRecover(t, func() { loadConfig(env.lookup) })
			requireFatalVar(t, fc, c.key)
			if fc != nil && (fc.arg("value") != c.val || fc.arg("want") == nil) {
				t.Errorf("fatal must carry value=%q and the expected form; args %v", c.val, fc.args)
			}
		})
	}
}

// Valid values parse; unset values keep their defaults.
func TestLoadConfig_ParsesValidNumbersAndDurations(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("PORT", "9090")
	env.Setenv("HTTP_READ_TIMEOUT", "45s")
	env.Setenv("HTTP_WRITE_TIMEOUT", "2m")
	env.Setenv("EMAIL_RATE_LIMIT_PER_HOUR", "0")
	env.Setenv("DB_CONN_MAX_IDLE_TIME", "0s")

	cfg := loadConfig(env.lookup)

	if cfg.Port != 9090 || cfg.ReadTimeout != 45*time.Second || cfg.WriteTimeout != 2*time.Minute {
		t.Errorf("Port/timeouts = %d/%s/%s, want 9090/45s/2m", cfg.Port, cfg.ReadTimeout, cfg.WriteTimeout)
	}
	if cfg.EmailConfig.RateLimitPerHour != 0 {
		t.Errorf("RateLimitPerHour = %d, want 0", cfg.EmailConfig.RateLimitPerHour)
	}
	if cfg.DB.ConnMaxIdleTime != 0 {
		t.Errorf("DB.ConnMaxIdleTime = %s, want 0", cfg.DB.ConnMaxIdleTime)
	}
}

// Each OAuth provider is enabled only when every one of its vars is set.
func TestLoadConfig_DoesNotEnablePartiallyConfiguredOAuth(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("GITHUB_CLIENT_ID", "gh-client")
	env.Setenv("GITHUB_CLIENT_SECRET", "gh-secret") // no GITHUB_REDIRECT_URL
	env.Setenv("GOOGLE_CLIENT_ID", "g-client")      // no secret / redirect
	env.Setenv("OIDC_ISSUER_URL", "https://issuer.example.com")
	env.Setenv("OIDC_CLIENT_ID", "oidc-client")
	env.Setenv("OIDC_CLIENT_SECRET", "oidc-secret") // no OIDC_REDIRECT_URL

	cfg := loadConfig(env.lookup)

	if cfg.OAuthConfig.GitHubEnabled || cfg.OAuthConfig.GoogleEnabled || cfg.OAuthConfig.OIDCEnabled {
		t.Errorf("partial provider config must not enable it: github=%v google=%v oidc=%v",
			cfg.OAuthConfig.GitHubEnabled, cfg.OAuthConfig.GoogleEnabled, cfg.OAuthConfig.OIDCEnabled)
	}
	if cfg.OAuthConfig.GitHubClientID != "" || cfg.OAuthConfig.OIDCDisplayName != "" {
		t.Errorf("disabled providers must not carry credentials: %+v", cfg.OAuthConfig)
	}
}

func TestLoadConfig_PartialOAuthAloneFatalsAsNoAuthMethod(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("AUTH_PASSWORD_ENABLED", "")
	env.Setenv("GITHUB_CLIENT_ID", "gh-client") // incomplete GitHub config

	got := withFatalRecover(t, func() { loadConfig(env.lookup) })
	if got == nil || got.msg != "no authentication method configured" {
		t.Fatalf("want no-auth-method fatal, got %+v", got)
	}
}

// OAUTH_AUTO_LINK_EMAIL is off unless exactly "true" (cm4f).
func TestLoadConfig_OAuthAutoLinkEmailRequiresLiteralTrue(t *testing.T) {
	for _, tc := range []struct {
		val  string
		want bool
	}{{"", false}, {"1", false}, {"TRUE", false}, {"true", true}} {
		t.Run("val="+tc.val, func(t *testing.T) {
			env := testEnv{}
			env.setRequired()
			env.Setenv("OAUTH_AUTO_LINK_EMAIL", tc.val)
			if got := loadConfig(env.lookup).OAuthConfig.AutoLinkEmail; got != tc.want {
				t.Errorf("AutoLinkEmail for %q = %v, want %v", tc.val, got, tc.want)
			}
		})
	}
}

func TestLoadConfig_NormalizesDemoIdentityEmail(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("DEMO_IDENTITY_EMAIL", "  Demo@Example.COM ")

	cfg := loadConfig(env.lookup)

	if cfg.OAuthConfig.DemoIdentityEmail != "demo@example.com" {
		t.Errorf("DemoIdentityEmail: want demo@example.com, got %q", cfg.OAuthConfig.DemoIdentityEmail)
	}
}

func TestLoadConfig_DemoIdentityEmailUnsetOrBlankIsOff(t *testing.T) {
	for _, val := range []string{"", "   "} {
		env := testEnv{}
		env.setRequired()
		env.Setenv("DEMO_IDENTITY_EMAIL", val)
		if got := loadConfig(env.lookup).OAuthConfig.DemoIdentityEmail; got != "" {
			t.Errorf("DemoIdentityEmail for %q: want empty, got %q", val, got)
		}
	}
}

func TestLoadConfig_FatalsOnInvalidDemoIdentityEmail(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("DEMO_IDENTITY_EMAIL", "not-an-email")

	requireFatalVar(t, withFatalRecover(t, func() { loadConfig(env.lookup) }), "DEMO_IDENTITY_EMAIL")
}

// AllowCredentials=true forbids a wildcard origin; it must fail startup
// wherever it appears in the list.
func TestLoadConfig_FatalsOnWildcardAllowedOrigin(t *testing.T) {
	for _, origins := range []string{"*", "http://a.example.com, * ,http://b.example.com"} {
		t.Run(origins, func(t *testing.T) {
			env := testEnv{}
			env.setRequired()
			env.Setenv("ALLOWED_ORIGINS", origins)

			got := withFatalRecover(t, func() { loadConfig(env.lookup) })
			requireFatalVar(t, got, "ALLOWED_ORIGINS")
			if got.msg != "invalid env var" {
				t.Errorf("fatal msg: got %q", got.msg)
			}
		})
	}
}

func TestLoadConfig_AcceptsExplicitOriginList(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("ALLOWED_ORIGINS", "http://a.example.com,https://*.example.com")

	if got := withFatalRecover(t, func() { loadConfig(env.lookup) }); got != nil {
		t.Fatalf("unexpected fatal %q %v", got.msg, got.args)
	}
}

// loadConfig builds the api.Config handed to api.NewServer from the injected
// lookup alone; api reads no environment (caxj).
func TestLoadConfig_BuildsAPIConfig(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("ALLOWED_ORIGINS", "HTTPS://App.Example.com/x, http://localhost:5173")
	env.Setenv("SUPPORT_EMAIL", "help@example.com")
	env.Setenv("ENABLE_SHARE_CREATION", "true")
	env.Setenv("ENABLE_SAAS_FOOTER", "true")
	env.Setenv("ENABLE_ORG_ANALYTICS", "true")
	env.Setenv("TRUSTED_PROXY_HEADERS", "Fly-Client-IP, CF-Connecting-IP")
	env.Setenv("STATIC_FILES_DIR", "/srv/static")
	env.Setenv("BACKEND_URL", "https://api.example.com")
	env.Setenv("INSECURE_DEV_MODE", "true")
	env.Setenv("SHARE_ALL_SESSIONS_TO_AUTHENTICATED", "true")
	env.Setenv("SUPER_ADMIN_EMAILS", "root@example.com")

	cfg := loadConfig(env.lookup)
	a := cfg.API

	if a.OAuth != cfg.OAuthConfig {
		t.Error("API.OAuth must be the same *auth.OAuthConfig as Config.OAuthConfig")
	}
	if want := []string{"https://app.example.com", "http://localhost:5173"}; !reflect.DeepEqual(a.AllowedOrigins, want) {
		t.Errorf("AllowedOrigins = %v, want normalized %v (parsed once here)", a.AllowedOrigins, want)
	}
	if a.SupportEmail != "help@example.com" || !a.SharesEnabled || !a.SaaSFooter || !a.OrgAnalytics {
		t.Errorf("flags not loaded: %+v", a)
	}
	if want := []string{"Fly-Client-IP", "CF-Connecting-IP"}; !reflect.DeepEqual(a.TrustedProxyHeaders, want) {
		t.Errorf("TrustedProxyHeaders = %v, want %v", a.TrustedProxyHeaders, want)
	}
	if a.StaticFilesDir != "/srv/static" || a.BackendURL != "https://api.example.com" {
		t.Errorf("StaticFilesDir/BackendURL = %q/%q", a.StaticFilesDir, a.BackendURL)
	}
	if !a.InsecureDevMode || !cfg.OAuthConfig.InsecureDevMode {
		t.Error("INSECURE_DEV_MODE must set both API.InsecureDevMode and OAuthConfig.InsecureDevMode")
	}
	if a.ShareDailyQuota != api.DefaultShareDailyQuota {
		t.Errorf("ShareDailyQuota = %d, want default %d", a.ShareDailyQuota, api.DefaultShareDailyQuota)
	}
	if a.Pricing.URL != "" {
		t.Errorf("SaaS must disable the pricing fetch, got URL %q", a.Pricing.URL)
	}
	if !cfg.ShareAllSessions || cfg.SuperAdminEmails != "root@example.com" {
		t.Errorf("ShareAllSessions=%v SuperAdminEmails=%q", cfg.ShareAllSessions, cfg.SuperAdminEmails)
	}
}

// Only the injected lookup is read: the real process environment is ignored.
func TestLoadConfig_ReadsOnlyTheLookup(t *testing.T) {
	t.Setenv("FRONTEND_URL", "https://process-env.example.com")
	t.Setenv("ENABLE_ORG_ANALYTICS", "true")
	env := testEnv{}
	env.setRequired()

	cfg := loadConfig(env.lookup)
	if cfg.OAuthConfig.FrontendURL != "http://localhost:5173" {
		t.Errorf("FrontendURL = %q, want the lookup's value", cfg.OAuthConfig.FrontendURL)
	}
	if cfg.API.OrgAnalytics {
		t.Error("OrgAnalytics must come from the lookup, not the process environment")
	}
}

func TestLoadConfig_ShareDailyQuota(t *testing.T) {
	for _, c := range []struct {
		val  string
		want int
	}{{"", api.DefaultShareDailyQuota}, {"0", 0}, {"7", 7}} {
		t.Run("valid "+c.val, func(t *testing.T) {
			env := testEnv{}
			env.setRequired()
			if c.val != "" {
				env.Setenv("SHARE_DAILY_QUOTA", c.val)
			}
			if got := loadConfig(env.lookup).API.ShareDailyQuota; got != c.want {
				t.Errorf("ShareDailyQuota = %d, want %d", got, c.want)
			}
		})
	}
	for _, bad := range []string{"-1", "lots"} {
		t.Run("invalid "+bad, func(t *testing.T) {
			env := testEnv{}
			env.setRequired()
			env.Setenv("SHARE_DAILY_QUOTA", bad)
			requireFatalVar(t, withFatalRecover(t, func() { loadConfig(env.lookup) }), "SHARE_DAILY_QUOTA")
		})
	}
}

// The smart recap loader's error is fatal in cmd/server (api no longer exits).
func TestLoadConfig_SmartRecap(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("SMART_RECAP_ENABLED", "true")
	env.Setenv("ANTHROPIC_API_KEY", "ak")
	env.Setenv("SMART_RECAP_MODEL", "m")
	if recap := loadConfig(env.lookup).API.SmartRecap; !recap.Enabled || recap.APIKey != "ak" || recap.Model != "m" {
		t.Errorf("SmartRecap not loaded: %+v", recap)
	}

	env.Setenv("SMART_RECAP_QUOTA_LIMIT", "lots")
	fc := withFatalRecover(t, func() { loadConfig(env.lookup) })
	if fc == nil || fc.msg != "invalid smart recap configuration" {
		t.Fatalf("invalid SMART_RECAP_QUOTA_LIMIT must be fatal at startup, got %+v", fc)
	}
}

// MAX_USERS is resolved once: unset means the default cap (nil), and 0 keeps
// its documented "block new registrations" meaning. Negative or non-numeric
// values are fatal (TestLoadConfig_FatalsOnInvalidNumbersAndDurations).
func TestLoadConfig_MaxUsers(t *testing.T) {
	cases := []struct {
		val  string
		want *int
	}{
		{"", nil},
		{"10", new(10)},
		{"0", new(0)},
	}
	for _, c := range cases {
		t.Run(c.val, func(t *testing.T) {
			env := testEnv{}
			env.setRequired()
			if c.val != "" {
				env.Setenv("MAX_USERS", c.val)
			}
			got := loadConfig(env.lookup).OAuthConfig.MaxUsers
			if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
				t.Errorf("MaxUsers = %v, want %v", deref(got), deref(c.want))
			}
		})
	}
}

func TestLoadConfig_DBOptionsAndBootstrapCredentials(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	env.Setenv("DB_CONN_MAX_IDLE_TIME", "5m")
	env.Setenv("ADMIN_BOOTSTRAP_EMAIL", "admin@example.com")
	env.Setenv("ADMIN_BOOTSTRAP_PASSWORD", "correct-horse-battery")
	cfg := loadConfig(env.lookup)
	if cfg.DB.ConnMaxIdleTime != 5*time.Minute {
		t.Errorf("DB.ConnMaxIdleTime = %v, want 5m", cfg.DB.ConnMaxIdleTime)
	}
	if cfg.AdminBootstrapEmail != "admin@example.com" || cfg.AdminBootstrapPassword != "correct-horse-battery" {
		t.Errorf("bootstrap credentials = %q/%q", cfg.AdminBootstrapEmail, cfg.AdminBootstrapPassword)
	}

	unset := testEnv{}
	if got := loadDBOptions(unset.lookup).ConnMaxIdleTime; got != 0 {
		t.Errorf("unset DB_CONN_MAX_IDLE_TIME: ConnMaxIdleTime = %v, want 0 (pool default)", got)
	}
}

// PRICING_SOURCE_URL keeps its presence semantics through the lookup:
// set-but-empty disables fetching, unset uses the canonical default.
func TestLoadConfig_PricingSourcePresence(t *testing.T) {
	env := testEnv{}
	env.setRequired()
	if got := loadConfig(env.lookup).API.Pricing.URL; got == "" {
		t.Error("unset PRICING_SOURCE_URL must keep the default fetch URL")
	}
	env.Setenv("PRICING_SOURCE_URL", "")
	if got := loadConfig(env.lookup).API.Pricing.URL; got != "" {
		t.Errorf("set-but-empty PRICING_SOURCE_URL must disable fetching, got %q", got)
	}
}

func deref(p *int) any {
	if p == nil {
		return "nil"
	}
	return *p
}

// 0gz5: a provider with some but not all of its vars set logs one startup WARN
// naming the provider and the missing vars, and stays disabled. A complete or
// empty set logs nothing.
func TestLoadConfig_WarnsOnPartiallyConfiguredOAuthProvider(t *testing.T) {
	cases := []struct {
		name        string
		set         map[string]string
		wantWarn    map[string]string // provider -> missing (comma-joined); nil = no WARN
		wantEnabled func(*auth.OAuthConfig) bool
	}{
		{"github id only", map[string]string{"GITHUB_CLIENT_ID": "id"},
			map[string]string{"github": "GITHUB_CLIENT_SECRET,GITHUB_REDIRECT_URL"},
			func(c *auth.OAuthConfig) bool { return c.GitHubEnabled }},
		{"github complete", map[string]string{"GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "s", "GITHUB_REDIRECT_URL": "https://x/cb"},
			nil, func(c *auth.OAuthConfig) bool { return !c.GitHubEnabled }},
		{"google missing redirect", map[string]string{"GOOGLE_CLIENT_ID": "id", "GOOGLE_CLIENT_SECRET": "s"},
			map[string]string{"google": "GOOGLE_REDIRECT_URL"},
			func(c *auth.OAuthConfig) bool { return c.GoogleEnabled }},
		{"oidc issuer only", map[string]string{"OIDC_ISSUER_URL": "https://idp"},
			map[string]string{"oidc": "OIDC_CLIENT_ID,OIDC_CLIENT_SECRET,OIDC_REDIRECT_URL"},
			func(c *auth.OAuthConfig) bool { return c.OIDCEnabled }},
		{"oidc missing secret", map[string]string{"OIDC_ISSUER_URL": "https://idp", "OIDC_CLIENT_ID": "id", "OIDC_REDIRECT_URL": "https://x/cb"},
			map[string]string{"oidc": "OIDC_CLIENT_SECRET"},
			func(c *auth.OAuthConfig) bool { return c.OIDCEnabled }},
		{"oidc display name alone is not a partial set", map[string]string{"OIDC_DISPLAY_NAME": "Okta"},
			nil, func(c *auth.OAuthConfig) bool { return c.OIDCEnabled }},
		{"no provider vars", nil, nil, func(*auth.OAuthConfig) bool { return false }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := testEnv{}
			env.setRequired() // password auth keeps startup valid
			for k, v := range c.set {
				env.Setenv(k, v)
			}
			var cfg Config
			logs := logger.CaptureForTest(func() { cfg = loadConfig(env.lookup) })

			got := map[string]string{}
			for line := range strings.SplitSeq(strings.TrimSpace(logs), "\n") {
				var rec map[string]any
				if json.Unmarshal([]byte(line), &rec) != nil || rec["msg"] != "oauth provider partially configured" {
					continue
				}
				if rec["level"] != "WARN" {
					t.Errorf("partial-provider log level = %v, want WARN", rec["level"])
				}
				got[fmt.Sprint(rec["provider"])] = fmt.Sprint(rec["missing"])
			}
			if len(got) != len(c.wantWarn) {
				t.Fatalf("partial-provider WARNs = %v, want %v", got, c.wantWarn)
			}
			for p, missing := range c.wantWarn {
				if got[p] != missing {
					t.Errorf("provider %s: missing = %q, want %q", p, got[p], missing)
				}
			}
			if c.wantEnabled(cfg.OAuthConfig) {
				t.Errorf("provider enabled state wrong for %v: %+v", c.set, cfg.OAuthConfig)
			}
		})
	}
}
