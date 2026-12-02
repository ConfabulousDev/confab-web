package analytics

import "testing"

// TestLanguageFromPath pins the extension→label table shared by the Codex,
// OpenCode, and Cursor code-activity cards: case-insensitive, aliases collapse
// to one label, unknown or missing extensions yield "" (not counted).
func TestLanguageFromPath(t *testing.T) {
	cases := map[string]string{
		"main.go":            "go",
		"script.py":          "python",
		"a/b/App.TSX":        "typescript",
		"index.ts":           "typescript",
		"x.jsx":              "javascript",
		"lib.rs":             "rust",
		"Main.java":          "java",
		"app.rb":             "ruby",
		"Prog.cs":            "csharp",
		"vec.hpp":            "cpp",
		"util.h":             "cpp",
		"util.c":             "c",
		"run.zsh":            "shell",
		"README.markdown":    "markdown",
		"ci.yml":             "yaml",
		"package.json":       "json",
		"schema.sql":         "sql",
		"index.html":         "html",
		"site.scss":          "css",
		"Makefile":           "",
		"archive.tar.gz":     "",
		"notes.txt":          "",
		".hidden/dir/no_ext": "",
		"":                   "",
	}
	for path, want := range cases {
		if got := languageFromPath(path); got != want {
			t.Errorf("languageFromPath(%q) = %q, want %q", path, got, want)
		}
	}
}
