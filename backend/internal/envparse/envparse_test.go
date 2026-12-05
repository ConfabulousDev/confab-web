package envparse

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

// requireEnvError asserts err is an *Error naming key and value, with a
// message that also names both.
func requireEnvError(t *testing.T, err error, key, value string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want *envparse.Error for %s=%q, got %v", key, value, err)
	}
	if e.Key != key || e.Value != value || e.Want == "" {
		t.Errorf("Error = %+v, want Key=%s Value=%q and a non-empty Want", e, key, value)
	}
	if msg := err.Error(); !strings.Contains(msg, key) || !strings.Contains(msg, value) {
		t.Errorf("message %q must name the variable and the value", msg)
	}
}

func TestInt(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want int
	}{{"", 8080}, {"1", 1}, {"443", 443}, {"0", 0}} {
		got, err := Int("PORT", c.raw, 8080, 0)
		if err != nil || got != c.want {
			t.Errorf("Int(%q) = %d, %v; want %d", c.raw, got, err, c.want)
		}
	}
	for _, bad := range []string{"80abc", "abc", "1.5", " 80", "-1", "99999999999999999999"} {
		_, err := Int("PORT", bad, 8080, 0)
		requireEnvError(t, err, "PORT", bad)
	}
	// The minimum is inclusive.
	if _, err := Int("WORKER_MAX_SESSIONS", "0", 0, 1); err == nil {
		t.Error("0 must be rejected when min is 1")
	}
}

func TestFloat(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want float64
	}{{"", 0.2}, {"0", 0}, {"0.35", 0.35}, {"1", 1}} {
		got, err := Float("WORKER_REGULAR_THRESHOLD_PCT", c.raw, 0.2, 0, 1)
		if err != nil || got != c.want {
			t.Errorf("Float(%q) = %v, %v; want %v", c.raw, got, err, c.want)
		}
	}
	for _, bad := range []string{"1.5", "-0.1", "lots", "NaN", "Inf"} {
		_, err := Float("WORKER_REGULAR_THRESHOLD_PCT", bad, 0.2, 0, 1)
		requireEnvError(t, err, "WORKER_REGULAR_THRESHOLD_PCT", bad)
	}
	if _, err := Float("X", "Inf", 0, 0, math.Inf(1)); err == nil {
		t.Error("Inf must be rejected even when max is +Inf")
	}
}

func TestDuration(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want time.Duration
	}{{"", time.Minute}, {"0s", 0}, {"3m", 3 * time.Minute}} {
		got, err := Duration("WORKER_REGULAR_BASE_MIN_TIME", c.raw, time.Minute, 0)
		if err != nil || got != c.want {
			t.Errorf("Duration(%q) = %v, %v; want %v", c.raw, got, err, c.want)
		}
	}
	for _, bad := range []string{"30", "-1m", "soon", "3 m"} {
		_, err := Duration("WORKER_REGULAR_BASE_MIN_TIME", bad, time.Minute, 0)
		requireEnvError(t, err, "WORKER_REGULAR_BASE_MIN_TIME", bad)
	}
}

func TestPositiveDuration(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want time.Duration
	}{{"", 30 * time.Second}, {"45s", 45 * time.Second}, {"48h", 48 * time.Hour}} {
		got, err := PositiveDuration("HTTP_WRITE_TIMEOUT", c.raw, 30*time.Second)
		if err != nil || got != c.want {
			t.Errorf("PositiveDuration(%q) = %v, %v; want %v", c.raw, got, err, c.want)
		}
	}
	// A bare number has no unit; zero and negative are not "> 0".
	for _, bad := range []string{"30", "0s", "0", "-5s", "soon"} {
		_, err := PositiveDuration("HTTP_WRITE_TIMEOUT", bad, 30*time.Second)
		requireEnvError(t, err, "HTTP_WRITE_TIMEOUT", bad)
	}
}
