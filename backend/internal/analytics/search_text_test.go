package analytics

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSearchTextBuilder(t *testing.T) {
	tests := []struct {
		name     string
		maxBytes int
		adds     []string
		want     string
	}{
		{name: "no writes", maxBytes: 10, adds: nil, want: ""},
		{name: "empty strings are skipped, no stray separators", maxBytes: 10, adds: []string{"", "a", "", "b", ""}, want: "a\nb"},
		{name: "exactly at cap including separator", maxBytes: 5, adds: []string{"ab", "cd"}, want: "ab\ncd"},
		{name: "overflow truncates the tail", maxBytes: 6, adds: []string{"ab", "cdefg"}, want: "ab\ncde"},
		{name: "writes after full are dropped", maxBytes: 6, adds: []string{"ab", "cdefg", "h"}, want: "ab\ncde"},
		{name: "first chunk over cap is truncated without separator", maxBytes: 3, adds: []string{"abcdef"}, want: "abc"},
		{name: "first chunk exactly at cap", maxBytes: 3, adds: []string{"abc"}, want: "abc"},
		// used=2, 2+1+2 > 3, remaining = 1: only the separator would fit, so
		// nothing is written and the next text is never glued onto "ab".
		{name: "one byte left writes nothing rather than gluing", maxBytes: 3, adds: []string{"ab", "cd"}, want: "ab"},
		{name: "one byte left before a one-byte text writes nothing", maxBytes: 3, adds: []string{"ab", "c"}, want: "ab"},
		// used=1, remaining = 2: the separator plus one byte of text.
		{name: "two bytes left writes separator and one byte", maxBytes: 3, adds: []string{"a", "bcd"}, want: "a\nb"},
		{name: "first chunk one byte over cap", maxBytes: 3, adds: []string{"abcd"}, want: "abc"},
		// used=3 == cap: remaining 0, nothing more is written.
		{name: "full after exact fill", maxBytes: 3, adds: []string{"abc", "d"}, want: "abc"},
		// "é" is 2 bytes: cutting at byte 3 would split it, so the cut backs
		// up to the rune start.
		{name: "truncation backs up to a rune boundary", maxBytes: 4, adds: []string{"a", "bé"}, want: "a\nb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newSearchTextBuilder(tt.maxBytes)
			for _, s := range tt.adds {
				b.Add(s)
			}
			got := b.String()
			if got != tt.want {
				t.Errorf("String() = %q, want %q", got, tt.want)
			}
			if len(got) > tt.maxBytes {
				t.Errorf("len = %d exceeds maxBytes %d", len(got), tt.maxBytes)
			}
			if !utf8.ValidString(got) {
				t.Errorf("output is not valid UTF-8: %q", got)
			}
		})
	}
}

// TestSearchTextBuilder_MultibyteAtCap fills to just under the cap with
// 3-byte runes so the final write must back up across a multi-byte rune.
func TestSearchTextBuilder_MultibyteAtCap(t *testing.T) {
	b := newSearchTextBuilder(10)
	b.Add(strings.Repeat("€", 5)) // 15 bytes, cap 10 → 3 whole runes (9 bytes)
	got := b.String()
	if got != "€€€" {
		t.Errorf("String() = %q, want %q", got, "€€€")
	}
	b.Add("x")
	if b.String() != "€€€" {
		t.Errorf("write after full changed output to %q", b.String())
	}
}
