package dbauth

import (
	"sync/atomic"
	"testing"
)

// CountBcryptCompares wraps the bcrypt comparison AuthenticatePassword uses so
// the test can count how many password verdicts were computed. The real
// comparison still runs. The original is restored when the test ends. Tests
// that call it swap a package variable, so they must not run in parallel.
func CountBcryptCompares(t *testing.T) *atomic.Int64 {
	t.Helper()
	var n atomic.Int64
	orig := compareHashAndPassword
	compareHashAndPassword = func(hash, password []byte) error {
		n.Add(1)
		return orig(hash, password)
	}
	t.Cleanup(func() { compareHashAndPassword = orig })
	return &n
}
