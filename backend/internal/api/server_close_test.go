package api

import (
	"context"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/storage"
)

// stopCountingLimiter records how many times Stop was called.
type stopCountingLimiter struct{ stops int }

func (l *stopCountingLimiter) Allow(context.Context, string) bool { return true }
func (l *stopCountingLimiter) Stop()                              { l.stops++ }

func TestServerClose_StopsEveryLimiter(t *testing.T) {
	limiters := make([]*stopCountingLimiter, 6)
	for i := range limiters {
		limiters[i] = &stopCountingLimiter{}
	}
	s := &Server{
		globalLimiter:       limiters[0],
		authLimiter:         limiters[1],
		uploadLimiter:       limiters[2],
		validationLimiter:   limiters[3],
		clientErrorLimiter:  limiters[4],
		externalReadLimiter: limiters[5],
	}

	s.Close()

	for i, l := range limiters {
		if l.stops != 1 {
			t.Errorf("limiter %d: Close must stop it once, got %d Stop calls", i, l.stops)
		}
	}
}

func TestServerClose_SafeToCallTwice(t *testing.T) {
	s := NewServer(&db.DB{}, &storage.S3Storage{}, Config{OAuth: &auth.OAuthConfig{}}, nil, BuildInfo{})
	s.Close()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("second Close must be a no-op, got panic: %v", r)
		}
	}()
	s.Close()
}
