package routes

import (
	"bytes"
	"os"
	"testing"

	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/immich"
	"github.com/damongolding/immich-kiosk/internal/kiosk"
	"github.com/damongolding/immich-kiosk/internal/utils"
)

func TestWebPPreview(t *testing.T) {
	imgBytes, err := os.ReadFile("../utils/testdata/preview.webp")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("kiosk page gets it unmodified", func(t *testing.T) {
		asset := immich.Asset{Type: immich.ImageType}
		got, _, _, prepErr := prepareImageForView(imgBytes, &asset, config.Config{}, requestMetadata{}, false)
		if prepErr != nil {
			t.Fatalf("prepareImageForView: %v", prepErr)
		}
		if got != utils.BytesToBase64(imgBytes, kiosk.MimeTypeWebp) {
			t.Errorf("image data starts %q, want the unmodified WebP", got[:min(len(got), 30)])
		}
	})

	t.Run("raw image routes get a JPEG", func(t *testing.T) {
		got, prepErr := prepareRawImage(imgBytes, config.Config{})
		if prepErr != nil {
			t.Fatalf("prepareRawImage: %v", prepErr)
		}
		if mimeType := utils.ImageMimeType(bytes.NewReader(got)); mimeType != kiosk.MimeTypeJpeg {
			t.Errorf("mime type = %q, want %q", mimeType, kiosk.MimeTypeJpeg)
		}
	})
}
