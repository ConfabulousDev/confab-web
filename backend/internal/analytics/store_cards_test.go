package analytics

import (
	"slices"
	"testing"
)

// Unit tests for the store_cards.go SQL generator and JSON column adapters.
// The round trip against Postgres is covered by the integration tests; these
// pin the generated SQL shape and the adapters' edge cases without Docker.

func TestCardTable_SelectSQL(t *testing.T) {
	ct := cardTable{name: "session_card_x", dataCols: []string{"a", "b"}}
	want := "SELECT session_id, version, computed_at, up_to_line, a, b FROM session_card_x WHERE session_id = $1"
	if got := ct.selectSQL(); got != want {
		t.Errorf("selectSQL() =\n%s\nwant\n%s", got, want)
	}
}

func TestCardTable_UpsertSQL(t *testing.T) {
	ct := cardTable{name: "session_card_x", dataCols: []string{"a", "b"}}
	want := "INSERT INTO session_card_x (session_id, version, computed_at, up_to_line, a, b) " +
		"VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (session_id) DO UPDATE SET " +
		"version = EXCLUDED.version, computed_at = EXCLUDED.computed_at, " +
		"up_to_line = EXCLUDED.up_to_line, a = EXCLUDED.a, b = EXCLUDED.b"
	if got := ct.upsertSQL(); got != want {
		t.Errorf("upsertSQL() =\n%s\nwant\n%s", got, want)
	}
}

func TestJSONCol_Scan(t *testing.T) {
	t.Run("bytes", func(t *testing.T) {
		var m map[string]int
		if err := (jsonCol[map[string]int]{&m}).Scan([]byte(`{"go":2}`)); err != nil {
			t.Fatal(err)
		}
		if m["go"] != 2 {
			t.Errorf("got %v", m)
		}
	})
	t.Run("string", func(t *testing.T) {
		var s []string
		if err := (jsonCol[[]string]{&s}).Scan(`["a","b"]`); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(s, []string{"a", "b"}) {
			t.Errorf("got %v", s)
		}
	})
	t.Run("NULL resets to zero value", func(t *testing.T) {
		s := []string{"stale"}
		if err := (jsonCol[[]string]{&s}).Scan(nil); err != nil {
			t.Fatal(err)
		}
		if s != nil {
			t.Errorf("got %v, want nil", s)
		}
	})
	t.Run("unsupported source type", func(t *testing.T) {
		var m map[string]int
		if err := (jsonCol[map[string]int]{&m}).Scan(42); err == nil {
			t.Error("expected error for int source")
		}
	})
	t.Run("malformed JSON", func(t *testing.T) {
		var m map[string]int
		if err := (jsonCol[map[string]int]{&m}).Scan([]byte(`{`)); err == nil {
			t.Error("expected error for malformed JSON")
		}
	})
}

func TestJSONCol_Value(t *testing.T) {
	var nilMap map[string]int
	v, err := (jsonCol[map[string]int]{&nilMap}).Value()
	if err != nil {
		t.Fatal(err)
	}
	// jsonCol keeps json.Marshal semantics: a nil map is stored as JSON null.
	if string(v.([]byte)) != "null" {
		t.Errorf("Value() = %s, want null", v)
	}
}

func TestJSONSliceCol_Value(t *testing.T) {
	var runs []WorkflowRun
	v, err := (jsonSliceCol[WorkflowRun]{&runs}).Value()
	if err != nil {
		t.Fatal(err)
	}
	if string(v.([]byte)) != "[]" {
		t.Errorf("nil slice Value() = %s, want []", v)
	}

	runs = []WorkflowRun{{RunID: "wf-1", EstimatedUSD: "0"}}
	v, err = (jsonSliceCol[WorkflowRun]{&runs}).Value()
	if err != nil {
		t.Fatal(err)
	}
	var back []WorkflowRun
	if err := (jsonSliceCol[WorkflowRun]{&back}).Scan(v); err != nil {
		t.Fatal(err)
	}
	if len(back) != 1 || back[0].RunID != "wf-1" {
		t.Errorf("round trip = %+v", back)
	}
}
