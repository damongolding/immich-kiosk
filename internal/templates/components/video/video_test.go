package components

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/damongolding/immich-kiosk/internal/common"
	"github.com/damongolding/immich-kiosk/internal/immich"
)

func renderVideo(t *testing.T, durationMs int64, playbackLimit int, start string) string {
	t.Helper()

	viewData := common.ViewData{
		Assets: []common.ViewImageData{{ImmichAsset: immich.Asset{ID: "video-id", Duration: durationMs}}},
	}
	viewData.DisableUI = true
	viewData.Videos.PlaybackLimit = playbackLimit
	viewData.Videos.PlaybackStart = start

	var buf bytes.Buffer
	if err := Video(viewData, "secret").Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	return buf.String()
}

func TestVideo_PlaybackWindowAttributes(t *testing.T) {
	html := renderVideo(t, 60_000, 30, "beginning")
	for _, want := range []string{`data-playback-start="0"`, `data-playback-end="30"`, `src="/video/video-id#t=0"`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s in %s", want, html)
		}
	}

	for name, html := range map[string]string{
		"no limit":      renderVideo(t, 60_000, 0, "random"),
		"shorter video": renderVideo(t, 20_000, 30, "random"),
	} {
		if strings.Contains(html, "data-playback-") || strings.Contains(html, "#t=") {
			t.Errorf("%s: playback window rendered", name)
		}
	}
}
