package testutil

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// These tests pin the container start policy used by SetupTestEnvironment:
// the per-attempt wait deadline, the number of attempts, and the inner
// wait-strategy timeouts. A healthy start is ready within a few seconds even
// under full parallel load; a rare stuck start never becomes ready, so the
// fix is a short deadline plus retry, not a longer deadline. If you genuinely
// need to change these, update the test and the production code together —
// and document why in the commit message.

func TestContainerStartPolicy(t *testing.T) {
	t.Parallel()

	if want := 20 * time.Second; containerStartDeadline != want {
		t.Errorf("containerStartDeadline = %v, want %v", containerStartDeadline, want)
	}
	if want := 3; containerStartAttempts != want {
		t.Errorf("containerStartAttempts = %d, want %d", containerStartAttempts, want)
	}
}

// deadlineProbe is a wait strategy that records the deadline of the context
// it is given. It must be a pointer type: MultiStrategy.WaitUntilReady calls
// reflect.ValueOf(strategy).IsNil(), which panics on a struct value.
type deadlineProbe struct {
	deadline    time.Time
	hasDeadline bool
}

func (p *deadlineProbe) WaitUntilReady(ctx context.Context, _ wait.StrategyTarget) error {
	p.deadline, p.hasDeadline = ctx.Deadline()
	return nil
}

func TestContainerWait_AppliesPerAttemptDeadline(t *testing.T) {
	t.Parallel()

	probe := &deadlineProbe{}
	var req testcontainers.GenericContainerRequest
	if err := containerWait(probe)(&req); err != nil {
		t.Fatalf("containerWait option returned error: %v", err)
	}
	if req.WaitingFor == nil {
		t.Fatal("containerWait did not set a wait strategy")
	}

	if err := req.WaitingFor.WaitUntilReady(context.Background(), nil); err != nil {
		t.Fatalf("WaitUntilReady returned error: %v", err)
	}
	if !probe.hasDeadline {
		t.Fatal("wait strategy ran without a deadline; want the per-attempt containerStartDeadline")
	}
	remaining := time.Until(probe.deadline)
	if remaining > containerStartDeadline || remaining <= containerStartDeadline-2*time.Second {
		t.Errorf("effective wait deadline = %v from now, want about %v (the per-attempt deadline, not testcontainers' 60s default)",
			remaining, containerStartDeadline)
	}
}

func TestMinioWaitStrategy_Timeout(t *testing.T) {
	t.Parallel()

	strategy := minioWaitStrategy()
	httpStrategy, ok := strategy.(*wait.HTTPStrategy)
	if !ok {
		t.Fatalf("minioWaitStrategy() returned %T, want *wait.HTTPStrategy", strategy)
	}

	got := httpStrategy.Timeout()
	if got == nil {
		t.Fatal("minioWaitStrategy() HTTP strategy has nil timeout; want explicit containerStartDeadline")
	}
	if *got != containerStartDeadline {
		t.Errorf("MinIO HTTP-wait timeout = %v, want containerStartDeadline (%v)", *got, containerStartDeadline)
	}
}

func TestPostgresWaitStrategy_Timeouts(t *testing.T) {
	t.Parallel()

	strategy := postgresWaitStrategy()
	multi, ok := strategy.(*wait.MultiStrategy)
	if !ok {
		t.Fatalf("postgresWaitStrategy() returned %T, want *wait.MultiStrategy", strategy)
	}

	var logStrategy *wait.LogStrategy
	var portStrategy *wait.HostPortStrategy
	for _, s := range multi.Strategies {
		switch ss := s.(type) {
		case *wait.LogStrategy:
			logStrategy = ss
		case *wait.HostPortStrategy:
			portStrategy = ss
		}
	}

	if logStrategy == nil {
		t.Fatal("postgresWaitStrategy() missing the ready-to-accept-connections LogStrategy")
	}
	if logStrategy.Occurrence != 2 {
		t.Errorf("Postgres log-wait occurrence = %d, want 2 (guards the initdb restart)", logStrategy.Occurrence)
	}
	if got := logStrategy.Timeout(); got == nil || *got != containerStartDeadline {
		t.Errorf("Postgres log-wait timeout = %v, want containerStartDeadline (%v)", got, containerStartDeadline)
	}

	if portStrategy == nil {
		t.Fatal("postgresWaitStrategy() missing the 5432 HostPortStrategy")
	}
	if portStrategy.Port != "5432/tcp" {
		t.Errorf("Postgres port-wait port = %q, want %q", portStrategy.Port, "5432/tcp")
	}
	if got := portStrategy.Timeout(); got == nil || *got != containerStartDeadline {
		t.Errorf("Postgres port-wait timeout = %v, want containerStartDeadline (%v)", got, containerStartDeadline)
	}
}

// fakeContainer satisfies testcontainers.Container through the embedded nil
// interface; only Terminate is ever called on it.
type fakeContainer struct {
	testcontainers.Container
	id         int
	terminated int
}

func (f *fakeContainer) Terminate(context.Context, ...testcontainers.TerminateOption) error {
	f.terminated++
	return nil
}

type startResult struct {
	c   *fakeContainer
	err error
}

// startScript feeds startWithRetry: start yields results in order and counts
// calls, and logf records every log line.
type startScript struct {
	t       *testing.T
	results []startResult
	calls   int
	logs    []string
}

func newStartScript(t *testing.T, results ...startResult) *startScript {
	return &startScript{t: t, results: results}
}

func (s *startScript) start() (*fakeContainer, error) {
	i := s.calls
	s.calls++
	if i >= len(s.results) {
		s.t.Fatalf("start called %d times, script has only %d results", i+1, len(s.results))
	}
	return s.results[i].c, s.results[i].err
}

func (s *startScript) logf(format string, args ...any) {
	s.logs = append(s.logs, fmt.Sprintf(format, args...))
}

func countRetryLogs(logs []string) int {
	n := 0
	for _, l := range logs {
		if strings.Contains(l, "retrying container start") {
			n++
		}
	}
	return n
}

func TestStartWithRetry_SucceedsAfterTransientFailures(t *testing.T) {
	t.Parallel()

	partial1 := &fakeContainer{id: 1}
	partial2 := &fakeContainer{id: 2}
	winner := &fakeContainer{id: 3}
	errStuck := errors.New("wait until ready: context deadline exceeded")
	script := newStartScript(t,
		startResult{partial1, errStuck},
		startResult{partial2, errStuck},
		startResult{winner, nil},
	)

	got, err := startWithRetry(script.logf, "minio", script.start)
	if err != nil {
		t.Fatalf("startWithRetry returned error after a successful third attempt: %v", err)
	}
	if got != winner {
		t.Errorf("startWithRetry returned container %v, want the third (successful) one", got)
	}
	if script.calls != 3 {
		t.Errorf("start called %d times, want 3", script.calls)
	}
	if partial1.terminated != 1 || partial2.terminated != 1 {
		t.Errorf("failed partial containers terminated %d/%d times, want 1/1", partial1.terminated, partial2.terminated)
	}
	if winner.terminated != 0 {
		t.Errorf("successful container terminated %d times, want 0", winner.terminated)
	}
	if n := countRetryLogs(script.logs); n != 2 {
		t.Errorf("logged %d \"retrying container start\" lines, want 2; logs: %q", n, script.logs)
	}
	for _, l := range script.logs {
		if strings.Contains(l, "retrying container start") &&
			(!strings.Contains(l, "minio") || !strings.Contains(l, errStuck.Error())) {
			t.Errorf("retry log %q should name the container and the start error", l)
		}
	}
}

func TestStartWithRetry_GivesUpAfterMaxAttempts(t *testing.T) {
	t.Parallel()

	var results []startResult
	var partials []*fakeContainer
	for i := range containerStartAttempts {
		p := &fakeContainer{id: i}
		partials = append(partials, p)
		results = append(results, startResult{p, fmt.Errorf("attempt %d: %w", i, context.DeadlineExceeded)})
	}
	lastErr := results[len(results)-1].err
	script := newStartScript(t, results...)

	got, err := startWithRetry(script.logf, "postgres", script.start)
	if err == nil {
		t.Fatal("startWithRetry returned nil error when every attempt failed")
	}
	if got != nil {
		t.Errorf("startWithRetry returned container %v on failure, want nil", got)
	}
	if script.calls != containerStartAttempts {
		t.Errorf("start called %d times, want exactly containerStartAttempts (%d)", script.calls, containerStartAttempts)
	}
	for i, p := range partials {
		if p.terminated != 1 {
			t.Errorf("partial container %d terminated %d times, want 1", i, p.terminated)
		}
	}
	if !errors.Is(err, lastErr) {
		t.Errorf("returned error %q does not wrap the last start error %q", err, lastErr)
	}
	if !strings.Contains(err.Error(), "postgres") || !strings.Contains(err.Error(), fmt.Sprint(containerStartAttempts)) {
		t.Errorf("returned error %q should name the container and the attempt count", err)
	}
}

func TestStartWithRetry_NilContainerOnFailure(t *testing.T) {
	t.Parallel()

	winner := &fakeContainer{id: 2}
	script := newStartScript(t,
		startResult{nil, errors.New("pull access denied")},
		startResult{winner, nil},
	)

	got, err := startWithRetry(script.logf, "minio", script.start)
	if err != nil {
		t.Fatalf("startWithRetry returned error after a successful second attempt: %v", err)
	}
	if got != winner {
		t.Errorf("startWithRetry returned %v, want the second container", got)
	}
	if script.calls != 2 {
		t.Errorf("start called %d times, want 2", script.calls)
	}
	if n := countRetryLogs(script.logs); n != 1 {
		t.Errorf("logged %d retry lines, want 1; logs: %q", n, script.logs)
	}
}

func TestStartWithRetry_FirstAttemptNoLog(t *testing.T) {
	t.Parallel()

	winner := &fakeContainer{id: 1}
	script := newStartScript(t, startResult{winner, nil})

	got, err := startWithRetry(script.logf, "postgres", script.start)
	if err != nil {
		t.Fatalf("startWithRetry returned error on an immediate success: %v", err)
	}
	if got != winner {
		t.Errorf("startWithRetry returned %v, want the first container", got)
	}
	if script.calls != 1 {
		t.Errorf("start called %d times, want 1", script.calls)
	}
	if winner.terminated != 0 {
		t.Errorf("successful container terminated %d times, want 0", winner.terminated)
	}
	if len(script.logs) != 0 {
		t.Errorf("logged %q on an immediate success, want nothing", script.logs)
	}
}
