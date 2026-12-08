package analytics

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/jackc/pgx/v5/pgconn"
)

// trends_shared.go: helpers shared by the Trends and org analytics read paths —
// the local date range a response reports, and the timeout predicate + PII-safe
// WARN for card aggregations that degrade instead of failing the response.

// localDateRange converts an epoch-second range into the local calendar dates a
// Trends/org response reports. tzOffsetMin is a JS getTimezoneOffset value
// (minutes, positive west of UTC). startTS is inclusive and endTS is exclusive,
// so EndDate is the local day before endTS.
func localDateRange(startTS, endTS int64, tzOffsetMin int) DateRange {
	tz := time.Duration(tzOffsetMin) * time.Minute
	return DateRange{
		StartDate: time.Unix(startTS, 0).UTC().Add(-tz).Format("2006-01-02"),
		EndDate:   time.Unix(endTS, 0).UTC().Add(-tz).Add(-24 * time.Hour).Format("2006-01-02"),
	}
}

// isTimeoutErr reports whether err is a query cancellation/deadline that should
// degrade the cost-by-model card rather than fail the whole Trends response —
// a context deadline (context.DeadlineExceeded, possibly wrapped) or a Postgres
// query_canceled (SQLSTATE 57014).
func isTimeoutErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "57014" {
		return true
	}
	return false
}

// logTrendsCardTimeout emits the shared PII-safe WARN for a timed-out Trends card
// aggregation (cost_by_model, cost_distribution). It logs filter SHAPES/COUNTS
// only — never owner emails or repo names — so a self-hoster can file a useful
// upstream issue without leaking data. One place keeps that PII-safe field list
// honest across cards (y1w5).
func logTrendsCardTimeout(ctx context.Context, cardName string, userID int64, req TrendsRequest, started time.Time, err error) {
	rangeDays := 0
	if req.EndTS > req.StartTS {
		rangeDays = int((req.EndTS - req.StartTS) / 86400)
	}
	logger.Ctx(ctx).Warn("trends card aggregation timed out — report upstream with this metadata",
		"card", cardName,
		"user_id", userID,
		"start_ts", req.StartTS,
		"end_ts", req.EndTS,
		"range_days", rangeDays,
		"tz_offset", req.TZOffset,
		"providers", strings.Join(req.Providers, ","),
		"owner_count", len(req.Owners),
		"repo_count", len(req.Repos),
		"include_no_repo", req.IncludeNoRepo,
		"model_filter_count", len(req.Models),
		"timeout_ms", costByModelTimeout.Milliseconds(),
		"elapsed_ms", time.Since(started).Milliseconds(),
		"error", err,
	)
}
