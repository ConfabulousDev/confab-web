package analytics

import (
	"path/filepath"
	"strings"
)

// CodeActivityResult contains code activity metrics.
type CodeActivityResult struct {
	FilesRead         int
	FilesModified     int
	LinesAdded        int
	LinesRemoved      int
	SearchCount       int
	LanguageBreakdown map[string]int
}

// otherLanguage buckets files whose extension languageFromPath doesn't know,
// so the language chart never silently drops part of a session.
const otherLanguage = "other"

// codeActivityAcc is the one counting rule behind the Code Activity card for
// Claude, Codex and Cursor (h207). Build one per session and feed it every
// rollout (main thread and subagents) before ApplyTo, so a file touched in both
// counts once.
//
//   - FilesRead / FilesModified count distinct paths. Paths are
//     filepath.Clean'ed, never resolved against the session cwd, so a file
//     named once relatively and once absolutely counts twice.
//   - LanguageBreakdown counts distinct files per language label (a file read
//     and edited counts once); unknown extensions go to "other".
//   - Lines and searches are sums: every change and every search call counts.
//
// OpenCode keeps its own per-call counter (frozen; see opencode_compute.go).
type codeActivityAcc struct {
	read, modified map[string]struct{}
	// unnamedReads counts reads that name no file (D4: a Codex parsed_cmd read
	// without a path). Each counts once so it is never dropped to zero.
	unnamedReads int
	langFiles    map[string]map[string]struct{}
	added        int
	removed      int
	search       int
}

func newCodeActivityAcc() *codeActivityAcc {
	return &codeActivityAcc{
		read:      make(map[string]struct{}),
		modified:  make(map[string]struct{}),
		langFiles: make(map[string]map[string]struct{}),
	}
}

// Read records a file read. An empty path is ignored.
func (a *codeActivityAcc) Read(path string) { a.record(a.read, path) }

// ReadUnnamed records a read that names no file.
func (a *codeActivityAcc) ReadUnnamed() { a.unnamedReads++ }

// Modify records a file write, edit or delete. An empty path is ignored.
func (a *codeActivityAcc) Modify(path string) { a.record(a.modified, path) }

// Lines adds one change's line counts.
func (a *codeActivityAcc) Lines(added, removed int) {
	a.added += added
	a.removed += removed
}

// Search records one search call.
func (a *codeActivityAcc) Search() { a.search++ }

func (a *codeActivityAcc) record(set map[string]struct{}, path string) {
	if path == "" {
		return
	}
	path = filepath.Clean(path)
	set[path] = struct{}{}
	lang := languageFromPath(path)
	if lang == "" {
		lang = otherLanguage
	}
	if a.langFiles[lang] == nil {
		a.langFiles[lang] = make(map[string]struct{})
	}
	a.langFiles[lang][path] = struct{}{}
}

// Result returns the accumulated metrics.
func (a *codeActivityAcc) Result() *CodeActivityResult {
	langs := make(map[string]int, len(a.langFiles))
	for lang, files := range a.langFiles {
		langs[lang] = len(files)
	}
	return &CodeActivityResult{
		FilesRead:         len(a.read) + a.unnamedReads,
		FilesModified:     len(a.modified),
		LinesAdded:        a.added,
		LinesRemoved:      a.removed,
		SearchCount:       a.search,
		LanguageBreakdown: langs,
	}
}

// ApplyTo writes the accumulated metrics into out, replacing its code activity
// fields. Call it once per session, after every rollout has been fed.
func (a *codeActivityAcc) ApplyTo(out *ComputeResult) {
	r := a.Result()
	out.FilesRead = r.FilesRead
	out.FilesModified = r.FilesModified
	out.LinesAdded = r.LinesAdded
	out.LinesRemoved = r.LinesRemoved
	out.SearchCount = r.SearchCount
	out.LanguageBreakdown = r.LanguageBreakdown
}

// languageFromPath returns a language label from a file extension, shared by
// every code-activity card. Returns "" for unrecognized extensions: the shared
// accumulator files those under "other"; OpenCode's own counter drops them.
func languageFromPath(path string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	switch ext {
	case "go":
		return "go"
	case "py":
		return "python"
	case "ts", "tsx", "mts", "cts":
		return "typescript"
	case "js", "jsx", "mjs", "cjs":
		return "javascript"
	case "rs":
		return "rust"
	case "java":
		return "java"
	case "kt", "kts":
		return "kotlin"
	case "scala":
		return "scala"
	case "swift":
		return "swift"
	case "dart":
		return "dart"
	case "rb":
		return "ruby"
	case "php":
		return "php"
	case "lua":
		return "lua"
	case "cs":
		return "csharp"
	case "cpp", "cc", "cxx", "hpp", "h":
		return "cpp"
	case "c":
		return "c"
	case "sh", "bash", "zsh":
		return "shell"
	case "md", "markdown":
		return "markdown"
	case "yml", "yaml":
		return "yaml"
	case "toml":
		return "toml"
	case "json":
		return "json"
	case "xml":
		return "xml"
	case "sql":
		return "sql"
	case "html":
		return "html"
	case "css", "scss":
		return "css"
	case "vue":
		return "vue"
	case "svelte":
		return "svelte"
	}
	return ""
}

// countLines counts the number of lines in a string.
// Empty string returns 0, otherwise count newlines + 1.
// Trailing newlines are ignored (e.g., "hello\n" = 1 line, not 2).
func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1
}
