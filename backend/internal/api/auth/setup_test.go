package auth_test

import (
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/api/apitest"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// Thin wrappers around apitest.NewServer shared by every test file in this
// package (csrf_guard, device_code, github_links, keys, shares, user).

// setupTestServerWithEnv brings up the default server (apitest zero Options).
func setupTestServerWithEnv(t *testing.T, env *testutil.TestEnvironment) *testutil.TestServer {
	t.Helper()
	return apitest.NewServer(t, env, apitest.Options{})
}

// setupDeviceCodeTestServerWithDomains restricts the device-code email-domain
// whitelist and leaves the OAuth client IDs empty.
func setupDeviceCodeTestServerWithDomains(t *testing.T, env *testutil.TestEnvironment, allowedDomains []string) *testutil.TestServer {
	t.Helper()
	return apitest.NewServer(t, env, apitest.Options{
		AllowedEmailDomains: allowedDomains,
		SkipOAuthClientIDs:  true,
	})
}

// setupSharesTestServer enables share creation (ENABLE_SHARE_CREATION=true).
func setupSharesTestServer(t *testing.T, env *testutil.TestEnvironment) *testutil.TestServer {
	t.Helper()
	return apitest.NewServer(t, env, apitest.Options{EnableShareCreation: true})
}
