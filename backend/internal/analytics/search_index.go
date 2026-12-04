package analytics

import (
	"context"
	"crypto/md5"
	"database/sql"
	"fmt"
	"strings"
)

const maxUserMessagesBytes = 500 * 1024 // 500KB

// SearchIndexContent holds the three weighted text components for the search index.
type SearchIndexContent struct {
	MetadataText     string // Weight A: titles, summary, first user message
	RecapText        string // Weight B: smart recap content
	UserMessagesText string // Weight C: human messages from transcript
	MetadataHash     string // MD5 hash of metadata fields for change detection
}

// CombinedText returns all text concatenated for storage in content_text.
func (c *SearchIndexContent) CombinedText() string {
	parts := make([]string, 0, 3)
	if c.MetadataText != "" {
		parts = append(parts, c.MetadataText)
	}
	if c.RecapText != "" {
		parts = append(parts, c.RecapText)
	}
	if c.UserMessagesText != "" {
		parts = append(parts, c.UserMessagesText)
	}
	return strings.Join(parts, "\n")
}

// extractSearchContent builds the search index content for a session: metadata
// (Weight A) is queried from the sessions table; the smart recap (Weight B) is
// loaded through store.GetSmartRecapCard and flattened by
// SmartRecapCardRecord.SearchText; userMessagesText is the provider's
// pre-extracted Weight C text (SessionProvider.SearchText).
func extractSearchContent(ctx context.Context, db *sql.DB, store *Store, sessionID string, userMessagesText string) (*SearchIndexContent, error) {
	content := &SearchIndexContent{}

	// Weight A: metadata from sessions table
	metadataText, metadataHash, err := extractMetadata(ctx, db, sessionID)
	if err != nil {
		return nil, fmt.Errorf("extracting metadata: %w", err)
	}
	content.MetadataText = sanitizeSearchText(metadataText)
	content.MetadataHash = metadataHash

	// Weight B: smart recap (nil card when the session has none)
	recap, err := store.GetSmartRecapCard(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("extracting recap: %w", err)
	}
	content.RecapText = sanitizeSearchText(recap.SearchText())

	// Weight C: user messages from transcript
	content.UserMessagesText = sanitizeSearchText(userMessagesText)

	return content, nil
}

// extractMetadata queries session metadata fields and computes their MD5 hash.
func extractMetadata(ctx context.Context, db *sql.DB, sessionID string) (text, hash string, err error) {
	var customTitle, suggestedTitle, summary, firstMsg sql.NullString
	query := `SELECT custom_title, suggested_session_title, summary, first_user_message FROM sessions WHERE id = $1`
	err = db.QueryRowContext(ctx, query, sessionID).Scan(&customTitle, &suggestedTitle, &summary, &firstMsg)
	if err != nil {
		return "", "", err
	}

	parts := make([]string, 0, 4)
	if customTitle.Valid && customTitle.String != "" {
		parts = append(parts, customTitle.String)
	}
	if suggestedTitle.Valid && suggestedTitle.String != "" {
		parts = append(parts, suggestedTitle.String)
	}
	if summary.Valid && summary.String != "" {
		parts = append(parts, summary.String)
	}
	if firstMsg.Valid && firstMsg.String != "" {
		parts = append(parts, firstMsg.String)
	}

	text = strings.Join(parts, "\n")

	// Hash for change detection: MD5 of concatenated raw values (empty string for NULL)
	hashInput := customTitle.String + "|" + suggestedTitle.String + "|" + summary.String + "|" + firstMsg.String
	hash = fmt.Sprintf("%x", md5.Sum([]byte(hashInput)))

	return text, hash, nil
}

// userMessagesBuilder accumulates the Claude Weight C search text (human
// messages only; tool results, skill expansions, and command expansions are
// skipped) incrementally across files, truncated at maxUserMessagesBytes by
// the shared searchTextBuilder. The zero value is ready to use: call
// ProcessFile for each transcript file, then Finish to get the result.
type userMessagesBuilder struct {
	inner *searchTextBuilder // created on first use
}

// ProcessFile adds human messages from a transcript file.
func (u *userMessagesBuilder) ProcessFile(tf *TranscriptFile) {
	if u.inner == nil {
		u.inner = newSearchTextBuilder(maxUserMessagesBytes)
	}
	for _, line := range tf.Lines {
		if u.inner.full {
			return
		}
		if !line.IsHumanMessage() || line.IsSkillExpansionMessage() || line.IsCommandExpansionMessage() {
			continue
		}
		u.inner.Add(getStringContent(line))
	}
}

// Finish returns the accumulated user messages text.
func (u *userMessagesBuilder) Finish() string {
	if u.inner == nil {
		return ""
	}
	return u.inner.String()
}

// sanitizeSearchText makes text storable in a Postgres text column, which
// rejects invalid UTF-8 and NUL bytes (SQLSTATE 22021): invalid sequences
// become U+FFFD and NUL bytes are dropped. A JSON "\u0000" in a transcript
// decodes to a NUL that is valid UTF-8 to Go, so both steps are needed.
func sanitizeSearchText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "")
}
