package components

import (
	"math/rand/v2"
	"strconv"

	"github.com/damongolding/immich-kiosk/internal/kiosk"
)

// playbackWindow returns the start and end, in seconds, of the part of a video to play.
// The bool is false when the whole video should play.
func playbackWindow(durationMs int64, playbackLimit int, mode string) (string, string, bool) {
	limitMs := int64(playbackLimit) * 1000
	if limitMs <= 0 || durationMs <= limitMs {
		return "", "", false
	}

	var startMs int64
	if mode == kiosk.VideoPlaybackStartRandom {
		startMs = rand.Int64N(durationMs - limitMs + 1)
	}

	return msToSeconds(startMs), msToSeconds(startMs + limitMs), true
}

func msToSeconds(ms int64) string {
	return strconv.FormatFloat(float64(ms)/1000, 'f', -1, 64)
}
