package utils

import (
	"bytes"
	"image/color"
	"os"
	"testing"

	"github.com/damongolding/immich-kiosk/internal/kiosk"
)

func TestBytesToImage_JXL(t *testing.T) {
	for _, name := range []string{"codestream.jxl", "container.jxl"} {
		t.Run(name, func(t *testing.T) {
			imgBytes, err := os.ReadFile("testdata/" + name)
			if err != nil {
				t.Fatal(err)
			}

			if _, ok := CanSendWithoutDecoding(imgBytes, false, false, 0, 0); ok {
				t.Error("JXL should not be sent to clients without JXL support")
			}

			img, mimeType, err := BytesToImage(imgBytes, false)
			if err != nil {
				t.Fatalf("BytesToImage: %v", err)
			}

			if mimeType != kiosk.MimeTypeJxl {
				t.Errorf("mime type = %q, want %q", mimeType, kiosk.MimeTypeJxl)
			}

			if b := img.Bounds(); b.Dx() != 64 || b.Dy() != 43 {
				t.Errorf("bounds = %v, want 64x43", b)
			}

			out, err := ImageToBytes(img)
			if err != nil {
				t.Fatalf("ImageToBytes: %v", err)
			}

			if got := ImageMimeType(bytes.NewReader(out)); got != kiosk.MimeTypeJpeg {
				t.Errorf("re-encoded mime type = %q, want %q", got, kiosk.MimeTypeJpeg)
			}
		})
	}
}

func TestBytesToImage_JXLDisplayP3(t *testing.T) {
	imgBytes, err := os.ReadFile("testdata/p3.jxl")
	if err != nil {
		t.Fatal(err)
	}

	img, _, err := BytesToImage(imgBytes, false)
	if err != nil {
		t.Fatalf("BytesToImage: %v", err)
	}

	// sRGB patches saved as Display P3
	want := []color.NRGBA{{230, 20, 20, 255}, {20, 200, 40, 255}, {30, 60, 230, 255}, {250, 200, 0, 255}}
	for i, w := range want {
		got := color.NRGBAModel.Convert(img.At(i*64+32, 32)).(color.NRGBA)
		if diff(got.R, w.R) > 6 || diff(got.G, w.G) > 6 || diff(got.B, w.B) > 6 {
			t.Errorf("patch %d = %v, want about %v", i, got, w)
		}
	}
}

func diff(a, b uint8) int {
	return max(int(a), int(b)) - min(int(a), int(b))
}
