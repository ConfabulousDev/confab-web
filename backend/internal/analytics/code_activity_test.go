package analytics

import (
	"maps"
	"testing"
)

func applyAcc(acc *codeActivityAcc) *ComputeResult {
	out := newComputeResult()
	acc.ApplyTo(out)
	return out
}

func TestCodeActivityAcc_SamePathReadTwiceCountsOnce(t *testing.T) {
	acc := newCodeActivityAcc()
	acc.Read("/w/a.go")
	acc.Read("/w/a.go")

	if got := applyAcc(acc).FilesRead; got != 1 {
		t.Errorf("FilesRead = %d, want 1 (distinct files, not calls)", got)
	}
}

func TestCodeActivityAcc_SamePathModifiedManyTimesCountsOnce(t *testing.T) {
	acc := newCodeActivityAcc()
	for range 30 {
		acc.Modify("/w/a.go")
	}

	if got := applyAcc(acc).FilesModified; got != 1 {
		t.Errorf("FilesModified = %d, want 1 (one file edited 30 times)", got)
	}
}

// A file read and then edited counts once in each row, and once in the
// language chart: the chart weighs languages by distinct files (D3).
func TestCodeActivityAcc_ReadAndModifySamePathCountsOnceInLanguages(t *testing.T) {
	acc := newCodeActivityAcc()
	acc.Read("/w/app.ts")
	acc.Modify("/w/app.ts")
	out := applyAcc(acc)

	if out.FilesRead != 1 || out.FilesModified != 1 {
		t.Errorf("FilesRead, FilesModified = %d, %d; want 1, 1", out.FilesRead, out.FilesModified)
	}
	if want := map[string]int{"typescript": 1}; !maps.Equal(out.LanguageBreakdown, want) {
		t.Errorf("LanguageBreakdown = %v, want %v", out.LanguageBreakdown, want)
	}
}

func TestCodeActivityAcc_LanguagesAreLabelsNotExtensions(t *testing.T) {
	acc := newCodeActivityAcc()
	acc.Read("/w/a.ts")
	acc.Read("/w/b.tsx")
	acc.Modify("/w/c.go")
	out := applyAcc(acc)

	want := map[string]int{"typescript": 2, "go": 1}
	if !maps.Equal(out.LanguageBreakdown, want) {
		t.Errorf("LanguageBreakdown = %v, want %v", out.LanguageBreakdown, want)
	}
}

func TestCodeActivityAcc_UnknownExtensionGoesToOther(t *testing.T) {
	acc := newCodeActivityAcc()
	acc.Read("/w/notes.txt")
	acc.Modify("/w/Makefile")
	out := applyAcc(acc)

	if want := map[string]int{"other": 2}; !maps.Equal(out.LanguageBreakdown, want) {
		t.Errorf("LanguageBreakdown = %v, want %v", out.LanguageBreakdown, want)
	}
}

func TestCodeActivityAcc_EmptyPathIsIgnored(t *testing.T) {
	acc := newCodeActivityAcc()
	acc.Read("")
	acc.Modify("")
	out := applyAcc(acc)

	if out.FilesRead != 0 || out.FilesModified != 0 {
		t.Errorf("FilesRead, FilesModified = %d, %d; want 0, 0 for empty paths", out.FilesRead, out.FilesModified)
	}
	if len(out.LanguageBreakdown) != 0 {
		t.Errorf("LanguageBreakdown = %v, want empty", out.LanguageBreakdown)
	}
}

// D9: paths are cleaned, not resolved against the session cwd.
func TestCodeActivityAcc_CleanDedupsEquivalentPaths(t *testing.T) {
	acc := newCodeActivityAcc()
	acc.Modify("a/../b.go")
	acc.Modify("b.go")
	acc.Modify("./b.go")

	if got := applyAcc(acc).FilesModified; got != 1 {
		t.Errorf("FilesModified = %d, want 1 (a/../b.go, ./b.go and b.go are one file)", got)
	}
}

// D4: a Codex read with no path still counts, once per call, so it is never
// silently dropped to 0. It has no extension, so it adds no language.
func TestCodeActivityAcc_UnnamedReadCountsOncePerCall(t *testing.T) {
	acc := newCodeActivityAcc()
	acc.Read("/w/a.go")
	acc.ReadUnnamed()
	acc.ReadUnnamed()
	out := applyAcc(acc)

	if out.FilesRead != 3 {
		t.Errorf("FilesRead = %d, want 3 (1 named + 2 unnamed reads)", out.FilesRead)
	}
	if want := map[string]int{"go": 1}; !maps.Equal(out.LanguageBreakdown, want) {
		t.Errorf("LanguageBreakdown = %v, want %v", out.LanguageBreakdown, want)
	}
}

// Lines stay sums of every change and searches stay a count of actions:
// neither has a path to deduplicate.
func TestCodeActivityAcc_LinesAndSearchesAreSums(t *testing.T) {
	acc := newCodeActivityAcc()
	acc.Lines(3, 1)
	acc.Lines(2, 4)
	acc.Search()
	acc.Search()
	out := applyAcc(acc)

	if out.LinesAdded != 5 || out.LinesRemoved != 5 {
		t.Errorf("LinesAdded, LinesRemoved = %d, %d; want 5, 5", out.LinesAdded, out.LinesRemoved)
	}
	if out.SearchCount != 2 {
		t.Errorf("SearchCount = %d, want 2", out.SearchCount)
	}
}

func TestCodeActivityAcc_EmptyAccumulatorAppliesZeros(t *testing.T) {
	out := applyAcc(newCodeActivityAcc())

	if out.FilesRead != 0 || out.FilesModified != 0 || out.LinesAdded != 0 || out.LinesRemoved != 0 || out.SearchCount != 0 {
		t.Errorf("empty accumulator applied non-zero counts: %+v", out)
	}
	if out.LanguageBreakdown == nil || len(out.LanguageBreakdown) != 0 {
		t.Errorf("LanguageBreakdown = %v, want a non-nil empty map", out.LanguageBreakdown)
	}
}

// TestLanguageFromPath pins the extension→label table shared by every
// code-activity card: case-insensitive, aliases collapse to one label, unknown
// or missing extensions yield "" (the accumulator files those under "other").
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
		"esm.mjs":            "javascript",
		"types.mts":          "typescript",
		"Main.kt":            "kotlin",
		"build.gradle.kts":   "kotlin",
		"App.swift":          "swift",
		"index.php":          "php",
		"Job.scala":          "scala",
		"Cargo.toml":         "toml",
		"pom.xml":            "xml",
		"App.vue":            "vue",
		"Page.svelte":        "svelte",
		"init.lua":           "lua",
		"main.dart":          "dart",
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
