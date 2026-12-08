package testutil

import (
	"context"
	"fmt"
	"testing"
	"time"

	minioclient "github.com/minio/minio-go/v7"
	miniocreds "github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/minio"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/storage"
)

// TestEnvironment holds test infrastructure (PostgreSQL + MinIO containers)
type TestEnvironment struct {
	DB                *db.DB
	Storage           *storage.S3Storage
	postgresContainer *postgres.PostgresContainer
	minioContainer    *minio.MinioContainer
	connStr           string // DSN of the test database (MigrateTo, NewDatabaseAtVersion)
	Ctx               context.Context
}

// SetupTestEnvironment starts PostgreSQL and MinIO containers for integration testing
// This function should be called once per test or test suite
func SetupTestEnvironment(t *testing.T) *TestEnvironment {
	t.Helper()
	ctx := context.Background()

	// Start PostgreSQL container with performance optimizations for testing:
	// - tmpfs mount for data directory (RAM-based storage)
	// - fsync=off and full_page_writes=off (no durability needed for tests)
	// - synchronous_commit=off for faster writes
	t.Log("Starting PostgreSQL container...")
	postgresContainer, err := startWithRetry(t.Logf, "postgres", func() (*postgres.PostgresContainer, error) {
		return postgres.Run(ctx,
			"postgres:16-alpine",
			postgres.WithDatabase("confab_test"),
			postgres.WithUsername("test"),
			postgres.WithPassword("test"),
			testcontainers.CustomizeRequest(testcontainers.GenericContainerRequest{
				Tmpfs: map[string]string{
					"/var/lib/postgresql/data": "rw",
				},
				Cmd: []string{
					"-c", "fsync=off",
					"-c", "full_page_writes=off",
					"-c", "synchronous_commit=off",
				},
			}),
			containerWait(postgresWaitStrategy()),
		)
	})
	if err != nil {
		t.Fatalf("Failed to start postgres container: %v", err)
	}

	// Get connection string
	connStr, err := postgresContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("Failed to get postgres connection string: %v", err)
	}

	// Connect to database
	database, err := db.Connect(connStr, db.Options{})
	if err != nil {
		t.Fatalf("Failed to connect to test database: %v", err)
	}

	// Run migrations (using testutil's migrate function with embedded SQL files)
	t.Log("Running database migrations...")
	if err := runMigrations(database.Conn()); err != nil {
		t.Fatalf("Failed to run migrations: %v", err)
	}

	// Start MinIO container. quay.io/minio/minio now requires authentication
	// for anonymous pulls (MinIO locked it down the same way they locked down
	// the Docker Hub image in 2025), so this uses the Bitnami Legacy mirror on
	// Docker Hub instead. That image runs as a non-root user by default and
	// can't write to /data under the module's default "server /data" command,
	// so it must run as root (uid 0).
	t.Log("Starting MinIO container...")
	minioContainer, err := startWithRetry(t.Logf, "minio", func() (*minio.MinioContainer, error) {
		return minio.Run(ctx,
			"bitnamilegacy/minio:2025.7.23-debian-12-r5",
			minio.WithUsername("minioadmin"),
			minio.WithPassword("minioadmin"),
			containerWait(minioWaitStrategy()),
			testcontainers.CustomizeRequest(testcontainers.GenericContainerRequest{
				ConfigModifier: func(c *container.Config) {
					c.User = "0"
				},
			}),
		)
	})
	if err != nil {
		t.Fatalf("Failed to start minio container: %v", err)
	}

	// Get MinIO endpoint
	minioEndpoint, err := minioContainer.ConnectionString(ctx)
	if err != nil {
		t.Fatalf("Failed to get minio endpoint: %v", err)
	}

	// Pre-create test bucket (MinIO needs time to initialize, so retry)
	t.Log("Creating test bucket...")
	maxRetries := 20
	for i := range maxRetries {
		mc, mcErr := minioclient.New(minioEndpoint, &minioclient.Options{
			Creds:  miniocreds.NewStaticV4("minioadmin", "minioadmin", ""),
			Secure: false,
		})
		if mcErr == nil {
			mcErr = mc.MakeBucket(ctx, TestBucket, minioclient.MakeBucketOptions{})
			if mcErr == nil {
				break
			}
		}
		if i == maxRetries-1 {
			t.Fatalf("Failed to create test bucket after %d retries: %v", maxRetries, mcErr)
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Create S3 storage client
	t.Log("Initializing S3 storage...")
	s3Storage, err := storage.NewS3Storage(storage.S3Config{
		Endpoint:        minioEndpoint,
		AccessKeyID:     "minioadmin",
		SecretAccessKey: "minioadmin",
		BucketName:      TestBucket,
		UseSSL:          false,
	})
	if err != nil {
		t.Fatalf("Failed to create S3 storage: %v", err)
	}

	env := &TestEnvironment{
		DB:                database,
		Storage:           s3Storage,
		postgresContainer: postgresContainer,
		minioContainer:    minioContainer,
		connStr:           connStr,
		Ctx:               ctx,
	}

	t.Cleanup(func() { env.Cleanup(t) })

	t.Log("Test environment ready!")
	return env
}

// Cleanup stops containers and closes connections
func (e *TestEnvironment) Cleanup(t *testing.T) {
	t.Helper()
	t.Log("Cleaning up test environment...")

	if e.DB != nil {
		if err := e.DB.Close(); err != nil {
			t.Logf("Warning: failed to close database: %v", err)
		}
	}

	if e.postgresContainer != nil {
		if err := e.postgresContainer.Terminate(e.Ctx); err != nil {
			t.Logf("Warning: failed to terminate postgres container: %v", err)
		}
	}

	if e.minioContainer != nil {
		if err := e.minioContainer.Terminate(e.Ctx); err != nil {
			t.Logf("Warning: failed to terminate minio container: %v", err)
		}
	}

	t.Log("Test environment cleaned up")
}

// CleanDB truncates all tables to provide clean state for each test
// Call this at the beginning of each test function for test isolation
func (e *TestEnvironment) CleanDB(t *testing.T) {
	t.Helper()

	// Truncate tables in reverse dependency order to avoid FK violations
	tables := []string{
		"session_share_recipients",
		"session_share_public",
		"session_share_system",
		"session_shares",
		"sync_files",
		"sessions",
		"api_keys",
		"device_codes",
		"web_sessions",
		"users",
	}

	for _, table := range tables {
		query := fmt.Sprintf("TRUNCATE TABLE %s CASCADE", table)
		if _, err := e.DB.Exec(e.Ctx, query); err != nil {
			t.Fatalf("Failed to truncate table %s: %v", table, err)
		}
	}
}

// Per-attempt container start policy (2n0g). A healthy start is ready within
// a few seconds even under full parallel `go test ./...` load (worst seen ~8s
// at -p 16); a rare stuck start never becomes ready however long it waits
// (MinIO serving, but the host-mapped port probe failing). So each attempt
// gets a short deadline, and a stuck start is terminated and retried. Worst
// case before a test fails is about containerStartDeadline x
// containerStartAttempts. Pinned by TestContainerStartPolicy.
const (
	containerStartDeadline = 20 * time.Second
	containerStartAttempts = 3
)

// containerWait is the only way SetupTestEnvironment attaches a wait
// strategy: it sets the outer ForAll deadline explicitly, so
// containerStartDeadline is the deadline that actually applies
// (testcontainers.WithWaitStrategy silently imposes 60s over any inner
// timeout). Pinned by TestContainerWait_AppliesPerAttemptDeadline.
func containerWait(strategies ...wait.Strategy) testcontainers.CustomizeRequestOption {
	return testcontainers.WithWaitStrategyAndDeadline(containerStartDeadline, strategies...)
}

// startWithRetry runs start up to containerStartAttempts times. After a
// failed attempt it terminates whatever partial container start returned
// (Run returns a non-nil container alongside a wait error) and logs the retry
// with its error via logf, so the flake stays visible in test output.
func startWithRetry[C testcontainers.Container](logf func(string, ...any), name string, start func() (C, error)) (C, error) {
	var lastErr error
	for attempt := 1; attempt <= containerStartAttempts; attempt++ {
		c, err := start()
		if err == nil {
			return c, nil
		}
		lastErr = err
		if termErr := testcontainers.TerminateContainer(c); termErr != nil {
			logf("Warning: failed to terminate %s container after failed start: %v", name, termErr)
		}
		if attempt < containerStartAttempts {
			logf("retrying container start: %s attempt %d/%d failed: %v", name, attempt, containerStartAttempts, err)
		}
	}
	var zero C
	return zero, fmt.Errorf("%s: %d attempts failed, last: %w", name, containerStartAttempts, lastErr)
}

// postgresWaitStrategy returns the wait strategy used when starting the
// Postgres test container. Every inner timeout equals containerStartDeadline,
// the per-attempt deadline containerWait sets on the outer ForAll, so no
// number here claims more time than actually applies. WithOccurrence(2) skips
// the first "ready" line, which Postgres logs before its initdb restart. Tight
// poll intervals keep healthy starts at about 1s. Pinned by
// TestPostgresWaitStrategy_Timeouts.
func postgresWaitStrategy() wait.Strategy {
	return wait.ForAll(
		wait.ForLog("database system is ready to accept connections").
			WithOccurrence(2).
			WithStartupTimeout(containerStartDeadline).
			WithPollInterval(100*time.Millisecond),
		wait.ForListeningPort("5432/tcp").
			WithStartupTimeout(containerStartDeadline).
			WithPollInterval(50*time.Millisecond),
	)
}

// minioWaitStrategy returns the wait strategy used when starting the MinIO
// test container. Its timeout equals containerStartDeadline for the same
// reason as postgresWaitStrategy. Pinned by TestMinioWaitStrategy_Timeout.
func minioWaitStrategy() wait.Strategy {
	return wait.ForHTTP("/minio/health/live").
		WithPort("9000/tcp").
		WithStartupTimeout(containerStartDeadline).
		WithPollInterval(100 * time.Millisecond)
}
