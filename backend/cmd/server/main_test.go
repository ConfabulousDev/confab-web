package main

import (
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/auth"
)

func TestLoadConfig_DefaultsWhenOnlyRequiredEnvSet(t *testing.T) {
	clearServerEnv(t)
	setRequiredServerEnv(t)

	cfg := loadConfig()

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
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("PORT", "9090")
	t.Setenv("HTTP_READ_TIMEOUT", "15s")
	t.Setenv("HTTP_WRITE_TIMEOUT", "45s")

	cfg := loadConfig()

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
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("GITHUB_CLIENT_ID", "gh-client")
	t.Setenv("GITHUB_CLIENT_SECRET", "gh-secret")
	t.Setenv("GITHUB_REDIRECT_URL", "http://localhost/gh/cb")

	cfg := loadConfig()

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
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("GOOGLE_CLIENT_ID", "g-client")
	t.Setenv("GOOGLE_CLIENT_SECRET", "g-secret")
	t.Setenv("GOOGLE_REDIRECT_URL", "http://localhost/google/cb")

	cfg := loadConfig()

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
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("OIDC_ISSUER_URL", "https://issuer.example.com")
	t.Setenv("OIDC_CLIENT_ID", "oidc-client")
	t.Setenv("OIDC_CLIENT_SECRET", "oidc-secret")
	t.Setenv("OIDC_REDIRECT_URL", "http://localhost/oidc/cb")

	cfg := loadConfig()

	if !cfg.OAuthConfig.OIDCEnabled {
		t.Fatal("OIDCEnabled: want true")
	}
	if cfg.OAuthConfig.OIDCDisplayName != "SSO" {
		t.Errorf("OIDCDisplayName default: want SSO, got %q", cfg.OAuthConfig.OIDCDisplayName)
	}
}

func TestLoadConfig_PreservesCustomOIDCDisplayName(t *testing.T) {
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("OIDC_ISSUER_URL", "https://issuer.example.com")
	t.Setenv("OIDC_CLIENT_ID", "oidc-client")
	t.Setenv("OIDC_CLIENT_SECRET", "oidc-secret")
	t.Setenv("OIDC_REDIRECT_URL", "http://localhost/oidc/cb")
	t.Setenv("OIDC_DISPLAY_NAME", "Okta")

	cfg := loadConfig()

	if cfg.OAuthConfig.OIDCDisplayName != "Okta" {
		t.Errorf("OIDCDisplayName: want Okta, got %q", cfg.OAuthConfig.OIDCDisplayName)
	}
}

func TestLoadConfig_ParsesAllowedEmailDomainsWithWhitespaceAndCase(t *testing.T) {
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("ALLOWED_EMAIL_DOMAINS", "  Example.com , ACME.co.uk ,, foo.IO ")

	cfg := loadConfig()

	want := []string{"example.com", "acme.co.uk", "foo.io"}
	if !reflect.DeepEqual(cfg.OAuthConfig.AllowedEmailDomains, want) {
		t.Errorf("AllowedEmailDomains: want %v, got %v", want, cfg.OAuthConfig.AllowedEmailDomains)
	}
}

func TestLoadConfig_EnablesEmailWhenAPIKeyAndFromAddressSet(t *testing.T) {
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("RESEND_API_KEY", "re_test_key")
	t.Setenv("EMAIL_FROM_ADDRESS", "noreply@example.com")
	t.Setenv("EMAIL_FROM_NAME", "Custom Sender")

	cfg := loadConfig()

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
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("RESEND_API_KEY", "re_test_key")
	// EMAIL_FROM_ADDRESS not set
	cfg := loadConfig()
	if cfg.EmailConfig.Enabled {
		t.Error("EmailConfig.Enabled: want false when from-address missing")
	}
}

func TestLoadConfig_DoesNotEnableEmailWithOnlyFromAddress(t *testing.T) {
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("EMAIL_FROM_ADDRESS", "noreply@example.com")
	// RESEND_API_KEY not set
	cfg := loadConfig()
	if cfg.EmailConfig.Enabled {
		t.Error("EmailConfig.Enabled: want false when API key missing")
	}
}

func TestLoadConfig_ParsesEmailRateLimitPerHour(t *testing.T) {
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("EMAIL_RATE_LIMIT_PER_HOUR", "250")

	cfg := loadConfig()

	if cfg.EmailConfig.RateLimitPerHour != 250 {
		t.Errorf("RateLimitPerHour: want 250, got %d", cfg.EmailConfig.RateLimitPerHour)
	}
}

func TestLoadConfig_FatalsWhenNoAuthMethodConfigured(t *testing.T) {
	clearServerEnv(t)
	t.Setenv("CSRF_SECRET_KEY", "this-is-a-32-character-long-secret-key")
	t.Setenv("DATABASE_URL", "postgres://test")
	t.Setenv("FRONTEND_URL", "http://localhost:5173")
	t.Setenv("ALLOWED_ORIGINS", "http://localhost:5173")
	// no auth method enabled

	got := withFatalRecover(t, func() { loadConfig() })
	if got == nil {
		t.Fatal("expected logFatal to be called")
	}
	if !strings.Contains(got.msg, "no authentication method configured") {
		t.Errorf("fatal msg: got %q", got.msg)
	}
}

func TestLoadConfig_FatalsWhenCSRFSecretKeyMissing(t *testing.T) {
	clearServerEnv(t)
	t.Setenv("AUTH_PASSWORD_ENABLED", "true")
	t.Setenv("DATABASE_URL", "postgres://test")
	t.Setenv("FRONTEND_URL", "http://localhost:5173")
	t.Setenv("ALLOWED_ORIGINS", "http://localhost:5173")
	// CSRF_SECRET_KEY missing

	got := withFatalRecover(t, func() { loadConfig() })
	requireFatalVar(t, got, "CSRF_SECRET_KEY")
	if !strings.Contains(got.msg, "missing required env var") {
		t.Errorf("fatal msg: got %q", got.msg)
	}
}

func TestLoadConfig_FatalsWhenCSRFSecretKeyTooShort(t *testing.T) {
	clearServerEnv(t)
	t.Setenv("AUTH_PASSWORD_ENABLED", "true")
	t.Setenv("CSRF_SECRET_KEY", "short-key-only-thirty-one-chars") // 31 chars
	t.Setenv("DATABASE_URL", "postgres://test")
	t.Setenv("FRONTEND_URL", "http://localhost:5173")
	t.Setenv("ALLOWED_ORIGINS", "http://localhost:5173")

	got := withFatalRecover(t, func() { loadConfig() })
	requireFatalVar(t, got, "CSRF_SECRET_KEY")
	if !strings.Contains(got.msg, "invalid env var") {
		t.Errorf("fatal msg: got %q", got.msg)
	}
}

func TestLoadConfig_FatalsWhenDatabaseURLMissing(t *testing.T) {
	clearServerEnv(t)
	t.Setenv("AUTH_PASSWORD_ENABLED", "true")
	t.Setenv("CSRF_SECRET_KEY", "this-is-a-32-character-long-secret-key")
	t.Setenv("FRONTEND_URL", "http://localhost:5173")
	t.Setenv("ALLOWED_ORIGINS", "http://localhost:5173")
	// DATABASE_URL missing

	got := withFatalRecover(t, func() { loadConfig() })
	requireFatalVar(t, got, "DATABASE_URL")
}

func TestLoadConfig_FatalsWhenFrontendURLMissing(t *testing.T) {
	clearServerEnv(t)
	t.Setenv("AUTH_PASSWORD_ENABLED", "true")
	t.Setenv("CSRF_SECRET_KEY", "this-is-a-32-character-long-secret-key")
	t.Setenv("DATABASE_URL", "postgres://test")
	t.Setenv("ALLOWED_ORIGINS", "http://localhost:5173")
	// FRONTEND_URL missing

	got := withFatalRecover(t, func() { loadConfig() })
	requireFatalVar(t, got, "FRONTEND_URL")
}

func TestLoadConfig_FatalsWhenAllowedOriginsMissing(t *testing.T) {
	clearServerEnv(t)
	t.Setenv("AUTH_PASSWORD_ENABLED", "true")
	t.Setenv("CSRF_SECRET_KEY", "this-is-a-32-character-long-secret-key")
	t.Setenv("DATABASE_URL", "postgres://test")
	t.Setenv("FRONTEND_URL", "http://localhost:5173")
	// ALLOWED_ORIGINS missing

	got := withFatalRecover(t, func() { loadConfig() })
	requireFatalVar(t, got, "ALLOWED_ORIGINS")
}

func TestLoadConfig_FatalsWhenAllowedEmailDomainsInvalid(t *testing.T) {
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("ALLOWED_EMAIL_DOMAINS", "nodot") // fails ValidateDomainList (no TLD)

	got := withFatalRecover(t, func() { loadConfig() })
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
			clearServerEnv(t)
			setRequiredServerEnv(t)
			t.Setenv("ALLOWED_EMAIL_DOMAINS", value)

			got := withFatalRecover(t, func() { loadConfig() })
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
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("ALLOWED_EMAIL_DOMAINS", "")

	var cfg Config
	if got := withFatalRecover(t, func() { cfg = loadConfig() }); got != nil {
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
			clearServerEnv(t)
			setRequiredServerEnv(t)
			t.Setenv("FRONTEND_URL", tt.in)

			var cfg Config
			if got := withFatalRecover(t, func() { cfg = loadConfig() }); got != nil {
				t.Fatalf("FRONTEND_URL=%q must be accepted, got fatal %q", tt.in, got.msg)
			}
			if got := cfg.OAuthConfig.FrontendURL; got != tt.want {
				t.Errorf("OAuthConfig.FrontendURL: want %q, got %q", tt.want, got)
			}
			// The trimmed value lives on the config only: loadConfig no longer
			// writes it back into the process environment (caxj).
			if got := os.Getenv("FRONTEND_URL"); got != tt.in {
				t.Errorf("FRONTEND_URL env after loadConfig: want the raw %q, got %q", tt.in, got)
			}
		})
	}
}

// SESSION_IDLE_TIMEOUT is resolved once at startup into the auth config. An
// unset, invalid, zero or negative value keeps the 48h default, and an invalid
// value logs exactly one WARN at load (never per request).
func TestLoadConfig_ResolvesSessionIdleTimeoutOnce(t *testing.T) {
	cases := []struct {
		name     string
		val      string
		want     time.Duration
		wantWarn bool
	}{
		{"unset → default", "", auth.DefaultSessionIdleTimeout, false},
		{"valid 1h", "1h", time.Hour, false},
		{"valid 30m", "30m", 30 * time.Minute, false},
		{"unparseable → default + warn", "soon", auth.DefaultSessionIdleTimeout, true},
		{"zero → default + warn", "0s", auth.DefaultSessionIdleTimeout, true},
		{"negative → default + warn", "-5m", auth.DefaultSessionIdleTimeout, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clearServerEnv(t)
			setRequiredServerEnv(t)
			t.Setenv("SESSION_IDLE_TIMEOUT", c.val)

			var cfg Config
			logs := captureLogs(t, func() { cfg = loadConfig() })

			if got := cfg.OAuthConfig.SessionIdleTimeout; got != c.want {
				t.Errorf("SessionIdleTimeout = %v, want %v", got, c.want)
			}
			warns := strings.Count(logs, `"SESSION_IDLE_TIMEOUT"`)
			if c.wantWarn && warns != 1 {
				t.Errorf("want exactly one WARN naming SESSION_IDLE_TIMEOUT, got %d in %s", warns, logs)
			}
			if !c.wantWarn && warns != 0 {
				t.Errorf("want no SESSION_IDLE_TIMEOUT WARN, got %d in %s", warns, logs)
			}
		})
	}
}

// INSECURE_DEV_MODE is resolved once into the auth config; anything but "true"
// keeps the secure default.
func TestLoadConfig_ResolvesInsecureDevMode(t *testing.T) {
	for _, c := range []struct {
		val  string
		want bool
	}{{"", false}, {"false", false}, {"1", false}, {"true", true}} {
		t.Run(c.val, func(t *testing.T) {
			clearServerEnv(t)
			setRequiredServerEnv(t)
			t.Setenv("INSECURE_DEV_MODE", c.val)
			if got := loadConfig().OAuthConfig.InsecureDevMode; got != c.want {
				t.Errorf("InsecureDevMode = %v, want %v (INSECURE_DEV_MODE=%q)", got, c.want, c.val)
			}
		})
	}
}

func TestLoadConfig_FatalsWhenFrontendURLIsOnlySlashes(t *testing.T) {
	for _, value := range []string{"/", "///"} {
		t.Run(value, func(t *testing.T) {
			clearServerEnv(t)
			setRequiredServerEnv(t)
			t.Setenv("FRONTEND_URL", value)

			got := withFatalRecover(t, func() { loadConfig() })
			if got == nil {
				t.Fatalf("FRONTEND_URL=%q is empty once trimmed and must fail startup, but loadConfig returned", value)
			}
			if !strings.Contains(got.msg, "missing required env var") {
				t.Errorf("fatal msg: want it to contain %q, got %q", "missing required env var", got.msg)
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
	clearServerEnv(t)
	setRequiredServerEnv(t)

	cfg := loadConfig()

	if cfg.OAuthConfig.CSRFSecretKey != "this-is-a-32-character-long-secret-key" {
		t.Errorf("CSRFSecretKey: got %q", cfg.OAuthConfig.CSRFSecretKey)
	}
	if cfg.S3Config.Endpoint != "s3.example.com" || cfg.S3Config.BucketName != "test-bucket" || !cfg.S3Config.UseSSL {
		t.Errorf("S3Config not loaded from env: %+v", cfg.S3Config)
	}
}

// PORT and EMAIL_RATE_LIMIT_PER_HOUR are parsed with fmt.Sscanf and the HTTP
// timeouts with time.ParseDuration; an unparseable value silently keeps the
// default rather than failing startup.
func TestLoadConfig_KeepsDefaultsForUnparseableNumbers(t *testing.T) {
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("PORT", "not-a-port")
	t.Setenv("HTTP_READ_TIMEOUT", "soon")
	t.Setenv("HTTP_WRITE_TIMEOUT", "30")
	t.Setenv("EMAIL_RATE_LIMIT_PER_HOUR", "lots")

	cfg := loadConfig()

	if cfg.Port != 8080 {
		t.Errorf("Port: want default 8080, got %d", cfg.Port)
	}
	if cfg.ReadTimeout != 30*time.Second || cfg.WriteTimeout != 30*time.Second {
		t.Errorf("timeouts: want 30s/30s defaults, got %s/%s", cfg.ReadTimeout, cfg.WriteTimeout)
	}
	if cfg.EmailConfig.RateLimitPerHour != 100 {
		t.Errorf("RateLimitPerHour: want default 100, got %d", cfg.EmailConfig.RateLimitPerHour)
	}
}

// Each OAuth provider is enabled only when every one of its vars is set.
func TestLoadConfig_DoesNotEnablePartiallyConfiguredOAuth(t *testing.T) {
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("GITHUB_CLIENT_ID", "gh-client")
	t.Setenv("GITHUB_CLIENT_SECRET", "gh-secret") // no GITHUB_REDIRECT_URL
	t.Setenv("GOOGLE_CLIENT_ID", "g-client")      // no secret / redirect
	t.Setenv("OIDC_ISSUER_URL", "https://issuer.example.com")
	t.Setenv("OIDC_CLIENT_ID", "oidc-client")
	t.Setenv("OIDC_CLIENT_SECRET", "oidc-secret") // no OIDC_REDIRECT_URL

	cfg := loadConfig()

	if cfg.OAuthConfig.GitHubEnabled || cfg.OAuthConfig.GoogleEnabled || cfg.OAuthConfig.OIDCEnabled {
		t.Errorf("partial provider config must not enable it: github=%v google=%v oidc=%v",
			cfg.OAuthConfig.GitHubEnabled, cfg.OAuthConfig.GoogleEnabled, cfg.OAuthConfig.OIDCEnabled)
	}
	if cfg.OAuthConfig.GitHubClientID != "" || cfg.OAuthConfig.OIDCDisplayName != "" {
		t.Errorf("disabled providers must not carry credentials: %+v", cfg.OAuthConfig)
	}
}

func TestLoadConfig_PartialOAuthAloneFatalsAsNoAuthMethod(t *testing.T) {
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("AUTH_PASSWORD_ENABLED", "")
	t.Setenv("GITHUB_CLIENT_ID", "gh-client") // incomplete GitHub config

	got := withFatalRecover(t, func() { loadConfig() })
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
			clearServerEnv(t)
			setRequiredServerEnv(t)
			t.Setenv("OAUTH_AUTO_LINK_EMAIL", tc.val)
			if got := loadConfig().OAuthConfig.AutoLinkEmail; got != tc.want {
				t.Errorf("AutoLinkEmail for %q = %v, want %v", tc.val, got, tc.want)
			}
		})
	}
}

func TestLoadConfig_NormalizesDemoIdentityEmail(t *testing.T) {
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("DEMO_IDENTITY_EMAIL", "  Demo@Example.COM ")

	cfg := loadConfig()

	if cfg.OAuthConfig.DemoIdentityEmail != "demo@example.com" {
		t.Errorf("DemoIdentityEmail: want demo@example.com, got %q", cfg.OAuthConfig.DemoIdentityEmail)
	}
}

func TestLoadConfig_DemoIdentityEmailUnsetOrBlankIsOff(t *testing.T) {
	for _, val := range []string{"", "   "} {
		clearServerEnv(t)
		setRequiredServerEnv(t)
		t.Setenv("DEMO_IDENTITY_EMAIL", val)
		if got := loadConfig().OAuthConfig.DemoIdentityEmail; got != "" {
			t.Errorf("DemoIdentityEmail for %q: want empty, got %q", val, got)
		}
	}
}

func TestLoadConfig_FatalsOnInvalidDemoIdentityEmail(t *testing.T) {
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("DEMO_IDENTITY_EMAIL", "not-an-email")

	requireFatalVar(t, withFatalRecover(t, func() { loadConfig() }), "DEMO_IDENTITY_EMAIL")
}

// AllowCredentials=true forbids a wildcard origin; it must fail startup
// wherever it appears in the list.
func TestLoadConfig_FatalsOnWildcardAllowedOrigin(t *testing.T) {
	for _, origins := range []string{"*", "http://a.example.com, * ,http://b.example.com"} {
		t.Run(origins, func(t *testing.T) {
			clearServerEnv(t)
			setRequiredServerEnv(t)
			t.Setenv("ALLOWED_ORIGINS", origins)

			got := withFatalRecover(t, func() { loadConfig() })
			requireFatalVar(t, got, "ALLOWED_ORIGINS")
			if got.msg != "invalid env var" {
				t.Errorf("fatal msg: got %q", got.msg)
			}
		})
	}
}

func TestLoadConfig_AcceptsExplicitOriginList(t *testing.T) {
	clearServerEnv(t)
	setRequiredServerEnv(t)
	t.Setenv("ALLOWED_ORIGINS", "http://a.example.com,https://*.example.com")

	if got := withFatalRecover(t, func() { loadConfig() }); got != nil {
		t.Fatalf("unexpected fatal %q %v", got.msg, got.args)
	}
}
