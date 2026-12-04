package routes

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	collageFramePattern = regexp.MustCompile(`frame--collage collage-(pair|top|left|right|brick)\b`)
	collageSlotPattern  = regexp.MustCompile(`frame--layout-collage collage-slot-[a-d]\b`)
	moreInfoPattern     = regexp.MustCompile(`id="more-info" class="[^"]*more-info--collage collage-(pair|top|left|right|brick)"`)
	moreInfoSlotPattern = regexp.MustCompile(`more-info--image-[a-z]+ collage-slot-([a-d])\b`)
)

func TestNewAsset_CollageRendersThreeOrFourImages(t *testing.T) {
	rt := newRouteTest(t)

	ids := []string{"col-1", "col-2", "col-3", "col-4", "col-5", "col-6"}
	assets := make([]string, len(ids))
	for i, id := range ids {
		assets[i] = imageAssetJSON(id, 400, 300)
		rt.immich.Handle("GET /api/assets/"+id+"/thumbnail", respondPNG(t, 400, 300))
	}
	rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+strings.Join(assets, ",")+"]"))

	form := url.Values{
		"client_width":  {"1600"},
		"client_height": {"900"},
		"layout":        {"collage"},
	}

	rec, err := rt.servePost(NewAsset(rt.cfg, rt.com), "/asset/new", form)
	if err != nil {
		t.Fatalf("NewAsset() error = %v", err)
	}
	body := rec.Body.String()

	frame := collageFramePattern.FindStringSubmatch(body)
	if frame == nil {
		t.Fatalf("no collage frame rendered; body starts: %.300s", body)
	}

	tiles := len(collageSlotPattern.FindAllString(body, -1))
	want := map[string]int{"top": 3, "brick": 4}[frame[1]]
	if want == 0 {
		t.Fatalf("arrangement = %q, want top or brick for landscape images", frame[1])
	}
	if tiles != want {
		t.Errorf("%s collage has %d tiles, want %d", frame[1], tiles, want)
	}
}

func TestPreviousAsset_CollagePortraitTakesTallSlot(t *testing.T) {
	rt := newRouteTest(t)

	for id, size := range map[string][2]int{"p-1": {300, 400}, "l-1": {400, 300}, "l-2": {400, 300}} {
		rt.immich.Handle("GET /api/assets/"+id, respondJSON(http.StatusOK, imageAssetJSON(id, size[0], size[1])))
		rt.immich.Handle("GET /api/assets/"+id+"/thumbnail", respondPNG(t, size[0], size[1]))
	}

	form := url.Values{
		"client_width":  {"1600"},
		"client_height": {"900"},
		"layout":        {"collage"},
		"history":       {"l-1:,p-1:,l-2:", "x:"},
	}

	rec, err := rt.servePost(PreviousHistoryAsset(rt.cfg, rt.com), "/asset/previous", form)
	if err != nil {
		t.Fatalf("PreviousHistoryAsset() error = %v", err)
	}
	body := rec.Body.String()

	frame := collageFramePattern.FindStringSubmatch(body)
	if frame == nil || !slices.Contains([]string{"left", "right"}, frame[1]) {
		t.Fatalf("arrangement = %v, want left or right; body starts: %.300s", frame, body)
	}

	slots := collageSlotPattern.FindAllString(body, -1)
	if got := fmt.Sprint(slots); got != "[frame--layout-collage collage-slot-b frame--layout-collage collage-slot-a frame--layout-collage collage-slot-c]" {
		t.Errorf("slots = %s, want the portrait (second) asset in slot a", got)
	}
}

// TestPreviousAsset_CollageMoreInfoMatchesTiles checks that the info overlay
// uses the same arrangement and slots as the frame, so each panel sits over
// the image it describes.
func TestPreviousAsset_CollageMoreInfoMatchesTiles(t *testing.T) {
	rt := newRouteTest(t)

	for id, size := range map[string][2]int{"p-1": {300, 400}, "l-1": {400, 300}, "l-2": {400, 300}} {
		rt.immich.Handle("GET /api/assets/"+id, respondJSON(http.StatusOK, imageAssetJSON(id, size[0], size[1])))
		rt.immich.Handle("GET /api/assets/"+id+"/thumbnail", respondPNG(t, size[0], size[1]))
	}

	form := url.Values{
		"client_width":      {"1600"},
		"client_height":     {"900"},
		"layout":            {"collage"},
		"more_info_display": {"true"},
		"history":           {"l-1:,p-1:,l-2:", "x:"},
	}

	rec, err := rt.servePost(PreviousHistoryAsset(rt.cfg, rt.com), "/asset/previous", form)
	if err != nil {
		t.Fatalf("PreviousHistoryAsset() error = %v", err)
	}
	body := rec.Body.String()

	frame := collageFramePattern.FindStringSubmatch(body)
	overlay := moreInfoPattern.FindStringSubmatch(body)
	if frame == nil || overlay == nil {
		t.Fatalf("frame arrangement = %v, overlay arrangement = %v; want both", frame, overlay)
	}
	if frame[1] != overlay[1] {
		t.Errorf("overlay arrangement = %q, frame arrangement = %q", overlay[1], frame[1])
	}

	var panels []string
	for _, m := range moreInfoSlotPattern.FindAllStringSubmatch(body, -1) {
		panels = append(panels, m[1])
	}
	if got := fmt.Sprint(panels); got != "[b a c]" {
		t.Errorf("overlay panel slots = %s, want [b a c] to match the tiles", got)
	}
}
