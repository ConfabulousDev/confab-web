package main

import (
	"errors"
	"strings"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/envparse"
	"github.com/ConfabulousDev/confab-web/internal/logger"
)

// The env* helpers apply the one startup parse rule (internal/envparse) to a
// variable read through lookup: unset returns def, and a set-but-invalid value
// is fatal, naming the variable, its value and the expected form.

func envInt(lookup lookupFunc, key string, def, min int) int {
	n, err := envparse.Int(key, lookup.get(key), def, min)
	if err != nil {
		fatalInvalidEnv(err)
	}
	return n
}

func envFloat(lookup lookupFunc, key string, def, min, max float64) float64 {
	f, err := envparse.Float(key, lookup.get(key), def, min, max)
	if err != nil {
		fatalInvalidEnv(err)
	}
	return f
}

func envDuration(lookup lookupFunc, key string, def, min time.Duration) time.Duration {
	d, err := envparse.Duration(key, lookup.get(key), def, min)
	if err != nil {
		fatalInvalidEnv(err)
	}
	return d
}

func envPositiveDuration(lookup lookupFunc, key string, def time.Duration) time.Duration {
	d, err := envparse.PositiveDuration(key, lookup.get(key), def)
	if err != nil {
		fatalInvalidEnv(err)
	}
	return d
}

// fatalInvalidEnv exits through logFatal with err's variable, value and
// expected form as structured fields.
func fatalInvalidEnv(err error) {
	logFatal("invalid env var", envErrorArgs(err)...)
}

// envErrorArgs returns the structured log fields for err: var/value/want for
// an *envparse.Error, otherwise just the error.
func envErrorArgs(err error) []any {
	if e, ok := errors.AsType[*envparse.Error](err); ok {
		return []any{"var", e.Key, "value", e.Value, "want", e.Want}
	}
	return []any{"error", err}
}

// loadSmartRecapConfig loads the smart recap config shared by the server and
// the worker. Any loader error (an unknown provider, or a quota/token cap that
// is not an integer >= 0) is fatal.
func loadSmartRecapConfig(lookup lookupFunc) analytics.SmartRecapConfig {
	recap, err := analytics.LoadSmartRecapConfig(lookup.get)
	if err != nil {
		logFatal("invalid smart recap configuration", envErrorArgs(err)...)
	}
	return recap
}

// warnPartialProvider logs one WARN when some but not all of an OAuth/OIDC
// provider's required vars are set (0gz5): the provider stays disabled, and
// the operator learns which vars are missing instead of a login button that
// silently never appears.
func warnPartialProvider(lookup lookupFunc, provider string, keys ...string) {
	var missing []string
	for _, k := range keys {
		if lookup.get(k) == "" {
			missing = append(missing, k)
		}
	}
	if len(missing) == 0 || len(missing) == len(keys) {
		return
	}
	logger.Warn("oauth provider partially configured",
		"provider", provider, "missing", strings.Join(missing, ","),
		"hint", "set every listed var to enable this provider, or unset the others")
}
