package api

import (
	"testing"
	"time"
)

// TestScaledDownloadTimeout pins the per-chunk storage download budget shared
// by sync/file and files/download: StorageTimeout plus 500ms per chunk, capped
// at 5 minutes (#103, krhy).
func TestScaledDownloadTimeout(t *testing.T) {
	tests := []struct {
		name    string
		nChunks int
		want    time.Duration
	}{
		{"zero chunks gets the base storage timeout", 0, StorageTimeout},
		{"one chunk adds 500ms", 1, StorageTimeout + 500*time.Millisecond},
		{"ten chunks add 5s", 10, StorageTimeout + 5*time.Second},
		{"just under the cap", 539, StorageTimeout + 539*500*time.Millisecond},
		{"exactly at the cap", 540, 5 * time.Minute},
		{"thousands of chunks are capped at 5 minutes", 1000, 5 * time.Minute},
		{"huge chunk counts stay capped", 1 << 30, 5 * time.Minute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scaledDownloadTimeout(tt.nChunks); got != tt.want {
				t.Errorf("scaledDownloadTimeout(%d) = %v, want %v", tt.nChunks, got, tt.want)
			}
		})
	}
}
