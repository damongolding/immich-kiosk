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
	CollageSideBySide = kiosk.CollageLayoutSideBySide // a | b
	CollageWideTop    = kiosk.CollageLayoutWideTop    // a across the top, b and c below
	CollageTallLeft   = kiosk.CollageLayoutTallLeft   // a down the left, b over c on the right
	CollageTallRight  = kiosk.CollageLayoutTallRight  // a down the right, b over c on the left
	CollageBrick      = kiosk.CollageLayoutBrick      // narrow a and wide b, over wide c and narrow d
	CollageColumns    = kiosk.CollageLayoutColumns    // a | b | c
)

// collageLayout is an arrangement and the orientation of each tile, in slot order.
type collageLayout struct {
	name  string
	tiles []immich.ImageOrientation
}

const (
	portrait  = immich.PortraitOrientation
	landscape = immich.LandscapeOrientation
)

var collageLayouts = []collageLayout{
	{CollageSideBySide, []immich.ImageOrientation{portrait, portrait}},
	{CollageWideTop, []immich.ImageOrientation{landscape, landscape, landscape}},
	{CollageTallLeft, []immich.ImageOrientation{portrait, landscape, landscape}},
	{CollageTallRight, []immich.ImageOrientation{portrait, landscape, landscape}},
	{CollageBrick, []immich.ImageOrientation{landscape, landscape, landscape, landscape}},
	{CollageColumns, []immich.ImageOrientation{portrait, portrait, portrait}},
}

// collageSlotNames lists the slot names in the order they are handed out.
var collageSlotNames = []string{"a", "b", "c", "d"}

func CreateDataTag(tags []immich.Tag) string {
	clean := make([]string, 0, len(tags))

	for _, tag := range tags {
		clean = append(clean, utils.SanitizeClassName(tag.Value))
	}

	return strings.Join(clean, " ")
}

// allowedCollageLayouts returns the layouts named in allowed, or all if empty.
func allowedCollageLayouts(allowed []string) []collageLayout {
	if len(allowed) == 0 {
		return collageLayouts
	}
	return slices.DeleteFunc(slices.Clone(collageLayouts), func(l collageLayout) bool {
		return !slices.Contains(allowed, l.name)
	})
}

// CollageTilePatterns returns the distinct tile orientations of the allowed layouts.
func CollageTilePatterns(allowed []string) [][]immich.ImageOrientation {
	var patterns [][]immich.ImageOrientation
	for _, l := range allowedCollageLayouts(allowed) {
		if !slices.ContainsFunc(patterns, func(p []immich.ImageOrientation) bool { return slices.Equal(p, l.tiles) }) {
			patterns = append(patterns, l.tiles)
		}
	}
	return patterns
}

// CollageOrientation is the tile orientation an asset fills.
func CollageOrientation(asset immich.Asset) immich.ImageOrientation {
	if asset.IsPortrait {
		return portrait
	}
	return landscape
}

// CollageArrangement returns the allowed layout that best fits assets, and
// each asset's slot. The same assets always get the same result.
func CollageArrangement(assets []common.ViewImageData, allowed []string) (string, []string) {
	assets = assets[:min(len(assets), len(collageSlotNames))]

	candidates := slices.DeleteFunc(slices.Clone(allowedCollageLayouts(allowed)), func(l collageLayout) bool {
		return len(l.tiles) != len(assets)
	})
	if len(candidates) == 0 {
		candidates = slices.DeleteFunc(slices.Clone(collageLayouts), func(l collageLayout) bool {
			return len(l.tiles) != len(assets)
		})
	}
	if len(candidates) == 0 {
		return CollageSideBySide, slices.Clone(collageSlotNames[:len(assets)])
	}

	var best []collageLayout
	var bestSlots [][]string
	bestScore := -1
	for _, l := range candidates {
		slots, score := collageSlots(assets, l.tiles)
		switch {
		case score > bestScore:
			best, bestSlots, bestScore = []collageLayout{l}, [][]string{slots}, score
		case score == bestScore:
			best, bestSlots = append(best, l), append(bestSlots, slots)
		}
	}

	pick := collageAssetsHash(assets) % uint32(len(best))
	return best[pick].name, bestSlots[pick]
}

// collageSlots returns each asset's slot and how many tiles fit their orientation.
func collageSlots(assets []common.ViewImageData, tiles []immich.ImageOrientation) ([]string, int) {
	inOrder := 0
	for i, want := range tiles {
		if CollageOrientation(assets[i].ImmichAsset) == want {
			inOrder++
		}
	}

	slots, score := collageMatchedSlots(assets, tiles)
	if score > inOrder {
		return slots, score
	}
	return slices.Clone(collageSlotNames[:len(assets)]), inOrder
}

// collageMatchedSlots gives each tile the first unused asset of its orientation.
func collageMatchedSlots(assets []common.ViewImageData, tiles []immich.ImageOrientation) ([]string, int) {
	slots := make([]string, len(assets))
	var unfilled []int
	score := 0

	for tile, want := range tiles {
		i := -1
		for j, a := range assets {
			if slots[j] == "" && CollageOrientation(a.ImmichAsset) == want {
				i = j
				break
			}
		}
		if i < 0 {
			unfilled = append(unfilled, tile)
			continue
		}
		slots[i] = collageSlotNames[tile]
		score++
	}

	for _, tile := range unfilled {
		i := slices.Index(slots, "")
		slots[i] = collageSlotNames[tile]
	}

	return slots, score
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
	CollageSideBySide: {landscape: []string{"b"}},
	CollageWideTop:    {landscape: []string{"c"}, portrait: []string{"b", "c"}},
	CollageTallLeft:   {landscape: []string{"b", "c"}, portrait: []string{"c"}},
	CollageTallRight:  {landscape: []string{"a"}, portrait: []string{"c"}},
	CollageBrick:      {landscape: []string{"b", "d"}, portrait: []string{"c", "d"}},
	CollageColumns:    {landscape: []string{"c"}, portrait: []string{"b"}},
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
	CollageTallLeft: {"b"},
	CollageBrick:    {"b"},
}

// CollageSlotIsUnderWeather reports whether slot sits under the weather in
// arrangement on landscape screens.
func CollageSlotIsUnderWeather(arrangement, slot string) bool {
	return slices.Contains(collageUnderWeatherSlots[arrangement], slot)
}

// SlideRandom returns the CSS class of a random slide direction if the transition is "slide-random".
func SlideRandom(transition string) (string, bool) {
	if !strings.EqualFold(transition, "slide-random") {
		return "", false
	}

	return utils.RandomItem([]string{"transition-slide-left", "transition-slide-right", "transition-slide-up", "transition-slide-down"}), true
}

// PushRandom returns the CSS class of a random push direction if the transition is "push-random".
func PushRandom(transition string) (string, bool) {
	if !strings.EqualFold(transition, "push-random") {
		return "", false
	}

	return utils.RandomItem([]string{"transition-push-left", "transition-push-right", "transition-push-up", "transition-push-down"}), true
}
