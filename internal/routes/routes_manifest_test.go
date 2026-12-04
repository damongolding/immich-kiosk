package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
)

func TestManifest_StartURL(t *testing.T) {
	tests := []struct {
		name    string
		referer string
		want    string
	}{
		{name: "no referer", referer: "", want: "/"},
		{name: "root", referer: "https://kiosk.example/", want: "/"},
		{name: "no path", referer: "https://kiosk.example", want: "/"},
		{name: "path", referer: "https://kiosk.example/kiosk", want: "/kiosk"},
		{
			name:    "password kept",
			referer: "https://kiosk.example/?password=p%40ss%26word",
			want:    "/?password=p%40ss%26word",
		},
		{
			name:    "all queries kept",
			referer: "https://kiosk.example/sub?albums=abc&layout=splitview&password=x",
			want:    "/sub?albums=abc&layout=splitview&password=x",
		},
		{name: "fragment dropped", referer: "https://kiosk.example/?password=x#top", want: "/?password=x"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/assets/manifest.json", nil)
			if tt.referer != "" {
				req.Header.Set("Referer", tt.referer)
			}
			rec := httptest.NewRecorder()

			if err := Manifest(echo.New().NewContext(req, rec)); err != nil {
				t.Fatalf("Manifest returned error: %v", err)
			}

			var got ManifestJSON
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decoding manifest: %v", err)
			}

			if got.StartURL != tt.want {
				t.Errorf("start_url = %q, want %q", got.StartURL, tt.want)
			}
		})
	}
}
