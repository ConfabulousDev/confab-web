package analytics

import (
	"strings"

	"github.com/ConfabulousDev/confab-web/internal/codex"
)

// computeCodexCodeActivity fills the Code Activity card from whichever stream
// the rollout's CLI era used. Codex reshaped both signals at 0.149.1, so both
// shapes are read per-event — a session that spans a CLI upgrade carries both
// in one file.
//
//	<=0.130.0  File edits arrive as apply_patch tool calls carrying a
//	           `*** Begin Patch` envelope. FilesRead and SearchCount stay at
//	           zero: exec_command records the shell line but nothing about what
//	           it did, and reconstructing that from command text would be a
//	           guess. Genuinely unavailable, not an omission.
//	>=0.149.1  File edits arrive as event_msg item_completed FileChange items
//	           carrying a per-file diff, and CommandExecution items carry
//	           Codex's own parsed_cmd classification — which does populate
//	           FilesRead and SearchCount.
//
// The asymmetry is deliberate and user-visible: the modern format states
// something the old one never recorded, and backfilling the old era would mean
// inventing a classifier for commands Codex itself never classified.
//
// acc is the session's shared accumulator (h207): the orchestrator feeds it
// every rollout, so files count once per session across both eras' shapes and
// across main + subagent rollouts.
func computeCodexCodeActivity(acc *codeActivityAcc, r *codex.ParsedRollout) {
	for _, turn := range r.Turns {
		for _, tc := range turn.ToolCalls {
			if tc.Name != "apply_patch" {
				continue
			}
			paths, added, removed := parseApplyPatch(tc.Arguments)
			for _, path := range paths {
				acc.Modify(path)
			}
			acc.Lines(added, removed)
		}

		for _, edit := range turn.FileEdits {
			acc.Modify(edit.Path)
			acc.Lines(countFileEditLines(edit))
		}

		for _, cmd := range turn.ParsedCommands {
			// Bucket explicitly. "unknown" is the majority of real entries
			// (159 of 214 across the sampled rollouts), so a default bucket
			// would inflate the card wildly; "list_files" is neither a read
			// nor a search.
			switch cmd.Kind {
			case "read":
				// Every observed read names its file; one that doesn't still
				// counts once rather than vanishing (D4).
				if cmd.Path == "" {
					acc.ReadUnnamed()
				} else {
					acc.Read(cmd.Path)
				}
			case "search":
				acc.Search()
			}
		}
	}
}

// countFileEditLines returns the +/- line counts for one >=0.149.1 file change.
// An `update` states them as a unified diff; an `add` carries the whole new
// file, every line of which is added. This mirrors what parseApplyPatch derives
// from the <=0.130.0 envelope, where an `*** Add File` block lists its content
// as `+` lines — so the two eras count the same edit the same way.
//
// Edit status is deliberately ignored, matching the old-era path: both count a
// reported change whether or not it ultimately applied.
func countFileEditLines(edit codex.FileEdit) (added, removed int) {
	if edit.UnifiedDiff == "" {
		return countLines(edit.Content), 0
	}
	// Same +/- accounting as parseApplyPatch below, headers excluded.
	for line := range strings.SplitSeq(edit.UnifiedDiff, "\n") {
		switch {
		case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			added++
		case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			removed++
		}
	}
	return added, removed
}

// parseApplyPatch parses a Codex apply_patch envelope, returning the path of
// every file header (any of Add/Update/Delete; a `*** Move to:` rename counts
// its source only) and the cumulative +/- line counts. The envelope has no
// per-line cap: it arrived inside a rollout line that already passed codex's
// line-size check.
func parseApplyPatch(envelope string) (paths []string, added, removed int) {
	inFile := false
	for line := range strings.SplitSeq(envelope, "\n") {
		line = strings.TrimSuffix(line, "\r")
		switch {
		case strings.HasPrefix(line, "*** Add File: "),
			strings.HasPrefix(line, "*** Update File: "),
			strings.HasPrefix(line, "*** Delete File: "):
			paths = append(paths, line[strings.Index(line, ": ")+2:])
			inFile = true
		case strings.HasPrefix(line, "*** End Patch"),
			strings.HasPrefix(line, "*** Begin Patch"):
			inFile = false
		case inFile && strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			added++
		case inFile && strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			removed++
		}
	}
	return paths, added, removed
}
