package db

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"
)

// updateGolden rewrites testdata/sessions_list_response/*.json. Use it only for
// an intended wire change: the frontend parses these files with the real Zod
// SessionListResponseSchema (frontend/src/schemas/api.test.ts).
var updateGolden = flag.Bool("update", false, "rewrite testdata/sessions_list_response golden files")

// goldenFullSessionList sets every field (pointers non-nil, slices non-empty,
// bools true) so the golden pins every wire key and its JSON type.
// TestSessionListGolden_FullFixtureHasNoZeroFields enforces this, so a new
// SessionListItem / SessionListResult field fails until it is added here.
// Values favor coverage over a realistic combination (e.g. is_owner with
// shared_by_email).
func goldenFullSessionList() SessionListResult {
	str := func(s string) *string { return &s }
	lastMessage := time.Date(2026, 1, 2, 4, 5, 6, 0, time.UTC)
	return SessionListResult{
		Sessions: []SessionListItem{{
			ID:                    "123e4567-e89b-12d3-a456-426614174000",
			ExternalID:            "ext-full",
			FirstSeen:             time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
			FileCount:             2,
			LastMessageAt:         &lastMessage,
			CustomTitle:           str("Custom title"),
			SuggestedSessionTitle: str("Suggested title"),
			Summary:               str("Summary text"),
			FirstUserMessage:      str("First user message"),
			Provider:              "claude-code",
			TotalLines:            123,
			GitRepo:               str("org/repo"),
			GitRepoURL:            str("https://github.com/org/repo"),
			GitBranch:             str("main"),
			GitHubPRs:             []string{"https://github.com/org/repo/pull/1"},
			GitHubCommits:         []string{"abc1234"},
			IsOwner:               true,
			AccessType:            "private_share",
			SharedByEmail:         str("sharer@example.com"),
			OwnerEmail:            "owner@example.com",
			EstimatedCostUSD:      str("1.2345"),
		}},
		HasMore:    true,
		NextCursor: "opaque-cursor",
		PageSize:   DefaultPageSize,
		FilterOptions: SessionFilterOptions{
			Repos:     []string{"org/repo"},
			Branches:  []string{"main"},
			Owners:    []string{"owner@example.com"},
			Providers: []string{"claude-code", "codex"},
		},
	}
}

// goldenMinimalSessionList is the sparsest payload the handler can serve: one
// row with every nullable nil and every omitempty field absent, no next page,
// and empty (never nil) filter arrays. The store always returns non-nil slices
// (scanSessionListItems, nonNilSlice), so arrays serialize as [] not null.
func goldenMinimalSessionList() SessionListResult {
	return SessionListResult{
		Sessions: []SessionListItem{{
			ID:         "123e4567-e89b-12d3-a456-426614174001",
			ExternalID: "ext-minimal",
			FirstSeen:  time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
			Provider:   "codex",
			AccessType: "owner",
			OwnerEmail: "owner@example.com",
		}},
		PageSize: DefaultPageSize,
		FilterOptions: SessionFilterOptions{
			Repos:     []string{},
			Branches:  []string{},
			Owners:    []string{},
			Providers: []string{},
		},
	}
}

type goldenSessionListCase struct {
	name   string
	result SessionListResult
}

// goldenSessionListCases are the fixtures behind the
// testdata/sessions_list_response golden files, one per file.
func goldenSessionListCases() []goldenSessionListCase {
	return []goldenSessionListCase{
		{"full", goldenFullSessionList()},
		{"minimal", goldenMinimalSessionList()},
	}
}

// TestSessionListResult_Golden pins the GET /api/v1/sessions wire bytes (the
// handler passes *SessionListResult straight to respondJSON).
func TestSessionListResult_Golden(t *testing.T) {
	for _, tc := range goldenSessionListCases() {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.MarshalIndent(tc.result, "", "  ")
			if err != nil {
				t.Fatalf("marshal SessionListResult: %v", err)
			}
			got = append(got, '\n')
			path := filepath.Join("testdata", "sessions_list_response", tc.name+".json")
			if *updateGolden {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden %s (run with -update to create): %v", path, err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("SessionListResult wire bytes for %q differ from %s\n--- got ---\n%s\n--- want ---\n%s", tc.name, path, got, want)
			}
		})
	}
}

// TestSessionListGolden_FullFixtureHasNoZeroFields fails when any field
// reachable from the full fixture is zero, so a new Go field cannot ship
// without appearing in the golden the frontend parses.
func TestSessionListGolden_FullFixtureHasNoZeroFields(t *testing.T) {
	for _, path := range zeroFieldPaths(reflect.ValueOf(goldenFullSessionList()), "SessionListResult") {
		t.Errorf("full sessions-list golden fixture leaves %s zero; populate it in goldenFullSessionList", path)
	}
}

// TestZeroFieldPaths_ReportsEachKindOfZero guards the reflection walk itself:
// a walk that silently skipped a kind would make the check above a false green.
func TestZeroFieldPaths_ReportsEachKindOfZero(t *testing.T) {
	type inner struct{ N int }
	type sample struct {
		S      string
		B      bool
		P      *string
		T      time.Time
		Sl     []string
		Nested inner
		Items  []inner
	}
	got := zeroFieldPaths(reflect.ValueOf(sample{Items: []inner{{}}}), "sample")
	want := []string{"sample.S", "sample.B", "sample.P", "sample.T", "sample.Sl", "sample.Nested.N", "sample.Items[0].N"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("zeroFieldPaths = %v, want %v", got, want)
	}

	full := goldenFullSessionList()
	full.Sessions[0].GitHubCommits = nil
	full.FilterOptions.Owners = []string{}
	got = zeroFieldPaths(reflect.ValueOf(full), "r")
	want = []string{"r.Sessions[0].GitHubCommits", "r.FilterOptions.Owners"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("zeroFieldPaths(full minus two fields) = %v, want %v", got, want)
	}
}

// zeroFieldPaths returns the path of every zero-valued exported field reachable
// from v. Pointers must be non-nil, slices and maps non-empty, and time.Time
// non-zero; structs, pointees and slice elements are walked recursively, so a
// zero field is reported by its own name rather than its parent's.
func zeroFieldPaths(v reflect.Value, path string) []string {
	var out []string
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return []string{path}
		}
		return zeroFieldPaths(v.Elem(), path)
	case reflect.Map:
		if v.Len() == 0 {
			return []string{path}
		}
	case reflect.Slice:
		if v.Len() == 0 {
			return []string{path}
		}
		for i := range v.Len() {
			out = append(out, zeroFieldPaths(v.Index(i), path+"["+strconv.Itoa(i)+"]")...)
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			if v.IsZero() {
				return []string{path}
			}
			return nil
		}
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() {
				out = append(out, zeroFieldPaths(v.Field(i), path+"."+f.Name)...)
			}
		}
	default:
		if v.IsZero() {
			return []string{path}
		}
	}
	return out
}
