package analytics

import (
	"github.com/ConfabulousDev/confab-web/internal/envparse"
	"github.com/ConfabulousDev/confab-web/internal/logger"
)

// SmartRecapLockTimeoutSecs is how long a smart recap card's generation lock
// is honored before another generator may take it over. The API server and the
// worker contend on the same lock row (SmartRecapCard.CanAcquireLock), so both
// must use this one value.
const SmartRecapLockTimeoutSecs = 60

// SmartRecapConfig is the smart recap configuration shared by the API server
// and the worker, loaded by LoadSmartRecapConfig.
type SmartRecapConfig struct {
	// Enabled is the effective state: SMART_RECAP_ENABLED=true and the active
	// vendor's API key and SMART_RECAP_MODEL are all set.
	Enabled             bool
	Provider            string // LLMProviderAnthropic or LLMProviderOpenAI
	APIKey              string // API key for Provider
	Model               string
	QuotaLimit          int    // per-user monthly cap; 0 means unlimited
	LockTimeoutSeconds  int    // SmartRecapLockTimeoutSecs, as loaded
	MaxOutputTokens     int    // 0 means use DefaultMaxOutputTokens
	MaxTranscriptTokens int    // 0 means use DefaultMaxTranscriptTokens
	BaseURL             string // TEST_SMART_RECAP_BASE_URL: the vendor API base URL override (tests only)
}

// LoadSmartRecapConfig reads the smart recap env vars through getenv:
// SMART_RECAP_ENABLED, the LLM settings (via ResolveSmartRecapLLMConfig),
// SMART_RECAP_QUOTA_LIMIT, SMART_RECAP_MAX_OUTPUT_TOKENS,
// SMART_RECAP_MAX_TRANSCRIPT_TOKENS and TEST_SMART_RECAP_BASE_URL.
//
// An invalid SMART_RECAP_LLM_PROVIDER (even with recap disabled), or a
// SMART_RECAP_QUOTA_LIMIT / SMART_RECAP_MAX_*_TOKENS value that is not an
// integer >= 0 (envparse.Int, the shared startup parse rule), returns an
// error; the caller decides how to exit. A missing key or model is not an
// error: it logs a warning (when recap was requested) and returns
// Enabled=false. Token caps of 0 or unset mean the defaults.
func LoadSmartRecapConfig(getenv func(string) string) (SmartRecapConfig, error) {
	llmConfig, err := ResolveSmartRecapLLMConfig(getenv)
	if err != nil {
		return SmartRecapConfig{}, err
	}
	config := SmartRecapConfig{
		Enabled:            getenv("SMART_RECAP_ENABLED") == "true",
		Provider:           llmConfig.Provider,
		APIKey:             llmConfig.APIKey,
		Model:              llmConfig.Model,
		LockTimeoutSeconds: SmartRecapLockTimeoutSecs,
		BaseURL:            getenv("TEST_SMART_RECAP_BASE_URL"),
	}

	// Each is an integer >= 0 or unset (0). Quota: positive = cap, 0 =
	// unlimited. Token caps: 0 = DefaultMaxOutputTokens /
	// DefaultMaxTranscriptTokens.
	for _, v := range []struct {
		key string
		dst *int
	}{
		{"SMART_RECAP_QUOTA_LIMIT", &config.QuotaLimit},
		{"SMART_RECAP_MAX_OUTPUT_TOKENS", &config.MaxOutputTokens},
		{"SMART_RECAP_MAX_TRANSCRIPT_TOKENS", &config.MaxTranscriptTokens},
	} {
		n, err := envparse.Int(v.key, getenv(v.key), 0, 0)
		if err != nil {
			return SmartRecapConfig{}, err
		}
		*v.dst = n
	}

	if llmConfig.MissingVar != "" {
		if config.Enabled {
			logger.Warn("smart recap disabled: missing env var",
				"var", llmConfig.MissingVar, "llm_provider", llmConfig.Provider)
		}
		config.Enabled = false
	}
	return config, nil
}

// GeneratorConfig returns the SmartRecapGeneratorConfig for this config.
// GenerationTimeout is left zero (the generator's 30s default); a caller with
// a different budget sets it.
func (c SmartRecapConfig) GeneratorConfig() SmartRecapGeneratorConfig {
	return SmartRecapGeneratorConfig{
		Provider:            c.Provider,
		APIKey:              c.APIKey,
		Model:               c.Model,
		MaxOutputTokens:     c.MaxOutputTokens,
		MaxTranscriptTokens: c.MaxTranscriptTokens,
		BaseURL:             c.BaseURL,
	}
}
