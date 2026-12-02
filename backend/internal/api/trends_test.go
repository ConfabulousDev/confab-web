package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestParseDateRangeParams_Defaults(t *testing.T) {
	utcToday := func() time.Time {
		now := time.Now().UTC()
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	}
	today := utcToday()
	rec := httptest.NewRecorder()
	got := parseDateRangeParams(rec, httptest.NewRequest("GET", "/api/v1/trends", nil))
	if got == nil {
		t.Fatalf("parseDateRangeParams returned nil, body=%s", rec.Body.String())
	}
	if !utcToday().Equal(today) {
		t.Skip("UTC date rolled over during the call")
	}

	// Default: the 7 UTC days before today, through the end of today.
	if want := today.Add(-7 * 24 * time.Hour).Unix(); got.StartTS != want {
		t.Errorf("StartTS = %d, want %d", got.StartTS, want)
	}
	if want := today.Add(24 * time.Hour).Unix(); got.EndTS != want {
		t.Errorf("EndTS = %d, want %d", got.EndTS, want)
	}
	if got.TZOffset != 0 {
		t.Errorf("TZOffset = %d, want 0", got.TZOffset)
	}
}

func TestParseDateRangeParams_Explicit(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/trends?start_ts=1000&end_ts=2000&tz_offset=-120", nil)
	got := parseDateRangeParams(rec, req)
	if got == nil {
		t.Fatalf("parseDateRangeParams returned nil, body=%s", rec.Body.String())
	}
	if got.StartTS != 1000 || got.EndTS != 2000 || got.TZOffset != -120 {
		t.Errorf("got %+v, want {StartTS:1000 EndTS:2000 TZOffset:-120}", *got)
	}
}

func TestParseDateRangeParams_Rejects(t *testing.T) {
	maxRange := strconv.Itoa(maxTrendsRangeSeconds)
	tests := []struct {
		name    string
		query   string
		wantErr string
	}{
		{"bad start_ts", "start_ts=abc&end_ts=10", "Invalid start_ts"},
		{"bad end_ts", "start_ts=1&end_ts=x", "Invalid end_ts"},
		{"bad tz_offset", "start_ts=1&end_ts=10&tz_offset=1.5", "Invalid tz_offset"},
		{"end equals start", "start_ts=10&end_ts=10", "end_ts must be after start_ts"},
		{"end before start", "start_ts=10&end_ts=5", "end_ts must be after start_ts"},
		{"range over 90 days", "start_ts=0&end_ts=" + strconv.Itoa(maxTrendsRangeSeconds+1), "Date range cannot exceed 90 days"},
		// Exactly 90 days is allowed (sanity check for the boundary below).
		{"range at 90 days", "start_ts=0&end_ts=" + maxRange, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			got := parseDateRangeParams(rec, httptest.NewRequest("GET", "/api/v1/trends?"+tt.query, nil))
			if tt.wantErr == "" {
				if got == nil {
					t.Fatalf("unexpected rejection: %s", rec.Body.String())
				}
				return
			}
			if got != nil {
				t.Fatalf("expected rejection, got %+v", *got)
			}
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
			var body struct {
				Error string `json:"error"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if body.Error != tt.wantErr {
				t.Errorf("error = %q, want %q", body.Error, tt.wantErr)
			}
		})
	}
}
