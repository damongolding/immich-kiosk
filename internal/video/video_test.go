package video

import (
	"testing"
	"time"
)

// TestCleanup_UsesMaxAge checks that cleanup removes only videos that have
// not been used for longer than the configured max age.
func TestCleanup_UsesMaxAge(t *testing.T) {
	now := time.Now()
	v := &Manager{
		Videos: []Video{
			{ID: "recent", FileName: "recent.mp4", LastAccessed: now.Add(-30 * time.Minute)},
			{ID: "old", FileName: "old.mp4", LastAccessed: now.Add(-2 * time.Hour)},
		},
	}
	v.SetMaxAge(time.Hour)

	v.cleanup()

	if v.IsDownloaded("old") {
		t.Error("video unused for 2h was kept with a 1h max age")
	}
	if !v.IsDownloaded("recent") {
		t.Error("video unused for 30m was removed with a 1h max age")
	}
}

// TestGetVideo_RefreshesLastAccessed checks that using a video keeps it in
// the cache.
func TestGetVideo_RefreshesLastAccessed(t *testing.T) {
	v := &Manager{
		Videos: []Video{
			{ID: "vid", FileName: "vid.mp4", LastAccessed: time.Now().Add(-2 * time.Hour)},
		},
	}
	v.SetMaxAge(time.Hour)

	if _, err := v.GetVideo("vid"); err != nil {
		t.Fatalf("GetVideo() error = %v", err)
	}
	v.cleanup()

	if !v.IsDownloaded("vid") {
		t.Error("video was removed straight after being used")
	}
}
