package analytics_test

import (
	"os"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/api/apitest"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// setupTestServerWithEnv brings up the standard analytics test server via
// apitest. The smart recap tests configure recap through t.Setenv; this helper
// (test code) turns that env into the typed config the server takes, the same
// way cmd/server does at startup.
func setupTestServerWithEnv(t *testing.T, env *testutil.TestEnvironment) *testutil.TestServer {
	t.Helper()
	recap, err := analytics.LoadSmartRecapConfig(os.Getenv)
	if err != nil {
		t.Fatalf("invalid smart recap test env: %v", err)
	}
	return apitest.NewServer(t, env, apitest.Options{SmartRecap: recap})
}
