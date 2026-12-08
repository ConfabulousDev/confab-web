package db

import (
	"slices"
	"testing"
)

// TestIsKnownCardTableName pins the SQL-interpolation gate: every card table is
// accepted, while the non-table session_title target, near-misses, and SQL
// payloads are rejected.
func TestIsKnownCardTableName(t *testing.T) {
	for _, name := range AllCardTableNames {
		if !IsKnownCardTableName(name) {
			t.Errorf("IsKnownCardTableName(%q) = false, want true", name)
		}
	}
	for _, name := range []string{
		SessionTitleInvalidationTarget,
		"",
		"session_card_",
		"SESSION_CARD_TOKENS",
		"session_card_tokens", // the retired v1 tokens table (x7tv)
		"session_card_tokens; DROP TABLE sessions",
		"sessions",
	} {
		if IsKnownCardTableName(name) {
			t.Errorf("IsKnownCardTableName(%q) = true, want false", name)
		}
	}
}

// TestIsKnownInvalidationTarget: the invalidation allowlist is exactly the card
// tables plus session_title.
func TestIsKnownInvalidationTarget(t *testing.T) {
	if got, want := len(AllInvalidationTargets), len(AllCardTableNames)+1; got != want {
		t.Fatalf("len(AllInvalidationTargets) = %d, want %d", got, want)
	}
	for _, name := range append(slices.Clone(AllCardTableNames), SessionTitleInvalidationTarget) {
		if !IsKnownInvalidationTarget(name) {
			t.Errorf("IsKnownInvalidationTarget(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"", "session_titles", "sessions"} {
		if IsKnownInvalidationTarget(name) {
			t.Errorf("IsKnownInvalidationTarget(%q) = true, want false", name)
		}
	}
}

// TestAllInvalidationTargets_DoesNotAliasCardTables: appending to
// AllInvalidationTargets' backing array must never write into AllCardTableNames.
func TestAllInvalidationTargets_DoesNotAliasCardTables(t *testing.T) {
	if len(AllCardTableNames) == 0 {
		t.Fatal("AllCardTableNames is empty")
	}
	if &AllInvalidationTargets[0] == &AllCardTableNames[0] {
		t.Error("AllInvalidationTargets shares AllCardTableNames' backing array; build it from a clone")
	}
	if got := AllInvalidationTargets[len(AllInvalidationTargets)-1]; got != SessionTitleInvalidationTarget {
		t.Errorf("last invalidation target = %q, want %q (wire order: card tables, then session_title)", got, SessionTitleInvalidationTarget)
	}
}
