package analytics_test

import (
	"encoding/json"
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

// cardData decodes result.Cards[key] (a JSON-decoded map after ParseJSON) into
// the card's typed wire shape T, reporting whether the card was served.
func cardData[T any](t *testing.T, result analytics.AnalyticsResponse, key string) (T, bool) {
	t.Helper()
	var data T
	raw, ok := result.Cards[key]
	if !ok {
		return data, false
	}
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("re-marshal cards.%s: %v", key, err)
	}
	if err := json.Unmarshal(b, &data); err != nil {
		t.Fatalf("decode cards.%s into %T: %v", key, data, err)
	}
	return data, true
}

// requireTokensV2 returns the served cards.tokens_v2 payload, failing the test
// when the card is absent.
func requireTokensV2(t *testing.T, result analytics.AnalyticsResponse) analytics.TokensV2Data {
	t.Helper()
	v2, ok := cardData[analytics.TokensV2Data](t, result, "tokens_v2")
	if !ok {
		t.Fatalf("cards.tokens_v2 missing from analytics response (cards: %v)", result.Cards)
	}
	return v2
}
