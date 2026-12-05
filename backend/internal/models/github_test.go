package models

import "testing"

func TestParseGitHubURL(t *testing.T) {
	t.Run("parses PR URL", func(t *testing.T) {
		result, err := ParseGitHubURL("https://github.com/owner/repo/pull/123")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.LinkType != GitHubLinkTypePullRequest {
			t.Errorf("expected pull_request, got %s", result.LinkType)
		}
		if result.Owner != "owner" {
			t.Errorf("expected owner 'owner', got %s", result.Owner)
		}
		if result.Repo != "repo" {
			t.Errorf("expected repo 'repo', got %s", result.Repo)
		}
		if result.Ref != "123" {
			t.Errorf("expected ref '123', got %s", result.Ref)
		}
	})

	t.Run("parses commit URL", func(t *testing.T) {
		result, err := ParseGitHubURL("https://github.com/owner/repo/commit/abc123def")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.LinkType != GitHubLinkTypeCommit {
			t.Errorf("expected commit, got %s", result.LinkType)
		}
		if result.Ref != "abc123def" {
			t.Errorf("expected ref 'abc123def', got %s", result.Ref)
		}
	})

	t.Run("parses URL with HTTP", func(t *testing.T) {
		result, err := ParseGitHubURL("http://github.com/owner/repo/pull/456")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Ref != "456" {
			t.Errorf("expected ref '456', got %s", result.Ref)
		}
	})

	t.Run("fails for non-GitHub URL", func(t *testing.T) {
		_, err := ParseGitHubURL("https://gitlab.com/owner/repo/pull/123")
		if err == nil {
			t.Error("expected error for non-GitHub URL")
		}
	})

	t.Run("fails for GitHub URL without PR or commit", func(t *testing.T) {
		_, err := ParseGitHubURL("https://github.com/owner/repo")
		if err == nil {
			t.Error("expected error for non-PR/commit URL")
		}
	})

	t.Run("fails for issues URL", func(t *testing.T) {
		_, err := ParseGitHubURL("https://github.com/owner/repo/issues/123")
		if err == nil {
			t.Error("expected error for issues URL")
		}
	})
}
