package analytics

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// TestLocalDateRange pins the epoch→local-date conversion shared by Trends and
// org analytics: the offset is a JS getTimezoneOffset value (minutes, positive
// west of UTC), StartTS is inclusive and EndTS is exclusive, so the reported
// end date is the local day before EndTS.
func TestLocalDateRange(t *testing.T) {
	at := func(s string) int64 {
		t.Helper()
		ts, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		return ts.Unix()
	}
	tests := []struct {
		name        string
		startTS     int64
		endTS       int64
		tzOffsetMin int
		want        DateRange
	}{
		{
			name:    "UTC week, exclusive end",
			startTS: at("2026-01-01T00:00:00Z"), endTS: at("2026-01-08T00:00:00Z"),
			want: DateRange{StartDate: "2026-01-01", EndDate: "2026-01-07"},
		},
		{
			name:    "positive offset (PST, west of UTC)",
			startTS: at("2026-01-01T08:00:00Z"), endTS: at("2026-01-08T08:00:00Z"), tzOffsetMin: 480,
			want: DateRange{StartDate: "2026-01-01", EndDate: "2026-01-07"},
		},
		{
			name:    "negative offset (JST, east of UTC) crosses the year in UTC",
			startTS: at("2025-12-31T15:00:00Z"), endTS: at("2026-01-07T15:00:00Z"), tzOffsetMin: -540,
			want: DateRange{StartDate: "2026-01-01", EndDate: "2026-01-07"},
		},
		{
			name:    "single local day: start and end dates coincide",
			startTS: at("2026-03-10T00:00:00Z"), endTS: at("2026-03-11T00:00:00Z"),
			want: DateRange{StartDate: "2026-03-10", EndDate: "2026-03-10"},
		},
		{
			name:    "end one second past local midnight still reports that day",
			startTS: at("2026-03-10T00:00:00Z"), endTS: at("2026-03-11T00:00:01Z"),
			want: DateRange{StartDate: "2026-03-10", EndDate: "2026-03-10"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := localDateRange(tt.startTS, tt.endTS, tt.tzOffsetMin)
			if got != tt.want {
				t.Errorf("localDateRange(%d, %d, %d) = %+v, want %+v", tt.startTS, tt.endTS, tt.tzOffsetMin, got, tt.want)
			}
		})
	}
}

// TestIsTimeoutErr pins which errors degrade the cost-by-model card (graceful)
// versus surface as a hard failure. Context deadlines (possibly wrapped) and
// Postgres query_canceled (57014) degrade; everything else does not.
func TestIsTimeoutErr(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"context deadline exceeded", context.DeadlineExceeded, true},
		{"wrapped context deadline", fmt.Errorf("cost-by-model query: %w", context.DeadlineExceeded), true},
		{"postgres query_canceled 57014", &pgconn.PgError{Code: "57014"}, true},
		{"wrapped postgres 57014", fmt.Errorf("scan: %w", &pgconn.PgError{Code: "57014"}), true},
		{"nil", nil, false},
		{"unrelated error", errors.New("connection refused"), false},
		{"other pg error", &pgconn.PgError{Code: "23505"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isTimeoutErr(tt.err); got != tt.want {
				t.Errorf("isTimeoutErr(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}
