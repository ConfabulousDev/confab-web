package testutil

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/ConfabulousDev/confab-web/internal/db/migrations"
)

// newMigrator builds a golang-migrate instance over the embedded migrations.
// Closing it also closes db (the postgres driver owns the instance it wraps).
func newMigrator(db *sql.DB) (*migrate.Migrate, error) {
	driver, err := postgres.WithInstance(db, &postgres.Config{})
	if err != nil {
		return nil, fmt.Errorf("failed to create postgres driver: %w", err)
	}

	source, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return nil, fmt.Errorf("failed to create migration source: %w", err)
	}

	m, err := migrate.NewWithInstance("iofs", source, "postgres", driver)
	if err != nil {
		return nil, fmt.Errorf("failed to create migrator: %w", err)
	}
	return m, nil
}

// runMigrations applies all database migrations using golang-migrate.
// This is only used by tests - production deployments run migrations via CLI.
func runMigrations(db *sql.DB) error {
	m, err := newMigrator(db)
	if err != nil {
		return err
	}

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("failed to run migrations: %w", err)
	}

	return nil
}

// migrateDSN moves the database at dsn to version through golang-migrate,
// running up or down files as needed (the production CLI's path). It opens
// and closes its own connection.
func migrateDSN(t *testing.T, dsn string, version uint) {
	t.Helper()
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open %s: %v", dsn, err)
	}
	m, err := newMigrator(conn)
	if err != nil {
		conn.Close()
		t.Fatalf("migrator: %v", err)
	}
	defer m.Close()
	if err := m.Migrate(version); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("migrate to version %d: %v", version, err)
	}
}

// MigrateTo moves the environment's database to the given migration version,
// running down or up files as needed. For migration up/down tests.
func (e *TestEnvironment) MigrateTo(t *testing.T, version uint) {
	t.Helper()
	migrateDSN(t, e.connStr, version)
}

// NewDatabaseAtVersion creates a sibling database named name in the same
// Postgres container, migrates it up to version, and returns a connection
// closed at test cleanup. Use it as a reference schema: the real migration
// chain at that version.
func (e *TestEnvironment) NewDatabaseAtVersion(t *testing.T, name string, version uint) *sql.DB {
	t.Helper()
	if _, err := e.DB.Exec(e.Ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database %s: %v", name, err)
	}
	u, err := url.Parse(e.connStr)
	if err != nil {
		t.Fatalf("parse connection string: %v", err)
	}
	u.Path = "/" + name
	dsn := u.String()

	migrateDSN(t, dsn, version)

	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}
