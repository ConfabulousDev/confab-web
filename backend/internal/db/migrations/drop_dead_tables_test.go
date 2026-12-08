package migrations_test

import (
	"database/sql"
	"fmt"
	"slices"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// The three tables 000061 drops (x7tv): the retired v1 tokens card and the
// pre-sync-API runs/files pair, none referenced by code since #533.
var droppedTables = []string{"session_card_tokens", "runs", "files"}

// Every relation the three tables own: the tables, their primary keys,
// secondary indexes and BIGSERIAL sequences.
var droppedRelations = []string{
	"session_card_tokens", "session_card_tokens_pkey",
	"runs", "runs_pkey", "runs_id_seq",
	"idx_runs_session_id", "idx_runs_end_timestamp", "idx_runs_created_at", "idx_runs_last_activity",
	"files", "files_pkey", "files_id_seq",
	"idx_files_run", "idx_files_run_type_size",
}

// tableShape describes the dropped tables in one line per column, index,
// constraint and comment, sorted, so two databases compare with slices.Equal.
func tableShape(t *testing.T, conn *sql.DB) []string {
	t.Helper()
	queries := []string{
		`SELECT format('column %s.%s #%s %s len=%s num=%s,%s null=%s default=%s comment=%s',
		        c.table_name, c.column_name, c.ordinal_position, c.data_type,
		        c.character_maximum_length, c.numeric_precision, c.numeric_scale,
		        c.is_nullable, c.column_default,
		        col_description(format('%I', c.table_name)::regclass, c.ordinal_position))
		   FROM information_schema.columns c
		  WHERE c.table_schema = 'public' AND c.table_name = ANY($1)`,
		`SELECT format('index %s', indexdef)
		   FROM pg_indexes WHERE schemaname = 'public' AND tablename = ANY($1)`,
		`SELECT format('constraint %s %s', con.conname, pg_get_constraintdef(con.oid))
		   FROM pg_constraint con JOIN pg_class rel ON rel.oid = con.conrelid
		  WHERE rel.relname = ANY($1)`,
		`SELECT format('table %s comment=%s', relname, obj_description(oid, 'pg_class'))
		   FROM pg_class WHERE relkind = 'r' AND relname = ANY($1)`,
	}
	var shape []string
	for _, q := range queries {
		shape = append(shape, queryStrings(t, conn, q, droppedTables)...)
	}
	slices.Sort(shape)
	return shape
}

func remainingRelations(t *testing.T, conn *sql.DB) []string {
	t.Helper()
	return queryStrings(t, conn, `SELECT relname FROM pg_class WHERE relname = ANY($1) ORDER BY relname`, droppedRelations)
}

// queryStrings runs a single-text-column query and returns its rows.
func queryStrings(t *testing.T, conn *sql.DB, query string, args ...any) []string {
	t.Helper()
	rows, err := conn.Query(query, args...)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return out
}

// TestMigration000061_DropsDeadTables runs 000061 up, down and up through
// golang-migrate. Up must remove the three tables with every index and
// sequence they own; down must recreate exactly the shape the real chain had
// at version 60 (000001 + 000010 for runs/files; 000015 + 000018 + 000039 for
// session_card_tokens), compared against a sibling database migrated to 60.
func TestMigration000061_DropsDeadTables(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	conn := env.DB.Conn()

	if got := remainingRelations(t, conn); len(got) != 0 {
		t.Fatalf("at head, 000061 must have dropped every dead relation; still present: %v", got)
	}

	ref := env.NewDatabaseAtVersion(t, "ref_v60", 60)
	want := tableShape(t, ref)
	if len(want) == 0 {
		t.Fatal("reference database at version 60 has none of the dead tables; the comparison would be vacuous")
	}

	env.MigrateTo(t, 60)
	got := tableShape(t, conn)
	if !slices.Equal(got, want) {
		t.Errorf("000061 down must recreate the version-60 shape\n%s", shapeDiff(want, got))
	}

	env.MigrateTo(t, 61)
	if got := remainingRelations(t, conn); len(got) != 0 {
		t.Errorf("000061 up after down must drop every dead relation; still present: %v", got)
	}
}

func shapeDiff(want, got []string) string {
	var out string
	for _, w := range want {
		if !slices.Contains(got, w) {
			out += fmt.Sprintf("  missing: %s\n", w)
		}
	}
	for _, g := range got {
		if !slices.Contains(want, g) {
			out += fmt.Sprintf("  extra:   %s\n", g)
		}
	}
	return out
}
