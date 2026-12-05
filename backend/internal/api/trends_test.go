package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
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

// commaList returns "<prefix>0,<prefix>1,…" with n values.
func commaList(prefix string, n int) string {
	vals := make([]string, n)
	for i := range vals {
		vals[i] = prefix + strconv.Itoa(i)
	}
	return strings.Join(vals, ",")
}

func TestParseSessionFilterParams_ParsesAllFilters(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/v1/trends?repos=org/a,%20org/b&include_no_repo=false&provider=Claude-Code,CODEX", nil)
	got, err := parseSessionFilterParams(req)
	if err != nil {
		t.Fatalf("parseSessionFilterParams error: %v", err)
	}
	if !slices.Equal(got.Repos, []string{"org/a", "org/b"}) {
		t.Errorf("Repos = %v, want [org/a org/b]", got.Repos)
	}
	if got.IncludeNoRepo {
		t.Error("IncludeNoRepo = true, want false for include_no_repo=false")
	}
	if !slices.Equal(got.Providers, []string{"claude-code", "codex"}) {
		t.Errorf("Providers = %v, want [claude-code codex]", got.Providers)
	}
}

func TestParseSessionFilterParams_DefaultsWhenOmitted(t *testing.T) {
	got, err := parseSessionFilterParams(httptest.NewRequest("GET", "/api/v1/trends", nil))
	if err != nil {
		t.Fatalf("parseSessionFilterParams error: %v", err)
	}
	if len(got.Repos) != 0 || len(got.Providers) != 0 {
		t.Errorf("got Repos=%v Providers=%v, want both empty", got.Repos, got.Providers)
	}
	if !got.IncludeNoRepo {
		t.Error("IncludeNoRepo = false, want true by default")
	}
}

func TestParseSessionFilterParams_IncludeNoRepo(t *testing.T) {
	for value, want := range map[string]bool{
		"true": true, "1": true, "false": false, "0": false, "yes": false,
	} {
		t.Run(value, func(t *testing.T) {
			got, err := parseSessionFilterParams(httptest.NewRequest("GET", "/x?include_no_repo="+value, nil))
			if err != nil {
				t.Fatalf("parseSessionFilterParams error: %v", err)
			}
			if got.IncludeNoRepo != want {
				t.Errorf("include_no_repo=%s → %v, want %v", value, got.IncludeNoRepo, want)
			}
		})
	}
}

func TestParseSessionFilterParams_Rejects(t *testing.T) {
	tests := []struct {
		name    string
		query   string
		wantErr string
	}{
		{"repos over the 50-value cap", "repos=" + commaList("org/r", 51), "repo filter exceeds maximum of 50 values"},
		{"repo value too long", "repos=" + strings.Repeat("a", 513), "repo filter value exceeds maximum length of 512"},
		{"unknown provider", "provider=nope", ""},
		{"providers over the 50-value cap", "provider=" + strings.Repeat("codex,", 51), "provider filter exceeds maximum of 50 values"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseSessionFilterParams(httptest.NewRequest("GET", "/x?"+tt.query, nil))
			if err == nil {
				t.Fatal("parseSessionFilterParams error = nil, want a rejection")
			}
			if tt.wantErr != "" && err.Error() != tt.wantErr {
				t.Errorf("error = %q, want %q", err.Error(), tt.wantErr)
			}
		})
	}
}

// Exactly 50 repos is allowed (the boundary of the cap above).
func TestParseSessionFilterParams_AcceptsFiftyRepos(t *testing.T) {
	got, err := parseSessionFilterParams(httptest.NewRequest("GET", "/x?repos="+commaList("org/r", 50), nil))
	if err != nil {
		t.Fatalf("50 repos rejected: %v", err)
	}
	if len(got.Repos) != 50 {
		t.Errorf("len(Repos) = %d, want 50", len(got.Repos))
	}
}
