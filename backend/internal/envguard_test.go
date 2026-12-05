// Package internal_test holds cross-package guards over backend/internal.
package internal_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// envReadPattern matches a process-environment read or write. Configuration is
// read once in cmd/server and passed into packages as typed config (caxj).
var envReadPattern = regexp.MustCompile(`\bos\.(Getenv|LookupEnv|Setenv)\(`)

// envReadAllowlist is every non-test file under internal/ that may still touch
// the environment, keyed by slash path relative to internal/, with the number
// of matching lines it is allowed. Adding an entry needs a reason here.
var envReadAllowlist = map[string]int{
	// LOG_LEVEL is read in init(), which runs before any config exists.
	"logger/logger.go": 1,
	// SUPER_ADMIN_EMAILS fallback for when admin.SetSuperAdmins was never
	// called. Production always calls it at startup; only tests rely on the
	// fallback (follow-up: move those tests to SetSuperAdmins and drop this).
	"admin/admin.go": 2,
}

// TestInternalPackagesDoNotReadEnv enforces caxj: no non-test code under
// internal/ reads or writes the process environment outside the allowlist.
// cmd/server is the only place that turns env vars into config.
func TestInternalPackagesDoNotReadEnv(t *testing.T) {
	found := map[string][]string{}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(src), "\n") {
			if trimmed := strings.TrimSpace(line); strings.HasPrefix(trimmed, "//") {
				continue
			}
			if envReadPattern.MatchString(line) {
				rel := filepath.ToSlash(path)
				found[rel] = append(found[rel], fmt.Sprintf("line %d: %s", i+1, strings.TrimSpace(line)))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}

	for file, lines := range found {
		if _, ok := envReadAllowlist[file]; ok {
			continue // count checked below
		}
		t.Errorf("internal/%s reads the environment; take the value as config from cmd/server instead:\n  %s",
			file, strings.Join(lines, "\n  "))
	}
	for file, want := range envReadAllowlist {
		if got := len(found[file]); got != want {
			t.Errorf("allowlist entry internal/%s expects %d env reads, found %d; update the allowlist", file, want, got)
		}
	}
}
