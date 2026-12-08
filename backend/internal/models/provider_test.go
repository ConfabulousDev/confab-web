package models

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

// TestProviderCanonicalConstants locks the wire values of the canonical
// provider constants. These strings appear in sessions.session_type and
// in API responses; changing them is a wire break and must be intentional.
func TestProviderCanonicalConstants(t *testing.T) {
	if ProviderClaudeCode != "claude-code" {
		t.Errorf("ProviderClaudeCode = %q, want %q", ProviderClaudeCode, "claude-code")
	}
	if ProviderCodex != "codex" {
		t.Errorf("ProviderCodex = %q, want %q", ProviderCodex, "codex")
	}
	if ProviderClaudeCodeLegacy != "Claude Code" {
		t.Errorf("ProviderClaudeCodeLegacy = %q, want %q", ProviderClaudeCodeLegacy, "Claude Code")
	}
	if ProviderOpencode != "opencode" {
		t.Errorf("ProviderOpencode = %q, want %q", ProviderOpencode, "opencode")
	}
	if ProviderCursor != "cursor" {
		t.Errorf("ProviderCursor = %q, want %q", ProviderCursor, "cursor")
	}
}

// TestCanonicalProvidersExcludesLegacy asserts that CanonicalProviders
// contains only canonical forms. CanonicalProviders is the wire-input
// allowlist (validation.ValidateProvider, filter UI enum); legacy values
// must NOT be acceptable inputs from clients.
func TestCanonicalProvidersExcludesLegacy(t *testing.T) {
	want := []string{ProviderClaudeCode, ProviderCodex, ProviderOpencode, ProviderCursor}
	if !reflect.DeepEqual(CanonicalProviders, want) {
		t.Errorf("CanonicalProviders = %v, want %v (deterministic order required)", CanonicalProviders, want)
	}
	for legacy := range LegacyAliases {
		for _, c := range CanonicalProviders {
			if c == legacy {
				t.Errorf("CanonicalProviders contains legacy alias %q; legacy values must not be accepted on the wire", legacy)
			}
		}
	}
}

// TestAllowedProvidersInSyncWithCanonicalAndLegacy guards the invariant
// that the SQL allowlist exactly equals CanonicalProviders ∪ keys(LegacyAliases).
// This is the compile-time check (well, test-time) that catches the case
// where someone adds a constant but forgets to extend AllowedProviders.
func TestAllowedProvidersInSyncWithCanonicalAndLegacy(t *testing.T) {
	got := append([]string{}, AllowedProviders...)
	sort.Strings(got)

	want := append([]string{}, CanonicalProviders...)
	for legacy := range LegacyAliases {
		want = append(want, legacy)
	}
	sort.Strings(want)

	if !reflect.DeepEqual(got, want) {
		t.Errorf("AllowedProviders out of sync with CanonicalProviders ∪ keys(LegacyAliases)\n  got  (sorted): %v\n  want (sorted): %v", got, want)
	}
}

// TestNormalizeProvider locks the legacy → canonical mapping plus the
// passthrough rule for unknown values. Passthrough (not erroring) means a
// future provider whose name we don't yet know flows through analytics
// without accidentally collapsing to claude-code.
func TestNormalizeProvider(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"claude-code", "claude-code"},
		{"Claude Code", "claude-code"},
		{"codex", "codex"},
		{"cursor", "cursor"},
		{"unknown-provider", "unknown-provider"},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := NormalizeProvider(tt.in); got != tt.want {
				t.Errorf("NormalizeProvider(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestExpandWithAliases — moved from
// backend/internal/db/session/expand_provider_legacy_test.go (CF-393).
// Locks the canonical → (canonical + legacy) expansion rule used by
// `session_type = ANY(...)` queries. Result fed into ANY; order does not
// matter, so the test compares sorted slices.
func TestExpandWithAliases(t *testing.T) {
	tests := []struct {
		name  string
		input []string
		want  []string
	}{
		{
			name:  "empty input returns empty",
			input: nil,
			want:  []string{},
		},
		{
			name:  "claude-code expands to canonical plus legacy",
			input: []string{"claude-code"},
			want:  []string{"claude-code", "Claude Code"},
		},
		{
			name:  "codex has no legacy form, passes through",
			input: []string{"codex"},
			want:  []string{"codex"},
		},
		{
			name:  "both providers includes both, plus claude-code legacy",
			input: []string{"claude-code", "codex"},
			want:  []string{"claude-code", "Claude Code", "codex"},
		},
		{
			name:  "ordering of inputs does not change the canonical/legacy expansion",
			input: []string{"codex", "claude-code"},
			want:  []string{"codex", "claude-code", "Claude Code"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExpandWithAliases(tt.input)
			gotSorted := append([]string{}, got...)
			wantSorted := append([]string{}, tt.want...)
			sort.Strings(gotSorted)
			sort.Strings(wantSorted)
			if !reflect.DeepEqual(gotSorted, wantSorted) {
				t.Errorf("ExpandWithAliases(%v) = %v, want %v (order-insensitive)",
					tt.input, got, tt.want)
			}
		})
	}
}

// TestDefaultSyncProvider pins the provider recorded when an older CLI omits
// `provider` on sync init: those CLIs only ever synced Claude Code sessions.
func TestDefaultSyncProvider(t *testing.T) {
	if DefaultSyncProvider != ProviderClaudeCode {
		t.Errorf("DefaultSyncProvider = %q, want %q", DefaultSyncProvider, ProviderClaudeCode)
	}
}

// TestProviderDisplayName pins the human-facing provider labels used in
// share-invitation emails (3pfh): every canonical provider has one, the legacy
// alias resolves to its canonical label, and anything else misses.
func TestProviderDisplayName(t *testing.T) {
	for _, tc := range []struct {
		provider string
		want     string
	}{
		{ProviderClaudeCode, "Claude Code"},
		{ProviderCodex, "Codex"},
		{ProviderOpencode, "OpenCode"},
		{ProviderCursor, "Cursor"},
		{ProviderClaudeCodeLegacy, "Claude Code"},
	} {
		got, ok := ProviderDisplayName(tc.provider)
		if !ok || got != tc.want {
			t.Errorf("ProviderDisplayName(%q) = (%q, %v), want (%q, true)", tc.provider, got, ok, tc.want)
		}
	}
	for _, unknown := range []string{"", "windsurf", "Codex", "CLAUDE-CODE"} {
		if got, ok := ProviderDisplayName(unknown); ok || got != "" {
			t.Errorf("ProviderDisplayName(%q) = (%q, %v), want (\"\", false)", unknown, got, ok)
		}
	}
}

// TestProviderDisplayNamesCoverCanonicalProviders: the label map has exactly
// one entry per canonical provider, so adding a provider without a label fails.
func TestProviderDisplayNamesCoverCanonicalProviders(t *testing.T) {
	got := make([]string, 0, len(providerDisplayNames))
	for p := range providerDisplayNames {
		got = append(got, p)
	}
	want := append([]string{}, CanonicalProviders...)
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("providerDisplayNames keys = %v, want CanonicalProviders %v", got, want)
	}
}

// TestCanonicalProvidersMatchSharedFixture loads the repo-root
// testdata/providers.json, which frontend/src/utils/providers.test.ts also
// asserts against PROVIDER_VALUES, so the Go and TypeScript provider lists
// can't drift apart. Order-sensitive: filter UIs show providers in this order.
func TestCanonicalProvidersMatchSharedFixture(t *testing.T) {
	path := filepath.Join("..", "..", "..", "testdata", "providers.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read shared provider fixture %s: %v", path, err)
	}
	var fixture struct {
		Providers []string `json:"providers"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("parse shared provider fixture: %v", err)
	}
	if len(fixture.Providers) == 0 {
		t.Fatal("shared provider fixture lists no providers")
	}
	if !reflect.DeepEqual(CanonicalProviders, fixture.Providers) {
		t.Errorf("CanonicalProviders = %v, want testdata/providers.json %v (update the fixture and frontend PROVIDER_VALUES together)",
			CanonicalProviders, fixture.Providers)
	}
}
