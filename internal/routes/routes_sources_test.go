package routes

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/damongolding/immich-kiosk/internal/i18n"
)

const testAlbumID = "11111111-2222-3333-4444-555555555555"

func noSourceAssetsMessage() string {
	return i18n.T()("error_message_no_source_assets")
}

// emptySourceTest serves an empty album and a library holding library-1.
func emptySourceTest(t *testing.T) *routeTest {
	t.Helper()

	rt := newRouteTest(t)
	rt.immich.Handle("POST /api/search/metadata", respondJSON(http.StatusOK, `{"assets":{"items":[],"nextPage":"","total":0}}`))
	rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+imageAssetJSON("library-1", 400, 300)+"]"))
	rt.immich.Handle("GET /api/assets/library-1/thumbnail", respondPNG(t, 400, 300))
	return rt
}

func TestNewAsset_EmptySourcesShowError(t *testing.T) {
	tests := []struct {
		name string
		form url.Values
	}{
		{name: "empty album", form: url.Values{"album": {testAlbumID}}},
		{name: "empty album and no memories", form: url.Values{"album": {testAlbumID}, "memories": {"true"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt := emptySourceTest(t)

			rec, err := rt.servePost(NewAsset(rt.cfg, rt.com), "/asset/new", tt.form)
			if err != nil {
				t.Fatalf("NewAsset() error = %v", err)
			}

			if msg := noSourceAssetsMessage(); msg != "No assets found in the configured sources" {
				t.Fatalf("message = %q, want the English translation", msg)
			}
			if body := rec.Body.String(); !strings.Contains(body, noSourceAssetsMessage()) {
				t.Errorf("body does not show %q; starts: %.300s", noSourceAssetsMessage(), body)
			}
			if n := len(rt.immich.RequestsTo(http.MethodPost, "/api/search/random")); n != 0 {
				t.Errorf("random library searches = %d, want 0", n)
			}
		})
	}
}

func TestNewAsset_NoSourcesShowLibrary(t *testing.T) {
	rt := emptySourceTest(t)

	rec, err := rt.servePost(NewAsset(rt.cfg, rt.com), "/asset/new", url.Values{"album": {"none"}})
	if err != nil {
		t.Fatalf("NewAsset() error = %v", err)
	}

	if src := mainImageSrc(t, rec.Body.String()); src == "" {
		t.Error("no main image rendered")
	}
	if n := len(rt.immich.RequestsTo(http.MethodPost, "/api/search/random")); n != 1 {
		t.Errorf("random library searches = %d, want 1", n)
	}
}

func TestNewAsset_EmptySourcesStillShowMemories(t *testing.T) {
	rt := emptySourceTest(t)
	rt.immich.Handle("GET /api/memories", respondJSON(http.StatusOK,
		`[{"id":"memory","type":"on_this_day","assets":[`+imageAssetJSON("memory-1", 400, 300)+`]}]`))
	rt.immich.Handle("GET /api/assets/memory-1", respondJSON(http.StatusOK, imageAssetJSON("memory-1", 400, 300)))
	rt.immich.Handle("GET /api/assets/memory-1/thumbnail", respondPNG(t, 400, 300))

	rec, err := rt.servePost(NewAsset(rt.cfg, rt.com), "/asset/new", url.Values{"album": {testAlbumID}, "memories": {"true"}})
	if err != nil {
		t.Fatalf("NewAsset() error = %v", err)
	}

	if body := rec.Body.String(); strings.Contains(body, noSourceAssetsMessage()) {
		t.Errorf("showed %q although there are memories", noSourceAssetsMessage())
	}
	if n := len(rt.immich.RequestsTo(http.MethodGet, "/api/assets/memory-1/thumbnail")); n != 1 {
		t.Errorf("memory thumbnail requests = %d, want 1", n)
	}
	if n := len(rt.immich.RequestsTo(http.MethodPost, "/api/search/random")); n != 0 {
		t.Errorf("random library searches = %d, want 0", n)
	}
}
