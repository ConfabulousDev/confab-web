package analytics

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/ConfabulousDev/confab-web/internal/models"
)

// claudePRLinkFromLine parses a Claude Code transcript line and extracts the PR
// link a "pr-link" event carries.
// Returns nil if the line is not a pr-link message or if any validation fails.
func claudePRLinkFromLine(line string) *models.GitHubLink {
	// Quick check to avoid JSON parsing on most lines
	if !strings.Contains(line, `"pr-link"`) {
		return nil
	}

	var entry map[string]any
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		return nil
	}

	// Check type field
	msgType, _ := entry["type"].(string)
	if msgType != "pr-link" {
		return nil
	}

	// Extract and validate prRepository (must be "owner/repo" format)
	prRepository, _ := entry["prRepository"].(string)
	if prRepository == "" {
		return nil
	}
	parts := strings.SplitN(prRepository, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil
	}
	owner, repo := parts[0], parts[1]

	// Extract and validate prNumber (JSON numbers are float64)
	prNumberFloat, ok := entry["prNumber"].(float64)
	if !ok || prNumberFloat < 1 {
		return nil
	}
	prNumber := int(prNumberFloat)
	ref := strconv.Itoa(prNumber)

	// Extract prUrl and cross-validate it is consistent with prRepository and prNumber
	prURL, _ := entry["prUrl"].(string)
	if prURL == "" {
		return nil
	}
	parsed, err := models.ParseGitHubURL(prURL)
	if err != nil {
		return nil
	}
	if parsed.Owner != owner || parsed.Repo != repo || parsed.Ref != ref {
		return nil
	}

	title := fmt.Sprintf("%s/%s#%d", owner, repo, prNumber)
	return &models.GitHubLink{
		LinkType: models.GitHubLinkTypePullRequest,
		URL:      prURL,
		Owner:    owner,
		Repo:     repo,
		Ref:      ref,
		Title:    &title,
		Source:   models.GitHubLinkSourceTranscript,
	}
}
