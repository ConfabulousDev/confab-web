package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// TestRepoNameFromURL pins the canonical git-remote → owner/repo extractor on
// the shared RepoNameCases table (HTTPS, SSH, scp, trailing slashes, .git).
func TestRepoNameFromURL(t *testing.T) {
	for _, c := range RepoNameCases {
		t.Run(c.Name, func(t *testing.T) {
			if got := RepoNameFromURL(c.Input); got != c.Want {
				t.Errorf("RepoNameFromURL(%q) = %q, want %q", c.Input, got, c.Want)
			}
		})
	}
}

// TestExtractRepoName_DelegatesToRepoNameFromURL: the *string wrapper used by
// the session list must return exactly what RepoNameFromURL returns.
func TestExtractRepoName_DelegatesToRepoNameFromURL(t *testing.T) {
	for _, c := range RepoNameCases {
		t.Run(c.Name, func(t *testing.T) {
			got := ExtractRepoName(c.Input)
			if got == nil {
				t.Fatalf("ExtractRepoName(%q) returned nil", c.Input)
			}
			if *got != c.Want {
				t.Errorf("ExtractRepoName(%q) = %q, want %q", c.Input, *got, c.Want)
			}
		})
	}
}

func TestIsInvalidUUIDError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"matches pg error string", errors.New(`pq: invalid input syntax for type uuid: "bogus"`), true},
		{"unrelated error", errors.New("ECONNREFUSED"), false},
		{"empty-ish error message", errors.New("some other error"), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := IsInvalidUUIDError(c.err); got != c.want {
				t.Errorf("IsInvalidUUIDError(%v) = %v, want %v", c.err, got, c.want)
			}
		})
	}
}

// TestIsSessionNotFound pins the one not-found mapper for sessions-row
// lookups: no row and a malformed (non-UUID) id both mean "not found".
func TestIsSessionNotFound(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"no rows", sql.ErrNoRows, true},
		{"wrapped no rows", fmt.Errorf("lookup: %w", sql.ErrNoRows), true},
		{"invalid uuid", errors.New(`ERROR: invalid input syntax for type uuid: "not-a-uuid" (SQLSTATE 22P02)`), true},
		{"unrelated error", errors.New("connection refused"), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := IsSessionNotFound(c.err); got != c.want {
				t.Errorf("IsSessionNotFound(%v) = %v, want %v", c.err, got, c.want)
			}
		})
	}
}

func TestIsUniqueViolation(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"pg code 23505", errors.New("ERROR: duplicate key value violates SQLSTATE 23505"), true},
		{"phrase match", errors.New("duplicate key value violates unique constraint"), true},
		{"unrelated", errors.New("not found"), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := IsUniqueViolation(c.err); got != c.want {
				t.Errorf("IsUniqueViolation(%v) = %v, want %v", c.err, got, c.want)
			}
		})
	}
}

func TestUnmarshalSessionGitInfo_PopulatesField(t *testing.T) {
	session := &SessionDetail{}
	gitInfo := map[string]any{
		"repo_url": "https://github.com/example/repo",
		"branch":   "main",
	}
	raw, err := json.Marshal(gitInfo)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := UnmarshalSessionGitInfo(session, raw); err != nil {
		t.Fatalf("UnmarshalSessionGitInfo returned error: %v", err)
	}
	if session.GitInfo == nil {
		t.Fatal("GitInfo not populated")
	}
	asMap, ok := session.GitInfo.(map[string]any)
	if !ok {
		t.Fatalf("GitInfo is %T, want map[string]any", session.GitInfo)
	}
	if asMap["repo_url"] != "https://github.com/example/repo" {
		t.Errorf("repo_url = %v", asMap["repo_url"])
	}
}

func TestUnmarshalSessionGitInfo_EmptyIsNoop(t *testing.T) {
	session := &SessionDetail{}
	if err := UnmarshalSessionGitInfo(session, nil); err != nil {
		t.Errorf("expected nil error for nil bytes, got %v", err)
	}
	if session.GitInfo != nil {
		t.Error("GitInfo should remain nil for empty input")
	}
}

func TestUnmarshalSessionGitInfo_InvalidJSON(t *testing.T) {
	session := &SessionDetail{}
	err := UnmarshalSessionGitInfo(session, []byte("not-json"))
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
	if !strings.Contains(err.Error(), "failed to unmarshal git_info") {
		t.Errorf("error message should mention git_info, got: %v", err)
	}
}
