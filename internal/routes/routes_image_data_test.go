package routes

import (
	"bytes"
	"encoding/json"
	"image/jpeg"
	"net/http"
	"strings"
	"testing"

	"github.com/damongolding/immich-kiosk/internal/imagestore"
)

// imageAssetWithMetadataJSON is an image asset with metadata.
func imageAssetWithMetadataJSON(id string) string {
	return `{"id":"` + id + `","type":"IMAGE","visibility":"timeline","originalMimeType":"image/jpeg",` +
		`"localDateTime":"2025-06-14T15:04:00Z",` +
		`"exifInfo":{"exifImageWidth":4,"exifImageHeight":3,` +
		`"city":"Whitstable","state":"Kent","country":"United Kingdom",` +
		`"make":"Apple","model":"iPhone 15 Pro","fNumber":1.8,"exposureTime":"1/120","iso":50,` +
		`"description":"Beach day"},` +
		`"people":[{"name":"Sam"},{"name":"Ada"}]}`
}

func decodeImageData(t *testing.T, body []byte) ImageDataResponse {
	t.Helper()
	var got ImageDataResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("body is not ImageDataResponse JSON: %v; body: %.200s", err, body)
	}
	return got
}

func TestImageData_ReturnsFrameImageURL(t *testing.T) {
	rt := newRouteTest(t)
	rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+imageAssetWithMetadataJSON("img-1")+"]"))
	rt.immich.Handle("GET /api/assets/img-1/thumbnail", respondPNG(t, 4, 3))

	rec, err := rt.serve(ImageData(rt.cfg, rt.com), "/image/data")
	if err != nil {
		t.Fatalf("ImageData() error = %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", got)
	}

	got := decodeImageData(t, rec.Body.Bytes())
	if got.ID != "img-1" {
		t.Errorf("id = %q, want img-1", got.ID)
	}
	if !frameImageURL.MatchString(got.URL) || frameImageURL.FindString(got.URL) != got.URL {
		t.Fatalf("url = %q, want a %s URL", got.URL, imagestore.RoutePrefix)
	}

	img := serveFrameImage(t, strings.TrimPrefix(got.URL, imagestore.RoutePrefix))
	if img.Code != http.StatusOK {
		t.Fatalf("frame image status = %d, want %d", img.Code, http.StatusOK)
	}
	if _, decodeErr := jpeg.Decode(bytes.NewReader(img.Body.Bytes())); decodeErr != nil {
		t.Errorf("frame image is not a valid JPEG: %v", decodeErr)
	}

	// Every show_* setting is off by default, so no metadata is given.
	if got.Date != "" || got.Location != "" || got.People != "" || got.Camera != "" || got.Exif != "" || got.Description != "" {
		t.Errorf("metadata = %+v, want none with the show_* settings off", got.AssetMetadataText)
	}
}

func TestImageData_MetadataFollowsShowSettings(t *testing.T) {
	rt := newRouteTest(t)
	rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+imageAssetWithMetadataJSON("img-1")+"]"))
	rt.immich.Handle("GET /api/assets/img-1/thumbnail", respondPNG(t, 4, 3))
	// Showing metadata fetches the asset's details and albums.
	rt.immich.Handle("GET /api/assets/img-1", respondJSON(http.StatusOK, imageAssetWithMetadataJSON("img-1")))
	rt.immich.Handle("GET /api/albums", respondJSON(http.StatusOK, "[]"))

	target := "/image/data?show_image_date=true&show_image_location=true&show_person_name=true" +
		"&show_image_camera=true&show_image_exif=true&show_image_description=true"
	rec, err := rt.serve(ImageData(rt.cfg, rt.com), target)
	if err != nil {
		t.Fatalf("ImageData() error = %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	got := decodeImageData(t, rec.Body.Bytes())

	checks := []struct{ field, got, want string }{
		{"location", got.Location, "Whitstable, Kent, United Kingdom"},
		{"people", got.People, "Ada, Sam"},
		{"camera", got.Camera, "Apple iPhone 15 Pro"},
		{"exif", got.Exif, "ƒ/1.8 | 1/120s | ISO 50"},
		{"description", got.Description, "Beach day"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.field, c.got, c.want)
		}
	}

	// Kiosk's default image_date_format.
	if got.Date != "14/06/2025" {
		t.Errorf("date = %q, want %q", got.Date, "14/06/2025")
	}

	for _, field := range []string{got.Date, got.Location, got.People, got.Exif} {
		if strings.ContainsAny(field, "<>&") {
			t.Errorf("metadata %q still has HTML in it", field)
		}
	}
}

func TestImageData_Focus(t *testing.T) {
	const face = `{"id":"face-1","imageWidth":1000,"imageHeight":500,` +
		`"boundingBoxX1":100,"boundingBoxX2":300,"boundingBoxY1":100,"boundingBoxY2":200,` +
		`"person":{"id":"p","name":"Hidden","isHidden":true}}`

	tests := []struct {
		name      string
		query     string
		faces     string
		want      *ImageFocus
		wantCalls int
	}{
		{name: "smart-zoom", query: "&image_effect=smart-zoom", faces: "[" + face + "]", want: &ImageFocus{X: 20, Y: 30}, wantCalls: 1},
		{name: "no faces", query: "&image_effect=smart-zoom", faces: "[]", wantCalls: 1},
		{name: "not asked for", faces: "[" + face + "]"},
		{name: "first image_effect wins", query: "&image_effect=none&image_effect=smart-zoom", faces: "[" + face + "]"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt := newRouteTest(t)
			rt.immich.Handle("POST /api/search/random", respondJSON(http.StatusOK, "["+imageAssetWithMetadataJSON("img-2")+"]"))
			rt.immich.Handle("GET /api/assets/img-2/thumbnail", respondPNG(t, 4, 3))
			rt.immich.Handle("GET /api/faces", respondJSON(http.StatusOK, tt.faces))

			rec, err := rt.serve(ImageData(rt.cfg, rt.com), "/image/data?show_person_name=true"+tt.query)
			if err != nil {
				t.Fatalf("ImageData() error = %v", err)
			}

			got := decodeImageData(t, rec.Body.Bytes())
			switch {
			case (got.Focus == nil) != (tt.want == nil):
				t.Errorf("focus = %v, want %v", got.Focus, tt.want)
			case got.Focus != nil && *got.Focus != *tt.want:
				t.Errorf("focus = %v, want %v", *got.Focus, *tt.want)
			}
			// The faces' people must not replace the asset's.
			if got.People != "Ada, Sam" {
				t.Errorf("people = %q, want %q", got.People, "Ada, Sam")
			}
			if n := len(rt.immich.RequestsTo(http.MethodGet, "/api/faces")); n != tt.wantCalls {
				t.Errorf("faces requests = %d, want %d", n, tt.wantCalls)
			}
		})
	}
}
