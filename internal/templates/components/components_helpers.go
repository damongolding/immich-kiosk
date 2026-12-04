package components

import (
	"strings"

	"github.com/a-h/templ"
	"github.com/damongolding/immich-kiosk/internal/imagestore"
	"github.com/damongolding/immich-kiosk/internal/immich"
	"github.com/damongolding/immich-kiosk/internal/utils"
)

// ImageSrc returns the <img> src for imageData. A base64 data URI is
// published to the imagestore and replaced with its URL; any other value is
// returned as-is.
func ImageSrc(imageData string) templ.SafeURL {
	return templ.SafeURL(imagestore.Publish(imageData))
}

func CreateDataTag(tags []immich.Tag) string {
	clean := make([]string, 0, len(tags))

	for _, tag := range tags {
		clean = append(clean, utils.SanitizeClassName(tag.Value))
	}

	return strings.Join(clean, " ")
}
