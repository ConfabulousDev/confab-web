package admin

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/models"
)

// Unit tests for parseSessionInsightsFilter: the success-path parsing that the
// HTTP integration tests (session_insights_test.go) only cover for 400s.

func TestParseSessionInsightsFilter(t *testing.T) {
	now := time.Date(2026, 3, 15, 12, 30, 0, 0, time.FixedZone("PST", -8*3600))
	nowUTC := now.UTC()

	t.Run("defaults: to=now (UTC), from=to-30d, no providers or owner", func(t *testing.T) {
		f, err := parseSessionInsightsFilter(url.Values{}, now)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !f.To.Equal(nowUTC) || f.To.Location() != time.UTC {
			t.Errorf("To = %v, want %v in UTC", f.To, nowUTC)
		}
		if want := nowUTC.Add(-defaultSessionInsightsRange); !f.From.Equal(want) {
			t.Errorf("From = %v, want %v", f.From, want)
		}
		if f.Providers != nil || f.OwnerID != nil {
			t.Errorf("Providers = %v, OwnerID = %v, want nil/nil", f.Providers, f.OwnerID)
		}
	})

	t.Run("RFC3339 with offset is normalized to UTC", func(t *testing.T) {
		q := url.Values{"from": {"2026-03-01T09:00:00+02:00"}, "to": {"2026-03-02T00:00:00-05:00"}}
		f, err := parseSessionInsightsFilter(q, now)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC); !f.From.Equal(want) || f.From.Location() != time.UTC {
			t.Errorf("From = %v, want %v (UTC)", f.From, want)
		}
		if want := time.Date(2026, 3, 2, 5, 0, 0, 0, time.UTC); !f.To.Equal(want) || f.To.Location() != time.UTC {
			t.Errorf("To = %v, want %v (UTC)", f.To, want)
		}
	})

	t.Run("date-only to is inclusive (next UTC midnight); date-only from is that midnight", func(t *testing.T) {
		q := url.Values{"from": {"2026-03-01"}, "to": {"2026-03-07"}}
		f, err := parseSessionInsightsFilter(q, now)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC); !f.From.Equal(want) {
			t.Errorf("From = %v, want %v", f.From, want)
		}
		if want := time.Date(2026, 3, 8, 0, 0, 0, 0, time.UTC); !f.To.Equal(want) {
			t.Errorf("To = %v, want %v", f.To, want)
		}
	})

	t.Run("same date for from and to is a valid one-day window", func(t *testing.T) {
		q := url.Values{"from": {"2026-03-01"}, "to": {"2026-03-01"}}
		if _, err := parseSessionInsightsFilter(q, now); err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("all=true leaves From zero and keeps To", func(t *testing.T) {
		q := url.Values{"all": {"true"}, "to": {"2026-03-01"}}
		f, err := parseSessionInsightsFilter(q, now)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !f.From.IsZero() {
			t.Errorf("From = %v, want zero", f.From)
		}
		if want := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC); !f.To.Equal(want) {
			t.Errorf("To = %v, want %v", f.To, want)
		}
	})

	t.Run("all=false behaves like the default window", func(t *testing.T) {
		f, err := parseSessionInsightsFilter(url.Values{"all": {"false"}}, now)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if f.From.IsZero() {
			t.Error("From is zero, want the default window start")
		}
	})

	t.Run("providers: repeated, comma-separated, case-folded, blanks skipped, order kept", func(t *testing.T) {
		q := url.Values{"provider": {" Codex , ,claude-code", "CURSOR", ""}}
		f, err := parseSessionInsightsFilter(q, now)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{models.ProviderCodex, models.ProviderClaudeCode, models.ProviderCursor}
		if !reflect.DeepEqual(f.Providers, want) {
			t.Errorf("Providers = %v, want %v", f.Providers, want)
		}
	})

	t.Run("user_id sets OwnerID", func(t *testing.T) {
		f, err := parseSessionInsightsFilter(url.Values{"user_id": {"42"}}, now)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if f.OwnerID == nil || *f.OwnerID != 42 {
			t.Errorf("OwnerID = %v, want 42", f.OwnerID)
		}
	})

	errCases := map[string]struct {
		q       url.Values
		wantSub string
	}{
		"unparseable to":            {url.Values{"to": {"tomorrow"}}, "dates must be YYYY-MM-DD or RFC3339"},
		"to without timezone":       {url.Values{"to": {"2026-03-01T00:00:00"}}, "dates must be YYYY-MM-DD or RFC3339"},
		"from equal to to":          {url.Values{"from": {"2026-03-01T00:00:00Z"}, "to": {"2026-03-01T00:00:00Z"}}, "from must be before to"},
		"default from after old to": {url.Values{"to": {"2026-03-01"}, "from": {"2026-03-05"}}, "from must be before to"},
		"all with from":             {url.Values{"all": {"1"}, "from": {"2026-03-01"}}, "all cannot be combined with from"},
		"bad all":                   {url.Values{"all": {"yes"}}, "all must be true or false"},
		"legacy provider":           {url.Values{"provider": {"claude code"}}, "unknown provider"},
		"negative user_id":          {url.Values{"user_id": {"-3"}}, "user_id must be a positive integer"},
	}
	for name, tc := range errCases {
		t.Run("error: "+name, func(t *testing.T) {
			_, err := parseSessionInsightsFilter(tc.q, now)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error = %q, want substring %q", err, tc.wantSub)
			}
		})
	}
}
