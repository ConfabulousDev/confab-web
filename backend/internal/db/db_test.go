package db

import (
	"testing"
	"time"
)

// Options.ConnMaxIdleTime is opt-in (cmd/server parses DB_CONN_MAX_IDLE_TIME
// into it): zero or negative leaves the pool's idle-time behavior untouched.
func TestOptionsConnMaxIdleTime(t *testing.T) {
	cases := []struct {
		name   string
		opts   Options
		want   time.Duration
		wantOK bool
	}{
		{"zero value leaves the pool alone", Options{}, 0, false},
		{"negative leaves the pool alone", Options{ConnMaxIdleTime: -time.Minute}, 0, false},
		{"positive is applied", Options{ConnMaxIdleTime: time.Minute}, time.Minute, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, ok := c.opts.connMaxIdleTime()
			if d != c.want || ok != c.wantOK {
				t.Errorf("connMaxIdleTime() = (%v, %v), want (%v, %v)", d, ok, c.want, c.wantOK)
			}
		})
	}
}

// Connect reads no environment: DB_CONN_MAX_IDLE_TIME in the process env has
// no effect on Options.
func TestOptionsIgnoreEnv(t *testing.T) {
	t.Setenv("DB_CONN_MAX_IDLE_TIME", "1m")
	if _, ok := (Options{}).connMaxIdleTime(); ok {
		t.Error("zero Options must not pick up DB_CONN_MAX_IDLE_TIME from the environment")
	}
}
