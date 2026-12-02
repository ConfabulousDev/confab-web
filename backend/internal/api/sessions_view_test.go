package api

import (
	"slices"
	"testing"
)

func TestParseCommaSeparated(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  []string
	}{
		{"empty", "", nil},
		{"only separators and spaces", " , ,, ", nil},
		{"single", "org/repo", []string{"org/repo"}},
		{"trims and drops empties", " a , ,b,, c ", []string{"a", "b", "c"}},
		{"keeps duplicates and case", "A,a,A", []string{"A", "a", "A"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseCommaSeparated(tt.value)
			if !slices.Equal(got, tt.want) {
				t.Errorf("parseCommaSeparated(%q) = %#v, want %#v", tt.value, got, tt.want)
			}
			if tt.want == nil && got != nil {
				t.Errorf("parseCommaSeparated(%q) = %#v, want nil (not an empty slice)", tt.value, got)
			}
		})
	}
}

func TestParseProviders(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    []string
		wantErr bool
	}{
		{"empty is nil", "", nil, false},
		{"blank entries only is nil", " , ", nil, false},
		{"canonical", "claude-code,codex", []string{"claude-code", "codex"}, false},
		{"case-insensitive", "Claude-Code, CODEX", []string{"claude-code", "codex"}, false},
		{"legacy DB form with a space is rejected", "Claude Code", nil, true},
		{"unknown provider is rejected", "codex,gemini", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseProviders(tt.value)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseProviders(%q) error = %v, wantErr %v", tt.value, err, tt.wantErr)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("parseProviders(%q) = %#v, want %#v", tt.value, got, tt.want)
			}
		})
	}
}
