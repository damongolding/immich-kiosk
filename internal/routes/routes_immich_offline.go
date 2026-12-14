package routes

import (
	"context"
	"net/http"
	"sync"
	"time"

	"charm.land/log/v2"
	"github.com/labstack/echo/v5"

	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/immich"
	"github.com/damongolding/immich-kiosk/internal/kiosk"
)

const immichPingTimeout = 5 * time.Second

// immichOffline holds, per Immich URL, when asset requests first found
// Immich offline. The entry is removed when Immich answers again.
var immichOffline = struct {
	mu    sync.Mutex
	since map[string]time.Time
}{since: make(map[string]time.Time)}

// timeNow is replaced in tests.
var timeNow = time.Now

func markImmichOnline(immichURL string) {
	immichOffline.mu.Lock()
	defer immichOffline.mu.Unlock()

	delete(immichOffline.since, immichURL)
}

// markImmichOffline returns when the current outage of immichURL started.
func markImmichOffline(immichURL string) time.Time {
	immichOffline.mu.Lock()
	defer immichOffline.mu.Unlock()

	since, ok := immichOffline.since[immichURL]
	if !ok {
		since = timeNow()
		immichOffline.since[immichURL] = since
	}
	return since
}

// withinGracePeriod reports whether an outage that started at since is still
// inside gracePeriod minutes.
func withinGracePeriod(gracePeriod int, since time.Time) bool {
	switch {
	case gracePeriod == kiosk.ImmichOfflineGracePeriodForever:
		return true
	case gracePeriod <= 0:
		return false
	}
	return timeNow().Sub(since) < time.Duration(gracePeriod)*time.Minute
}

// RenderAssetError keeps the asset on screen while Immich is offline, for up
// to immich_offline_grace_period: it answers 503 with no body, which htmx does
// not swap, and the frontend shows the offline icon. Errors from an Immich
// that is online, a request with no asset on screen and an outage longer
// than the grace period render the error page.
func RenderAssetError(c *echo.Context, requestConfig config.Config, err error, message string) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), immichPingTimeout)
	defer cancel()

	if immich.IsOnline(ctx, requestConfig.ImmichURL) {
		markImmichOnline(requestConfig.ImmichURL)
		return RenderError(c, err, message, requestConfig.Duration)
	}

	since := markImmichOffline(requestConfig.ImmichURL)
	if assetOnScreen(requestConfig) && withinGracePeriod(requestConfig.Kiosk.ImmichOfflineGracePeriod, since) {
		log.Error("Immich is offline, keeping current asset", "offline_since", since, "err", err)
		return c.NoContent(http.StatusServiceUnavailable)
	}

	return RenderError(c, err, message, requestConfig.Duration)
}

// assetOnScreen reports whether the client shows an asset. History stays
// after an error page or a message replaces the asset, so it alone is not
// enough.
func assetOnScreen(requestConfig config.Config) bool {
	return len(requestConfig.History) > 0 && !requestConfig.ClientData.MessageShown
}
