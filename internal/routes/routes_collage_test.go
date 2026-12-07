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

var historyEntryPattern = regexp.MustCompile(`value="\*([^"]+)"`)

// TestNewAsset_CollageSameSourceKeepsUser checks that with collage_source:
// same, every tile comes from the first tile's user, even when the URL lists
// several users for Kiosk to pick from at random.
func TestNewAsset_CollageSameSourceKeepsUser(t *testing.T) {
	rt := newRouteTest(t)
	rt.cfg.ImmichUsersAPIKeys = map[string]string{
		"default": "test-api-key",
		"alice":   "alice-key",
		"bob":     "bob-key",
	}

	libraries := map[string][]string{}
	for key, prefix := range map[string]string{"alice-key": "alice", "bob-key": "bob"} {
		assets := make([]string, 6)
		for i := range assets {
			id := fmt.Sprintf("%s-%d", prefix, i)
			assets[i] = imageAssetJSON(id, 400, 300)
			rt.immich.Handle("GET /api/assets/"+id+"/thumbnail", respondPNG(t, 400, 300))
		}
		libraries[key] = assets
	}
	rt.immich.Handle("POST /api/search/random", func(w http.ResponseWriter, r *http.Request) {
		assets, ok := libraries[r.Header.Get("x-api-key")]
		if !ok {
			t.Errorf("random search with unexpected API key %q", r.Header.Get("x-api-key"))
			assets = nil
		}
		respondJSON(http.StatusOK, "["+strings.Join(assets, ",")+"]")(w, r)
	})

	form := url.Values{
		"client_width":   {"1600"},
		"client_height":  {"900"},
		"layout":         {"collage"},
		"collage_source": {"same"},
		"user":           {"alice", "bob"},
	}

	rec, err := rt.servePost(NewAsset(rt.cfg, rt.com), "/asset/new", form)
	if err != nil {
		t.Fatalf("NewAsset() error = %v", err)
	}
	body := rec.Body.String()

	entry := historyEntryPattern.FindStringSubmatch(body)
	if entry == nil {
		t.Fatalf("no history entry rendered; body starts: %.300s", body)
	}
	tiles := strings.Split(entry[1], ",")
	if len(tiles) < 3 {
		t.Fatalf("collage has %d tiles (%v), want at least 3", len(tiles), tiles)
	}

	_, firstUser, _ := strings.Cut(tiles[0], ":")
	if firstUser == "" {
		t.Fatalf("first tile %q has no user", tiles[0])
	}
	for _, tile := range tiles {
		id, user, _ := strings.Cut(tile, ":")
		if user != firstUser || !strings.HasPrefix(id, firstUser+"-") {
			t.Errorf("tile %q is not from %s's library", tile, firstUser)
		}
	}

	for _, req := range rt.immich.RequestsTo(http.MethodPost, "/api/search/random") {
		if got := req.Header.Get("x-api-key"); got != firstUser+"-key" {
			t.Errorf("random search used API key %q, want only %q", got, firstUser+"-key")
		}
	}
}

// TestNewAsset_CollagePortraitOnlyFallsBackToPair checks that a source with
// no landscape images still gets a collage: two portraits side by side.
func TestNewAsset_CollagePortraitOnlyFallsBackToPair(t *testing.T) {
	rt := newRouteTest(t)

	ids := []string{"p-1", "p-2", "p-3", "p-4", "p-5", "p-6"}
	assets := make([]string, len(ids))
	for i, id := range ids {
		assets[i] = imageAssetJSON(id, 300, 400)
		rt.immich.Handle("GET /api/assets/"+id+"/thumbnail", respondPNG(t, 300, 400))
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
	if frame == nil || frame[1] != "pair" {
		t.Fatalf("arrangement = %v, want pair; body starts: %.300s", frame, body)
	}
	if tiles := len(collageSlotPattern.FindAllString(body, -1)); tiles != 2 {
		t.Errorf("pair collage has %d tiles, want 2", tiles)
	}

	entry := historyEntryPattern.FindStringSubmatch(body)
	if entry == nil {
		t.Fatalf("no history entry rendered")
	}
	if tiles := strings.Split(entry[1], ","); len(tiles) != 2 || tiles[0] == tiles[1] {
		t.Errorf("history tiles = %v, want two different assets", tiles)
	}
}
