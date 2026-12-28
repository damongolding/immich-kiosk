package routes

import (
	"net/http"
	"slices"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/damongolding/immich-kiosk/internal/cache"
	"github.com/damongolding/immich-kiosk/internal/immich"
)

func TestHistoryAssetIDs(t *testing.T) {
	tests := []struct {
		name    string
		history []string
		want    []string
	}{
		{name: "none"},
		{name: "empty values", history: []string{"", ",", "*", ":user"}},
		{name: "repeated", history: []string{"a", "b"}, want: []string{"a", "b"}},
		{name: "comma-separated", history: []string{"a, b,c"}, want: []string{"a", "b", "c"}},
		{name: "kiosk entries", history: []string{"a:", "*b:user1,c:user2"}, want: []string{"a", "b", "c"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := historyAssetIDs(tt.history); !slices.Equal(got, tt.want) {
				t.Errorf("historyAssetIDs(%q) = %q, want %q", tt.history, got, tt.want)
			}
		})
	}
}

func TestImageEndpoints_History(t *testing.T) {
	tests := []struct {
		name              string
		query             string
		blacklist         []string
		disableURLQueries bool
		want              string
	}{
		{name: "no history", want: "img-1"},
		{name: "skips seen", query: "?history=img-1", want: "img-2"},
		{name: "skips repeated", query: "?history=img-1&history=img-2", want: "img-3"},
		{name: "skips comma-separated", query: "?history=img-1,img-2", want: "img-3"},
		{name: "keeps blacklist", query: "?history=img-1", blacklist: []string{"img-2"}, want: "img-3"},
		{name: "works with url queries disabled", query: "?history=img-1", disableURLQueries: true, want: "img-2"},
		{name: "all seen repeats", query: "?history=img-1,img-2,img-3", want: "img-1"},
		{name: "all seen still keeps blacklist", query: "?history=img-1,img-2,img-3", blacklist: []string{"img-1"}, want: "img-2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt := newRouteTest(t)
			// Spare capacity would let an append write into the shared base config.
			rt.cfg.Blacklist = append(make([]string, 0, 10), tt.blacklist...)
			rt.cfg.Kiosk.DisableURLQueries = tt.disableURLQueries

			rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+
				imageAssetJSON("img-1", 4, 3)+","+imageAssetJSON("img-2", 4, 3)+","+imageAssetJSON("img-3", 4, 3)+"]"))
			rt.immich.Handle("GET /api/assets/{id}/thumbnail", respondPNG(t, 4, 3))

			image, err := rt.serve(Image(rt.cfg, rt.com), "/image"+tt.query)
			if err != nil {
				t.Fatalf("Image() error = %v", err)
			}
			if got := image.Header().Get("X-Immich-Asset-ID"); got != tt.want {
				t.Errorf("/image asset = %q, want %q", got, tt.want)
			}

			// Assets are cached per request ID, which the harness doesn't vary.
			cache.Flush()

			data, err := rt.serve(ImageData(rt.cfg, rt.com), "/image/data"+tt.query)
			if err != nil {
				t.Fatalf("ImageData() error = %v", err)
			}
			if got := decodeImageData(t, data.Body.Bytes()).ID; got != tt.want {
				t.Errorf("/image/data asset = %q, want %q", got, tt.want)
			}

			if spare := rt.cfg.Blacklist[:cap(rt.cfg.Blacklist)]; slices.Contains(spare[len(tt.blacklist):], "img-1") {
				t.Error("history was written to the base config's blacklist")
			}
		})
	}
}

// TestImage_HistoryStillErrorsWithNoAssets checks that the retry without
// history does not hide a source with nothing to show.
func TestImage_HistoryStillErrorsWithNoAssets(t *testing.T) {
	rt := newRouteTest(t)
	rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "[]"))

	for _, h := range []echo.HandlerFunc{Image(rt.cfg, rt.com), ImageData(rt.cfg, rt.com)} {
		if _, err := rt.serve(h, "/image?history=img-1"); err == nil {
			t.Error("error = nil, want an error with no assets")
		}
	}
}

// TestImage_HistoryLimitsSearchesWhenAllSeen checks that a fully seen source
// falls back without using every retry.
func TestImage_HistoryLimitsSearchesWhenAllSeen(t *testing.T) {
	rt := newRouteTest(t)
	rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+imageAssetJSON("img-1", 4, 3)+"]"))
	rt.immich.Handle("GET /api/assets/img-1/thumbnail", respondPNG(t, 4, 3))

	rec, err := rt.serve(Image(rt.cfg, rt.com), "/image?history=img-1")
	if err != nil {
		t.Fatalf("Image() error = %v", err)
	}
	if got := rec.Header().Get("X-Immich-Asset-ID"); got != "img-1" {
		t.Errorf("asset = %q, want img-1", got)
	}

	// The unseen attempts, then one search for the fallback.
	want := maxUnseenAssetRetries*immich.MaxRetries + 1
	if got := len(rt.immich.RequestsTo(http.MethodPost, "/api/search/random")); got != want {
		t.Errorf("random search requests = %d, want %d", got, want)
	}
}

// TestImage_HistoryKeptWhenPreviewFails checks that failing to download an
// unseen image is an error, rather than a repeat of a seen one.
func TestImage_HistoryKeptWhenPreviewFails(t *testing.T) {
	rt := newRouteTest(t)
	rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+
		imageAssetJSON("img-1", 4, 3)+","+imageAssetJSON("img-2", 4, 3)+"]"))
	rt.immich.Handle("GET /api/assets/img-1/thumbnail", respondPNG(t, 4, 3))
	rt.immich.Handle("GET /api/assets/img-2/thumbnail", respondJSON(http.StatusNotFound, "{}"))

	rec, err := rt.serve(Image(rt.cfg, rt.com), "/image?history=img-1")
	if err == nil {
		t.Errorf("error = nil, want the preview error; served asset %q", rec.Header().Get("X-Immich-Asset-ID"))
	}
}
