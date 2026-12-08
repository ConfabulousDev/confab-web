package admin

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/models"
)

// Unit tests for parseInvalidateCardsRequest. The HTTP integration tests
// (card_invalidations_test.go) assert the 400 status; these pin the parsed
// values and the exact user-facing error messages.

func TestParseInvalidateCardsRequest_Success(t *testing.T) {
	falseVal := false
	req := &InvalidateCardsRequest{
		StartDate: "2026-04-01T00:00:00+02:00",
		EndDate:   "2026-04-10T00:00:00Z",
		CardTypes: []string{"session_card_tokens_v2", analytics.SessionTitleInvalidationTarget},
		Providers: []string{models.ProviderClaudeCode},
		Reason:    "  pricing fix  ",
		DryRun:    &falseVal,
	}
	out, dryRun, reason, err := parseInvalidateCardsRequest(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := time.Date(2026, 3, 31, 22, 0, 0, 0, time.UTC); !out.StartDate.Equal(want) {
		t.Errorf("StartDate = %v, want %v", out.StartDate, want)
	}
	if out.EndDate == nil || !out.EndDate.Equal(time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("EndDate = %v, want 2026-04-10T00:00:00Z", out.EndDate)
	}
	if !reflect.DeepEqual(out.CardTypes, req.CardTypes) {
		t.Errorf("CardTypes = %v, want %v", out.CardTypes, req.CardTypes)
	}
	if want := models.ExpandWithAliases([]string{models.ProviderClaudeCode}); !reflect.DeepEqual(out.Providers, want) {
		t.Errorf("Providers = %v, want alias-expanded %v", out.Providers, want)
	}
	if !slices.Contains(out.Providers, models.ProviderClaudeCodeLegacy) {
		t.Errorf("Providers = %v, want legacy alias %q included", out.Providers, models.ProviderClaudeCodeLegacy)
	}
	if dryRun {
		t.Error("dryRun = true, want false (explicit)")
	}
	if reason != "pricing fix" {
		t.Errorf("reason = %q, want trimmed %q", reason, "pricing fix")
	}
}

func TestParseInvalidateCardsRequest_Defaults(t *testing.T) {
	out, dryRun, _, err := parseInvalidateCardsRequest(&InvalidateCardsRequest{
		StartDate: "2026-04-01T00:00:00Z",
		CardTypes: []string{"session_card_tokens_v2"},
		Reason:    "r",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dryRun {
		t.Error("dryRun = false, want true when dry_run is omitted")
	}
	if out.EndDate != nil {
		t.Errorf("EndDate = %v, want nil (open-ended)", out.EndDate)
	}
	if out.Providers != nil {
		t.Errorf("Providers = %v, want nil (all providers)", out.Providers)
	}
}

func TestParseInvalidateCardsRequest_ReasonLengthBoundary(t *testing.T) {
	base := InvalidateCardsRequest{StartDate: "2026-04-01T00:00:00Z", CardTypes: []string{"session_card_tokens_v2"}}

	ok := base
	ok.Reason = strings.Repeat("a", maxReasonLen)
	if _, _, _, err := parseInvalidateCardsRequest(&ok); err != nil {
		t.Errorf("reason of exactly %d chars: unexpected error %v", maxReasonLen, err)
	}

	tooLong := base
	tooLong.Reason = strings.Repeat("a", maxReasonLen+1)
	_, _, _, err := parseInvalidateCardsRequest(&tooLong)
	if err == nil || err.Error() != "reason too long (max 500 chars)" {
		t.Errorf("reason of %d chars: err = %v, want %q", maxReasonLen+1, err, "reason too long (max 500 chars)")
	}
}

func TestParseInvalidateCardsRequest_Errors(t *testing.T) {
	cases := []struct {
		name    string
		req     InvalidateCardsRequest
		wantErr string
	}{
		{
			name:    "whitespace start_date",
			req:     InvalidateCardsRequest{StartDate: "   ", CardTypes: []string{"session_card_tokens_v2"}, Reason: "r"},
			wantErr: "start_date is required",
		},
		{
			name:    "unparseable end_date",
			req:     InvalidateCardsRequest{StartDate: "2026-04-01T00:00:00Z", EndDate: "2026-04-10", CardTypes: []string{"session_card_tokens_v2"}, Reason: "r"},
			wantErr: "timestamp must include timezone (Z or ±hh:mm): 2026-04-10",
		},
		{
			name:    "end equal to start",
			req:     InvalidateCardsRequest{StartDate: "2026-04-01T00:00:00Z", EndDate: "2026-04-01T00:00:00Z", CardTypes: []string{"session_card_tokens_v2"}, Reason: "r"},
			wantErr: "end_date must be after start_date",
		},
		{
			name:    "unknown card type",
			req:     InvalidateCardsRequest{StartDate: "2026-04-01T00:00:00Z", CardTypes: []string{"session_card_tokens_v2", "nope"}, Reason: "r"},
			wantErr: "unknown card_type: nope",
		},
		{
			name:    "legacy provider alias",
			req:     InvalidateCardsRequest{StartDate: "2026-04-01T00:00:00Z", CardTypes: []string{"session_card_tokens_v2"}, Providers: []string{models.ProviderClaudeCodeLegacy}, Reason: "r"},
			wantErr: "unknown provider: " + models.ProviderClaudeCodeLegacy,
		},
		{
			name:    "whitespace reason",
			req:     InvalidateCardsRequest{StartDate: "2026-04-01T00:00:00Z", CardTypes: []string{"session_card_tokens_v2"}, Reason: " \t "},
			wantErr: "reason is required",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, _, err := parseInvalidateCardsRequest(&tc.req)
			if err == nil || err.Error() != tc.wantErr {
				t.Errorf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
