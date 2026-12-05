package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"testing"
	"time"
)

// TestOAuthConfigIdleTimeout pins the idle window resolved once at startup
// (60j6, caxj): a positive SessionIdleTimeout is honored, and a zero or
// negative one (including a hand-built OAuthConfig{} or a nil config) falls
// back to the 48h default. It must never reach GetWebSession as <= 0, which
// would disable the idle gate.
func TestOAuthConfigIdleTimeout(t *testing.T) {
	cases := []struct {
		name string
		cfg  *OAuthConfig
		want time.Duration
	}{
		{"nil config → default", nil, DefaultSessionIdleTimeout},
		{"zero → default", &OAuthConfig{}, DefaultSessionIdleTimeout},
		{"negative → default", &OAuthConfig{SessionIdleTimeout: -5 * time.Minute}, DefaultSessionIdleTimeout},
		{"1h honored", &OAuthConfig{SessionIdleTimeout: time.Hour}, time.Hour},
		{"30m honored", &OAuthConfig{SessionIdleTimeout: 30 * time.Minute}, 30 * time.Minute},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.cfg.idleTimeout(); got != c.want {
				t.Errorf("idleTimeout() = %v, want %v", got, c.want)
			}
		})
	}
}

// TestOAuthConfigUserCap: MaxUsers is resolved at startup (MAX_USERS). nil
// means the default cap; an explicit 0 keeps its documented meaning of "block
// new registrations"; nothing is read from the environment per login.
func TestOAuthConfigUserCap(t *testing.T) {
	zero, ten, neg := 0, 10, -5
	cases := []struct {
		name string
		cfg  *OAuthConfig
		want int
	}{
		{"nil config → default", nil, DefaultMaxUsers},
		{"unset → default", &OAuthConfig{}, DefaultMaxUsers},
		{"explicit 0 blocks new users", &OAuthConfig{MaxUsers: &zero}, 0},
		{"explicit 10", &OAuthConfig{MaxUsers: &ten}, 10},
		{"negative kept (blocks new users)", &OAuthConfig{MaxUsers: &neg}, -5},
	}
	t.Setenv("MAX_USERS", "1") // ignored: config is the only source
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.cfg.userCap(); got != c.want {
				t.Errorf("userCap() = %d, want %d", got, c.want)
			}
		})
	}
}

// TestSessionIdleTimeoutIgnoresEnv: the idle window comes from the config
// built at startup, never from a per-request SESSION_IDLE_TIMEOUT read.
func TestSessionIdleTimeoutIgnoresEnv(t *testing.T) {
	t.Setenv("SESSION_IDLE_TIMEOUT", "1m")
	if got := (&OAuthConfig{}).idleTimeout(); got != DefaultSessionIdleTimeout {
		t.Errorf("idleTimeout() = %v with SESSION_IDLE_TIMEOUT=1m set, want config-driven default %v", got, DefaultSessionIdleTimeout)
	}
}

// TestGeneratePKCE verifies the RFC 7636 S256 contract (r9zn): the challenge is
// base64url-no-pad(SHA256(verifier)), both stay in the unreserved charset, and
// two calls produce distinct verifiers.
func TestGeneratePKCE(t *testing.T) {
	v1, c1, err := generatePKCE()
	if err != nil {
		t.Fatalf("generatePKCE: %v", err)
	}
	if v1 == "" || c1 == "" {
		t.Fatal("verifier/challenge must be non-empty")
	}
	// Challenge is the S256 of the verifier.
	sum := sha256.Sum256([]byte(v1))
	if want := base64.RawURLEncoding.EncodeToString(sum[:]); want != c1 {
		t.Errorf("challenge = %q, want S256 %q", c1, want)
	}
	// RFC 7636 verifier length: 43 chars for 32 raw bytes, base64url no padding.
	if len(v1) != 43 {
		t.Errorf("verifier length = %d, want 43", len(v1))
	}
	// Charset: base64url unreserved only (no '+', '/', or '=').
	for _, ch := range v1 + c1 {
		ok := (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') ||
			(ch >= '0' && ch <= '9') || ch == '-' || ch == '_'
		if !ok {
			t.Errorf("non-unreserved char %q in PKCE value", ch)
		}
	}
	// Uniqueness across calls.
	v2, _, err := generatePKCE()
	if err != nil {
		t.Fatalf("generatePKCE (2nd): %v", err)
	}
	if v1 == v2 {
		t.Error("two generatePKCE calls produced identical verifiers")
	}
}

// Test random string generation for OAuth state - security critical
func TestGenerateRandomString(t *testing.T) {
	t.Run("generates string of correct length", func(t *testing.T) {
		str, err := generateRandomString(32)
		if err != nil {
			t.Fatalf("generateRandomString failed: %v", err)
		}

		if len(str) != 32 {
			t.Errorf("expected length 32, got %d", len(str))
		}
	})

	t.Run("generates different strings each time", func(t *testing.T) {
		str1, err := generateRandomString(32)
		if err != nil {
			t.Fatalf("generateRandomString failed: %v", err)
		}

		str2, err := generateRandomString(32)
		if err != nil {
			t.Fatalf("generateRandomString failed: %v", err)
		}

		if str1 == str2 {
			t.Error("generated identical strings - randomness failure")
		}
	})

	t.Run("generates multiple unique strings", func(t *testing.T) {
		states := make(map[string]bool)
		count := 100

		for range count {
			str, err := generateRandomString(32)
			if err != nil {
				t.Fatalf("generateRandomString failed: %v", err)
			}

			if states[str] {
				t.Errorf("duplicate state generated: %s", str)
				break
			}
			states[str] = true
		}

		if len(states) != count {
			t.Errorf("expected %d unique states, got %d", count, len(states))
		}
	})

	t.Run("generates alphanumeric characters only", func(t *testing.T) {
		str, err := generateRandomString(100)
		if err != nil {
			t.Fatalf("generateRandomString failed: %v", err)
		}

		for _, c := range str {
			isAlphanumeric := (c >= 'a' && c <= 'z') ||
				(c >= 'A' && c <= 'Z') ||
				(c >= '0' && c <= '9') ||
				c == '-' || c == '_'

			if !isAlphanumeric {
				t.Errorf("generated string contains non-alphanumeric character: %c", c)
				break
			}
		}
	})
}

// Note: canUserLogin tests are in auth_integration_test.go since they require a database
