package api

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/db"
)

// TestSanitizeContentDispositionFilename pins the behavior that the
// download endpoint emits a safe filename in the Content-Disposition header —
// stripping characters that could break header syntax (CR/LF/quotes) or be
// misinterpreted as a path by client tools (/, \, ..).
func TestSanitizeContentDispositionFilename(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"transcript.jsonl", "transcript.jsonl"},
		{"file with spaces.jsonl", "file_with_spaces.jsonl"},
		{"../../etc/passwd", ".._.._etc_passwd"},
		{"name\r\nInjected: yes", "name__Injected__yes"},
		{`evil";X-Injected: 1`, "evil__X-Injected__1"},
		{"", "download.txt"},
		{"中文.txt", "__.txt"},
	}
	for _, tc := range cases {
		got := sanitizeContentDispositionFilename(tc.in)
		if got != tc.want {
			t.Errorf("sanitize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestBuildCondensedMetadata_RepoFromAnyRemoteShape: metadata.repo is the
// owner/repo of the remote for HTTPS, SSH (scp-style) and ssh:// remotes,
// with or without .git and trailing slashes (h5c5; extraction is the shared
// db.RepoNameFromURL, whose full table lives in package db).
func TestBuildCondensedMetadata_RepoFromAnyRemoteShape(t *testing.T) {
	cases := []struct {
		repoURL string
		want    string
	}{
		{"https://github.com/org/repo.git", "org/repo"},
		{"https://github.com/org/repo", "org/repo"},
		{"https://github.com/org/repo/", "org/repo"},
		{"https://github.com/org/repo.git/", "org/repo"},
		{"git@github.com:org/repo.git", "org/repo"},
		{"git@github.com:org/repo/", "org/repo"},
		{"git@git.corp.example:team/repo.git", "team/repo"},
		{"ssh://git@github.com:2222/org/repo.git", "org/repo"},
		{"repo", "repo"},
	}
	for _, tc := range cases {
		meta := buildCondensedMetadata(&db.SessionDetail{GitInfo: map[string]any{"repo_url": tc.repoURL}}, 0)
		if meta.Repo == nil {
			t.Errorf("repo_url %q: Repo = nil, want %q", tc.repoURL, tc.want)
		} else if *meta.Repo != tc.want {
			t.Errorf("repo_url %q: Repo = %q, want %q", tc.repoURL, *meta.Repo, tc.want)
		}
	}
}

func TestTruncateTranscriptFromStart(t *testing.T) {
	transcript := `<transcript>
<user id="1">Hello world</user>
<assistant id="2">Hi there! How can I help?</assistant>
<user id="3">What is 2+2?</user>
<assistant id="4">The answer is 4.</assistant>
</transcript>`

	t.Run("no truncation when under limit", func(t *testing.T) {
		result := truncateTranscriptFromStart(transcript, len(transcript)+100)
		if result != transcript {
			t.Error("expected no truncation")
		}
	})

	t.Run("truncates from beginning preserving element boundaries", func(t *testing.T) {
		// Request only ~100 chars — should find a clean element boundary
		result := truncateTranscriptFromStart(transcript, 100)
		if !strings.Contains(result, "[Transcript truncated") {
			t.Error("expected truncation header")
		}
		// Should start at an element boundary
		if !strings.Contains(result, "<user ") && !strings.Contains(result, "<assistant ") {
			t.Error("expected result to contain a complete element start")
		}
	})

	t.Run("exact length returns unchanged", func(t *testing.T) {
		result := truncateTranscriptFromStart(transcript, len(transcript))
		if result != transcript {
			t.Error("expected no truncation at exact length")
		}
	})
}

func TestBuildCondensedMetadata_TitlePriority(t *testing.T) {
	custom, suggested, summary, first, empty := "custom", "suggested", "summary", "first message", ""
	tests := []struct {
		name    string
		session db.SessionDetail
		want    string
	}{
		{"custom wins", db.SessionDetail{CustomTitle: &custom, SuggestedSessionTitle: &suggested, Summary: &summary, FirstUserMessage: &first}, "custom"},
		{"suggested over summary", db.SessionDetail{SuggestedSessionTitle: &suggested, Summary: &summary, FirstUserMessage: &first}, "suggested"},
		{"summary over first message", db.SessionDetail{Summary: &summary, FirstUserMessage: &first}, "summary"},
		{"first message last", db.SessionDetail{FirstUserMessage: &first}, "first message"},
		{"no title sources", db.SessionDetail{}, ""},
		{"empty custom falls through to suggested", db.SessionDetail{CustomTitle: &empty, SuggestedSessionTitle: &suggested, Summary: &summary}, "suggested"},
		{"empty custom and suggested fall through to summary", db.SessionDetail{CustomTitle: &empty, SuggestedSessionTitle: &empty, Summary: &summary}, "summary"},
		{"empty summary falls through to first message", db.SessionDetail{Summary: &empty, FirstUserMessage: &first}, "first message"},
		{"all empty", db.SessionDetail{CustomTitle: &empty, SuggestedSessionTitle: &empty, Summary: &empty, FirstUserMessage: &empty}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := buildCondensedMetadata(&tt.session, 0).Title; got != tt.want {
				t.Errorf("Title = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildCondensedMetadata_Fields(t *testing.T) {
	firstSeen := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	lastSync := firstSeen.Add(time.Hour)
	session := &db.SessionDetail{
		ID:         "sess-1",
		ExternalID: "ext-1",
		FirstSeen:  firstSeen,
		LastSyncAt: &lastSync,
		GitInfo:    map[string]any{"repo_url": "https://github.com/org/repo.git", "branch": "main"},
	}
	meta := buildCondensedMetadata(session, 123)
	if meta.SessionID != "sess-1" || meta.ExternalID != "ext-1" || meta.TotalLines != 123 {
		t.Errorf("identity fields = %q/%q/%d", meta.SessionID, meta.ExternalID, meta.TotalLines)
	}
	if !meta.FirstSeen.Equal(firstSeen) || meta.LastSyncAt == nil || !meta.LastSyncAt.Equal(lastSync) {
		t.Errorf("timestamps = %v / %v", meta.FirstSeen, meta.LastSyncAt)
	}
	if meta.Repo == nil || *meta.Repo != "org/repo" {
		t.Errorf("Repo = %v, want org/repo", meta.Repo)
	}
	if meta.Branch == nil || *meta.Branch != "main" {
		t.Errorf("Branch = %v, want main", meta.Branch)
	}

	// Missing / empty / non-map git_info leaves repo and branch unset
	// (both are omitempty on the wire).
	for _, gi := range []any{nil, map[string]any{"repo_url": "", "branch": ""}, "not-a-map"} {
		m := buildCondensedMetadata(&db.SessionDetail{GitInfo: gi}, 0)
		if m.Repo != nil || m.Branch != nil {
			t.Errorf("GitInfo=%#v: Repo=%v Branch=%v, want both nil", gi, m.Repo, m.Branch)
		}
	}
}

func TestConvertSmartRecap(t *testing.T) {
	computed := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	card := &analytics.SmartRecapCardRecord{
		Recap:            "did things",
		WentWell:         []analytics.AnnotatedItem{{Text: "a", MessageID: "m1"}, {Text: "b"}},
		WentBad:          []analytics.AnnotatedItem{{Text: "c"}},
		HumanSuggestions: []analytics.AnnotatedItem{},
		ComputedAt:       computed,
	}
	got := convertSmartRecap(card)
	if got.Recap != "did things" {
		t.Errorf("Recap = %q", got.Recap)
	}
	if !slices.Equal(got.WentWell, []string{"a", "b"}) || !slices.Equal(got.WentBad, []string{"c"}) {
		t.Errorf("WentWell/WentBad = %v / %v", got.WentWell, got.WentBad)
	}
	// Empty and nil item lists both map to nil so the omitempty suggestion
	// fields drop off the wire.
	if got.HumanSuggestions != nil || got.EnvironmentSuggestions != nil || got.DefaultContextSuggestions != nil {
		t.Errorf("suggestions = %v / %v / %v, want all nil", got.HumanSuggestions, got.EnvironmentSuggestions, got.DefaultContextSuggestions)
	}
	if got.ComputedAt != "2026-03-04T05:06:07Z" {
		t.Errorf("ComputedAt = %q, want RFC3339", got.ComputedAt)
	}
}
