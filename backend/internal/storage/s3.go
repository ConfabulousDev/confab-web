package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/validation"
)

// Sentinel errors for storage operations
var (
	// ErrObjectNotFound indicates the requested object does not exist
	ErrObjectNotFound = errors.New("object not found")

	// ErrAccessDenied indicates insufficient permissions for the operation
	ErrAccessDenied = errors.New("access denied")

	// ErrNetworkError indicates a network connectivity issue
	ErrNetworkError = errors.New("network error")

	// ErrTooManyChunks indicates a file has exceeded the maximum allowed chunks
	ErrTooManyChunks = errors.New("file has too many chunks")
)

// MaxChunksPerFile is the maximum number of chunks allowed per file.
// This is a sanity limit to prevent unbounded memory usage when listing chunks.
// At 100 lines per chunk, this allows for 3 million lines per file.
const MaxChunksPerFile = 30000

// MaxAgentFiles is the maximum number of agent files to download per session.
// For providers that materialize every agent in memory (Codex, OpenCode,
// Cursor — see 8gp1) it is an OOM guard; Claude streams one agent at a time,
// so for Claude it bounds compute time and S3 traffic instead. Agents past the
// cap are skipped: Claude falls back to toolUseResult.usage for their tokens,
// which background launches (status "async_launched") do not carry.
const MaxAgentFiles = 500

// S3Config holds S3/MinIO configuration
type S3Config struct {
	Endpoint        string
	AccessKeyID     string
	SecretAccessKey string
	BucketName      string
	UseSSL          bool
}

// S3Storage handles object storage operations
type S3Storage struct {
	client *minio.Client
	bucket string
}

// NewS3Storage creates a new S3/MinIO storage client
func NewS3Storage(config S3Config) (*S3Storage, error) {
	return newS3Storage(config, nil)
}

// newS3Storage is NewS3Storage with an optional HTTP transport (nil = minio's
// default), so tests can observe the requests the client sends.
func newS3Storage(config S3Config, transport http.RoundTripper) (*S3Storage, error) {
	client, err := minio.New(config.Endpoint, &minio.Options{
		Creds:     credentials.NewStaticV4(config.AccessKeyID, config.SecretAccessKey, ""),
		Secure:    config.UseSSL,
		Transport: transport,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create S3 client: %w", err)
	}

	// Verify bucket exists (bucket must be created out-of-band)
	ctx := context.Background()
	exists, err := client.BucketExists(ctx, config.BucketName)
	if err != nil {
		return nil, fmt.Errorf("failed to check bucket existence: %w", err)
	}
	if !exists {
		return nil, fmt.Errorf("bucket %q does not exist: create it before starting the server", config.BucketName)
	}

	return &S3Storage{
		client: client,
		bucket: config.BucketName,
	}, nil
}

// Download retrieves a file from S3/MinIO
func (s *S3Storage) Download(ctx context.Context, key string) ([]byte, error) {
	object, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, classifyStorageError(err, "download")
	}
	defer object.Close()

	data, err := io.ReadAll(object)
	if err != nil {
		return nil, classifyStorageError(err, "download")
	}

	return data, nil
}

// Delete removes a file from S3/MinIO
func (s *S3Storage) Delete(ctx context.Context, key string) error {
	err := s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{})
	if err != nil {
		return fmt.Errorf("failed to delete from S3: %w", err)
	}
	return nil
}

// classifyStorageError examines a storage error and returns an appropriate sentinel error
func classifyStorageError(err error, operation string) error {
	if err == nil {
		return nil
	}

	// Check for MinIO error response
	if minioErr, ok := errors.AsType[minio.ErrorResponse](err); ok {
		switch minioErr.Code {
		case "NoSuchKey", "NoSuchBucket":
			return fmt.Errorf("%s: %w", operation, ErrObjectNotFound)
		case "AccessDenied", "InvalidAccessKeyId", "SignatureDoesNotMatch":
			return fmt.Errorf("%s: %w", operation, ErrAccessDenied)
		}
	}

	// Check for network/connection errors
	errStr := err.Error()
	if containsAny(errStr, []string{"connection", "timeout", "network", "dial", "refused"}) {
		return fmt.Errorf("%s network issue: %w", operation, ErrNetworkError)
	}

	// Return wrapped generic error for unknown cases
	return fmt.Errorf("%s failed: %w", operation, err)
}

// containsAny checks if a string contains any of the given substrings
func containsAny(s string, substrs []string) bool {
	for _, substr := range substrs {
		if strings.Contains(s, substr) {
			return true
		}
	}
	return false
}

// ============================================================================
// Incremental Sync - Chunk Operations
// ============================================================================

// maxLineNumber is the upper bound for chunk line numbers. The %08d formatting
// requires values to fit in 8 digits so that lexicographic order equals numeric order.
const maxLineNumber = 99999999

// sessionChunksPrefix returns the per-(user, provider, session) prefix that
// covers every chunk file for a session. The trailing slash makes it usable
// directly as a ListObjects prefix.
//
// Format: {userID}/{provider}/{externalID}/chunks/
func sessionChunksPrefix(userID int64, provider string, externalID string) string {
	return fmt.Sprintf("%d/%s/%s/chunks/", userID, provider, externalID)
}

// chunkPrefix returns the per-(user, provider, session, file) prefix used for
// chunk objects in S3. The provider segment makes the path canonical for the
// agent that produced the session ("claude-code" or "codex"). The trailing
// slash makes the result usable directly as a ListObjects prefix.
//
// Format: {userID}/{provider}/{externalID}/chunks/{fileName}/
func chunkPrefix(userID int64, provider string, externalID, fileName string) string {
	return sessionChunksPrefix(userID, provider, externalID) + fileName + "/"
}

// UploadChunk uploads a chunk file for incremental sync.
// Key format: {user_id}/{provider}/{external_id}/chunks/{file_name}/chunk_{first:08d}_{last:08d}.jsonl
func (s *S3Storage) UploadChunk(ctx context.Context, userID int64, provider string, externalID, fileName string, firstLine, lastLine int, data []byte) (string, error) {
	// Reject invalid provider before any S3 call so plumbing bugs fail loudly
	// at the storage boundary instead of as missing objects.
	if err := validation.ValidateProvider(provider); err != nil {
		return "", fmt.Errorf("upload chunk: %w", err)
	}

	// Validate line number bounds: must be positive and fit in 8-digit zero-padding
	if firstLine < 1 || lastLine < firstLine || lastLine > maxLineNumber {
		return "", fmt.Errorf("invalid line range [%d, %d]: must satisfy 1 <= firstLine <= lastLine <= %d", firstLine, lastLine, maxLineNumber)
	}

	key := chunkPrefix(userID, provider, externalID, fileName) +
		fmt.Sprintf("chunk_%08d_%08d.jsonl", firstLine, lastLine)

	reader := bytes.NewReader(data)
	_, err := s.client.PutObject(ctx, s.bucket, key, reader, int64(len(data)), minio.PutObjectOptions{
		ContentType: "application/json",
	})
	if err != nil {
		return "", classifyStorageError(err, "upload chunk")
	}

	return key, nil
}

// ListChunks lists all chunk files for a given session and file name
// Returns keys sorted by name (which gives correct line order due to zero-padded naming)
// Returns ErrTooManyChunks if the file exceeds MaxChunksPerFile.
func (s *S3Storage) ListChunks(ctx context.Context, userID int64, provider string, externalID, fileName string) ([]string, error) {
	if err := validation.ValidateProvider(provider); err != nil {
		return nil, fmt.Errorf("list chunks: %w", err)
	}

	prefix := chunkPrefix(userID, provider, externalID, fileName)

	var keys []string
	err := s.forEachObject(ctx, prefix, "list chunks", func(key string) error {
		keys = append(keys, key)
		// Sanity check to prevent unbounded memory usage
		if len(keys) > MaxChunksPerFile {
			return fmt.Errorf("list chunks: %w (limit: %d)", ErrTooManyChunks, MaxChunksPerFile)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Keys are already sorted by ListObjects (lexicographic order)
	// Due to zero-padded line numbers, this gives correct order
	return keys, nil
}

// DeleteAllSessionChunks deletes all chunks for all files in a session under
// the given provider. The prefix is provider-scoped — chunks written under a
// different provider for the same (user, externalID) pair are NOT touched.
func (s *S3Storage) DeleteAllSessionChunks(ctx context.Context, userID int64, provider string, externalID string) error {
	if err := validation.ValidateProvider(provider); err != nil {
		return fmt.Errorf("delete session chunks: %w", err)
	}

	// Session-wide prefix (no file-name segment) — deletes every chunk under
	// this session's chunks/ subtree, scoped to the named provider.
	prefix := sessionChunksPrefix(userID, provider, externalID)

	return s.deletePrefix(ctx, prefix, "list session chunks")
}

// DeleteAllUserData deletes all S3 objects for a user (prefix: {userID}/).
func (s *S3Storage) DeleteAllUserData(ctx context.Context, userID int64) error {
	return s.deletePrefix(ctx, fmt.Sprintf("%d/", userID), "list user objects")
}

// deleteBatchSize is the number of keys per DeleteObjects request. It sits
// deliberately below S3's 1,000-key per-request maximum (also minio-go's
// internal chunk size) to leave margin under providers with lower caps and to
// keep a failed request small; it also makes each removeKeys call exactly one
// request (v2m4).
const deleteBatchSize = 200

// deletePrefix deletes every object under prefix with multi-object
// DeleteObjects requests of up to deleteBatchSize keys, fed from the listing
// (k98m: one DELETE per object ran out the session and admin deadlines).
// Batches run one at a time inside forEachObject's callback, so the listing is
// paused, not leaked, while a batch is in flight. The first failed batch stops
// the delete; a listing error is classified under op.
func (s *S3Storage) deletePrefix(ctx context.Context, prefix, op string) error {
	start := time.Now()
	deleted := 0
	batch := make([]string, 0, deleteBatchSize)
	flush := func() error {
		if err := s.removeKeys(ctx, batch); err != nil {
			return err
		}
		deleted += len(batch)
		batch = batch[:0]
		return nil
	}

	err := s.forEachObject(ctx, prefix, op, func(key string) error {
		batch = append(batch, key)
		if len(batch) < deleteBatchSize {
			return nil
		}
		return flush()
	})
	if err == nil {
		err = flush() // the remainder; removeKeys is a no-op when it is empty
	}

	logger.Ctx(ctx).Info("deleted objects",
		"op", op,
		"prefix", prefix,
		"count", deleted,
		"duration_ms", time.Since(start).Milliseconds(),
		"error", err)
	return err
}

// removeKeys deletes keys with one RemoveObjectsWithIter pass, a single
// POST ?delete since callers pass at most deleteBatchSize keys. The iterator
// API is pull-based, so unlike the channel RemoveObjects there are no
// goroutines or channels to drain. Returns the first per-key error, wrapped
// with its key; a failed request reports its error for every key in the batch.
func (s *S3Storage) removeKeys(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	objects := func(yield func(minio.ObjectInfo) bool) {
		for _, key := range keys {
			if !yield(minio.ObjectInfo{Key: key}) {
				return
			}
		}
	}
	results, err := s.client.RemoveObjectsWithIter(ctx, s.bucket, objects, minio.RemoveObjectsOptions{})
	if err != nil {
		return fmt.Errorf("failed to delete objects: %w", err)
	}
	var first error
	for r := range results {
		if r.Err != nil && first == nil {
			first = fmt.Errorf("failed to delete object %s: %w", r.ObjectName, r.Err)
		}
	}
	return first
}

// forEachObject lists every object under prefix and calls fn with each key, in
// listing order, stopping at the first error. A listing error is classified
// under op; an error from fn is returned unchanged.
//
// Every ListObjects consumer must go through here. minio-go's producer
// goroutine blocks forever on an unread channel, even after its context is
// cancelled: on cancel it does an unconditional send of ctx.Err() into a
// buffer that may already be full (minio-go v7.3.0 api-list.go:774-806). So
// each return path cancels the listing and then drains the channel (cnze).
func (s *S3Storage) forEachObject(ctx context.Context, prefix, op string, fn func(key string) error) error {
	listCtx, cancel := context.WithCancel(ctx)
	ch := s.client.ListObjects(listCtx, s.bucket, minio.ListObjectsOptions{
		Prefix:    prefix,
		Recursive: true,
	})
	return consumeListing(cancel, ch, op, fn)
}

// consumeListing is forEachObject's loop, split out so a fake producer can
// unit-test the cancel-and-drain. On return it cancels the listing and reads
// ch until the producer closes it, so the producer goroutine always exits.
func consumeListing(cancel context.CancelFunc, ch <-chan minio.ObjectInfo, op string, fn func(key string) error) error {
	defer func() {
		cancel()
		for range ch {
		}
	}()
	for obj := range ch {
		if obj.Err != nil {
			return classifyStorageError(obj.Err, op)
		}
		if err := fn(obj.Key); err != nil {
			return err
		}
	}
	return nil
}
