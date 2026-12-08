// Package logger provides the process-wide structured JSON logger (slog,
// level from LOG_LEVEL) and a request-scoped logger carried in context.
package logger

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
)

var log *slog.Logger
var logLevel slog.Level

func init() {
	logLevel = parseLevel(os.Getenv("LOG_LEVEL"))

	// Create JSON handler for production-ready structured logging
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: logLevel,
	})
	log = slog.New(handler)

	// Set as default so any code using slog directly gets JSON output
	slog.SetDefault(log)
}

// parseLevel maps a LOG_LEVEL value to a slog level. Supports debug, info,
// warn/warning and error (case-insensitive); anything else, including the
// empty string, falls back to info.
func parseLevel(s string) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// Info logs an informational message with structured fields
func Info(msg string, args ...any) {
	log.Info(msg, args...)
}

// Warn logs a warning message with structured fields
func Warn(msg string, args ...any) {
	log.Warn(msg, args...)
}

// Error logs an error message with structured fields
func Error(msg string, args ...any) {
	log.Error(msg, args...)
}

// Fatal logs an error message and exits with status 1
func Fatal(msg string, args ...any) {
	log.Error(msg, args...)
	os.Exit(1)
}

// SetOutputForTest redirects log output (the package logger and
// slog.Default) to w and returns a func that restores the previous output.
// Tests only. The swap is not synchronized: don't use it in t.Parallel tests.
func SetOutputForTest(w io.Writer) func() {
	originalHandler := log.Handler()
	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: logLevel,
	})
	log = slog.New(handler)
	slog.SetDefault(log)
	return func() {
		log = slog.New(originalHandler)
		slog.SetDefault(log)
	}
}

// CaptureForTest runs fn with log output redirected to an in-memory buffer
// and returns the JSON lines fn wrote. The previous output is restored when
// fn returns or panics. The buffer is locked, so goroutines fn starts may log
// concurrently, and it has no size limit. Tests only; not for t.Parallel tests.
func CaptureForTest(fn func()) string {
	var buf lockedBuffer
	restore := SetOutputForTest(&buf)
	defer restore()
	fn()
	return buf.String()
}

// lockedBuffer is a bytes.Buffer safe for concurrent writers.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
