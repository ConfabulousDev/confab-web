package db

// RepoNameCase is one row of the shared repo-name extraction table.
type RepoNameCase struct {
	Name  string
	Input string
	Want  string
}

// RepoNameCases is the single case table for git-remote → owner/repo
// extraction. TestRepoNameFromURL runs it through the Go extractor and
// TestRepoExtractExpr_MatchesGoExtractor (repo_filter_integration_test.go)
// runs it through the SQL fragment, so the two cannot drift. Exported (from a
// _test.go file, so test builds only) because the integration test lives in
// package db_test.
var RepoNameCases = []RepoNameCase{
	{"https with .git", "https://github.com/org/repo.git", "org/repo"},
	{"https without .git", "https://github.com/org/repo", "org/repo"},
	{"https trailing slash", "https://github.com/org/repo/", "org/repo"},
	{"https double trailing slash", "https://github.com/org/repo//", "org/repo"},
	{"https .git then slash", "https://github.com/org/repo.git/", "org/repo"},
	{"https with credentials", "https://user:token@github.com/org/repo.git", "org/repo"},
	{"scp with user and .git", "git@github.com:org/repo.git", "org/repo"},
	{"scp with user without .git", "git@github.com:org/repo", "org/repo"},
	{"scp with user trailing slash", "git@github.com:org/repo/", "org/repo"},
	{"scp with user .git then slash", "git@github.com:org/repo.git/", "org/repo"},
	{"scp without user", "github.com:org/repo.git", "org/repo"},
	{"ssh scheme with port", "ssh://git@github.com:2222/org/repo.git", "org/repo"},
	{"ssh scheme without port", "ssh://git@github.com/org/repo.git", "org/repo"},
	{"self-hosted scp", "git@git.corp.example:team/repo.git", "team/repo"},
	{"gitlab nested groups keep last two segments", "https://gitlab.com/group/subgroup/repo.git", "subgroup/repo"},
	{"only one .git suffix stripped", "https://github.com/org/repo.git.git", "org/repo.git"},
	{"local path keeps last two segments", "/home/me/repos/repo", "repos/repo"},
	{"bare owner/repo falls through", "org/repo", "org/repo"},
	{"bare name falls through", "repo", "repo"},
	{"bare name trailing slash", "repo/", "repo"},
	{"non-url string falls through", "just-a-string", "just-a-string"},
	{"only slashes", "///", ""},
	{"empty", "", ""},
	// Postgres' `.` matches newlines; the Go regexp must too (the (?s) flag).
	{"embedded newline matches like SQL", "a\nb/org/repo", "org/repo"},
}
