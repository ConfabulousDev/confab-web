package analytics

import (
	"strings"
	"testing"
)

func envFunc(env map[string]string) func(string) string {
	return func(k string) string { return env[k] }
}

func TestLoadSmartRecapConfig(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want SmartRecapConfig
	}{
		{
			name: "defaults: disabled, anthropic, shared lock timeout, no caps",
			env:  map[string]string{},
			want: SmartRecapConfig{Provider: LLMProviderAnthropic, LockTimeoutSeconds: SmartRecapLockTimeoutSecs},
		},
		{
			name: "enabled with anthropic key and model",
			env:  map[string]string{"SMART_RECAP_ENABLED": "true", "ANTHROPIC_API_KEY": "ak", "SMART_RECAP_MODEL": "claude-haiku-4-5"},
			want: SmartRecapConfig{Enabled: true, Provider: LLMProviderAnthropic, APIKey: "ak", Model: "claude-haiku-4-5", LockTimeoutSeconds: SmartRecapLockTimeoutSecs},
		},
		{
			name: "openai selects OPENAI_API_KEY",
			env: map[string]string{
				"SMART_RECAP_ENABLED": "true", "SMART_RECAP_LLM_PROVIDER": "openai",
				"ANTHROPIC_API_KEY": "ak", "OPENAI_API_KEY": "ok", "SMART_RECAP_MODEL": "gpt-6-luna",
			},
			want: SmartRecapConfig{Enabled: true, Provider: LLMProviderOpenAI, APIKey: "ok", Model: "gpt-6-luna", LockTimeoutSeconds: SmartRecapLockTimeoutSecs},
		},
		{
			name: "missing API key disables recap",
			env:  map[string]string{"SMART_RECAP_ENABLED": "true", "SMART_RECAP_MODEL": "claude-haiku-4-5"},
			want: SmartRecapConfig{Provider: LLMProviderAnthropic, Model: "claude-haiku-4-5", LockTimeoutSeconds: SmartRecapLockTimeoutSecs},
		},
		{
			name: "missing model disables recap",
			env:  map[string]string{"SMART_RECAP_ENABLED": "true", "ANTHROPIC_API_KEY": "ak"},
			want: SmartRecapConfig{Provider: LLMProviderAnthropic, APIKey: "ak", LockTimeoutSeconds: SmartRecapLockTimeoutSecs},
		},
		{
			name: "wrong vendor's key does not count",
			env: map[string]string{
				"SMART_RECAP_ENABLED": "true", "SMART_RECAP_LLM_PROVIDER": "openai",
				"ANTHROPIC_API_KEY": "ak", "SMART_RECAP_MODEL": "gpt-6-luna",
			},
			want: SmartRecapConfig{Provider: LLMProviderOpenAI, Model: "gpt-6-luna", LockTimeoutSeconds: SmartRecapLockTimeoutSecs},
		},
		{
			name: "enabled must be exactly true",
			env:  map[string]string{"SMART_RECAP_ENABLED": "1", "ANTHROPIC_API_KEY": "ak", "SMART_RECAP_MODEL": "m"},
			want: SmartRecapConfig{Provider: LLMProviderAnthropic, APIKey: "ak", Model: "m", LockTimeoutSeconds: SmartRecapLockTimeoutSecs},
		},
		{
			name: "positive quota is a cap",
			env:  map[string]string{"SMART_RECAP_QUOTA_LIMIT": "500"},
			want: SmartRecapConfig{Provider: LLMProviderAnthropic, QuotaLimit: 500, LockTimeoutSeconds: SmartRecapLockTimeoutSecs},
		},
		{
			name: "zero quota means unlimited",
			env:  map[string]string{"SMART_RECAP_QUOTA_LIMIT": "0"},
			want: SmartRecapConfig{Provider: LLMProviderAnthropic, LockTimeoutSeconds: SmartRecapLockTimeoutSecs},
		},
		{
			name: "valid token caps are parsed",
			env:  map[string]string{"SMART_RECAP_MAX_OUTPUT_TOKENS": "8192", "SMART_RECAP_MAX_TRANSCRIPT_TOKENS": "120000"},
			want: SmartRecapConfig{Provider: LLMProviderAnthropic, MaxOutputTokens: 8192, MaxTranscriptTokens: 120000, LockTimeoutSeconds: SmartRecapLockTimeoutSecs},
		},
		{
			name: "zero token caps mean the defaults",
			env:  map[string]string{"SMART_RECAP_MAX_OUTPUT_TOKENS": "0", "SMART_RECAP_MAX_TRANSCRIPT_TOKENS": "0"},
			want: SmartRecapConfig{Provider: LLMProviderAnthropic, LockTimeoutSeconds: SmartRecapLockTimeoutSecs},
		},
		{
			name: "test base URL passes through",
			env:  map[string]string{"TEST_SMART_RECAP_BASE_URL": "http://mock"},
			want: SmartRecapConfig{Provider: LLMProviderAnthropic, LockTimeoutSeconds: SmartRecapLockTimeoutSecs, BaseURL: "http://mock"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := LoadSmartRecapConfig(envFunc(tt.env))
			if err != nil {
				t.Fatalf("LoadSmartRecapConfig: unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("LoadSmartRecapConfig =\n  %+v\nwant\n  %+v", got, tt.want)
			}
		})
	}
}

func TestLoadSmartRecapConfigRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantVar string
	}{
		{"invalid provider errors even when disabled", map[string]string{"SMART_RECAP_LLM_PROVIDER": "gemini"}, "SMART_RECAP_LLM_PROVIDER"},
		{"invalid provider errors when enabled", map[string]string{"SMART_RECAP_ENABLED": "true", "SMART_RECAP_LLM_PROVIDER": "gemini", "ANTHROPIC_API_KEY": "ak", "SMART_RECAP_MODEL": "m"}, "SMART_RECAP_LLM_PROVIDER"},
		{"negative quota errors", map[string]string{"SMART_RECAP_QUOTA_LIMIT": "-1"}, "SMART_RECAP_QUOTA_LIMIT"},
		{"non-integer quota errors", map[string]string{"SMART_RECAP_QUOTA_LIMIT": "abc"}, "SMART_RECAP_QUOTA_LIMIT"},
		{"non-integer output token cap errors", map[string]string{"SMART_RECAP_MAX_OUTPUT_TOKENS": "abc"}, "SMART_RECAP_MAX_OUTPUT_TOKENS"},
		{"negative output token cap errors", map[string]string{"SMART_RECAP_MAX_OUTPUT_TOKENS": "-1"}, "SMART_RECAP_MAX_OUTPUT_TOKENS"},
		{"non-integer transcript token cap errors", map[string]string{"SMART_RECAP_MAX_TRANSCRIPT_TOKENS": "abc"}, "SMART_RECAP_MAX_TRANSCRIPT_TOKENS"},
		{"negative transcript token cap errors", map[string]string{"SMART_RECAP_MAX_TRANSCRIPT_TOKENS": "-5"}, "SMART_RECAP_MAX_TRANSCRIPT_TOKENS"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadSmartRecapConfig(envFunc(tt.env))
			if err == nil {
				t.Fatalf("LoadSmartRecapConfig: want an error naming %s, got nil", tt.wantVar)
			}
			if !strings.Contains(err.Error(), tt.wantVar) {
				t.Errorf("error %q does not name %s", err, tt.wantVar)
			}
		})
	}
}

func TestSmartRecapConfigGeneratorConfigMapsEveryField(t *testing.T) {
	cfg := SmartRecapConfig{
		Enabled: true, Provider: LLMProviderOpenAI, APIKey: "ok", Model: "gpt-6-luna",
		QuotaLimit: 7, LockTimeoutSeconds: SmartRecapLockTimeoutSecs, MaxOutputTokens: 8192, MaxTranscriptTokens: 120000,
		BaseURL: "http://mock",
	}
	want := SmartRecapGeneratorConfig{
		Provider: LLMProviderOpenAI, APIKey: "ok", Model: "gpt-6-luna",
		MaxOutputTokens: 8192, MaxTranscriptTokens: 120000, BaseURL: "http://mock",
		// GenerationTimeout left zero: each caller picks its own (API keeps the 30s default).
	}
	if got := cfg.GeneratorConfig(); got != want {
		t.Errorf("GeneratorConfig =\n  %+v\nwant\n  %+v", got, want)
	}
}
