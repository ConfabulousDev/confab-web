package analytics

import (
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/models"
)

// providerIntake returns the registered provider's intake declaration.
func providerIntake(t *testing.T, provider string) IntakeSpec {
	t.Helper()
	sp, err := ProviderFor(provider)
	if err != nil {
		t.Fatalf("ProviderFor(%q): %v", provider, err)
	}
	return sp.Intake()
}

// TestProviderIntake pins every provider's chunk-intake declaration (mnmb).
// Intake() is a required SessionProvider method so a new provider cannot
// silently inherit another provider's line parsers; this table pins today's
// choices and fails when a canonical provider is missing from it.
func TestProviderIntake(t *testing.T) {
	type want struct {
		lineTimestamp, firstUserMessage, normalize, prLink bool
		acceptsCodexRollout, persistsModelSidecar          bool
	}
	table := map[string]want{
		models.ProviderClaudeCode: {lineTimestamp: true, prLink: true},
		models.ProviderCodex:      {lineTimestamp: true, firstUserMessage: true, acceptsCodexRollout: true},
		models.ProviderOpencode:   {lineTimestamp: true},
		models.ProviderCursor:     {normalize: true, persistsModelSidecar: true},
	}
	for _, p := range models.CanonicalProviders {
		if _, ok := table[p]; !ok {
			t.Errorf("canonical provider %q has no row in TestProviderIntake: decide its Intake() and pin it here", p)
		}
	}
	for provider, w := range table {
		t.Run(provider, func(t *testing.T) {
			spec := providerIntake(t, provider)
			check := func(field string, got, want bool) {
				if got != want {
					t.Errorf("Intake().%s set = %v, want %v", field, got, want)
				}
			}
			check("LineTimestamp", spec.LineTimestamp != nil, w.lineTimestamp)
			check("FirstUserMessage", spec.FirstUserMessage != nil, w.firstUserMessage)
			check("NormalizeFirstUserMessage", spec.NormalizeFirstUserMessage != nil, w.normalize)
			check("PRLink", spec.PRLink != nil, w.prLink)
			check("AcceptsCodexRollout", spec.AcceptsCodexRollout, w.acceptsCodexRollout)
			check("PersistsModelSidecar", spec.PersistsModelSidecar, w.persistsModelSidecar)
		})
	}
}

// TestProviderIntakeHooks checks each provider gets the parser that matches
// its line shape, not merely a non-nil one.
func TestProviderIntakeHooks(t *testing.T) {
	const (
		isoLine      = `{"type":"assistant","timestamp":"2025-01-15T11:30:00.000Z"}`
		openCodeLine = `{"info":{"id":"msg_01","role":"assistant","time":{"created":1717689600000}},"parts":[]}`
		prLinkLine   = `{"type":"pr-link","prNumber":44,"prUrl":"https://github.com/owner/repo/pull/44","prRepository":"owner/repo"}`
		codexUser    = `{"timestamp":"2026-05-13T01:00:00.000Z","type":"event_msg","payload":{"type":"user_message","message":"fix it"}}`
	)
	spec := func(p string) IntakeSpec { return providerIntake(t, p) }

	for _, p := range []string{models.ProviderClaudeCode, models.ProviderClaudeCodeLegacy, models.ProviderCodex} {
		ts := spec(p).LineTimestamp
		if ts(isoLine) == nil {
			t.Errorf("%s: LineTimestamp(top-level ISO line) = nil, want a time", p)
		}
		if got := ts(openCodeLine); got != nil {
			t.Errorf("%s: LineTimestamp(info.time.created line) = %v, want nil", p, got)
		}
	}

	oc := spec(models.ProviderOpencode).LineTimestamp
	if got := oc(openCodeLine); got == nil || got.UnixMilli() != 1717689600000 {
		t.Errorf("opencode: LineTimestamp(info.time.created line) = %v, want 1717689600000ms", got)
	}
	if got := oc(isoLine); got != nil {
		t.Errorf("opencode: LineTimestamp(top-level ISO line) = %v, want nil", got)
	}

	if link := spec(models.ProviderClaudeCode).PRLink(prLinkLine); link == nil || link.Ref != "44" {
		t.Errorf("claude-code: PRLink(pr-link line) = %+v, want ref 44", link)
	}
	if got := spec(models.ProviderCodex).FirstUserMessage(codexUser); got != "fix it" {
		t.Errorf("codex: FirstUserMessage(user_message line) = %q, want %q", got, "fix it")
	}
	if got := spec(models.ProviderCursor).NormalizeFirstUserMessage("<user_query>hi</user_query>"); got != "hi" {
		t.Errorf("cursor: NormalizeFirstUserMessage(envelope) = %q, want %q", got, "hi")
	}
}

// TestISOLineTimestamp pins the helper's schema-agnostic behavior.
// Both Claude Code transcript lines and Codex rollout lines carry a top-level
// ISO-8601 "timestamp" field; the helper must parse either without provider
// knowledge. CF-355: regression guard so a future "tighten with a type check"
// refactor cannot silently break Codex last-message-at tracking.
func TestISOLineTimestamp(t *testing.T) {
	// want is RFC3339Nano; empty string means "expect nil".
	tests := []struct {
		name string
		line string
		want string
	}{
		{
			name: "claude code transcript line",
			line: `{"type":"assistant","timestamp":"2025-01-15T11:30:00.000Z","message":{"role":"assistant","content":"hi"}}`,
			want: "2025-01-15T11:30:00.000Z",
		},
		{
			name: "codex session_meta line",
			line: `{"timestamp":"2026-05-13T01:00:00.000Z","type":"session_meta","payload":{"id":"abc","cwd":"/p"}}`,
			want: "2026-05-13T01:00:00.000Z",
		},
		{
			name: "codex response_item line",
			line: `{"timestamp":"2026-05-13T01:00:00.300Z","type":"response_item","payload":{"type":"message","role":"developer","content":[]}}`,
			want: "2026-05-13T01:00:00.300Z",
		},
		{
			name: "missing timestamp field",
			line: `{"type":"summary","summary":"hello"}`,
		},
		{
			name: "empty timestamp value",
			line: `{"type":"user","timestamp":""}`,
		},
		{
			name: "malformed timestamp value",
			line: `{"type":"user","timestamp":"not-a-date"}`,
		},
		{
			name: "malformed json",
			line: `{"timestamp":"2026-05-13T01:00:00.000Z","type":`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isoLineTimestamp(tt.line)
			if tt.want == "" {
				if got != nil {
					t.Errorf("isoLineTimestamp() = %v, want nil", got)
				}
				return
			}
			want, err := time.Parse(time.RFC3339Nano, tt.want)
			if err != nil {
				t.Fatalf("test fixture: bad RFC3339Nano %q: %v", tt.want, err)
			}
			if got == nil {
				t.Fatalf("isoLineTimestamp() = nil, want %v", want)
			}
			if !got.Equal(want) {
				t.Errorf("isoLineTimestamp() = %v, want %v", got, want)
			}
		})
	}
}
