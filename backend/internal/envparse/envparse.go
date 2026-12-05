// Package envparse is the one parse rule for numeric and duration environment
// values (caxj). Every function takes the variable's name and its raw value and
// reads no environment itself, so cmd/server and the pure config loaders
// (analytics.LoadSmartRecapConfig, pricingsource.LoadConfig) share one rule:
//
//   - an empty value means "unset" and returns the caller's default;
//   - a value that does not parse, or is out of range, is an *Error naming the
//     variable, the value and the expected form. Callers treat it as fatal at
//     startup; nothing falls back to the default silently.
package envparse

import (
	"fmt"
	"math"
	"strconv"
	"time"
)

// Error is a set-but-invalid environment value.
type Error struct {
	Key   string // variable name, e.g. "PORT"
	Value string // the raw value as set
	Want  string // the expected form, e.g. "an integer >= 1"
}

func (e *Error) Error() string {
	return fmt.Sprintf("invalid %s=%q: want %s", e.Key, e.Value, e.Want)
}

// Int parses raw as a base-10 integer >= min. Empty raw returns def.
func Int(key, raw string, def, min int) (int, error) {
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < min {
		return 0, &Error{Key: key, Value: raw, Want: fmt.Sprintf("an integer >= %d", min)}
	}
	return n, nil
}

// Float parses raw as a float in [min, max]. Empty raw returns def.
func Float(key, raw string, def, min, max float64) (float64, error) {
	if raw == "" {
		return def, nil
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < min || f > max {
		return 0, &Error{Key: key, Value: raw, Want: fmt.Sprintf("a number in [%g, %g]", min, max)}
	}
	return f, nil
}

// Duration parses raw as a Go duration (with a unit, e.g. "30s", "48h") that is
// >= min. Empty raw returns def.
func Duration(key, raw string, def, min time.Duration) (time.Duration, error) {
	if raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < min {
		return 0, &Error{Key: key, Value: raw, Want: fmt.Sprintf("a duration >= %s with a unit, e.g. 30s or 48h", min)}
	}
	return d, nil
}

// PositiveDuration parses raw as a Go duration > 0 (with a unit, e.g. "30s",
// "48h"). Empty raw returns def.
func PositiveDuration(key, raw string, def time.Duration) (time.Duration, error) {
	if raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, &Error{Key: key, Value: raw, Want: "a duration > 0 with a unit, e.g. 30s or 48h"}
	}
	return d, nil
}
