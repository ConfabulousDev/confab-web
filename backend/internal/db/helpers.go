package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// IsInvalidUUIDError checks if the error is a PostgreSQL invalid UUID format error.
// Exported for use by sub-packages.
func IsInvalidUUIDError(err error) bool {
	return strings.Contains(err.Error(), "invalid input syntax for type uuid")
}

// IsSessionNotFound reports whether a sessions-row lookup error means the
// session does not exist for the caller: no matching row, or a session ID that
// is not a valid UUID. It is the one not-found mapper for session lookups;
// callers map a true result to ErrSessionNotFound.
func IsSessionNotFound(err error) bool {
	return errors.Is(err, sql.ErrNoRows) || IsInvalidUUIDError(err)
}

// IsUniqueViolation checks if the error is a PostgreSQL unique constraint violation.
// Exported for use by sub-packages.
func IsUniqueViolation(err error) bool {
	// PostgreSQL error code 23505 = unique_violation
	return strings.Contains(err.Error(), "23505") || strings.Contains(err.Error(), "unique constraint")
}

// repoNameRe takes the final `owner/repo` after the last `/` or `:`. It is the
// Go twin of the third regexp in repoExtractFromURL (repo_filter.go); (?s)
// makes `.` match newlines as Postgres' `.` does.
var repoNameRe = regexp.MustCompile(`(?s)^.*[/:]([^/:]+/[^/:]+)$`)

// RepoNameFromURL extracts `owner/repo` from a git remote URL: HTTPS, ssh://
// and scp-style (`git@host:owner/repo.git`), with or without `.git` and
// trailing slashes. It strips trailing slashes, then one `.git` suffix, then
// takes the final `owner/repo` after the last `/` or `:`; input with no such
// pair is returned after the first two steps. Byte-identical to the SQL
// fragment RepoExtractExpr — TestRepoExtractExpr_MatchesGoExtractor runs the
// shared RepoNameCases table through both.
// Examples:
//   - "https://github.com/ConfabulousDev/confab-web.git" -> "ConfabulousDev/confab-web"
//   - "git@github.com:ConfabulousDev/confab.git/" -> "ConfabulousDev/confab"
//   - "/home/me/repos/repo" -> "repos/repo"
func RepoNameFromURL(repoURL string) string {
	repoURL = strings.TrimSuffix(strings.TrimRight(repoURL, "/"), ".git")
	if m := repoNameRe.FindStringSubmatch(repoURL); m != nil {
		return m[1]
	}
	return repoURL
}

// ExtractRepoName is RepoNameFromURL returning a pointer, for nullable
// fields such as the session list's git_repo.
func ExtractRepoName(repoURL string) *string {
	name := RepoNameFromURL(repoURL)
	return &name
}

// UnmarshalSessionGitInfo unmarshals git_info JSONB bytes into the session's GitInfo field.
// Exported for use by sub-packages (session, access).
func UnmarshalSessionGitInfo(session *SessionDetail, gitInfoBytes []byte) error {
	if len(gitInfoBytes) > 0 {
		if err := json.Unmarshal(gitInfoBytes, &session.GitInfo); err != nil {
			return fmt.Errorf("failed to unmarshal git_info: %w", err)
		}
	}
	return nil
}

// LoadSessionSyncFiles loads sync files for a session from the database.
// Excludes todo files - they are transient state not useful for transcript history.
// Exported for use by sub-packages (session, access).
func LoadSessionSyncFiles(ctx context.Context, d *DB, session *SessionDetail) error {
	filesQuery := `
		SELECT file_name, file_type, last_synced_line, updated_at
		FROM sync_files
		WHERE session_id = $1 AND file_type != 'todo'
		ORDER BY file_type DESC, file_name ASC
	`

	rows, err := d.conn.QueryContext(ctx, filesQuery, session.ID)
	if err != nil {
		return fmt.Errorf("failed to query sync files: %w", err)
	}
	defer rows.Close()

	session.Files = make([]SyncFileDetail, 0)
	for rows.Next() {
		var file SyncFileDetail
		if err := rows.Scan(&file.FileName, &file.FileType, &file.LastSyncedLine, &file.UpdatedAt); err != nil {
			return fmt.Errorf("failed to scan sync file: %w", err)
		}
		session.Files = append(session.Files, file)
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("error iterating sync files: %w", err)
	}

	return nil
}

// SessionTitleExpr returns the SQL expression for a session's display title,
// given the sessions table alias: custom_title, then the Smart Recap
// suggested_session_title, then summary, then first_user_message — the same
// precedence (and empty-string skipping) the frontend's session list applies via
// getSessionTitle. Nullable when all four are null or empty.
func SessionTitleExpr(alias string) string {
	cols := []string{"custom_title", "suggested_session_title", "summary", "first_user_message"}
	parts := make([]string, len(cols))
	for i, c := range cols {
		parts[i] = "NULLIF(" + alias + "." + c + ", '')"
	}
	return "COALESCE(" + strings.Join(parts, ", ") + ")"
}
