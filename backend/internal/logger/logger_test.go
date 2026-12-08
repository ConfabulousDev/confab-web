package logger

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestInfoEmitsJSONLine(t *testing.T) {
	out := CaptureForTest(func() {
		Info("hello", "user", "alice", "count", 3)
	})

	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 line, got %d: %q", len(lines), out)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &decoded); err != nil {
		t.Fatalf("not valid JSON: %v (line=%q)", err, lines[0])
	}
	if decoded["msg"] != "hello" {
		t.Errorf("msg = %v, want hello", decoded["msg"])
	}
	if decoded["user"] != "alice" {
		t.Errorf("user = %v, want alice", decoded["user"])
	}
	if decoded["level"] != "INFO" {
		t.Errorf("level = %v, want INFO", decoded["level"])
	}
}

func TestWarnAndErrorLevels(t *testing.T) {
	out := CaptureForTest(func() {
		Warn("careful")
		Error("oops")
	})
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d: %q", len(lines), out)
	}
	for i, want := range []string{"WARN", "ERROR"} {
		var decoded map[string]any
		if err := json.Unmarshal([]byte(lines[i]), &decoded); err != nil {
			t.Fatalf("line %d not valid JSON: %v", i, err)
		}
		if decoded["level"] != want {
			t.Errorf("line %d level = %v, want %s", i, decoded["level"], want)
		}
	}
}

func TestParseLevel(t *testing.T) {
	cases := map[string]slog.Level{
		"":        slog.LevelInfo,
		"debug":   slog.LevelDebug,
		"DEBUG":   slog.LevelDebug,
		"info":    slog.LevelInfo,
		"warn":    slog.LevelWarn,
		"Warning": slog.LevelWarn,
		"error":   slog.LevelError,
		"verbose": slog.LevelInfo, // unknown values fall back to info
	}
	for in, want := range cases {
		if got := parseLevel(in); got != want {
			t.Errorf("parseLevel(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestSetOutputForTestRedirectsAndRestores(t *testing.T) {
	var outer, inner bytes.Buffer
	restoreOuter := SetOutputForTest(&outer)
	defer restoreOuter()

	restore := SetOutputForTest(&inner)
	Info("redirected")
	restore()
	Info("after-restore")

	if !strings.Contains(inner.String(), "redirected") || strings.Contains(inner.String(), "after-restore") {
		t.Errorf("inner writer = %q, want only the redirected line", inner.String())
	}
	if !strings.Contains(outer.String(), "after-restore") {
		t.Errorf("restore did not return output to the previous writer: %q", outer.String())
	}
}

// TestSlogDefaultSync verifies that the package keeps slog.Default in sync:
// SetOutputForTest (and so CaptureForTest) swaps both the package log and
// slog.Default.
func TestSlogDefaultSync(t *testing.T) {
	out := CaptureForTest(func() { slog.Default().Info("via-slog-default") })
	if !strings.Contains(out, "via-slog-default") {
		t.Errorf("slog.Default did not pick up CaptureForTest: %q", out)
	}
}

func TestCaptureForTestReturnsOnlyLinesWrittenDuringFn(t *testing.T) {
	Info("before")
	out := CaptureForTest(func() { Info("during") })
	Info("after")
	if !strings.Contains(out, `"msg":"during"`) {
		t.Errorf("capture missing the line written during fn: %q", out)
	}
	if strings.Contains(out, "before") || strings.Contains(out, "after") {
		t.Errorf("capture holds lines written outside fn: %q", out)
	}
}

func TestCaptureForTestEmptyWhenFnLogsNothing(t *testing.T) {
	if out := CaptureForTest(func() {}); out != "" {
		t.Errorf("capture = %q, want empty", out)
	}
}

// A pipe-backed capture deadlocked once fn wrote more than the OS pipe buffer
// (64 KiB) before anything drained it. The buffer has no such limit.
func TestCaptureForTestLargeOutputDoesNotDeadlock(t *testing.T) {
	payload := strings.Repeat("x", 1024)
	done := make(chan string, 1)
	go func() {
		done <- CaptureForTest(func() {
			for range 1100 { // > 1 MiB of log output
				Info("big", "payload", payload)
			}
		})
	}()
	select {
	case out := <-done:
		if n := strings.Count(out, "\n"); n != 1100 {
			t.Errorf("captured %d lines, want 1100", n)
		}
		if len(out) < 1<<20 {
			t.Errorf("captured %d bytes, want more than 1 MiB", len(out))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("CaptureForTest did not return: large output deadlocked")
	}
}

func TestCaptureForTestRestoresOutputAfterPanic(t *testing.T) {
	var outer bytes.Buffer
	restore := SetOutputForTest(&outer)
	defer restore()

	func() {
		defer func() {
			if r := recover(); r != "boom" {
				t.Errorf("recovered %v, want the original panic value", r)
			}
		}()
		CaptureForTest(func() {
			Info("inside")
			panic("boom")
		})
	}()

	Info("after-panic")
	if !strings.Contains(outer.String(), "after-panic") {
		t.Errorf("output not restored after a panic in fn: %q", outer.String())
	}
	if strings.Contains(outer.String(), "inside") {
		t.Errorf("line written inside the capture leaked to the outer writer: %q", outer.String())
	}
}

func TestCaptureForTestNestedCapturesSeparateLines(t *testing.T) {
	var inner string
	outer := CaptureForTest(func() {
		Info("outer-before")
		inner = CaptureForTest(func() { Info("inner") })
		Info("outer-after")
	})
	if !strings.Contains(inner, "inner") || strings.Contains(inner, "outer-") {
		t.Errorf("inner capture = %q, want only the inner line", inner)
	}
	if !strings.Contains(outer, "outer-before") || !strings.Contains(outer, "outer-after") || strings.Contains(outer, `"msg":"inner"`) {
		t.Errorf("outer capture = %q, want both outer lines and not the inner one", outer)
	}
}

// Goroutines started by fn may log concurrently; the capture buffer is locked
// (run with -race).
func TestCaptureForTestConcurrentWriters(t *testing.T) {
	out := CaptureForTest(func() {
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Go(func() { Info("worker", "i", i) })
		}
		wg.Wait()
	})
	if n := strings.Count(out, `"msg":"worker"`); n != 20 {
		t.Errorf("captured %d worker lines, want 20", n)
	}
}
