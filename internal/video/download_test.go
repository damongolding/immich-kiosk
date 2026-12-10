package video

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/damongolding/immich-kiosk/internal/cache"
	"github.com/damongolding/immich-kiosk/internal/common"
	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/immich"
)

const (
	testDeviceID   = "device"
	testRequestURL = "/asset/new"
)

// fakeImmich serves a video and a preview image. The preview handler blocks
// until release is closed so tests can inspect state mid-download.
func fakeImmich(t *testing.T, release <-chan struct{}, previewRequested chan<- struct{}, previewHits *atomic.Int32) *httptest.Server {
	t.Helper()

	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/video/playback"):
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("video"))
		case strings.HasSuffix(r.URL.Path, "/thumbnail"):
			previewHits.Add(1)
			if previewRequested != nil {
				previewRequested <- struct{}{}
			}
			if release != nil {
				<-release
			}
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpg.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	return srv
}

func setupDownloadTest(t *testing.T, srv *httptest.Server, prefetch bool) (*Manager, config.Config, immich.Asset) {
	t.Helper()

	oldDir := customTempVideoDir
	customTempVideoDir = t.TempDir()
	t.Cleanup(func() { customTempVideoDir = oldDir })

	cache.Initialize()

	cfg := config.Config{
		ImmichURL:            srv.URL,
		ImmichAPIKey:         "key",
		BackgroundBlur:       true,
		BackgroundBlurAmount: 10,
		Duration:             60,
	}
	cfg.Kiosk.PreFetch = prefetch

	asset := immich.New(context.Background(), cfg)
	asset.ID = "vid"
	asset.OriginalFileName = "vid.mp4"

	v := &Manager{}
	v.SetMaxAge(time.Hour)

	return v, cfg, asset
}

// TestDownloadVideo_NotDownloadedUntilCached checks that, with prefetch on, a
// video is only marked as downloaded once its view is cached, so it can't
// also be picked at random and play back to back.
func TestDownloadVideo_NotDownloadedUntilCached(t *testing.T) {
	release := make(chan struct{})
	previewRequested := make(chan struct{}, 1)
	var previewHits atomic.Int32

	srv := fakeImmich(t, release, previewRequested, &previewHits)
	v, cfg, asset := setupDownloadTest(t, srv, true)

	done := make(chan struct{})
	go func() {
		v.DownloadVideo(asset, cfg, testDeviceID, testRequestURL)
		close(done)
	}()

	select {
	case <-previewRequested:
	case <-time.After(5 * time.Second):
		t.Fatal("preview was never requested")
	}

	if v.IsDownloaded("vid") {
		t.Error("video marked as downloaded while its preview was still being processed")
	}
	if !v.IsDownloading("vid") {
		t.Error("video not in the download queue while its preview was being processed")
	}

	releasedAt := time.Now()
	close(release)

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("DownloadVideo did not finish")
	}

	v.mu.RLock()
	if len(v.Videos) != 1 {
		v.mu.RUnlock()
		t.Fatalf("got %d videos, want 1", len(v.Videos))
	}
	lastAccessed := v.Videos[0].LastAccessed
	v.mu.RUnlock()

	if lastAccessed.Before(releasedAt) {
		t.Error("LastAccessed was set before the preview finished processing")
	}
	if v.IsDownloading("vid") {
		t.Error("video still in the download queue after DownloadVideo returned")
	}

	cached, ok := cache.PopView[common.ViewData](&cfg, testDeviceID, testRequestURL)
	if !ok {
		t.Fatal("video view was not cached")
	}
	if len(cached.Assets) != 1 || cached.Assets[0].ImmichAsset.ID != "vid" {
		t.Errorf("cached view has wrong assets: %+v", cached.Assets)
	}
	if cached.Assets[0].ImageBlurData == "" {
		t.Error("cached view has no blurred image with background blur on")
	}
}

// TestDownloadVideo_NoPrefetchSkipsPreview checks that, with prefetch off, no
// preview is fetched or cached and the video is still marked as downloaded.
func TestDownloadVideo_NoPrefetchSkipsPreview(t *testing.T) {
	var previewHits atomic.Int32

	srv := fakeImmich(t, nil, nil, &previewHits)
	v, cfg, asset := setupDownloadTest(t, srv, false)

	v.DownloadVideo(asset, cfg, testDeviceID, testRequestURL)

	if !v.IsDownloaded("vid") {
		t.Error("video not marked as downloaded")
	}
	if n := previewHits.Load(); n != 0 {
		t.Errorf("preview requested %d times with prefetch off, want 0", n)
	}
	if _, ok := cache.PopView[common.ViewData](&cfg, testDeviceID, testRequestURL); ok {
		t.Error("video view was cached with prefetch off")
	}
}
