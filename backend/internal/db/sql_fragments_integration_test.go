package db_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// Integration tests for the pure-string SQL fragment helpers (SessionTitleExpr,
// the V2*Expr token readers, RepoMatchExpr, ListableSessionPredicate). Each one
// is executed against the test Postgres so a typo in a column name, JSONB key,
// or operator fails here rather than only in a downstream caller's test.
// Where the fragment reads only columns of its alias, the alias is bound to a
// derived table of parameters so no schema rows are needed.

func TestSessionTitleExpr_PrecedenceAndEmptySkipping(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)

	query := `SELECT ` + db.SessionTitleExpr("s") + ` FROM (SELECT
		$1::text AS custom_title, $2::text AS suggested_session_title,
		$3::text AS summary, $4::text AS first_user_message) s`

	cases := []struct {
		name                                  string
		custom, suggested, summary, firstUser *string
		want                                  *string
	}{
		{"custom wins", new("C"), new("S"), new("Y"), new("F"), new("C")},
		{"suggested when no custom", nil, new("S"), new("Y"), new("F"), new("S")},
		{"summary when no custom or suggested", nil, nil, new("Y"), new("F"), new("Y")},
		{"first user message last", nil, nil, nil, new("F"), new("F")},
		{"empty strings are skipped", new(""), new(""), new(""), new("F"), new("F")},
		{"all null is null", nil, nil, nil, nil, nil},
		{"all empty is null", new(""), new(""), new(""), new(""), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got *string
			if err := env.DB.QueryRow(context.Background(), query,
				c.custom, c.suggested, c.summary, c.firstUser).Scan(&got); err != nil {
				t.Fatalf("query: %v", err)
			}
			if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
				t.Errorf("title = %v, want %v", deref(got), deref(c.want))
			}
		})
	}
}

func deref(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%q", *p)
}

func TestV2TokenExprs_ExtractTopLevelKeys(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)

	query := fmt.Sprintf(`SELECT %s, %s, %s, %s, %s FROM (SELECT $1::jsonb AS data) v`,
		db.V2TotalCostExpr("v"), db.V2TotalInputExpr("v"), db.V2TotalOutputExpr("v"),
		db.V2TotalCacheCreationExpr("v"), db.V2TotalCacheReadExpr("v"))

	t.Run("all keys present", func(t *testing.T) {
		data := `{"total_cost_usd":"1.25","total_input":10,"total_output":20,"total_cache_creation":30,"total_cache_read":40,"models":{}}`
		var cost, in, out, cc, cr *string
		if err := env.DB.QueryRow(context.Background(), query, data).Scan(&cost, &in, &out, &cc, &cr); err != nil {
			t.Fatalf("query: %v", err)
		}
		got := []string{deref(cost), deref(in), deref(out), deref(cc), deref(cr)}
		want := []string{`"1.25"`, `"10"`, `"20"`, `"30"`, `"40"`}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("column %d = %s, want %s", i, got[i], want[i])
			}
		}
	})

	t.Run("missing keys are null", func(t *testing.T) {
		var cost, in, out, cc, cr *string
		if err := env.DB.QueryRow(context.Background(), query, `{}`).Scan(&cost, &in, &out, &cc, &cr); err != nil {
			t.Fatalf("query: %v", err)
		}
		for i, p := range []*string{cost, in, out, cc, cr} {
			if p != nil {
				t.Errorf("column %d = %q, want NULL", i, *p)
			}
		}
	})
}

func TestRepoMatchExpr_ComparesResolvedRoot(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)

	query := `SELECT ` + db.RepoMatchExpr("s", "$2::text[]") + ` FROM (SELECT $1::jsonb AS git_info) s`

	forkWithUpstream := `{"repo_url":"git@github.com:jackie/confab-web.git","remotes":[{"name":"upstream","fetch_url":"https://github.com/ConfabulousDev/confab-web.git"}],"tracking_remote":"upstream"}`
	plain := `{"repo_url":"https://github.com/acme/widgets"}`

	cases := []struct {
		name    string
		gitInfo string
		repos   []string
		want    bool
	}{
		{"plain repo matches its own owner/repo", plain, []string{"acme/widgets"}, true},
		{"any element of the array matches", plain, []string{"x/y", "acme/widgets"}, true},
		{"plain repo does not match other repo", plain, []string{"acme/other"}, false},
		{"fork resolves to tracked upstream", forkWithUpstream, []string{"ConfabulousDev/confab-web"}, true},
		{"fork's own name no longer matches", forkWithUpstream, []string{"jackie/confab-web"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got bool
			if err := env.DB.QueryRow(context.Background(), query, c.gitInfo, c.repos).Scan(&got); err != nil {
				t.Fatalf("query: %v", err)
			}
			if got != c.want {
				t.Errorf("match = %v, want %v", got, c.want)
			}
		})
	}
}

func TestListableSessionPredicate_RequiresLinesAndSummaryOrFirstMessage(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	ctx := context.Background()

	user := testutil.CreateTestUser(t, env, "listable@example.com", "Listable User")

	mk := func(ext string, summary, firstMsg *string, lines ...int) string {
		t.Helper()
		id := testutil.CreateTestSession(t, env, user.ID, ext)
		if _, err := env.DB.Exec(ctx,
			`UPDATE sessions SET summary = $2, first_user_message = $3 WHERE id = $1`,
			id, summary, firstMsg); err != nil {
			t.Fatalf("update session: %v", err)
		}
		for i, n := range lines {
			testutil.CreateTestSyncFile(t, env, id, fmt.Sprintf("f%d.jsonl", i), "transcript", n)
		}
		return id
	}

	withSummary := mk("summary-and-lines", new("sum"), nil, 5)
	withFirstMsg := mk("first-msg-and-lines", nil, new("hi"), 0, 3)
	noText := mk("lines-but-no-text", nil, nil, 5)
	zeroLines := mk("text-but-zero-lines", new("sum"), new("hi"), 0)
	noFiles := mk("text-but-no-files", new("sum"), nil)

	rows, err := env.DB.Conn().QueryContext(ctx,
		`SELECT s.id::text FROM sessions s WHERE s.user_id = $1 AND `+db.ListableSessionPredicate("s"), user.ID)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()
	got := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got[id] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}

	for id, want := range map[string]bool{
		withSummary: true, withFirstMsg: true,
		noText: false, zeroLines: false, noFiles: false,
	} {
		if got[id] != want {
			t.Errorf("session %s listable = %v, want %v", id, got[id], want)
		}
	}
}
