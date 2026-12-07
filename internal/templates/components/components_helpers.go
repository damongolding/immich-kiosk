package components

import (
	"strings"

	"github.com/damongolding/immich-kiosk/internal/imagestore"
	"github.com/damongolding/immich-kiosk/internal/immich"
	"github.com/damongolding/immich-kiosk/internal/kiosk"
	"github.com/damongolding/immich-kiosk/internal/utils"
)

// ImageSrc returns the <img> src for imageData. With inline delivery it is
// returned as-is. Otherwise a base64 data URI is published to the imagestore
// and replaced with its URL; any other value is returned as-is.
func ImageSrc(delivery, imageData string) string {
	if delivery == kiosk.ImageDeliveryInline {
		return imageData
	}
	return imagestore.Publish(imageData)
}

func CreateDataTag(tags []immich.Tag) string {
	clean := make([]string, 0, len(tags))

	for _, tag := range tags {
		clean = append(clean, utils.SanitizeClassName(tag.Value))
	}

	return strings.Join(clean, " ")
}
