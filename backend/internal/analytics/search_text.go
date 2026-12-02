package analytics

import (
	"strings"

	"github.com/ConfabulousDev/confab-web/internal/validation"
)

// searchTextBuilder accumulates newline-separated strings up to maxBytes
// (inclusive of separators), truncating the final write on a UTF-8 codepoint
// boundary. Once full, subsequent writes are dropped. Used by both Codex's
// and OpenCode's search-index extractors so the byte-cap + UTF-8-safe
// truncation lives in one place.
type searchTextBuilder struct {
	b        strings.Builder
	maxBytes int
	used     int
	full     bool
}

func newSearchTextBuilder(maxBytes int) *searchTextBuilder {
	return &searchTextBuilder{maxBytes: maxBytes}
}

// Add appends text after a single '\n' separator (skipped before the first
// chunk). If the addition would exceed the cap, it writes the separator and a
// prefix of text cut on a UTF-8 rune boundary, then marks the builder full.
// When only the separator would fit, nothing is written: text is never glued
// onto the previous chunk, so the result may end up to 1 byte under the cap.
func (s *searchTextBuilder) Add(text string) {
	if s.full || text == "" {
		return
	}
	sep := 0
	if s.b.Len() > 0 {
		sep = 1
	}
	if room := s.maxBytes - s.used - sep; len(text) > room {
		s.full = true
		// TruncateToByteLimit treats a limit <= 0 as "no limit".
		if room <= 0 {
			return
		}
		text = validation.TruncateToByteLimit(text, room)
		if text == "" {
			return
		}
	}
	if sep > 0 {
		s.b.WriteByte('\n')
		s.used += sep
	}
	s.b.WriteString(text)
	s.used += len(text)
}

func (s *searchTextBuilder) String() string {
	return s.b.String()
}
