package routes

import (
	"net/http"

	"github.com/damongolding/immich-kiosk/internal/imagestore"
	"github.com/labstack/echo/v5"
)

// FrameImage serves the imagestore image for the token path parameter,
// or 404 if the token is unknown or expired.
func FrameImage(c *echo.Context) error {
	data, mimeType, ok := imagestore.Get(c.Param("token"))
	if !ok {
		return echo.NewHTTPError(http.StatusNotFound, "Image not found")
	}

	c.Response().Header().Set("Cache-Control", imagestore.CacheControl)

	return c.Blob(http.StatusOK, mimeType, data)
}
