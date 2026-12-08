package analytics

import (
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/db"
)

// Unit tests for the regular-card registry (card_registry.go) and the
// staleness SQL generated from it. The Postgres behavior of the generated SQL
// is gated by TestStalenessQueries_EveryRegularCard (precompute integration).

// TestRegularCards_Order pins the registry order: ToResponse's
// ComputedAt/ComputedLines fallback takes the first present card in this order
// (tokens_v2 preferred).
func TestRegularCards_Order(t *testing.T) {
	want := []string{"tokens_v2", "session", "tools", "code_activity", "conversation",
		"agents_and_skills", "redactions", "workflows"}
	var got []string
	for _, rc := range regularCards {
		got = append(got, rc.key)
	}
	if !slices.Equal(got, want) {
		t.Errorf("regularCards keys = %v, want %v", got, want)
	}
}

// TestRegularCards_TablesMatchAllCardTableNames pins the admin invalidation
// list (db.AllCardTableNames, kept in db for import-graph rule 4) to the tables
// the store reads and writes: one table per registry card plus smart_recap,
// which is stored outside the registry. A retired table left in the list would
// make every invalidation DELETE from it; a missing one would never be
// invalidated.
func TestRegularCards_TablesMatchAllCardTableNames(t *testing.T) {
	want := []string{"session_card_smart_recap"}
	for _, rc := range regularCards {
		want = append(want, rc.table.name)
	}
	got := slices.Clone(db.AllCardTableNames)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("db.AllCardTableNames = %v, want registry tables + smart_recap = %v", got, want)
	}
}

func TestRegularCards_KeysUniqueAndTablesNamedAfterKeys(t *testing.T) {
	seen := map[string]bool{}
	for _, rc := range regularCards {
		if rc.key == "" {
			t.Fatal("registry card with an empty key")
		}
		if seen[rc.key] {
			t.Errorf("duplicate registry key %q", rc.key)
		}
		seen[rc.key] = true
		if rc.table.name != "session_card_"+rc.key {
			t.Errorf("card %q: table %q, want session_card_%s", rc.key, rc.table.name, rc.key)
		}
		if rc.version <= 0 {
			t.Errorf("card %q: version %d, want a positive compute version", rc.key, rc.version)
		}
	}
}

// TestRegularCards_CoverEveryCardsField: every *XCardRecord field of Cards is
// reached by exactly one registry card, and the registry has no card without a
// field. Adding a Cards field without a registry entry (or wiring an entry to
// the wrong field) fails here.
func TestRegularCards_CoverEveryCardsField(t *testing.T) {
	fields := 0
	for field := range reflect.TypeFor[Cards]().Fields() {
		if field.Type.Kind() != reflect.Pointer || !strings.HasSuffix(field.Type.Elem().Name(), "CardRecord") {
			continue
		}
		fields++
		c := &Cards{}
		reflect.ValueOf(c).Elem().FieldByName(field.Name).Set(reflect.New(field.Type.Elem()))
		var reached []string
		for _, rc := range regularCards {
			if rc.header(c) != nil {
				reached = append(reached, rc.key)
			}
		}
		if len(reached) != 1 {
			t.Errorf("Cards.%s is reached by registry cards %v, want exactly one", field.Name, reached)
		}
	}
	if fields != len(regularCards) {
		t.Errorf("Cards has %d *CardRecord fields, registry has %d cards", fields, len(regularCards))
	}
}

// TestRegularCards_ColumnTargetsMatchColumns guards each card's single
// column-target list (used for both Scan and the upsert binds) against
// drifting from its column list: one target per column.
func TestRegularCards_ColumnTargetsMatchColumns(t *testing.T) {
	for _, rc := range regularCards {
		if want := len(rc.table.allCols()); rc.numCols != want {
			t.Errorf("%s: %d column targets, %d columns %v", rc.table.name, rc.numCols, want, rc.table.allCols())
		}
	}
}

// TestToCards_StampsEveryRegistryCard is the D3 guard for the explicit
// ToCards: every registry card is written, stamped with its registry version,
// the session and the line count.
func TestToCards_StampsEveryRegistryCard(t *testing.T) {
	cards := (&ComputeResult{}).ToCards("sess-1", 42)
	for _, rc := range regularCards {
		h := rc.header(cards)
		if h == nil {
			t.Errorf("ToCards does not set card %q", rc.key)
			continue
		}
		if h.Version != rc.version || h.UpToLine != 42 || h.SessionID != "sess-1" || h.ComputedAt.IsZero() {
			t.Errorf("card %q header = %+v, want version %d, up_to_line 42, session sess-1, computed_at set",
				rc.key, *h, rc.version)
		}
	}
	if !cards.AllValid(42) {
		t.Error("ToCards result is not AllValid at its own line count")
	}
}

func TestCardHeader_IsValid(t *testing.T) {
	tests := []struct {
		name string
		h    *CardHeader
		want bool
	}{
		{"nil header", nil, false},
		{"current", &CardHeader{Version: 3, UpToLine: 100}, true},
		{"wrong version", &CardHeader{Version: 2, UpToLine: 100}, false},
		{"stale line count", &CardHeader{Version: 3, UpToLine: 99}, false},
		{"future line count", &CardHeader{Version: 3, UpToLine: 101}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.h.isValid(3, 100); got != tt.want {
				t.Errorf("isValid(3, 100) = %v, want %v", got, tt.want)
			}
		})
	}
}

// fakeCards is a registry stand-in for the SQL fragment tests.
func fakeCards(keys ...string) []regularCard {
	var cards []regularCard
	for i, k := range keys {
		cards = append(cards, regularCard{key: k, version: 10 + i, table: cardTable{name: "session_card_" + k}})
	}
	return cards
}

func TestStaleSQLFragments_OneCard(t *testing.T) {
	cards := fakeCards("a")
	checks := []struct{ name, got, want string }{
		{"left joins", cardsLeftJoinSQL(cards),
			"LEFT JOIN session_card_a rc_a ON sl.session_id = rc_a.session_id"},
		{"all exist", cardsAllExistSQL(cards), "rc_a.session_id IS NOT NULL"},
		{"version mismatch", cardsVersionMismatchSQL(cards, 8),
			"(rc_a.session_id IS NOT NULL AND rc_a.version != $8)"},
		{"least up_to_line", cardsLeastSQL(cards, "up_to_line", "0"), "LEAST(COALESCE(rc_a.up_to_line, 0))"},
		{"current joins", cardsCurrentJoinSQL(cards, 4),
			"JOIN session_card_a rc_a ON sl.session_id = rc_a.session_id" +
				" AND rc_a.version = $4 AND rc_a.up_to_line = sl.total_lines"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s =\n%s\nwant\n%s", c.name, c.got, c.want)
		}
	}
	if got := cardVersionArgs(cards); !reflect.DeepEqual(got, []any{10}) {
		t.Errorf("cardVersionArgs = %v, want [10]", got)
	}
}

func TestStaleSQLFragments_TwoCards(t *testing.T) {
	cards := fakeCards("a", "b")
	checks := []struct{ name, got, want string }{
		{"left joins", cardsLeftJoinSQL(cards),
			"LEFT JOIN session_card_a rc_a ON sl.session_id = rc_a.session_id\n\t\t\t" +
				"LEFT JOIN session_card_b rc_b ON sl.session_id = rc_b.session_id"},
		{"all exist", cardsAllExistSQL(cards),
			"rc_a.session_id IS NOT NULL\n\t\t\t\tAND rc_b.session_id IS NOT NULL"},
		{"version mismatch", cardsVersionMismatchSQL(cards, 8),
			"(rc_a.session_id IS NOT NULL AND rc_a.version != $8)\n\t\t\t\tOR (rc_b.session_id IS NOT NULL AND rc_b.version != $9)"},
		{"least computed_at", cardsLeastSQL(cards, "computed_at", "NOW()"),
			"LEAST(COALESCE(rc_a.computed_at, NOW()), COALESCE(rc_b.computed_at, NOW()))"},
		{"current joins", cardsCurrentJoinSQL(cards, 4),
			"JOIN session_card_a rc_a ON sl.session_id = rc_a.session_id" +
				" AND rc_a.version = $4 AND rc_a.up_to_line = sl.total_lines\n\t\t\t" +
				"JOIN session_card_b rc_b ON sl.session_id = rc_b.session_id" +
				" AND rc_b.version = $5 AND rc_b.up_to_line = sl.total_lines"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s =\n%s\nwant\n%s", c.name, c.got, c.want)
		}
	}
	if got := cardVersionArgs(cards); !reflect.DeepEqual(got, []any{10, 11}) {
		t.Errorf("cardVersionArgs = %v, want [10 11]", got)
	}
}

var placeholderRe = regexp.MustCompile(`\$(\d+)`)

// TestStaleQueries_PlaceholdersAndTables checks each rendered staleness query
// (built from the real registry) at the text level: its placeholders are
// exactly $1..$(fixed + cards), with the card versions after the fixed
// parameters, every regular card table is joined once, and the session_lines
// CTE is shared. Run with -v to print the rendered queries.
func TestStaleQueries_PlaceholdersAndTables(t *testing.T) {
	queries := []struct {
		name   string
		sql    string
		fixed  int
		joinKw string // how each card table is joined
	}{
		{"FindStaleSessions", findStaleSessionsSQL, staleSessionsFixedParams, "LEFT JOIN "},
		{"FindStaleSmartRecapSessions", findStaleSmartRecapSQL, staleSmartRecapFixedParams, "\tJOIN "},
		{"FindStaleSearchIndexSessions", findStaleSearchIndexSQL, staleSearchIndexFixedParams, "\tJOIN "},
	}
	for _, q := range queries {
		t.Run(q.name, func(t *testing.T) {
			t.Log(q.sql)
			seen := map[int]bool{}
			for _, m := range placeholderRe.FindAllStringSubmatch(q.sql, -1) {
				n, _ := strconv.Atoi(m[1])
				seen[n] = true
			}
			wantMax := q.fixed + len(regularCards)
			for n := 1; n <= wantMax; n++ {
				if !seen[n] {
					t.Errorf("placeholder $%d unused (want $1..$%d)", n, wantMax)
				}
			}
			for n := range seen {
				if n < 1 || n > wantMax {
					t.Errorf("placeholder $%d out of range $1..$%d", n, wantMax)
				}
			}
			for i, rc := range regularCards {
				join := q.joinKw + rc.table.name + " rc_" + rc.key + " ON "
				if c := strings.Count(q.sql, join); c != 1 {
					t.Errorf("%q appears %d times, want 1", join, c)
				}
				version := "rc_" + rc.key + ".version " // followed by = or !=
				param := "$" + strconv.Itoa(q.fixed+i+1)
				if !strings.Contains(q.sql, version) || !strings.Contains(q.sql, param) {
					t.Errorf("card %s is not version-checked against %s", rc.key, param)
				}
			}
			if !strings.Contains(q.sql, sessionLinesCTE) {
				t.Error("query does not use the shared sessionLinesCTE")
			}
		})
	}
}
