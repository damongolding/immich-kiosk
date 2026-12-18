package routes

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/damongolding/immich-kiosk/internal/video"
)

var (
	collageFramePattern = regexp.MustCompile(`frame--collage collage-(2-side-by-side|3-wide-top|3-tall-left|3-tall-right|3-columns|4-brick)\b`)
	collageSlotPattern  = regexp.MustCompile(`frame--layout-collage collage-slot-[a-d]\b`)
	moreInfoPattern     = regexp.MustCompile(`id="more-info" class="[^"]*more-info--collage collage-(2-side-by-side|3-wide-top|3-tall-left|3-tall-right|3-columns|4-brick)"`)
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
	want := map[string]int{"3-wide-top": 3, "4-brick": 4}[frame[1]]
	if want == 0 {
		t.Fatalf("arrangement = %q, want 3-wide-top or 4-brick for landscape images", frame[1])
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
	if frame == nil || !slices.Contains([]string{"3-tall-left", "3-tall-right"}, frame[1]) {
		t.Fatalf("arrangement = %v, want 3-tall-left or 3-tall-right; body starts: %.300s", frame, body)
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

// collageSlides requests n collage slides in a row, sending back the history
// the way the browser does, and returns each slide's tiles as asset IDs.
func collageSlides(t *testing.T, rt *routeTest, n int) [][]string {
	t.Helper()

	var history, slides [][]string
	for range n {
		form := url.Values{
			"client_width":  {"1600"},
			"client_height": {"900"},
			"layout":        {"collage"},
		}
		for i, tiles := range history {
			entry := strings.Join(tiles, ",")
			if i == len(history)-1 {
				entry = "*" + entry
			}
			form.Add("history", entry)
		}

		rec, err := rt.servePost(NewAsset(rt.cfg, rt.com), "/asset/new", form)
		if err != nil {
			t.Fatalf("NewAsset() error = %v", err)
		}

		entries := historyEntryPattern.FindAllStringSubmatch(rec.Body.String(), -1)
		if len(entries) == 0 {
			t.Fatalf("slide %d: no history entry rendered", len(slides))
		}
		tiles := strings.Split(entries[len(entries)-1][1], ",")
		history = append(history, tiles)

		ids := make([]string, len(tiles))
		for i, tile := range tiles {
			ids[i], _, _ = strings.Cut(tile, ":")
		}
		slides = append(slides, ids)
	}
	return slides
}

// TestNewAsset_CollagePortraitOnlyMakesPairsOrColumns checks portrait-only sources don't repeat tiles.
func TestNewAsset_CollagePortraitOnlyMakesPairsOrColumns(t *testing.T) {
	rt := newRouteTest(t)

	assets := make([]string, 12)
	for i := range assets {
		id := fmt.Sprintf("p-%02d", i)
		assets[i] = imageAssetJSON(id, 300, 400)
		rt.immich.Handle("GET /api/assets/"+id+"/thumbnail", respondPNG(t, 300, 400))
	}
	rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+strings.Join(assets, ",")+"]"))

	seen := map[string]bool{}
	for i, slide := range collageSlides(t, rt, 4) {
		if len(slide) != 2 && len(slide) != 3 {
			t.Errorf("slide %d has tiles %v, want a pair or columns", i, slide)
		}
		for _, id := range slide {
			if seen[id] {
				t.Errorf("slide %d repeats %s before all 12 assets were shown", i, id)
			}
			seen[id] = true
		}
	}

	if n := len(rt.immich.RequestsTo(http.MethodPost, "/api/search/random")); n > 4 {
		t.Errorf("random searches = %d for 4 slides, want at most 4", n)
	}
}

// TestNewAsset_CollagePortraitThenLandscape checks that a collage starting
// with a portrait still becomes a three-tile collage when its second tile is
// landscape.
func TestNewAsset_CollagePortraitThenLandscape(t *testing.T) {
	rt := newRouteTest(t)

	assets := []string{imageAssetJSON("p-1", 300, 400)}
	rt.immich.Handle("GET /api/assets/p-1/thumbnail", respondPNG(t, 300, 400))
	for i := range 5 {
		id := fmt.Sprintf("l-%d", i)
		assets = append(assets, imageAssetJSON(id, 400, 300))
		rt.immich.Handle("GET /api/assets/"+id+"/thumbnail", respondPNG(t, 400, 300))
	}
	rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+strings.Join(assets, ",")+"]"))

	slides := collageSlides(t, rt, 1)
	if got := fmt.Sprint(slides[0]); got != "[p-1 l-0 l-1]" {
		t.Errorf("tiles = %s, want [p-1 l-0 l-1]", got)
	}
}

// imageAssetWithChecksumJSON is imageAssetJSON with a file checksum, so
// tests can store the same file under two asset IDs.
func imageAssetWithChecksumJSON(id, checksum string, width, height int) string {
	return fmt.Sprintf(`{"id":%q,"checksum":%q,"type":"IMAGE","visibility":"timeline","originalMimeType":"image/jpeg",`+
		`"exifInfo":{"exifImageWidth":%d,"exifImageHeight":%d}}`, id, checksum, width, height)
}

// TestNewAsset_CollageSkipsSameFile checks that a file stored twice in Immich
// under different asset IDs is not shown twice on one slide.
func TestNewAsset_CollageSkipsSameFile(t *testing.T) {
	rt := newRouteTest(t)

	assets := []string{
		imageAssetWithChecksumJSON("p-1", "file-a", 300, 400),
		imageAssetWithChecksumJSON("p-1-copy", "file-a", 300, 400),
		imageAssetWithChecksumJSON("p-2", "file-b", 300, 400),
	}
	for _, id := range []string{"p-1", "p-1-copy", "p-2"} {
		rt.immich.Handle("GET /api/assets/"+id+"/thumbnail", respondPNG(t, 300, 400))
	}
	rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+strings.Join(assets, ",")+"]"))

	slides := collageSlides(t, rt, 1)
	if got := fmt.Sprint(slides[0]); got != "[p-1 p-2]" {
		t.Errorf("tiles = %s, want [p-1 p-2] without the copy of p-1", got)
	}
}

// TestNewAsset_CollageFallsBackToSingle checks that when a collage can't be
// filled with different assets, the slide shows the first asset on its own
// instead of a partial collage or a repeat.
func TestNewAsset_CollageFallsBackToSingle(t *testing.T) {
	rt := newRouteTest(t)

	assets := []string{imageAssetJSON("l-1", 400, 300), imageAssetJSON("l-2", 400, 300)}
	for _, id := range []string{"l-1", "l-2"} {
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

	if frame := collageFramePattern.FindString(body); frame != "" {
		t.Errorf("rendered a collage (%s) from 2 landscape assets, want the single layout", frame)
	}
	entry := historyEntryPattern.FindStringSubmatch(body)
	if entry == nil || entry[1] != "l-1:" {
		t.Errorf("history entry = %v, want only l-1", entry)
	}
	if n := strings.Count(body, `alt="Main image"`); n != 1 {
		t.Errorf("main images = %d, want 1", n)
	}
}

// extraTileSearches serves images of the given size, renders one slide in
// layout with videos on, and returns how many random searches asked for
// videos and how many didn't.
func extraTileSearches(t *testing.T, layout string, width, height int) (int, int) {
	t.Helper()

	rt := newRouteTest(t)
	VideoManager = &video.Manager{}
	rt.cfg.Videos.Show = true

	assets := make([]string, 8)
	for i := range assets {
		id := fmt.Sprintf("img-%d", i)
		assets[i] = imageAssetJSON(id, width, height)
		rt.immich.Handle("GET /api/assets/"+id+"/thumbnail", respondPNG(t, width, height))
	}
	rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+strings.Join(assets, ",")+"]"))

	form := url.Values{
		"client_width":  {"1600"},
		"client_height": {"900"},
		"layout":        {layout},
	}
	if _, err := rt.servePost(NewAsset(rt.cfg, rt.com), "/asset/new", form); err != nil {
		t.Fatalf("NewAsset() error = %v", err)
	}

	var withVideos, imageOnly int
	for _, req := range rt.immich.RequestsTo(http.MethodPost, "/api/search/random") {
		if strings.Contains(string(req.Body), `"VIDEO"`) {
			withVideos++
		} else {
			imageOnly++
		}
	}
	return withVideos, imageOnly
}

func TestNewAsset_ExtraTilesAreImageOnly(t *testing.T) {
	tests := []struct {
		layout        string
		width, height int
	}{
		{layout: "collage", width: 400, height: 300},
		{layout: "splitview", width: 300, height: 400},
	}

	for _, tt := range tests {
		t.Run(tt.layout, func(t *testing.T) {
			withVideos, imageOnly := extraTileSearches(t, tt.layout, tt.width, tt.height)
			if withVideos != 1 {
				t.Errorf("searches including videos = %d, want 1 (the first tile)", withVideos)
			}
			if imageOnly == 0 {
				t.Error("no image-only search for the extra tiles")
			}
		})
	}
}

// collageWithLayouts renders one slide and returns its arrangement ("" if none) and tile count.
func collageWithLayouts(t *testing.T, portraits, landscapes int, layouts ...string) (string, int) {
	t.Helper()

	rt := newRouteTest(t)
	var assets []string
	add := func(id string, width, height int) {
		assets = append(assets, imageAssetJSON(id, width, height))
		rt.immich.Handle("GET /api/assets/"+id+"/thumbnail", respondPNG(t, width, height))
	}
	for i := range portraits {
		add(fmt.Sprintf("p-%d", i), 300, 400)
	}
	for i := range landscapes {
		add(fmt.Sprintf("l-%d", i), 400, 300)
	}
	rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+strings.Join(assets, ",")+"]"))

	form := url.Values{
		"client_width":   {"1600"},
		"client_height":  {"900"},
		"layout":         {"collage"},
		"collage_layout": layouts,
	}
	rec, err := rt.servePost(NewAsset(rt.cfg, rt.com), "/asset/new", form)
	if err != nil {
		t.Fatalf("NewAsset() error = %v", err)
	}

	body := rec.Body.String()
	frame := collageFramePattern.FindStringSubmatch(body)
	if frame == nil {
		return "", 0
	}
	return frame[1], len(collageSlotPattern.FindAllString(body, -1))
}

func TestNewAsset_CollageLayoutsLimitArrangements(t *testing.T) {
	for range 5 {
		if got, tiles := collageWithLayouts(t, 0, 8, "4-brick"); got != "4-brick" || tiles != 4 {
			t.Fatalf("brick only: got %q with %d tiles, want brick with 4", got, tiles)
		}
	}
}

func TestNewAsset_CollageLayoutsNoneFitShowsSingle(t *testing.T) {
	if got, _ := collageWithLayouts(t, 0, 8, "2-side-by-side"); got != "" {
		t.Errorf("pair only with landscape images: got %q, want a single image", got)
	}
}

func TestNewAsset_CollageFallsBackToSmallerLayout(t *testing.T) {
	for range 8 {
		if got, tiles := collageWithLayouts(t, 0, 3, "3-wide-top", "4-brick"); got != "3-wide-top" || tiles != 3 {
			t.Fatalf("3 images with top and brick: got %q with %d tiles, want top with 3", got, tiles)
		}
	}
}

func TestNewAsset_CollageFirstTileFitsLayouts(t *testing.T) {
	if got, tiles := collageWithLayouts(t, 2, 6, "4-brick"); got != "4-brick" || tiles != 4 {
		t.Errorf("brick only with portraits first: got %q with %d tiles, want brick with 4", got, tiles)
	}
}

func TestNewAsset_CollageNoTileFitsShowsSingle(t *testing.T) {
	if got, _ := collageWithLayouts(t, 6, 0, "4-brick"); got != "" {
		t.Errorf("brick only with portrait images: got %q, want a single image", got)
	}
}

func TestNewAsset_CollageColumns(t *testing.T) {
	for range 5 {
		if got, tiles := collageWithLayouts(t, 8, 0, "3-columns"); got != "3-columns" || tiles != 3 {
			t.Fatalf("columns only with portraits: got %q with %d tiles, want 3-columns with 3", got, tiles)
		}
	}
}

func TestNewAsset_CollageSameSourceKeepsAlbum(t *testing.T) {
	rt := newRouteTest(t)

	albums := map[string]string{
		"aaaaaaaa-0000-0000-0000-000000000000": "a",
		"bbbbbbbb-0000-0000-0000-000000000000": "b",
	}
	items := map[string]string{}
	for albumID, prefix := range albums {
		assets := make([]string, 6)
		for i := range assets {
			id := fmt.Sprintf("%s-%d", prefix, i)
			assets[i] = imageAssetJSON(id, 400, 300)
			rt.immich.Handle("GET /api/assets/"+id+"/thumbnail", respondPNG(t, 400, 300))
		}
		items[albumID] = strings.Join(assets, ",")
	}

	rt.immich.Handle("POST /api/search/metadata", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Filter struct {
				AlbumIDs struct {
					Any []string `json:"any"`
				} `json:"albumIds"`
			} `json:"filter"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Filter.AlbumIDs.Any) != 1 {
			http.Error(w, "want one album", http.StatusBadRequest)
			return
		}
		album := items[body.Filter.AlbumIDs.Any[0]]
		respondJSON(http.StatusOK, `{"assets":{"items":[`+album+`],"nextPage":""}}`)(w, r)
	})

	rt.cfg.Albums = []string{"aaaaaaaa-0000-0000-0000-000000000000", "bbbbbbbb-0000-0000-0000-000000000000"}
	rt.cfg.CollageSource = "same"

	for i, slide := range collageSlides(t, rt, 4) {
		if len(slide) < 2 {
			t.Fatalf("slide %d has tiles %v, want a collage", i, slide)
		}
		album, _, _ := strings.Cut(slide[0], "-")
		for _, id := range slide[1:] {
			if !strings.HasPrefix(id, album+"-") {
				t.Errorf("slide %d has tiles %v, want all from album %q", i, slide, album)
				break
			}
		}
	}
}
