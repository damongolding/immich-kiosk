package components

import (
	"strconv"
	"testing"
)

func TestPlaybackWindow(t *testing.T) {
	tests := []struct {
		name          string
		durationMs    int64
		playbackLimit int
		mode          string
		wantOK        bool
		wantStart     string
		wantEnd       string
	}{
		{"no limit", 60_000, 0, "beginning", false, "", ""},
		{"shorter than limit", 20_000, 30, "beginning", false, "", ""},
		{"equal to limit", 30_000, 30, "random", false, "", ""},
		{"beginning", 60_000, 30, "beginning", true, "0", "30"},
		{"unknown mode", 60_000, 30, "middle", true, "0", "30"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end, ok := playbackWindow(tt.durationMs, tt.playbackLimit, tt.mode)
			if ok != tt.wantOK || start != tt.wantStart || end != tt.wantEnd {
				t.Errorf("got (%q, %q, %v), want (%q, %q, %v)", start, end, ok, tt.wantStart, tt.wantEnd, tt.wantOK)
			}
		})
	}
}

func TestPlaybackWindow_RandomStaysInsideVideo(t *testing.T) {
	const durationMs, playbackLimit = 45_500, 30

	for range 1000 {
		startStr, endStr, ok := playbackWindow(durationMs, playbackLimit, "random")
		if !ok {
			t.Fatal("expected a window")
		}
		start, _ := strconv.ParseFloat(startStr, 64)
		end, _ := strconv.ParseFloat(endStr, 64)

		if start < 0 || end > durationMs/1000.0 {
			t.Fatalf("window %v-%v outside 0-%v", start, end, durationMs/1000.0)
		}
		if diff := end - start; diff < playbackLimit-0.001 || diff > playbackLimit+0.001 {
			t.Fatalf("window length %v, want %d", diff, playbackLimit)
		}
	}
}
