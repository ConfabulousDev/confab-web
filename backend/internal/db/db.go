package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/logger"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// DB wraps a PostgreSQL database connection
type DB struct {
	conn *sql.DB

	// ShareAllSessions makes all sessions visible to all authenticated users
	// as system shares (no database rows needed). For on-prem deployments.
	ShareAllSessions bool
}

// Options tunes the connection pool. cmd/server resolves it once at startup;
// the zero value keeps Go's pool defaults.
type Options struct {
	// ConnMaxIdleTime (DB_CONN_MAX_IDLE_TIME) closes connections idle longer
	// than this, letting managed Postgres with autosuspend (e.g. Neon) suspend
	// compute between bursts. <= 0 leaves idle connections open forever.
	ConnMaxIdleTime time.Duration
}

// connMaxIdleTime reports the idle timeout to apply, ok=false when the pool's
// default (never close idle connections) should be left alone.
func (o Options) connMaxIdleTime() (time.Duration, bool) {
	if o.ConnMaxIdleTime <= 0 {
		return 0, false
	}
	return o.ConnMaxIdleTime, true
}

// Connect establishes a connection to PostgreSQL
func Connect(dsn string, opts Options) (*DB, error) {
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// Test connection
	if err := conn.Ping(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	// Configure connection pool
	// MaxOpenConns: Limit total connections to avoid overwhelming the database
	conn.SetMaxOpenConns(500)
	// MaxIdleConns: Keep some connections ready for reuse, but not too many
	conn.SetMaxIdleConns(100)
	// ConnMaxLifetime: Recycle connections periodically to avoid stale connections
	conn.SetConnMaxLifetime(20 * time.Minute)
	// ConnMaxIdleTime: unset by default (Go's zero-value: idle connections
	// live forever). See Options.ConnMaxIdleTime.
	if d, ok := opts.connMaxIdleTime(); ok {
		conn.SetConnMaxIdleTime(d)
		logger.Info("db connection pool: idle timeout configured", "conn_max_idle_time", d)
	}

	return &DB{conn: conn}, nil
}

// ConnectWithRetry attempts to connect to the database with exponential backoff.
// It retries until the context is cancelled or a connection is established.
// Backoff schedule: 1s, 2s, 4s, 8s, 16s, 32s, then capped at 60s.
func ConnectWithRetry(ctx context.Context, dsn string, opts Options) (*DB, error) {
	delay := time.Second
	const maxDelay = 60 * time.Second

	for {
		database, err := Connect(dsn, opts)
		if err == nil {
			return database, nil
		}

		logger.Warn("database connection failed, retrying", "error", err, "retry_in", delay)

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("giving up connecting to database: %w (last error: %v)", ctx.Err(), err)
		case <-time.After(delay):
		}

		// Exponential backoff with cap
		delay *= 2
		if delay > maxDelay {
			delay = maxDelay
		}
	}
}

// Close closes the database connection
func (db *DB) Close() error {
	return db.conn.Close()
}

// Exec executes a query without returning rows (for testing/migrations)
func (db *DB) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return db.conn.ExecContext(ctx, query, args...)
}

// QueryRow executes a query that returns at most one row (for testing)
func (db *DB) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return db.conn.QueryRowContext(ctx, query, args...)
}

// Conn returns the underlying *sql.DB connection. Every sub-package store
// (db/session, db/access, ...) queries through it, as do packages that run
// their own SQL (analytics, api, admin) and testutil.
func (db *DB) Conn() *sql.DB {
	return db.conn
}
