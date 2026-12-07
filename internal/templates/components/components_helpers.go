package components

import (
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"strings"

	"github.com/damongolding/immich-kiosk/internal/common"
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

// Collage arrangements. Each is a CSS grid template; the slots it uses are
// named a, b, c and d, with a being the largest or tallest.
const (
	CollagePair  = "pair"  // a | b
	CollageTop   = "top"   // a across the top, b and c below
	CollageLeft  = "left"  // a down the left, b over c on the right
	CollageRight = "right" // a down the right, b over c on the left
	CollageBrick = "brick" // narrow a and wide b, over wide c and narrow d
)

// collageTallArrangements are the 3-asset arrangements with a tall slot a.
var collageTallArrangements = []string{CollageLeft, CollageRight}

// collageSlotNames lists the slot names in the order they are handed out.
var collageSlotNames = []string{"a", "b", "c", "d"}

func CreateDataTag(tags []immich.Tag) string {
	clean := make([]string, 0, len(tags))

	for _, tag := range tags {
		clean = append(clean, utils.SanitizeClassName(tag.Value))
	}

	return strings.Join(clean, " ")
}

// CollageArrangement returns the arrangement for assets and the slot each
// asset occupies, indexed like assets. The result depends only on the
// assets' IDs and orientations, so the same assets always get the same
// arrangement.
//
//   - 2 assets: pair.
//   - 3 assets with a portrait: left or right, with the first portrait
//     asset in the tall slot a.
//   - 3 assets, none portrait: top.
//   - 4 or more assets: brick, using the first 4.
func CollageArrangement(assets []common.ViewImageData) (string, []string) {
	switch {
	case len(assets) >= 4:
		return CollageBrick, slices.Clone(collageSlotNames[:4])

	case len(assets) == 3:
		portrait := slices.IndexFunc(assets, func(a common.ViewImageData) bool {
			return a.ImmichAsset.IsPortrait
		})
		if portrait < 0 {
			return CollageTop, slices.Clone(collageSlotNames[:3])
		}

		slots := make([]string, 3)
		slots[portrait] = "a"
		next := 1
		for i := range slots {
			if i != portrait {
				slots[i] = collageSlotNames[next]
				next++
			}
		}

		pick := collageAssetsHash(assets) % uint32(len(collageTallArrangements))
		return collageTallArrangements[pick], slots

	default:
		return CollagePair, slices.Clone(collageSlotNames[:len(assets)])
	}
}

// collageAssetsHash returns the first 4 bytes of the SHA-256 of the assets' IDs.
func collageAssetsHash(assets []common.ViewImageData) uint32 {
	h := sha256.New()
	for _, a := range assets {
		h.Write([]byte(a.ImmichAsset.ID))
	}
	return binary.BigEndian.Uint32(h.Sum(nil)[:4])
}

// collageEndSlots lists, per arrangement, the slots that sit on the right of
// a row of two tiles, for landscape and portrait screens.
var collageEndSlots = map[string]struct{ landscape, portrait []string }{
	CollagePair:  {landscape: []string{"b"}},
	CollageTop:   {landscape: []string{"c"}, portrait: []string{"b", "c"}},
	CollageLeft:  {landscape: []string{"b", "c"}, portrait: []string{"c"}},
	CollageRight: {landscape: []string{"a"}, portrait: []string{"c"}},
	CollageBrick: {landscape: []string{"b", "d"}, portrait: []string{"c", "d"}},
}

// CollageSlotIsEnd reports whether slot sits on the right of a row of two
// tiles in arrangement, on landscape and on portrait screens.
func CollageSlotIsEnd(arrangement, slot string) (bool, bool) {
	end := collageEndSlots[arrangement]
	return slices.Contains(end.landscape, slot), slices.Contains(end.portrait, slot)
}

// collageUnderWeatherSlots lists, per arrangement, the slots whose bottom
// right corner sits under the weather on landscape screens.
var collageUnderWeatherSlots = map[string][]string{
	CollageLeft:  {"b"},
	CollageBrick: {"b"},
}

// CollageSlotIsUnderWeather reports whether slot sits under the weather in
// arrangement on landscape screens.
func CollageSlotIsUnderWeather(arrangement, slot string) bool {
	return slices.Contains(collageUnderWeatherSlots[arrangement], slot)
}
