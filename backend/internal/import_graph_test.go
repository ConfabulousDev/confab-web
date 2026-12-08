package internal_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
)

// modulePath is the backend Go module; go list reports import paths under it.
const modulePath = "github.com/ConfabulousDev/confab-web/"

// allowedImports is the enforced internal dependency map (3pfh): every package
// under internal/ that has non-test Go files, keyed by its path relative to
// internal/, mapped to exactly the internal packages its production files
// import. Test-only imports are not constrained. The match is exact both ways:
// a new edge fails, and so does an entry the code no longer needs.
//
// The Dependency Map in internal/README.md describes this map by hand; change
// both together.
var allowedImports = map[string][]string{
	"admin": {"analytics", "auth", "clientip", "db", "db/access", "db/dbadmincardinvalidations",
		"db/dbadminsettings", "db/dbauth", "db/user", "httputil", "logger", "models", "recapquota",
		"storage", "validation"},
	"analytics": {"anthropic", "codex", "db", "db/dbadminsettings", "envparse", "logger", "models",
		"openai", "pricingsource", "recapquota", "storage", "validation"},
	"anthropic": {},
	"api": {"admin", "analytics", "auth", "clientip", "db", "db/access", "db/codex", "db/cursor",
		"db/dbauth", "db/events", "db/github", "db/session", "db/user", "email", "httputil", "logger",
		"models", "pricingsource", "ratelimit", "recapquota", "storage", "updatecheck", "validation"},
	"api/apitest":                 {"analytics", "api", "auth", "testutil"},
	"auth":                        {"clientip", "db", "db/dbauth", "db/user", "httputil", "logger", "models", "validation"},
	"clientip":                    {},
	"codex":                       {},
	"db":                          {"logger"},
	"db/access":                   {"db", "models"},
	"db/codex":                    {"db"},
	"db/cursor":                   {"db"},
	"db/dbadmincardinvalidations": {"db", "models"},
	"db/dbadminsettings":          {"db"},
	"db/dbauth":                   {"db", "logger", "models"},
	"db/events":                   {"db"},
	"db/github":                   {"db", "models"},
	"db/migrations":               {},
	"db/session":                  {"db", "models"},
	"db/user":                     {"db", "models"},
	"email":                       {"logger", "models"},
	"envparse":                    {},
	"httputil":                    {},
	"logger":                      {},
	"models":                      {},
	"openai":                      {},
	"pricingsource":               {"envparse", "logger"},
	"ratelimit":                   {"clientip", "logger"},
	"recapquota":                  {},
	"storage":                     {"logger", "validation"},
	"testutil":                    {"analytics", "auth", "db", "db/migrations", "models", "storage"},
	"updatecheck":                 {"logger"},
	"validation":                  {"models"},
}

// The layering rules below are checked on the real graph independently of
// allowedImports, so re-adding a reversed edge (this ticket's bug class) needs
// a visible rule change, not just one more map entry. Numbers refer to the
// Layering Rules in internal/README.md.
var (
	// dbSubpackageDeps is everything a db/* sub-package may import (rule 4).
	dbSubpackageDeps = []string{"db", "models", "logger"}
	// leafPackages import nothing under internal/ (rule 5).
	leafPackages = []string{"anthropic", "clientip", "codex", "envparse", "httputil", "logger",
		"models", "openai", "recapquota", "db/migrations"}
	// infraPackages sit below the HTTP and compute layers (rule 5).
	infraPackages = []string{"validation", "storage", "ratelimit", "pricingsource", "updatecheck",
		"envparse", "email"}
	// upperLayers (and their sub-packages) must not be imported by leaf, infra
	// or db packages (rules 3 and 5).
	upperLayers = []string{"api", "admin", "auth", "analytics"}
	// testutilImporters are the only production packages that may import
	// testutil (rule 6); cmd/server is checked too.
	testutilImporters = []string{"internal/api/apitest"}
)

// goListPackage is the subset of `go list -json` output the guard reads.
type goListPackage struct {
	ImportPath string
	Imports    []string
	GoFiles    []string
}

// loadImportGraph runs go list once over the whole module and returns every
// package with non-test Go files, keyed by its path relative to the module
// root ("cmd/server", "internal/admin"), mapped to the internal packages its
// production files import, relative to internal/ ("db/access").
var loadImportGraph = sync.OnceValues(func() (map[string][]string, error) {
	cmd := exec.Command("go", "list", "-json=ImportPath,Imports,GoFiles", "./...")
	cmd.Dir = ".." // the module root, so cmd/server is included
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list ./... in backend/: %w\n%s", err, stderr.String())
	}
	graph := map[string][]string{}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p goListPackage
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("decode go list output: %w", err)
		}
		pkg, ok := strings.CutPrefix(p.ImportPath, modulePath)
		if !ok || len(p.GoFiles) == 0 {
			continue // test-only directories have nothing to constrain
		}
		deps := []string{}
		for _, imp := range p.Imports {
			if dep, ok := strings.CutPrefix(imp, modulePath+"internal/"); ok {
				deps = append(deps, dep)
			}
		}
		graph[pkg] = deps
	}
	return graph, nil
})

func mustLoadImportGraph(t *testing.T) map[string][]string {
	t.Helper()
	graph, err := loadImportGraph()
	if err != nil {
		// Never skip: a silently skipped guard is no guard.
		t.Fatalf("load import graph: %v", err)
	}
	if len(graph) == 0 {
		t.Fatal("go list reported no packages; the guard would pass vacuously")
	}
	return graph
}

// importGraphDiff compares the internal packages of graph with allowed and
// returns one message per difference, in a stable order.
func importGraphDiff(graph, allowed map[string][]string) []string {
	actual := map[string][]string{}
	for pkg, deps := range graph {
		if name, ok := strings.CutPrefix(pkg, "internal/"); ok {
			actual[name] = deps
		}
	}
	var problems []string
	for _, pkg := range sortedKeys(actual) {
		want, ok := allowed[pkg]
		if !ok {
			problems = append(problems, fmt.Sprintf("internal/%s has no allowedImports entry: check Layering Rules "+
				"in internal/README.md, then add it here (a leaf maps to {}) AND to the Dependency Map.", pkg))
			continue
		}
		for _, dep := range actual[pkg] {
			if !slices.Contains(want, dep) {
				problems = append(problems, fmt.Sprintf("internal/%s imports internal/%s: not in allowedImports[%q]. "+
					"If intended, check Layering Rules in internal/README.md, then add it here AND to the Dependency Map.",
					pkg, dep, pkg))
			}
		}
		for _, dep := range want {
			if !slices.Contains(actual[pkg], dep) {
				problems = append(problems, fmt.Sprintf("stale entry allowedImports[%q] lists internal/%s, which it "+
					"no longer imports: remove it here and from internal/README.md's Dependency Map.", pkg, dep))
			}
		}
	}
	for _, pkg := range sortedKeys(allowed) {
		if _, ok := actual[pkg]; !ok {
			problems = append(problems, fmt.Sprintf("stale entry allowedImports[%q]: internal/%s has no non-test Go "+
				"files: remove it here and from internal/README.md's Dependency Map.", pkg, pkg))
		}
	}
	return problems
}

// layeringViolations checks graph (as loadImportGraph returns it) against the
// layering rules and returns one message per violation, in a stable order.
func layeringViolations(graph map[string][]string) []string {
	var problems []string
	for _, pkg := range sortedKeys(graph) {
		name, isInternal := strings.CutPrefix(pkg, "internal/")
		for _, dep := range graph[pkg] {
			if dep == "testutil" && !slices.Contains(testutilImporters, pkg) {
				problems = append(problems, fmt.Sprintf("%s imports internal/testutil: production code must not "+
					"(rule 6); only %v may.", pkg, testutilImporters))
			}
			if !isInternal {
				continue
			}
			if strings.HasPrefix(name, "db/") && !slices.Contains(dbSubpackageDeps, dep) {
				problems = append(problems, fmt.Sprintf("internal/%s imports internal/%s: db sub-packages may "+
					"import only %v (rule 4).", name, dep, dbSubpackageDeps))
			}
			if slices.Contains(leafPackages, name) {
				problems = append(problems, fmt.Sprintf("internal/%s imports internal/%s: leaf packages import "+
					"nothing internal (rule 5).", name, dep))
			}
			if isLowerLayer(name) && isUpperLayer(dep) {
				problems = append(problems, fmt.Sprintf("internal/%s imports internal/%s: leaf, infra and db "+
					"packages must not import %v (rules 3 and 5).", name, dep, upperLayers))
			}
		}
	}
	return problems
}

func isLowerLayer(name string) bool {
	return name == "db" || strings.HasPrefix(name, "db/") ||
		slices.Contains(leafPackages, name) || slices.Contains(infraPackages, name)
}

func isUpperLayer(name string) bool {
	for _, layer := range upperLayers {
		if name == layer || strings.HasPrefix(name, layer+"/") {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// TestImportGraph_MatchesAllowedImports enforces the dependency map: the
// production import graph under internal/ equals allowedImports exactly.
func TestImportGraph_MatchesAllowedImports(t *testing.T) {
	for _, p := range importGraphDiff(mustLoadImportGraph(t), allowedImports) {
		t.Error(p)
	}
}

// TestImportGraph_LayeringRules enforces the layering rules on the production
// import graph of the whole module.
func TestImportGraph_LayeringRules(t *testing.T) {
	for _, p := range layeringViolations(mustLoadImportGraph(t)) {
		t.Error(p)
	}
}

// TestImportGraph_SeesKnownEdges guards against a vacuous pass: the loaded
// graph must contain packages and edges that certainly exist.
func TestImportGraph_SeesKnownEdges(t *testing.T) {
	graph := mustLoadImportGraph(t)
	for pkg, dep := range map[string]string{
		"cmd/server":         "api",
		"internal/api":       "analytics",
		"internal/db/access": "db",
	} {
		if !slices.Contains(graph[pkg], dep) {
			t.Errorf("graph[%q] = %v, want it to include %q", pkg, graph[pkg], dep)
		}
	}
	if _, ok := graph["internal"]; ok {
		t.Error(`graph has "internal", a test-only directory; packages without GoFiles must be skipped`)
	}
}

// TestImportGraphDiff_ReportsEveryMismatch pins the exact-match semantics on a
// synthetic graph: new edges, stale edges, unmapped and stale packages all fail,
// and non-internal importers are ignored.
func TestImportGraphDiff_ReportsEveryMismatch(t *testing.T) {
	graph := map[string][]string{
		"cmd/server":        {"anything"},
		"internal/email":    {"logger", "analytics"},
		"internal/db":       {},
		"internal/newthing": {"logger"},
	}
	allowed := map[string][]string{
		"email": {"logger", "models"},
		"db":    {},
		"gone":  {},
	}
	got := importGraphDiff(graph, allowed)
	want := []string{
		`internal/email imports internal/analytics: not in allowedImports["email"]`,
		`stale entry allowedImports["email"] lists internal/models`,
		`internal/newthing has no allowedImports entry`,
		`stale entry allowedImports["gone"]: internal/gone has no non-test Go files`,
	}
	assertProblems(t, got, want)
}

// TestImportGraphDiff_ExactMatchPasses: a graph equal to the map, in any order,
// reports nothing.
func TestImportGraphDiff_ExactMatchPasses(t *testing.T) {
	graph := map[string][]string{"internal/api": {"db", "admin"}, "internal/db": {}}
	allowed := map[string][]string{"api": {"admin", "db"}, "db": {}}
	if got := importGraphDiff(graph, allowed); len(got) != 0 {
		t.Errorf("importGraphDiff = %q, want none", got)
	}
}

// TestLayeringViolations_ReportsEachRule pins every rule on a synthetic graph,
// including the two reversed edges 3pfh removed.
func TestLayeringViolations_ReportsEachRule(t *testing.T) {
	graph := map[string][]string{
		"cmd/server":                           {"testutil"},
		"internal/email":                       {"analytics"},
		"internal/db/dbadmincardinvalidations": {"analytics", "db"},
		"internal/db/session":                  {"db/user"},
		"internal/models":                      {"logger"},
		"internal/storage":                     {"api/apitest"},
		"internal/admin":                       {"testutil"},
	}
	got := layeringViolations(graph)
	want := []string{
		"internal/admin imports internal/testutil: production code must not (rule 6)",
		"cmd/server imports internal/testutil: production code must not (rule 6)",
		"internal/db/dbadmincardinvalidations imports internal/analytics: db sub-packages may import only",
		"internal/db/dbadmincardinvalidations imports internal/analytics: leaf, infra and db packages must not import",
		"internal/db/session imports internal/db/user: db sub-packages may import only",
		"internal/email imports internal/analytics: leaf, infra and db packages must not import",
		"internal/models imports internal/logger: leaf packages import nothing internal",
		"internal/storage imports internal/api/apitest: leaf, infra and db packages must not import",
	}
	assertProblems(t, got, want)
}

// TestLayeringViolations_AllowedShapesPass: the permitted edges at each layer
// boundary report nothing.
func TestLayeringViolations_AllowedShapesPass(t *testing.T) {
	graph := map[string][]string{
		"cmd/server":           {"api", "admin", "analytics", "auth", "db"},
		"internal/api/apitest": {"testutil", "api"},
		"internal/api":         {"admin", "analytics", "auth", "email", "db/session"},
		"internal/db/dbauth":   {"db", "models", "logger"},
		"internal/email":       {"logger", "models"},
		"internal/db":          {"logger"},
		"internal/models":      {},
		"internal/testutil":    {"analytics", "auth"},
	}
	if got := layeringViolations(graph); len(got) != 0 {
		t.Errorf("layeringViolations = %q, want none", got)
	}
}

// assertProblems checks that got has exactly len(want) messages and that each
// want prefix starts some message.
func assertProblems(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("got %d problems, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for _, w := range want {
		if !slices.ContainsFunc(got, func(g string) bool { return strings.HasPrefix(g, w) }) {
			t.Errorf("no problem starting %q in:\n%s", w, strings.Join(got, "\n"))
		}
	}
}
