package routes

import (
	"context"
	"net/http"
	"time"

	"charm.land/log/v2"
	"github.com/labstack/echo/v5"

	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/immich"
	"github.com/damongolding/immich-kiosk/internal/kiosk"
)

const immichPingTimeout = 5 * time.Second

// timeNow is replaced in tests.
var timeNow = time.Now

func markImmichOnline(immichURL string) {
	if since, ok := immich.MarkOnline(immichURL); ok {
		log.Warn("Immich is back online", "offline_for", timeNow().Sub(since).Round(time.Second))
	}
}

func withinGracePeriod(gracePeriod int, since, now time.Time) bool {
	switch {
	case gracePeriod == kiosk.ImmichOfflineGracePeriodForever:
		return true
	case gracePeriod <= 0:
		return false
	}
	return now.Sub(since) < time.Duration(gracePeriod)*time.Minute
}

// renderAssetError keeps the asset on screen while Immich is offline, up to the grace period.
func renderAssetError(c *echo.Context, requestConfig config.Config, err error, message string) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), immichPingTimeout)
	defer cancel()

	if immich.IsOnline(ctx, requestConfig.ImmichURL) {
		markImmichOnline(requestConfig.ImmichURL)
		return RenderError(c, err, message, requestConfig.Duration)
	}

	now := timeNow()
	since := immich.ReportOffline(requestConfig.ImmichURL, now, err)

	if assetOnScreen(requestConfig) && withinGracePeriod(requestConfig.Kiosk.ImmichOfflineGracePeriod, since, now) {
		return c.NoContent(http.StatusServiceUnavailable)
	}

	log.Debug(message, "err", err)
	return renderErrorPage(c, err, message, requestConfig.Duration)
}

// assetOnScreen reports whether the client shows an asset rather than an error page or message.
func assetOnScreen(requestConfig config.Config) bool {
	return len(requestConfig.History) > 0 && !requestConfig.ClientData.MessageShown
}
