package api

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// providerLiteral matches any provider constant (models.ProviderClaudeCode,
// models.ProviderCursor, ...), so a provider added later is covered without
// editing the guards below.
var providerLiteral = regexp.MustCompile(`models\.Provider[A-Z]\w*`)

// assertNoProviderLiterals fails for every provider constant in file.
func assertNoProviderLiterals(t *testing.T, file, dispatch string) {
	t.Helper()
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read %s: %v", file, err)
	}
	for _, lit := range providerLiteral.FindAllString(string(source), -1) {
		t.Errorf("api/%s should dispatch through %s, but references %s", file, dispatch, lit)
	}
}

// TestAnalyticsGoHasNoProviderLiterals enforces CF-403's done-state: dispatch
// in api/analytics.go goes through analytics.ProviderFor exclusively. After
// the refactor, the file must not reference codex-specific helpers,
// provider literals, or the isCodexSession guard. The Claude, Codex and Cursor
// analytics entry points (computeFromCodexRollout, prepareCodexTranscript, ...)
// are unexported, so the compiler already keeps api/ from calling them.
//
// Mirrors TestPrecomputeGoHasNoProviderSwitchOrLiterals (CF-402) in spirit:
// a source-scan test that survives implementation churn and fails loudly if
// future changes accidentally reintroduce provider-aware branching at this
// boundary.
func TestAnalyticsGoHasNoProviderLiterals(t *testing.T) {
	source, err := os.ReadFile("analytics.go")
	if err != nil {
		t.Fatalf("read analytics.go: %v", err)
	}
	text := string(source)
	forbidden := []string{
		"isCodexSession",
		"handleCodexCacheMiss",
		"downloadCodexTranscriptForRecap",
		"downloadAndBuildTranscript",
	}
	for _, s := range forbidden {
		if strings.Contains(text, s) {
			t.Errorf("api/analytics.go should dispatch through analytics.ProviderFor, but still contains %q", s)
		}
	}
	assertNoProviderLiterals(t, "analytics.go", "analytics.ProviderFor")
}

// TestSyncGoHasNoProviderLiterals enforces mnmb: the sync handlers branch on
// no provider. Per-provider chunk intake (line timestamps, first-message
// derivation and normalization, PR links, sidecar flags) comes from
// analytics.SessionProvider.Intake(), and the init default is
// models.DefaultSyncProvider. The allowlist is deliberately empty.
func TestSyncGoHasNoProviderLiterals(t *testing.T) {
	for _, file := range []string{"sync.go", "sync_read.go"} {
		assertNoProviderLiterals(t, file, "analytics.SessionProvider.Intake()")
	}
}
