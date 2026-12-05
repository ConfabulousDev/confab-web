package models

import (
	"fmt"
	"regexp"
)

// GitHub URL patterns
var (
	// Matches: https://github.com/owner/repo/pull/123
	prURLPattern = regexp.MustCompile(`^https?://github\.com/([^/]+)/([^/]+)/pull/(\d+)`)
	// Matches: https://github.com/owner/repo/commit/abc123
	commitURLPattern = regexp.MustCompile(`^https?://github\.com/([^/]+)/([^/]+)/commit/([a-f0-9]+)`)
)

// ParsedGitHubURL contains the parsed components of a GitHub URL
type ParsedGitHubURL struct {
	LinkType GitHubLinkType
	Owner    string
	Repo     string
	Ref      string // PR number or commit SHA
}

// ParseGitHubURL extracts owner, repo, and ref from a GitHub PR or commit URL
func ParseGitHubURL(url string) (*ParsedGitHubURL, error) {
	// Try PR pattern first
	if matches := prURLPattern.FindStringSubmatch(url); matches != nil {
		return &ParsedGitHubURL{
			LinkType: GitHubLinkTypePullRequest,
			Owner:    matches[1],
			Repo:     matches[2],
			Ref:      matches[3],
		}, nil
	}

	// Try commit pattern
	if matches := commitURLPattern.FindStringSubmatch(url); matches != nil {
		return &ParsedGitHubURL{
			LinkType: GitHubLinkTypeCommit,
			Owner:    matches[1],
			Repo:     matches[2],
			Ref:      matches[3],
		}, nil
	}

	return nil, fmt.Errorf("invalid GitHub URL: must be a PR or commit URL")
}
