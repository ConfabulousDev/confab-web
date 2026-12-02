package storage

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
)

// producerExitTimeout bounds how long a test waits for the fake producer to
// exit after consumeListing returns. A leaked producer never exits.
const producerExitTimeout = time.Second

// fakeListing mirrors minio-go v7.3.0's ListObjects producer
// (api-list.go:774-806): a channel with a buffer of one, each object sent
// through a select on ctx.Done(), and on cancel an unconditional send of
// ctx.Err() before closing. That unconditional send is what blocks forever
// when the consumer stops reading. When listErr is set, the producer yields it
// as the first item and closes, as minio does after a failed listing request.
// done closes when the producer goroutine exits.
func fakeListing(ctx context.Context, keys []string, listErr error) (ch <-chan minio.ObjectInfo, done <-chan struct{}) {
	out := make(chan minio.ObjectInfo, 1)
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		defer close(out)
		if listErr != nil {
			out <- minio.ObjectInfo{Err: listErr}
			return
		}
		for _, k := range keys {
			select {
			case <-ctx.Done():
				out <- minio.ObjectInfo{Err: ctx.Err()}
				return
			case out <- minio.ObjectInfo{Key: k}:
			}
		}
	}()
	return out, exited
}

func manyKeys(n int) []string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = fmt.Sprintf("key-%05d", i)
	}
	return keys
}

func requireProducerExited(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(producerExitTimeout):
		t.Fatal("listing producer goroutine leaked: still blocked after consumeListing returned")
	}
}

func TestConsumeListing_EarlyReturnDoesNotLeakProducer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ch, done := fakeListing(ctx, manyKeys(100), nil)
	boom := errors.New("delete failed")

	calls := 0
	err := consumeListing(cancel, ch, "list test", func(string) error {
		calls++
		return boom
	})

	if !errors.Is(err, boom) {
		t.Fatalf("consumeListing must return fn's error unchanged, got %v", err)
	}
	if calls != 1 {
		t.Errorf("fn must not be called after it returns an error, called %d times", calls)
	}
	requireProducerExited(t, done)
}

func TestConsumeListing_EarlyReturnFromCapError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ch, done := fakeListing(ctx, manyKeys(10), nil)

	seen := 0
	err := consumeListing(cancel, ch, "list chunks", func(string) error {
		seen++
		if seen > 3 {
			return fmt.Errorf("list chunks: %w (limit: %d)", ErrTooManyChunks, 3)
		}
		return nil
	})

	if !errors.Is(err, ErrTooManyChunks) {
		t.Fatalf("consumeListing must surface ErrTooManyChunks from fn, got %v", err)
	}
	requireProducerExited(t, done)
}

func TestConsumeListing_ListErrorIsClassified(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ch, done := fakeListing(ctx, nil, minio.ErrorResponse{Code: "AccessDenied", Message: "denied"})

	called := false
	err := consumeListing(cancel, ch, "list user objects", func(string) error {
		called = true
		return nil
	})

	if !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("a listing error must come back classified as ErrAccessDenied, got %v", err)
	}
	if called {
		t.Error("fn must not be called when the listing fails")
	}
	requireProducerExited(t, done)
}

func TestConsumeListing_FullListingCallsFnForEveryKeyInOrder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	want := manyKeys(50)
	ch, done := fakeListing(ctx, want, nil)

	var got []string
	err := consumeListing(cancel, ch, "list test", func(k string) error {
		got = append(got, k)
		return nil
	})

	if err != nil {
		t.Fatalf("a complete listing must return nil, got %v", err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("fn must see every key in listing order: got %d keys, want %d", len(got), len(want))
	}
	requireProducerExited(t, done)
}

func TestConsumeListing_EmptyListingReturnsNil(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ch, done := fakeListing(ctx, nil, nil)

	err := consumeListing(cancel, ch, "list test", func(string) error {
		t.Error("fn must not be called for an empty listing")
		return nil
	})

	if err != nil {
		t.Fatalf("an empty listing must return nil, got %v", err)
	}
	requireProducerExited(t, done)
}

func TestConsumeListing_ContextAlreadyCancelledReturnsError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ch, done := fakeListing(ctx, manyKeys(5), nil)

	err := consumeListing(cancel, ch, "list test", func(string) error { return nil })

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a listing cancelled before the first object must return context.Canceled, got %v", err)
	}
	requireProducerExited(t, done)
}
