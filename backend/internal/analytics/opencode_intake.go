package analytics

import (
	"encoding/json"
	"strings"
	"time"
)

// openCodeLineTimestamp pulls the message creation time from an
// OpenCode transcript line. OpenCode messages carry info.time.created as epoch
// milliseconds (not a top-level ISO-8601 "timestamp" like Claude/Codex), so it
// needs its own extractor. Returns nil for lines without a positive created time.
func openCodeLineTimestamp(line string) *time.Time {
	// Quick check to avoid parsing lines without a created time.
	if !strings.Contains(line, `"created"`) {
		return nil
	}

	var entry struct {
		Info struct {
			Time struct {
				Created int64 `json:"created"`
			} `json:"time"`
		} `json:"info"`
	}
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		return nil
	}
	if entry.Info.Time.Created <= 0 {
		return nil
	}
	ts := time.UnixMilli(entry.Info.Time.Created).UTC()
	return &ts
}
