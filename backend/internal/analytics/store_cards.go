package analytics

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// =============================================================================
// Generic session_card_* get/upsert
//
// Every card table shares the same four-column header (session_id, version,
// computed_at, up_to_line) and an ON CONFLICT (session_id) DO UPDATE upsert.
// The machinery below generates the SQL from a per-card column list and binds
// rows through one per-card column-target list (headerCols plus the card's
// cols func, see newRegularCard), used for both reads and writes. The cards
// themselves are listed once, in the regularCards registry (card_registry.go).
//
// JSONB columns are handled by sql.Scanner/driver.Valuer wrappers so the same
// target works for both reads and writes.
// =============================================================================

// jsonCol adapts a pointer to a JSON-serializable value to a JSONB column,
// implementing both sql.Scanner (unmarshal) and driver.Valuer (marshal).
type jsonCol[V any] struct{ ptr *V }

func (c jsonCol[V]) Scan(src any) error {
	if src == nil {
		var zero V
		*c.ptr = zero
		return nil
	}
	var b []byte
	switch s := src.(type) {
	case []byte:
		b = s
	case string:
		b = []byte(s)
	default:
		return fmt.Errorf("jsonCol: unsupported source type %T", src)
	}
	return json.Unmarshal(b, c.ptr)
}

func (c jsonCol[V]) Value() (driver.Value, error) { return json.Marshal(*c.ptr) }

// jsonSliceCol is like jsonCol but marshals a nil slice as an empty JSON array
// ("[]") rather than null, preserving the workflows card's stored shape.
type jsonSliceCol[E any] struct{ ptr *[]E }

func (c jsonSliceCol[E]) Scan(src any) error { return jsonCol[[]E](c).Scan(src) }

func (c jsonSliceCol[E]) Value() (driver.Value, error) {
	s := *c.ptr
	if s == nil {
		s = []E{}
	}
	return json.Marshal(s)
}

// cardHeaderCols are the columns every session_card_* table shares, in order.
var cardHeaderCols = []string{"session_id", "version", "computed_at", "up_to_line"}

// headerCols returns the column targets for cardHeaderCols, in order.
func headerCols(h *CardHeader) []any {
	return []any{&h.SessionID, &h.Version, &h.ComputedAt, &h.UpToLine}
}

// cardTable describes one session_card_* table for SQL generation.
type cardTable struct {
	name     string   // table name, e.g. "session_card_tokens_v2"
	dataCols []string // card-specific columns, after the shared header
}

func (ct cardTable) allCols() []string {
	cols := make([]string, 0, len(cardHeaderCols)+len(ct.dataCols))
	cols = append(cols, cardHeaderCols...)
	return append(cols, ct.dataCols...)
}

func (ct cardTable) selectSQL() string {
	return fmt.Sprintf("SELECT %s FROM %s WHERE session_id = $1",
		strings.Join(ct.allCols(), ", "), ct.name)
}

func (ct cardTable) upsertSQL() string {
	cols := ct.allCols()
	placeholders := make([]string, len(cols))
	sets := make([]string, 0, len(cols)-1)
	for i, c := range cols {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		if c != "session_id" {
			sets = append(sets, fmt.Sprintf("%s = EXCLUDED.%s", c, c))
		}
	}
	return fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s) ON CONFLICT (session_id) DO UPDATE SET %s",
		ct.name, strings.Join(cols, ", "), strings.Join(placeholders, ", "),
		strings.Join(sets, ", "))
}

// getCard runs the table's SELECT and scans the row into cols' targets.
// Returns (nil, nil) when the session has no row in this table.
func getCard[T any](ctx context.Context, s *Store, ct cardTable, sessionID string,
	cols func(*T) []any) (*T, error) {
	var record T
	err := s.db.QueryRowContext(ctx, ct.selectSQL(), sessionID).Scan(cols(&record)...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &record, nil
}

// upsertCard inserts or updates a single card row, binding cols' targets.
// They are pointers: the pgx driver binds the value they point to, and a nil
// pointer field (a nil *int64 reached through **int64) as NULL.
func upsertCard[T any](ctx context.Context, s *Store, ct cardTable, record *T,
	cols func(*T) []any) error {
	_, err := s.db.ExecContext(ctx, ct.upsertSQL(), cols(record)...)
	return err
}

// =============================================================================
// Parallel GetCards/UpsertCards over the registry
// =============================================================================

// GetCards retrieves all cached card data for a session.
// Returns a Cards struct with nil fields for cards that don't exist.
// All card queries run in parallel to minimize latency.
func (s *Store) GetCards(ctx context.Context, sessionID string) (*Cards, error) {
	cards := &Cards{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	errs := make(chan error, len(regularCards))

	for _, rc := range regularCards {
		wg.Go(func() {
			assign, err := rc.fetch(ctx, s, sessionID)
			if err != nil {
				errs <- fmt.Errorf("%s: %w", rc.key, err)
				return
			}
			mu.Lock()
			assign(cards)
			mu.Unlock()
		})
	}

	wg.Wait()
	close(errs)

	if err := joinErrors(errs); err != nil {
		return nil, err
	}
	return cards, nil
}

// UpsertCards inserts or updates all set cards for a session.
// All card upserts run in parallel to minimize latency.
func (s *Store) UpsertCards(ctx context.Context, cards *Cards) error {
	var wg sync.WaitGroup
	errs := make(chan error, len(regularCards))

	for _, rc := range regularCards {
		if rc.header(cards) == nil {
			continue
		}
		wg.Go(func() {
			if err := rc.upsert(ctx, s, cards); err != nil {
				errs <- fmt.Errorf("%s: %w", rc.key, err)
			}
		})
	}

	wg.Wait()
	close(errs)

	return joinErrors(errs)
}

// joinErrors drains a closed error channel and joins its contents,
// returning nil if the channel was empty.
func joinErrors(errs <-chan error) error {
	var allErrs []error
	for err := range errs {
		allErrs = append(allErrs, err)
	}
	return errors.Join(allErrs...)
}
