package org_test

import (
	"os"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/api/apitest"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// setupTestServerWithEnv brings up the standard org test server via apitest.
// The org analytics tests toggle the feature with t.Setenv; this helper (test
// code) turns ENABLE_ORG_ANALYTICS into the typed config the server takes, the
// same way cmd/server does at startup.
func setupTestServerWithEnv(t *testing.T, env *testutil.TestEnvironment) *testutil.TestServer {
	t.Helper()
	return apitest.NewServer(t, env, apitest.Options{OrgAnalytics: os.Getenv("ENABLE_ORG_ANALYTICS") == "true"})
}
