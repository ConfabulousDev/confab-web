package db

import (
	"strings"
	"testing"
)

// TestSessionDetailScanTargets_MatchesColumnOrder pins the invariant that
// SessionDetailScanTargets returns one pointer per SessionDetailColumns entry,
// in the same order. database/sql would surface a count mismatch at Scan time,
// but a same-count reorder would silently scan values into the wrong fields.
func TestSessionDetailScanTargets_MatchesColumnOrder(t *testing.T) {
	var cols []string
	for c := range strings.SplitSeq(SessionDetailColumns, ",") {
		cols = append(cols, strings.TrimSpace(c))
	}

	var s SessionDetail
	var gitInfo []byte
	targets := SessionDetailScanTargets(&s, &gitInfo)

	want := map[string]any{
		"s.id":                      &s.ID,
		"s.external_id":             &s.ExternalID,
		"s.session_type":            &s.Provider,
		"s.custom_title":            &s.CustomTitle,
		"s.suggested_session_title": &s.SuggestedSessionTitle,
		"s.summary":                 &s.Summary,
		"s.first_user_message":      &s.FirstUserMessage,
		"s.first_seen":              &s.FirstSeen,
		"s.cwd":                     &s.CWD,
		"s.transcript_path":         &s.TranscriptPath,
		"s.git_info":                &gitInfo,
		"s.last_sync_at":            &s.LastSyncAt,
		"s.hostname":                &s.Hostname,
		"s.username":                &s.Username,
		"u.email":                   &s.OwnerEmail,
	}

	if len(targets) != len(cols) {
		t.Fatalf("got %d scan targets for %d columns", len(targets), len(cols))
	}
	if len(cols) != len(want) {
		t.Fatalf("SessionDetailColumns has %d columns, test expects %d: %v", len(cols), len(want), cols)
	}
	for i, col := range cols {
		exp, ok := want[col]
		if !ok {
			t.Errorf("column %d %q not covered by this test", i, col)
			continue
		}
		if targets[i] != exp {
			t.Errorf("column %d %q: scan target points at the wrong field", i, col)
		}
	}
}
