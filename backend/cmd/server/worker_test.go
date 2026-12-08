package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/pricingsource"
)

// ---------- loadWorkerConfig ----------

func TestLoadWorkerConfig_DefaultsWhenOnlyRequiredEnvSet(t *testing.T) {
	env := testEnv{}
	env.Setenv("WORKER_MAX_SESSIONS", "50")

	cfg := loadWorkerConfig(env.lookup)

	if cfg.PollInterval != 30*time.Minute {
		t.Errorf("PollInterval: want 30m, got %s", cfg.PollInterval)
	}
	if cfg.MaxSessions != 50 {
		t.Errorf("MaxSessions: want 50, got %d", cfg.MaxSessions)
	}
	if cfg.MaxSearchIndexSessions != 200 {
		t.Errorf("MaxSearchIndexSessions: want 200, got %d", cfg.MaxSearchIndexSessions)
	}
	if cfg.DryRun {
		t.Error("DryRun: want false")
	}
}

func TestLoadWorkerConfig_ParsesCustomPollInterval(t *testing.T) {
	env := testEnv{}
	env.Setenv("WORKER_MAX_SESSIONS", "50")
	env.Setenv("WORKER_POLL_INTERVAL", "5m")

	cfg := loadWorkerConfig(env.lookup)

	if cfg.PollInterval != 5*time.Minute {
		t.Errorf("PollInterval: want 5m, got %s", cfg.PollInterval)
	}
}

// One strict parse rule (caxj D1): every set-but-invalid worker number or
// duration is fatal at startup, naming the variable. Durations need a unit
// (Go has no "d", so 30 days is "720h").
func TestLoadWorkerConfig_FatalsOnInvalidValues(t *testing.T) {
	for _, c := range []struct{ key, val string }{
		{"WORKER_POLL_INTERVAL", "not-a-duration"},
		{"WORKER_POLL_INTERVAL", "0s"},
		{"WORKER_POLL_INTERVAL", "-1m"},
		{"WORKER_MAX_SEARCH_INDEX_SESSIONS", "abc"},
		{"WORKER_MAX_SEARCH_INDEX_SESSIONS", "0"},
		{"WORKER_MAX_SEARCH_INDEX_SESSIONS", "-3"},
		{"WORKER_SHARE_RETENTION", "not-a-duration"},
		{"WORKER_SHARE_RETENTION", "30d"},
		{"WORKER_SHARE_RETENTION", "0s"},
		{"WORKER_SHARE_RETENTION", "-1h"},
		{"WORKER_MAX_SESSIONS", "0"},
		{"WORKER_MAX_SESSIONS", "-5"},
		{"WORKER_MAX_SESSIONS", "abc"},
	} {
		t.Run(c.key+"="+c.val, func(t *testing.T) {
			env := testEnv{}
			env.Setenv("WORKER_MAX_SESSIONS", "50")
			env.Setenv(c.key, c.val)
			requireFatalVar(t, withFatalRecover(t, func() { loadWorkerConfig(env.lookup) }), c.key)
		})
	}
}

func TestLoadWorkerConfig_ParsesCustomMaxSearchIndexSessions(t *testing.T) {
	env := testEnv{}
	env.Setenv("WORKER_MAX_SESSIONS", "50")
	env.Setenv("WORKER_MAX_SEARCH_INDEX_SESSIONS", "777")

	cfg := loadWorkerConfig(env.lookup)

	if cfg.MaxSearchIndexSessions != 777 {
		t.Errorf("MaxSearchIndexSessions: want 777, got %d", cfg.MaxSearchIndexSessions)
	}
}

func TestLoadWorkerConfig_EnablesDryRunForTrueAnd1(t *testing.T) {
	cases := []struct {
		val      string
		wantTrue bool
	}{
		{"true", true},
		{"1", true},
		{"TRUE", false},
		{"yes", false},
		{"", false},
	}
	for _, c := range cases {
		t.Run("val="+c.val, func(t *testing.T) {
			env := testEnv{}
			env.Setenv("WORKER_MAX_SESSIONS", "50")
			if c.val != "" {
				env.Setenv("WORKER_DRY_RUN", c.val)
			}
			cfg := loadWorkerConfig(env.lookup)
			if cfg.DryRun != c.wantTrue {
				t.Errorf("DryRun for %q: want %v, got %v", c.val, c.wantTrue, cfg.DryRun)
			}
		})
	}
}

func TestLoadWorkerConfig_DefaultsShareRetentionTo30Days(t *testing.T) {
	env := testEnv{}
	env.Setenv("WORKER_MAX_SESSIONS", "50")

	cfg := loadWorkerConfig(env.lookup)

	if cfg.ShareRetention != 30*24*time.Hour {
		t.Errorf("ShareRetention: want 720h (30d), got %s", cfg.ShareRetention)
	}
}

func TestLoadWorkerConfig_ParsesCustomShareRetention(t *testing.T) {
	env := testEnv{}
	env.Setenv("WORKER_MAX_SESSIONS", "50")
	env.Setenv("WORKER_SHARE_RETENTION", "1h")

	cfg := loadWorkerConfig(env.lookup)

	if cfg.ShareRetention != time.Hour {
		t.Errorf("ShareRetention: want 1h, got %s", cfg.ShareRetention)
	}
}

func TestLoadWorkerConfig_FatalsWhenMaxSessionsMissing(t *testing.T) {
	env := testEnv{}

	got := withFatalRecover(t, func() { loadWorkerConfig(env.lookup) })
	requireFatalVar(t, got, "WORKER_MAX_SESSIONS")
	if !strings.Contains(got.msg, "missing required env var") {
		t.Errorf("fatal msg: %q", got.msg)
	}
}

// ---------- loadS3Config ----------

func TestLoadS3Config_LoadsAllFieldsWithSSLDefaultTrue(t *testing.T) {
	env := testEnv{}
	env.Setenv("S3_ENDPOINT", "s3.example.com")
	env.Setenv("AWS_ACCESS_KEY_ID", "AKIA")
	env.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
	env.Setenv("BUCKET_NAME", "bucket")

	cfg := loadS3Config(env.lookup)

	if cfg.Endpoint != "s3.example.com" {
		t.Errorf("Endpoint: %q", cfg.Endpoint)
	}
	if cfg.AccessKeyID != "AKIA" {
		t.Errorf("AccessKeyID: %q", cfg.AccessKeyID)
	}
	if cfg.SecretAccessKey != "secret" {
		t.Errorf("SecretAccessKey: %q", cfg.SecretAccessKey)
	}
	if cfg.BucketName != "bucket" {
		t.Errorf("BucketName: %q", cfg.BucketName)
	}
	if !cfg.UseSSL {
		t.Error("UseSSL default: want true")
	}
}

func TestLoadS3Config_DisablesSSLWhenEnvIsFalse(t *testing.T) {
	env := testEnv{}
	env.Setenv("S3_ENDPOINT", "s3.example.com")
	env.Setenv("AWS_ACCESS_KEY_ID", "AKIA")
	env.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
	env.Setenv("BUCKET_NAME", "bucket")
	env.Setenv("S3_USE_SSL", "false")

	cfg := loadS3Config(env.lookup)

	if cfg.UseSSL {
		t.Error("UseSSL: want false when S3_USE_SSL=false")
	}
}

func TestLoadS3Config_KeepsSSLEnabledForAnyOtherString(t *testing.T) {
	cases := []string{"no", "0", "False"} // case-sensitive: "False" != "false"
	for _, v := range cases {
		t.Run(v, func(t *testing.T) {
			env := testEnv{}
			env.Setenv("S3_ENDPOINT", "s3.example.com")
			env.Setenv("AWS_ACCESS_KEY_ID", "AKIA")
			env.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
			env.Setenv("BUCKET_NAME", "bucket")
			env.Setenv("S3_USE_SSL", v)
			cfg := loadS3Config(env.lookup)
			if !cfg.UseSSL {
				t.Errorf("UseSSL for %q: want true (only literal 'false' disables)", v)
			}
		})
	}
}

func TestLoadS3Config_FatalsWhenS3EndpointMissing(t *testing.T) {
	env := testEnv{}
	env.Setenv("AWS_ACCESS_KEY_ID", "AKIA")
	env.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
	env.Setenv("BUCKET_NAME", "bucket")

	requireFatalVar(t, withFatalRecover(t, func() { loadS3Config(env.lookup) }), "S3_ENDPOINT")
}

func TestLoadS3Config_FatalsWhenAWSAccessKeyIDMissing(t *testing.T) {
	env := testEnv{}
	env.Setenv("S3_ENDPOINT", "s3.example.com")
	env.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
	env.Setenv("BUCKET_NAME", "bucket")

	requireFatalVar(t, withFatalRecover(t, func() { loadS3Config(env.lookup) }), "AWS_ACCESS_KEY_ID")
}

func TestLoadS3Config_FatalsWhenAWSSecretAccessKeyMissing(t *testing.T) {
	env := testEnv{}
	env.Setenv("S3_ENDPOINT", "s3.example.com")
	env.Setenv("AWS_ACCESS_KEY_ID", "AKIA")
	env.Setenv("BUCKET_NAME", "bucket")

	requireFatalVar(t, withFatalRecover(t, func() { loadS3Config(env.lookup) }), "AWS_SECRET_ACCESS_KEY")
}

func TestLoadS3Config_FatalsWhenBucketNameMissing(t *testing.T) {
	env := testEnv{}
	env.Setenv("S3_ENDPOINT", "s3.example.com")
	env.Setenv("AWS_ACCESS_KEY_ID", "AKIA")
	env.Setenv("AWS_SECRET_ACCESS_KEY", "secret")

	requireFatalVar(t, withFatalRecover(t, func() { loadS3Config(env.lookup) }), "BUCKET_NAME")
}

// ---------- loadPrecomputeConfig ----------
// The env parsing itself is covered by analytics.LoadSmartRecapConfig's tests;
// these check the worker's wiring: field mapping, fatal on loader errors, and
// the worker-only staleness thresholds.

func TestLoadPrecomputeConfig_DefaultsWhenSmartRecapDisabled(t *testing.T) {
	env := testEnv{}

	cfg := loadPrecomputeConfig(env.lookup)

	want := analytics.SmartRecapConfig{
		Provider:           analytics.LLMProviderAnthropic,
		LockTimeoutSeconds: analytics.SmartRecapLockTimeoutSecs,
	}
	if cfg.SmartRecap != want {
		t.Errorf("SmartRecap: want disabled defaults %+v, got %+v", want, cfg.SmartRecap)
	}
	if cfg.RegularCardsThresholds != analytics.DefaultRegularCardsThresholds() {
		t.Errorf("RegularCardsThresholds: want defaults, got %+v", cfg.RegularCardsThresholds)
	}
	if cfg.SmartRecapThresholds != analytics.DefaultSmartRecapThresholds() {
		t.Errorf("SmartRecapThresholds: want defaults, got %+v", cfg.SmartRecapThresholds)
	}
}

func TestLoadPrecomputeConfig_CarriesSharedSmartRecapConfig(t *testing.T) {
	env := testEnv{}
	env.Setenv("SMART_RECAP_ENABLED", "true")
	env.Setenv("SMART_RECAP_LLM_PROVIDER", "openai")
	env.Setenv("ANTHROPIC_API_KEY", "anthropic-key")
	env.Setenv("OPENAI_API_KEY", "openai-key")
	env.Setenv("SMART_RECAP_MODEL", "gpt-6-luna")
	env.Setenv("SMART_RECAP_QUOTA_LIMIT", "500")
	env.Setenv("SMART_RECAP_MAX_OUTPUT_TOKENS", "8192")
	env.Setenv("SMART_RECAP_MAX_TRANSCRIPT_TOKENS", "120000")
	env.Setenv("TEST_SMART_RECAP_BASE_URL", "http://mock-llm.invalid")

	cfg := loadPrecomputeConfig(env.lookup)

	want := analytics.SmartRecapConfig{
		Enabled:             true,
		Provider:            analytics.LLMProviderOpenAI,
		APIKey:              "openai-key",
		Model:               "gpt-6-luna",
		QuotaLimit:          500,
		LockTimeoutSeconds:  analytics.SmartRecapLockTimeoutSecs,
		MaxOutputTokens:     8192,
		MaxTranscriptTokens: 120000,
		BaseURL:             "http://mock-llm.invalid",
	}
	if cfg.SmartRecap != want {
		t.Errorf("SmartRecap: want the shared loader's config %+v, got %+v", want, cfg.SmartRecap)
	}
}

func TestLoadPrecomputeConfig_DisablesWhenAPIKeyMissing(t *testing.T) {
	env := testEnv{}
	env.Setenv("SMART_RECAP_ENABLED", "true")
	env.Setenv("SMART_RECAP_MODEL", "claude-sonnet-4-6")
	// ANTHROPIC_API_KEY missing

	cfg := loadPrecomputeConfig(env.lookup)

	if cfg.SmartRecap.Enabled {
		t.Error("SmartRecap.Enabled: want false when ANTHROPIC_API_KEY missing")
	}
}

// A loader error is fatal with the shared message; the error names the bad var.
func TestLoadPrecomputeConfig_FatalsOnInvalidSmartRecapConfig(t *testing.T) {
	for _, tt := range []struct {
		name, key, val string
	}{
		// SMART_RECAP_ENABLED unset: a provider typo must still never ship silently.
		{"invalid provider even when disabled", "SMART_RECAP_LLM_PROVIDER", "gemini"},
		{"negative quota", "SMART_RECAP_QUOTA_LIMIT", "-1"},
		{"non-integer quota", "SMART_RECAP_QUOTA_LIMIT", "abc"},
		{"negative output token cap", "SMART_RECAP_MAX_OUTPUT_TOKENS", "-1"},
		{"non-integer output token cap", "SMART_RECAP_MAX_OUTPUT_TOKENS", "lots"},
		{"non-integer transcript token cap", "SMART_RECAP_MAX_TRANSCRIPT_TOKENS", "50k"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := testEnv{}
			env.Setenv(tt.key, tt.val)

			got := withFatalRecover(t, func() { loadPrecomputeConfig(env.lookup) })
			if got == nil {
				t.Fatalf("expected logFatal for %s=%q", tt.key, tt.val)
			}
			if got.msg != "invalid smart recap configuration" {
				t.Errorf("fatal msg: got %q", got.msg)
			}
			if !strings.Contains(fmt.Sprint(got.args...), tt.key) {
				t.Errorf("fatal args %v do not name %s", got.args, tt.key)
			}
		})
	}
}

func TestLoadPrecomputeConfig_LoadsRegularAndSmartRecapThresholdsWithCorrectPrefixes(t *testing.T) {
	env := testEnv{}
	env.Setenv("WORKER_REGULAR_BASE_MIN_LINES", "42")
	env.Setenv("WORKER_RECAP_BASE_MIN_LINES", "999")

	cfg := loadPrecomputeConfig(env.lookup)

	if cfg.RegularCardsThresholds.BaseMinLines != 42 {
		t.Errorf("RegularCardsThresholds.BaseMinLines: want 42, got %d", cfg.RegularCardsThresholds.BaseMinLines)
	}
	if cfg.SmartRecapThresholds.BaseMinLines != 999 {
		t.Errorf("SmartRecapThresholds.BaseMinLines: want 999, got %d", cfg.SmartRecapThresholds.BaseMinLines)
	}
}

// ---------- loadStalenessThresholds ----------

func TestLoadStalenessThresholds_KeepsDefaultsWhenEnvUnset(t *testing.T) {
	env := testEnv{}
	defaults := analytics.DefaultRegularCardsThresholds()

	got := loadStalenessThresholds(env.lookup, "WORKER_REGULAR", defaults)

	if got != defaults {
		t.Errorf("want defaults %+v, got %+v", defaults, got)
	}
}

func TestLoadStalenessThresholds_ParsesAllFiveFields(t *testing.T) {
	env := testEnv{}
	env.Setenv("WORKER_REGULAR_THRESHOLD_PCT", "0.35")
	env.Setenv("WORKER_REGULAR_BASE_MIN_LINES", "7")
	env.Setenv("WORKER_REGULAR_BASE_MIN_TIME", "5m")
	env.Setenv("WORKER_REGULAR_MIN_INITIAL_LINES", "12")
	env.Setenv("WORKER_REGULAR_MIN_SESSION_AGE", "15m")

	got := loadStalenessThresholds(env.lookup, "WORKER_REGULAR", analytics.DefaultRegularCardsThresholds())

	if got.ThresholdPct != 0.35 {
		t.Errorf("ThresholdPct: want 0.35, got %f", got.ThresholdPct)
	}
	if got.BaseMinLines != 7 {
		t.Errorf("BaseMinLines: want 7, got %d", got.BaseMinLines)
	}
	if got.BaseMinTime != 5*time.Minute {
		t.Errorf("BaseMinTime: want 5m, got %s", got.BaseMinTime)
	}
	if got.MinInitialLines != 12 {
		t.Errorf("MinInitialLines: want 12, got %d", got.MinInitialLines)
	}
	if got.MinSessionAge != 15*time.Minute {
		t.Errorf("MinSessionAge: want 15m, got %s", got.MinSessionAge)
	}
}

// Staleness thresholds follow the same strict rule: out-of-range, negative or
// unparseable values are fatal and name the prefixed variable.
func TestLoadStalenessThresholds_FatalsOnInvalidValues(t *testing.T) {
	defaults := analytics.DefaultRegularCardsThresholds()
	for _, c := range []struct{ suffix, val string }{
		{"_THRESHOLD_PCT", "1.5"},
		{"_THRESHOLD_PCT", "-0.2"},
		{"_THRESHOLD_PCT", "abc"},
		{"_BASE_MIN_LINES", "-3"},
		{"_BASE_MIN_LINES", "xyz"},
		{"_BASE_MIN_TIME", "-5m"},
		{"_BASE_MIN_TIME", "5"},
		{"_MIN_INITIAL_LINES", "-1"},
		{"_MIN_INITIAL_LINES", "qqq"},
		{"_MIN_SESSION_AGE", "-2m"},
		{"_MIN_SESSION_AGE", "garbage"},
	} {
		key := "WORKER_RECAP" + c.suffix
		t.Run(key+"="+c.val, func(t *testing.T) {
			env := testEnv{}
			env.Setenv(key, c.val)
			requireFatalVar(t, withFatalRecover(t, func() { loadStalenessThresholds(env.lookup, "WORKER_RECAP", defaults) }), key)
		})
	}
}

// ---------- Worker.processSessions ----------

func newTestWorker(fp *fakePrecomputer, cfg WorkerConfig) *Worker {
	return newTestWorkerWithFailures(fp, &fakeFailureTracker{}, cfg)
}

func newTestWorkerWithFailures(fp *fakePrecomputer, ft *fakeFailureTracker, cfg WorkerConfig) *Worker {
	// Disabled source (empty URL) → runOnce primes from the embedded table, no network.
	return &Worker{
		precomputer:   fp,
		failures:      ft,
		config:        cfg,
		pricingSource: pricingsource.NewSource(pricingsource.Embedded(), "", time.Hour),
	}
}

func sess(id string) analytics.StaleSession {
	return analytics.StaleSession{SessionID: id, UserID: 1, ExternalID: "ext-" + id, Provider: "claude-code"}
}

func TestWorkerProcessSessions_EmptyInputReturnsZeroCounts(t *testing.T) {
	w := newTestWorker(&fakePrecomputer{}, WorkerConfig{MaxSessions: 10})
	called := false
	processed, errs := w.processSessions(context.Background(), nil, analytics.BucketRegularCards, "test",
		func(context.Context, analytics.StaleSession) error { called = true; return nil }, 0)
	if processed != 0 || errs != 0 {
		t.Errorf("counts: processed=%d errors=%d, want 0/0", processed, errs)
	}
	if called {
		t.Error("process fn must not be called for empty input")
	}
}

func TestWorkerProcessSessions_CountsSuccessesAndErrorsSeparately(t *testing.T) {
	w := newTestWorker(&fakePrecomputer{}, WorkerConfig{MaxSessions: 10})
	sessions := []analytics.StaleSession{sess("a"), sess("b"), sess("c"), sess("d")}

	processed, errs := w.processSessions(context.Background(), sessions, analytics.BucketRegularCards, "test",
		func(_ context.Context, s analytics.StaleSession) error {
			if s.SessionID == "b" || s.SessionID == "d" {
				return errors.New("boom")
			}
			return nil
		}, 0)

	if processed != 2 {
		t.Errorf("processed: want 2, got %d", processed)
	}
	if errs != 2 {
		t.Errorf("errors: want 2, got %d", errs)
	}
}

func TestWorkerProcessSessions_TreatsQuotaExceededAsErrorCount(t *testing.T) {
	w := newTestWorker(&fakePrecomputer{}, WorkerConfig{MaxSessions: 10})
	sessions := []analytics.StaleSession{sess("a"), sess("b")}

	processed, errs := w.processSessions(context.Background(), sessions, analytics.BucketRegularCards, "test",
		func(context.Context, analytics.StaleSession) error { return analytics.ErrQuotaExceeded }, 0)

	if processed != 0 {
		t.Errorf("processed: want 0, got %d", processed)
	}
	if errs != 2 {
		t.Errorf("errors: want 2 (quota counts as error), got %d", errs)
	}
}

func TestWorkerProcessSessions_ContextCancelBeforeFirstSessionReturnsImmediately(t *testing.T) {
	w := newTestWorker(&fakePrecomputer{}, WorkerConfig{MaxSessions: 10})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	called := false
	processed, errs := w.processSessions(ctx, []analytics.StaleSession{sess("a"), sess("b")}, analytics.BucketRegularCards, "test",
		func(context.Context, analytics.StaleSession) error { called = true; return nil }, 0)

	if called {
		t.Error("process fn called despite canceled ctx")
	}
	if processed != 0 || errs != 0 {
		t.Errorf("counts: processed=%d errors=%d, want 0/0", processed, errs)
	}
}

func TestWorkerProcessSessions_ContextCancelMidLoopStopsProcessing(t *testing.T) {
	w := newTestWorker(&fakePrecomputer{}, WorkerConfig{MaxSessions: 10})
	ctx, cancel := context.WithCancel(context.Background())

	var calls int32
	processed, _ := w.processSessions(ctx, []analytics.StaleSession{sess("a"), sess("b"), sess("c")}, analytics.BucketRegularCards, "test",
		func(context.Context, analytics.StaleSession) error {
			atomic.AddInt32(&calls, 1)
			if atomic.LoadInt32(&calls) == 1 {
				cancel()
			}
			return nil
		}, 0)

	if atomic.LoadInt32(&calls) != 1 {
		t.Errorf("process fn called %d times after cancel; want 1", calls)
	}
	if processed != 1 {
		t.Errorf("processed: want 1, got %d", processed)
	}
}

func TestWorkerProcessSessions_NoPacingAfterLastSession(t *testing.T) {
	// With a single session, no inter-session pacing fires at all, so any
	// elapsed time near `pacing` would mean a trailing pacing leaked. The
	// production loop guards this with `if i < len(sessions)-1`.
	w := newTestWorker(&fakePrecomputer{}, WorkerConfig{MaxSessions: 10})
	pacing := 2 * time.Second
	start := time.Now()
	processed, _ := w.processSessions(context.Background(),
		[]analytics.StaleSession{sess("a")}, analytics.BucketRegularCards, "test",
		func(context.Context, analytics.StaleSession) error { return nil },
		pacing)
	elapsed := time.Since(start)
	if processed != 1 {
		t.Errorf("processed: want 1, got %d", processed)
	}
	if elapsed >= pacing {
		t.Errorf("elapsed %s — pacing should not apply after last session", elapsed)
	}
}

// ---------- Worker.buckets ----------

func TestWorkerBuckets_FourBucketsInOrderWithLimitsAndPacing(t *testing.T) {
	w := newTestWorker(&fakePrecomputer{}, WorkerConfig{MaxSessions: 7, MaxSearchIndexSessions: 13})
	got := w.buckets()

	want := []struct {
		bucket string
		limit  int
		pacing time.Duration
	}{
		{analytics.BucketRegularCards, 7, 500 * time.Millisecond},
		{analytics.BucketSmartRecap, 7, 500 * time.Millisecond},
		{analytics.BucketSearchIndex, 13, 50 * time.Millisecond},
		{analytics.BucketSessionTitle, 7, 50 * time.Millisecond},
	}
	if len(got) != len(want) {
		t.Fatalf("buckets() has %d rows, want %d", len(got), len(want))
	}
	for i, wb := range want {
		b := got[i]
		if b.bucket != wb.bucket || b.limit != wb.limit || b.pacing != wb.pacing {
			t.Errorf("row %d = {bucket %q, limit %d, pacing %s}, want {%q, %d, %s}",
				i, b.bucket, b.limit, b.pacing, wb.bucket, wb.limit, wb.pacing)
		}
		if b.label == "" || b.dryRunMsg == "" || b.find == nil || b.process == nil {
			t.Errorf("row %d (%s) has an empty label, dry-run message, find or process", i, b.bucket)
		}
	}
}

// Each row's find and process must reach its own precomputer methods and no
// other bucket's, and processing must track failures under that row's bucket.
func TestWorkerBuckets_EachRowCallsItsOwnPrecomputerMethods(t *testing.T) {
	calls := func(fp *fakePrecomputer) map[string][2]int {
		return map[string][2]int{
			analytics.BucketRegularCards: {fp.findStaleCalls, len(fp.regularCalls)},
			analytics.BucketSmartRecap:   {fp.findSmartRecapCalls, len(fp.recapCalls)},
			analytics.BucketSearchIndex:  {fp.findSearchIndexCalls, len(fp.searchIdxCalls)},
			analytics.BucketSessionTitle: {fp.findTitleCalls, len(fp.titleCalls)},
		}
	}
	for i := range newTestWorker(&fakePrecomputer{}, WorkerConfig{}).buckets() {
		fp := &fakePrecomputer{}
		ft := &fakeFailureTracker{}
		w := newTestWorkerWithFailures(fp, ft, WorkerConfig{MaxSessions: 10, MaxSearchIndexSessions: 10})
		b := w.buckets()[i]
		t.Run(b.bucket, func(t *testing.T) {
			if _, err := b.find(context.Background(), b.limit); err != nil {
				t.Fatalf("find: %v", err)
			}
			processed, errs := w.processSessions(context.Background(), []analytics.StaleSession{sess("a")}, b.bucket, b.label, b.process, 0)
			if processed != 1 || errs != 0 {
				t.Errorf("counts: processed=%d errors=%d, want 1/0", processed, errs)
			}
			for name, c := range calls(fp) {
				want := [2]int{0, 0}
				if name == b.bucket {
					want = [2]int{1, 1}
				}
				if c != want {
					t.Errorf("%s: {find, process} calls = %v, want %v", name, c, want)
				}
			}
			if len(ft.calls) != 2 || ft.calls[0].bucket != b.bucket || ft.calls[1].bucket != b.bucket {
				t.Errorf("failure tracking = %+v, want claim+success under %q", ft.calls, b.bucket)
			}
		})
	}
}

// logRecord returns the first JSON log line whose msg is msg, failing the test
// when none exists.
func logRecord(t *testing.T, logs, msg string) map[string]any {
	t.Helper()
	for line := range strings.SplitSeq(strings.TrimSpace(logs), "\n") {
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) == nil && rec["msg"] == msg {
			return rec
		}
	}
	t.Fatalf("no %q log line in:\n%s", msg, logs)
	return nil
}

func allBucketsFake() *fakePrecomputer {
	return &fakePrecomputer{
		findStaleFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("r1"), sess("r2")}, nil
		},
		findSmartRecapFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("sr1")}, nil
		},
		findSearchIndexFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("si1"), sess("si2"), sess("si3")}, nil
		},
		findTitleFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return nil, nil
		},
		precomputeRegFn: func(_ context.Context, s analytics.StaleSession) error {
			if s.SessionID == "r2" {
				return errors.New("boom")
			}
			return nil
		},
	}
}

// Summary log keys are <bucket>_found / <bucket>_processed / <bucket>_errors,
// with the analytics.Bucket* constant as the prefix (0dv8 D2).
func TestWorkerRunOnce_LogsNormalizedPerBucketKeys(t *testing.T) {
	w := newTestWorker(allBucketsFake(), WorkerConfig{MaxSessions: 10, MaxSearchIndexSessions: 10})
	logs := logger.CaptureForTest(func() { w.runOnce(context.Background()) })

	found := logRecord(t, logs, "found stale sessions")
	wantFound := map[string]float64{
		"regular_cards_found": 2, "smart_recap_found": 1, "search_index_found": 3, "session_title_found": 0,
	}
	for k, v := range wantFound {
		if found[k] != v {
			t.Errorf("found stale sessions: %s = %v, want %v", k, found[k], v)
		}
	}

	done := logRecord(t, logs, "precomputation cycle complete")
	wantDone := map[string]float64{
		"regular_cards_processed": 1, "regular_cards_errors": 1,
		"smart_recap_processed": 1, "smart_recap_errors": 0,
		"search_index_processed": 3, "search_index_errors": 0,
		"session_title_processed": 0, "session_title_errors": 0,
	}
	for k, v := range wantDone {
		if done[k] != v {
			t.Errorf("precomputation cycle complete: %s = %v, want %v", k, done[k], v)
		}
	}
	for _, old := range []string{"regular_cards", "smart_recap_only", "regular_processed", "regular_errors"} {
		if _, ok := found[old]; ok {
			t.Errorf("found stale sessions still carries old key %q", old)
		}
		if _, ok := done[old]; ok {
			t.Errorf("precomputation cycle complete still carries old key %q", old)
		}
	}
}

func TestWorkerRunOnce_DryRunLogsWouldProcessPerBucketKeys(t *testing.T) {
	fp := allBucketsFake()
	w := newTestWorker(fp, WorkerConfig{MaxSessions: 10, MaxSearchIndexSessions: 10, DryRun: true})
	logs := logger.CaptureForTest(func() { w.runOnce(context.Background()) })

	rec := logRecord(t, logs, "[DRY-RUN] precomputation cycle complete")
	want := map[string]float64{
		"would_process_regular_cards": 2, "would_process_smart_recap": 1,
		"would_process_search_index": 3, "would_process_session_title": 0,
	}
	for k, v := range want {
		if rec[k] != v {
			t.Errorf("dry-run summary: %s = %v, want %v", k, rec[k], v)
		}
	}
	if n := strings.Count(logs, "[DRY-RUN] would "); n != 6 {
		t.Errorf("per-session dry-run lines = %d, want 6 (one per found session)", n)
	}
	if len(fp.regularCalls)+len(fp.recapCalls)+len(fp.searchIdxCalls) != 0 {
		t.Error("dry-run must not process")
	}
}

// ---------- Worker.runOnce ----------

func TestWorkerRunOnce_NoStaleSessionsReturnsEarly(t *testing.T) {
	fp := &fakePrecomputer{} // all Find* default to empty
	w := newTestWorker(fp, WorkerConfig{MaxSessions: 10, MaxSearchIndexSessions: 10})
	w.runOnce(context.Background())

	if fp.findStaleCalls != 1 || fp.findSmartRecapCalls != 1 || fp.findSearchIndexCalls != 1 || fp.findTitleCalls != 1 {
		t.Errorf("Find* calls: stale=%d recap=%d search=%d title=%d; want 1/1/1/1",
			fp.findStaleCalls, fp.findSmartRecapCalls, fp.findSearchIndexCalls, fp.findTitleCalls)
	}
	if len(fp.regularCalls) != 0 || len(fp.recapCalls) != 0 || len(fp.searchIdxCalls) != 0 || len(fp.titleCalls) != 0 {
		t.Error("Precompute* must not be called when all buckets empty")
	}
}

// Bucket 4 (nbrd): sessions marked for session-title recompute.
func TestWorkerRunOnce_ProcessesTitleRecomputeBucket(t *testing.T) {
	var gotLimit int
	fp := &fakePrecomputer{
		findTitleFn: func(_ context.Context, limit int) ([]analytics.StaleSession, error) {
			gotLimit = limit
			return []analytics.StaleSession{sess("t1"), sess("t2")}, nil
		},
	}
	w := newTestWorker(fp, WorkerConfig{MaxSessions: 7, MaxSearchIndexSessions: 10})
	w.runOnce(context.Background())

	if gotLimit != 7 {
		t.Errorf("FindTitleRecomputeSessions limit = %d, want MaxSessions (7)", gotLimit)
	}
	if len(fp.titleCalls) != 2 || fp.titleCalls[0].SessionID != "t1" || fp.titleCalls[1].SessionID != "t2" {
		t.Errorf("RecomputeSessionTitle calls: %+v", fp.titleCalls)
	}
	if len(fp.regularCalls) != 0 || len(fp.recapCalls) != 0 || len(fp.searchIdxCalls) != 0 {
		t.Error("other buckets must not be processed")
	}
}

func TestWorkerRunOnce_TitleRecomputeDryRunDoesNotProcess(t *testing.T) {
	fp := &fakePrecomputer{
		findTitleFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("t1")}, nil
		},
	}
	w := newTestWorker(fp, WorkerConfig{MaxSessions: 10, MaxSearchIndexSessions: 10, DryRun: true})
	w.runOnce(context.Background())

	if fp.findTitleCalls != 1 {
		t.Errorf("FindTitleRecomputeSessions calls = %d, want 1", fp.findTitleCalls)
	}
	if len(fp.titleCalls) != 0 {
		t.Errorf("dry-run must not recompute titles; got %d calls", len(fp.titleCalls))
	}
}

func TestWorkerRunOnce_FindTitleRecomputeErrorSkipsProcessing(t *testing.T) {
	fp := &fakePrecomputer{
		findStaleFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("r1")}, nil
		},
		findTitleFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return nil, errors.New("bucket4 find failed")
		},
	}
	w := newTestWorker(fp, WorkerConfig{MaxSessions: 10, MaxSearchIndexSessions: 10})
	w.runOnce(context.Background())

	if len(fp.regularCalls) != 0 || len(fp.titleCalls) != 0 {
		t.Errorf("no processing should happen when bucket4 Find fails; regular=%d title=%d",
			len(fp.regularCalls), len(fp.titleCalls))
	}
}

func TestWorkerRunOnce_DryRunModeLogsButDoesNotProcess(t *testing.T) {
	fp := &fakePrecomputer{
		findStaleFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("a")}, nil
		},
		findSmartRecapFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("b")}, nil
		},
		findSearchIndexFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("c")}, nil
		},
	}
	w := newTestWorker(fp, WorkerConfig{MaxSessions: 10, MaxSearchIndexSessions: 10, DryRun: true})
	w.runOnce(context.Background())

	if len(fp.regularCalls) != 0 || len(fp.recapCalls) != 0 || len(fp.searchIdxCalls) != 0 {
		t.Errorf("dry-run must skip processing; regular=%d recap=%d search=%d",
			len(fp.regularCalls), len(fp.recapCalls), len(fp.searchIdxCalls))
	}
}

func TestWorkerRunOnce_ProcessesAllFourBuckets(t *testing.T) {
	fp := &fakePrecomputer{
		findStaleFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("r1"), sess("r2")}, nil
		},
		findSmartRecapFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("sr1")}, nil
		},
		findSearchIndexFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("si1"), sess("si2"), sess("si3")}, nil
		},
		findTitleFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("t1")}, nil
		},
	}
	w := newTestWorker(fp, WorkerConfig{MaxSessions: 10, MaxSearchIndexSessions: 10})
	w.runOnce(context.Background())

	if len(fp.titleCalls) != 1 {
		t.Errorf("session-title bucket: want 1 call, got %d", len(fp.titleCalls))
	}
	if len(fp.regularCalls) != 2 {
		t.Errorf("regular bucket: want 2 calls, got %d", len(fp.regularCalls))
	}
	if len(fp.recapCalls) != 1 {
		t.Errorf("recap bucket: want 1 call, got %d", len(fp.recapCalls))
	}
	if len(fp.searchIdxCalls) != 3 {
		t.Errorf("search-index bucket: want 3 calls, got %d", len(fp.searchIdxCalls))
	}
}

func TestWorkerRunOnce_FindStaleSessionsErrorSkipsRemainingBuckets(t *testing.T) {
	// Pins current behavior: an error in bucket 1's Find* aborts the whole cycle.
	fp := &fakePrecomputer{
		findStaleFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return nil, errors.New("bucket1 find failed")
		},
	}
	w := newTestWorker(fp, WorkerConfig{MaxSessions: 10, MaxSearchIndexSessions: 10})
	w.runOnce(context.Background())

	if fp.findSmartRecapCalls != 0 {
		t.Errorf("FindStaleSmartRecapSessions should not be called when bucket1 fails; calls=%d", fp.findSmartRecapCalls)
	}
	if fp.findSearchIndexCalls != 0 {
		t.Errorf("FindStaleSearchIndexSessions should not be called when bucket1 fails; calls=%d", fp.findSearchIndexCalls)
	}
	if fp.findTitleCalls != 0 {
		t.Errorf("FindTitleRecomputeSessions should not be called when bucket1 fails; calls=%d", fp.findTitleCalls)
	}
	if len(fp.regularCalls) != 0 {
		t.Error("PrecomputeRegularCards must not be called when bucket1 Find fails")
	}
}

func TestWorkerRunOnce_FindSmartRecapErrorSkipsSearchIndexAndProcessing(t *testing.T) {
	fp := &fakePrecomputer{
		findSmartRecapFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return nil, errors.New("bucket2 find failed")
		},
	}
	w := newTestWorker(fp, WorkerConfig{MaxSessions: 10, MaxSearchIndexSessions: 10})
	w.runOnce(context.Background())

	if fp.findSearchIndexCalls != 0 || fp.findTitleCalls != 0 {
		t.Errorf("later Find* must not run when bucket2 fails; search=%d title=%d", fp.findSearchIndexCalls, fp.findTitleCalls)
	}
	if len(fp.regularCalls) != 0 || len(fp.recapCalls) != 0 || len(fp.searchIdxCalls) != 0 {
		t.Error("no Precompute* must be called when a Find error short-circuits the cycle")
	}
}

func TestWorkerRunOnce_FindSearchIndexErrorSkipsProcessing(t *testing.T) {
	fp := &fakePrecomputer{
		findStaleFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("r1")}, nil
		},
		findSmartRecapFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("sr1")}, nil
		},
		findSearchIndexFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return nil, errors.New("bucket3 find failed")
		},
	}
	w := newTestWorker(fp, WorkerConfig{MaxSessions: 10, MaxSearchIndexSessions: 10})
	w.runOnce(context.Background())

	if fp.findTitleCalls != 0 {
		t.Errorf("FindTitleRecomputeSessions should not be called when bucket3 fails; calls=%d", fp.findTitleCalls)
	}
	// Even though buckets 1 and 2 returned sessions, the early return on bucket 3's
	// error happens before any processing starts.
	if len(fp.regularCalls) != 0 || len(fp.recapCalls) != 0 || len(fp.searchIdxCalls) != 0 {
		t.Errorf("no processing should happen when bucket3 Find fails; regular=%d recap=%d search=%d",
			len(fp.regularCalls), len(fp.recapCalls), len(fp.searchIdxCalls))
	}
}

// MaxSessions caps buckets 1, 2 and 4; bucket 3 (search index) has its own cap.
func TestWorkerRunOnce_PassesPerBucketLimits(t *testing.T) {
	limits := map[string]int{}
	record := func(bucket string) func(context.Context, int) ([]analytics.StaleSession, error) {
		return func(_ context.Context, limit int) ([]analytics.StaleSession, error) {
			limits[bucket] = limit
			return nil, nil
		}
	}
	fp := &fakePrecomputer{
		findStaleFn:       record("regular"),
		findSmartRecapFn:  record("recap"),
		findSearchIndexFn: record("search"),
		findTitleFn:       record("title"),
	}
	w := newTestWorker(fp, WorkerConfig{MaxSessions: 7, MaxSearchIndexSessions: 13})
	w.runOnce(context.Background())

	want := map[string]int{"regular": 7, "recap": 7, "search": 13, "title": 7}
	for bucket, wantLimit := range want {
		if limits[bucket] != wantLimit {
			t.Errorf("%s Find* limit = %d, want %d", bucket, limits[bucket], wantLimit)
		}
	}
}

// ---------- Worker.Run ----------

func TestWorkerRun_RunsOnceImmediatelyThenExitsOnContextCancel(t *testing.T) {
	var cycles atomic.Int32
	fp := &fakePrecomputer{
		findStaleFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			cycles.Add(1)
			return nil, nil
		},
	}
	w := newTestWorker(fp, WorkerConfig{
		MaxSessions: 10, MaxSearchIndexSessions: 10,
		PollInterval: 1 * time.Hour, // ticker won't fire within the test window
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()

	// Wait for the immediate-on-startup run to register.
	deadline := time.After(2 * time.Second)
	for cycles.Load() < 1 {
		select {
		case <-deadline:
			t.Fatal("worker did not run immediately on startup")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not exit within 2s after context cancel")
	}
	if got := cycles.Load(); got != 1 {
		t.Errorf("cycles: want exactly 1 (immediate, no ticker fired), got %d", got)
	}
}

func TestWorkerRun_TickerFiresSubsequentCycles(t *testing.T) {
	var cycles atomic.Int32
	fp := &fakePrecomputer{
		findStaleFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			cycles.Add(1)
			return nil, nil
		},
	}
	w := newTestWorker(fp, WorkerConfig{
		MaxSessions: 10, MaxSearchIndexSessions: 10,
		PollInterval: 10 * time.Millisecond,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	w.Run(ctx)

	if got := cycles.Load(); got < 2 {
		t.Errorf("cycles: want >= 2 with 10ms ticker over 80ms, got %d", got)
	}
}

// ---------- precompute failure tracking (6kbe) ----------

func TestWorkerProcessSessions_ClaimsThenRecordsSuccess(t *testing.T) {
	ft := &fakeFailureTracker{}
	w := newTestWorkerWithFailures(&fakePrecomputer{}, ft, WorkerConfig{MaxSessions: 10})

	var claimedBeforeProcess bool
	w.processSessions(context.Background(), []analytics.StaleSession{sess("a")}, analytics.BucketSmartRecap, "test",
		func(context.Context, analytics.StaleSession) error {
			claimedBeforeProcess = len(ft.calls) == 1 && ft.calls[0].op == "claim"
			return nil
		}, 0)

	if !claimedBeforeProcess {
		t.Error("ClaimAttempt must run before process")
	}
	if got := strings.Join(ft.ops("a"), ","); got != "claim,success" {
		t.Fatalf("ops = %s, want claim,success", got)
	}
	for _, c := range ft.calls {
		if c.bucket != analytics.BucketSmartRecap {
			t.Errorf("%s bucket = %q, want %q", c.op, c.bucket, analytics.BucketSmartRecap)
		}
	}
}

func TestWorkerProcessSessions_ErrorRecordsFailureWithMessage(t *testing.T) {
	ft := &fakeFailureTracker{}
	w := newTestWorkerWithFailures(&fakePrecomputer{}, ft, WorkerConfig{MaxSessions: 10})

	_, errs := w.processSessions(context.Background(), []analytics.StaleSession{sess("a")}, analytics.BucketRegularCards, "test",
		func(context.Context, analytics.StaleSession) error { return errors.New("parse exploded") }, 0)

	if errs != 1 {
		t.Errorf("errors = %d, want 1", errs)
	}
	if got := strings.Join(ft.ops("a"), ","); got != "claim,failure" {
		t.Fatalf("ops = %s, want claim,failure", got)
	}
	if ft.calls[1].errMsg != "parse exploded" {
		t.Errorf("RecordFailure errMsg = %q, want the process error", ft.calls[1].errMsg)
	}
}

func TestWorkerProcessSessions_PanicIsCountedAsFailureAndLoopContinues(t *testing.T) {
	ft := &fakeFailureTracker{}
	w := newTestWorkerWithFailures(&fakePrecomputer{}, ft, WorkerConfig{MaxSessions: 10})

	processed, errs := w.processSessions(context.Background(), []analytics.StaleSession{sess("a"), sess("b")},
		analytics.BucketSearchIndex, "search index",
		func(_ context.Context, s analytics.StaleSession) error {
			if s.SessionID == "a" {
				panic("index out of range [512000] with length 512000")
			}
			return nil
		}, 0)

	if errs != 1 || processed != 1 {
		t.Fatalf("a panicking session must count as one failure and the loop must continue: processed=%d errors=%d, want 1/1", processed, errs)
	}
	if got := strings.Join(ft.ops("a"), ","); got != "claim,failure" {
		t.Fatalf("panicking session ops = %s, want claim,failure", got)
	}
	if got := strings.Join(ft.ops("b"), ","); got != "claim,success" {
		t.Errorf("next session ops = %s, want claim,success", got)
	}
	msg := ft.calls[1].errMsg
	if !strings.Contains(msg, "panicked") || !strings.Contains(msg, "index out of range [512000]") {
		t.Errorf("RecordFailure errMsg = %q, want a panicked message carrying the panic value", msg)
	}
	if ft.calls[1].bucket != analytics.BucketSearchIndex {
		t.Errorf("failure recorded for bucket %q, want %q", ft.calls[1].bucket, analytics.BucketSearchIndex)
	}
}

func TestWorkerProcessSessions_PanicWithErrorValueIsRecorded(t *testing.T) {
	ft := &fakeFailureTracker{}
	w := newTestWorkerWithFailures(&fakePrecomputer{}, ft, WorkerConfig{MaxSessions: 10})

	_, errs := w.processSessions(context.Background(), []analytics.StaleSession{sess("a")}, analytics.BucketRegularCards, "test",
		func(context.Context, analytics.StaleSession) error { panic(errors.New("nil map write")) }, 0)

	if errs != 1 {
		t.Fatalf("errors = %d, want 1", errs)
	}
	if msg := ft.calls[1].errMsg; !strings.Contains(msg, "panicked") || !strings.Contains(msg, "nil map write") {
		t.Errorf("RecordFailure errMsg = %q, want the panic error in it", msg)
	}
}

func TestWorkerProcessSessions_QuotaExceededReleasesAttemptWithoutCountingFailure(t *testing.T) {
	ft := &fakeFailureTracker{}
	w := newTestWorkerWithFailures(&fakePrecomputer{}, ft, WorkerConfig{MaxSessions: 10})

	w.processSessions(context.Background(), []analytics.StaleSession{sess("a")}, analytics.BucketSmartRecap, "test",
		func(context.Context, analytics.StaleSession) error {
			return fmt.Errorf("wrapped: %w", analytics.ErrQuotaExceeded)
		}, 0)

	if got := strings.Join(ft.ops("a"), ","); got != "claim,release" {
		t.Fatalf("ops = %s, want claim,release (quota is not a failure)", got)
	}
}

func TestWorkerProcessSessions_CanceledContextReleasesAttempt(t *testing.T) {
	ft := &fakeFailureTracker{}
	w := newTestWorkerWithFailures(&fakePrecomputer{}, ft, WorkerConfig{MaxSessions: 10})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	w.processSessions(ctx, []analytics.StaleSession{sess("a"), sess("b")}, analytics.BucketRegularCards, "test",
		func(ctx context.Context, _ analytics.StaleSession) error {
			cancel()
			return ctx.Err()
		}, 0)

	if got := strings.Join(ft.ops(""), ","); got != "claim,release" {
		t.Fatalf("ops = %s, want claim,release (shutdown is not a failure; b never claimed)", got)
	}
	if err := ft.calls[1].ctxErr; err != nil {
		t.Errorf("ReleaseAttempt ran on a canceled ctx (%v); bookkeeping must outlive shutdown", err)
	}
}

func TestWorkerProcessSessions_ErrorAfterShutdownReleasesAttempt(t *testing.T) {
	// A process that surfaces a wrapped/unrelated error because the ctx was
	// canceled (e.g. an S3 read aborted by SIGTERM) must not count as a failure.
	ft := &fakeFailureTracker{}
	w := newTestWorkerWithFailures(&fakePrecomputer{}, ft, WorkerConfig{MaxSessions: 10})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	w.processSessions(ctx, []analytics.StaleSession{sess("a")}, analytics.BucketRegularCards, "test",
		func(context.Context, analytics.StaleSession) error {
			cancel()
			return errors.New("read chunk: connection reset")
		}, 0)

	if got := strings.Join(ft.ops("a"), ","); got != "claim,release" {
		t.Fatalf("ops = %s, want claim,release", got)
	}
}

func TestWorkerProcessSessions_ClaimFailureStillProcesses(t *testing.T) {
	ft := &fakeFailureTracker{claimErr: errors.New("db blip")}
	w := newTestWorkerWithFailures(&fakePrecomputer{}, ft, WorkerConfig{MaxSessions: 10})

	processed, _ := w.processSessions(context.Background(), []analytics.StaleSession{sess("a")}, analytics.BucketRegularCards, "test",
		func(context.Context, analytics.StaleSession) error { return nil }, 0)

	if processed != 1 {
		t.Errorf("processed = %d, want 1 (bookkeeping is best-effort)", processed)
	}
}

func TestWorkerProcessSessions_BookkeepingErrorDoesNotAbortCycle(t *testing.T) {
	ft := &fakeFailureTracker{
		recordFailureFn: func(string, string, string) (int, bool, error) { return 0, false, errors.New("db down") },
	}
	w := newTestWorkerWithFailures(&fakePrecomputer{}, ft, WorkerConfig{MaxSessions: 10})

	processed, errs := w.processSessions(context.Background(), []analytics.StaleSession{sess("a"), sess("b")}, analytics.BucketRegularCards, "test",
		func(_ context.Context, s analytics.StaleSession) error {
			if s.SessionID == "a" {
				return errors.New("boom")
			}
			return nil
		}, 0)

	if processed != 1 || errs != 1 {
		t.Errorf("processed=%d errors=%d, want 1/1 (b must still run)", processed, errs)
	}
}

func TestWorkerProcessSessions_QuarantineIsReported(t *testing.T) {
	// The fake reports the 5th failure as quarantining; the worker must keep
	// going and count it as an ordinary error.
	ft := &fakeFailureTracker{
		recordFailureFn: func(string, string, string) (int, bool, error) {
			return analytics.QuarantineAfterAttempts, true, nil
		},
	}
	w := newTestWorkerWithFailures(&fakePrecomputer{}, ft, WorkerConfig{MaxSessions: 10})

	_, errs := w.processSessions(context.Background(), []analytics.StaleSession{sess("a")}, analytics.BucketSearchIndex, "test",
		func(context.Context, analytics.StaleSession) error { return errors.New("boom") }, 0)
	if errs != 1 {
		t.Errorf("errors = %d, want 1", errs)
	}
}

func TestWorkerRunOnce_DryRunWritesNoClaims(t *testing.T) {
	fp := &fakePrecomputer{
		findStaleFn: func(context.Context, int) ([]analytics.StaleSession, error) {
			return []analytics.StaleSession{sess("a")}, nil
		},
	}
	ft := &fakeFailureTracker{}
	w := newTestWorkerWithFailures(fp, ft, WorkerConfig{MaxSessions: 10, MaxSearchIndexSessions: 10, DryRun: true})
	w.runOnce(context.Background())

	if len(ft.calls) != 0 {
		t.Errorf("dry-run must not touch failure tracking; got %+v", ft.calls)
	}
}

func TestWorkerSweepCrashedAttempts_RunsSweepAndToleratesErrors(t *testing.T) {
	ft := &fakeFailureTracker{sweepFn: func() (int, error) { return 3, nil }}
	w := newTestWorkerWithFailures(&fakePrecomputer{}, ft, WorkerConfig{MaxSessions: 10})
	w.sweepCrashedAttempts(context.Background())
	if got := strings.Join(ft.ops(""), ","); got != "sweep" {
		t.Errorf("ops = %s, want sweep", got)
	}

	failing := &fakeFailureTracker{sweepFn: func() (int, error) { return 0, errors.New("db down") }}
	w = newTestWorkerWithFailures(&fakePrecomputer{}, failing, WorkerConfig{MaxSessions: 10})
	w.sweepCrashedAttempts(context.Background()) // must not panic or fatal
	if len(failing.calls) != 1 {
		t.Errorf("sweep calls = %d, want 1", len(failing.calls))
	}
}
