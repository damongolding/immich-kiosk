package routes

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/immich"
	"github.com/damongolding/immich-kiosk/internal/utils"
)

func TestTrimHistory(t *testing.T) {
	testCases := []struct {
		name      string
		history   []string
		maxLength int
		expected  []string
	}{
		{
			name:      "Empty history",
			history:   []string{},
			maxLength: 5,
			expected:  []string{},
		},
		{
			name:      "History shorter than maxLength",
			history:   []string{"a", "b", "c"},
			maxLength: 5,
			expected:  []string{"a", "b", "c"},
		},
		{
			name:      "History equal to maxLength",
			history:   []string{"a", "b", "c", "d", "e"},
			maxLength: 5,
			expected:  []string{"a", "b", "c", "d", "e"},
		},
		{
			name:      "History longer than maxLength",
			history:   []string{"a", "b", "c", "d", "e", "f", "g"},
			maxLength: 5,
			expected:  []string{"c", "d", "e", "f", "g"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			history := tc.history
			utils.TrimHistory(&history, tc.maxLength)
			if !reflect.DeepEqual(history, tc.expected) {
				t.Errorf("trimmed history = %#v, want %#v", history, tc.expected)
			}
		})
	}
}

func TestTruncateURLQueries(t *testing.T) {
	tests := []struct {
		name      string
		rawURL    string
		maxLength int
		want      string
	}{
		{
			name:      "No query string",
			rawURL:    "https://example.com/path",
			maxLength: 50,
			want:      "https://example.com/path",
		},
		{
			name:      "Base exceeds maxLength",
			rawURL:    "https://example.com/this/is/a/very/long/path",
			maxLength: 20,
			want:      "https://example.com/this/is/a/very/long/path",
		},
		{
			name:      "Single query fits",
			rawURL:    "https://example.com/path?a=1",
			maxLength: 50,
			want:      "https://example.com/path?a=1",
		},
		{
			name:      "Truncate after first query",
			rawURL:    "https://example.com/path?a=1&b=2&c=3",
			maxLength: len("https://example.com/path?a=1"),
			want:      "https://example.com/path?a=1",
		},
		{
			name:      "Include first two queries but not third",
			rawURL:    "https://example.com/path?a=1&b=2&c=3",
			maxLength: len("https://example.com/path?a=1&b=2"),
			want:      "https://example.com/path?a=1&b=2",
		},
		{
			name:      "Exactly full length allowed",
			rawURL:    "https://example.com/path?a=1&b=2",
			maxLength: len("https://example.com/path?a=1&b=2"),
			want:      "https://example.com/path?a=1&b=2",
		},
		{
			name:      "URL with trailing question mark",
			rawURL:    "https://example.com/path?",
			maxLength: 50,
			want:      "https://example.com/path?",
		},
		{
			name:      "URL with empty parameter value",
			rawURL:    "https://example.com/path?a=&b=2",
			maxLength: 50,
			want:      "https://example.com/path?a=&b=2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := truncateURLQueries(tt.rawURL, tt.maxLength)
			if got != tt.want {
				t.Errorf("truncateURLQueries() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestShouldSkipBlur(t *testing.T) {
	tests := []struct {
		name       string
		config     config.Config
		assetType  immich.AssetType
		shouldSkip bool
	}{
		{
			name:       "Blur off disables blur",
			config:     config.Config{BackgroundBlur: false},
			assetType:  immich.ImageType,
			shouldSkip: true,
		},
		{
			name:       "Blur on, image fit cover, live photos enabled",
			config:     config.Config{BackgroundBlur: true, ImageFit: "cover", LivePhotos: true},
			assetType:  immich.ImageType,
			shouldSkip: false,
		},
		{
			name:       "Blur on, image fit cover, live photos disabled",
			config:     config.Config{BackgroundBlur: true, ImageFit: "cover", LivePhotos: false},
			assetType:  immich.ImageType,
			shouldSkip: true,
		},
		{
			name:       "Blur on, image fit cover, image effect zoom",
			config:     config.Config{BackgroundBlur: true, ImageFit: "cover", ImageEffect: "zoom"},
			assetType:  immich.ImageType,
			shouldSkip: true,
		},
		{
			name:       "Blur on, image fit cover, image effect smart-zoom",
			config:     config.Config{BackgroundBlur: true, ImageFit: "cover", ImageEffect: "smart-zoom"},
			assetType:  immich.ImageType,
			shouldSkip: true,
		},
		{
			name:       "Blur on, image fit contain, no effect",
			config:     config.Config{BackgroundBlur: true, ImageFit: "contain", ImageEffect: ""},
			assetType:  immich.ImageType,
			shouldSkip: false,
		},
		{
			name:       "Blur on, image fit cover, effect none",
			config:     config.Config{BackgroundBlur: true, ImageFit: "cover", ImageEffect: "none"},
			assetType:  immich.ImageType,
			shouldSkip: true,
		},
		{
			name:       "Blur on, image fit cover, effect zoom, live photos enabled",
			config:     config.Config{BackgroundBlur: true, ImageFit: "cover", ImageEffect: "zoom", LivePhotos: true},
			assetType:  immich.ImageType,
			shouldSkip: false,
		},
		{
			name:       "Blur on, image fit contain, image effect smart-zoom",
			config:     config.Config{BackgroundBlur: true, ImageFit: "contain", ImageEffect: "smart-zoom"},
			assetType:  immich.ImageType,
			shouldSkip: false,
		},
		{
			name:       "Blur on, layout splitview, image fit contain, image effect zoom, live photos disabled",
			config:     config.Config{BackgroundBlur: true, Layout: "splitview", ImageFit: "contain", ImageEffect: "zoom", LivePhotos: false},
			assetType:  immich.ImageType,
			shouldSkip: false,
		},
		{
			name:       "Blur off, video",
			config:     config.Config{BackgroundBlur: false},
			assetType:  immich.VideoType,
			shouldSkip: true,
		},
		{
			name:       "Blur on, video, image fit contain",
			config:     config.Config{BackgroundBlur: true, ImageFit: "contain"},
			assetType:  immich.VideoType,
			shouldSkip: false,
		},
		{
			name:       "Blur on, video, image fit cover, live photos disabled",
			config:     config.Config{BackgroundBlur: true, ImageFit: "cover", LivePhotos: false},
			assetType:  immich.VideoType,
			shouldSkip: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldSkipBlur(tt.config, tt.assetType)
			if got != tt.shouldSkip {
				t.Errorf("shouldSkipBlur() = %v, want %v", got, tt.shouldSkip)
			}
		})
	}
}

func TestRenderServiceWorkerFallbackHTML(t *testing.T) {
	sw, err := os.ReadFile("../../frontend/public/assets/js/sw.js.tmpl")
	if err != nil {
		t.Fatal(err)
	}

	fallbackHTML := "<!doctype html><html><body>`\\${\"'<> &\u2028\u2029</body></html>"
	version := "0.44.0\"\nself.skipWaiting();"

	var output bytes.Buffer
	if err = renderServiceWorker(&output, sw, version, fallbackHTML); err != nil {
		t.Fatal(err)
	}

	worker := output.String()
	if strings.Contains(worker, "&lt;!doctype html&gt;") {
		t.Fatal("fallback HTML was HTML-escaped")
	}
	if got := workerString(t, worker, "FALLBACK_HTML"); got != fallbackHTML {
		t.Errorf("FALLBACK_HTML = %q, want %q", got, fallbackHTML)
	}
	if got := workerString(t, worker, "CACHE"); got != "immich-kiosk-"+version {
		t.Errorf("CACHE = %q, want %q", got, "immich-kiosk-"+version)
	}
}

func workerString(t *testing.T, worker, name string) string {
	t.Helper()
	pattern := regexp.MustCompile("(?m)^var " + name + " = (.+);$")
	match := pattern.FindStringSubmatch(worker)
	if match == nil {
		t.Fatalf("%s assignment not found", name)
	}

	var value string
	if err := json.Unmarshal([]byte(match[1]), &value); err != nil {
		t.Fatalf("%s is not a valid JavaScript string: %v", name, err)
	}
	return value
}

func TestNewAsset_SkipsStackedNonPrimary(t *testing.T) {
	rt := newRouteTest(t)

	const stack = `"stack":{"id":"stack-1","primaryAssetId":"cover","assetCount":2}`
	member := imageAssetJSON("member", 400, 300)
	cover := imageAssetJSON("cover", 400, 300)

	// Search results carry no stack info
	rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+member+","+cover+"]"))
	rt.immich.Handle("GET /api/assets/member", respondJSON(http.StatusOK, strings.TrimSuffix(member, "}")+","+stack+"}"))
	rt.immich.Handle("GET /api/assets/cover", respondJSON(http.StatusOK, strings.TrimSuffix(cover, "}")+","+stack+"}"))
	rt.immich.Handle("GET /api/assets/member/thumbnail", respondPNG(t, 400, 300))
	rt.immich.Handle("GET /api/assets/cover/thumbnail", respondPNG(t, 400, 300))

	if _, err := rt.servePost(NewAsset(rt.cfg, rt.com), "/asset/new", url.Values{}); err != nil {
		t.Fatalf("NewAsset() error = %v", err)
	}

	if n := len(rt.immich.RequestsTo(http.MethodGet, "/api/assets/member/thumbnail")); n != 0 {
		t.Errorf("stacked non-primary thumbnail requests = %d, want 0", n)
	}
	if n := len(rt.immich.RequestsTo(http.MethodGet, "/api/assets/cover/thumbnail")); n != 1 {
		t.Errorf("stack primary thumbnail requests = %d, want 1", n)
	}
}
