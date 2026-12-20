package utils

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"os"
	"testing"

	"github.com/damongolding/immich-kiosk/internal/kiosk"
	"github.com/gen2brain/jxl"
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

func TestPQToLinear(t *testing.T) {
	tests := []struct {
		name     string
		signal   float64
		wantNits float64
	}{
		{name: "code value 0", signal: 0, wantNits: 0},
		{name: "reference white", signal: 0.58, wantNits: hdrRefWhite},
		{name: "peak", signal: 1, wantNits: 10000},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := float64(pqToLinear[int(math.Round(tt.signal*65535))]) * hdrRefWhite
			if math.Abs(got-tt.wantNits) > tt.wantNits*0.01 {
				t.Errorf("PQ %v = %.2f nits, want %.2f ±1%%", tt.signal, got, tt.wantNits)
			}
		})
	}
}

func TestPQToSDR(t *testing.T) {
	grey := uint16(math.Round(0.58 * 65535))

	img := image.NewNRGBA64(image.Rect(0, 0, 2, 1))
	img.SetNRGBA64(0, 0, color.NRGBA64{A: 0xffff})
	img.SetNRGBA64(1, 0, color.NRGBA64{R: grey, G: grey, B: grey, A: 0x8000})

	out := pqToSDR(img)

	if got := out.NRGBAAt(0, 0); got != (color.NRGBA{A: 255}) {
		t.Errorf("PQ black = %v, want black", got)
	}

	got := out.NRGBAAt(1, 0)
	if diff(got.R, got.G) > 1 || diff(got.G, got.B) > 1 {
		t.Errorf("PQ grey = %v, want neutral", got)
	}
	if got.R == 0 || got.R == 255 {
		t.Errorf("PQ grey = %v, want between black and white", got)
	}
	if got.A != 0x80 {
		t.Errorf("alpha = %d, want %d", got.A, 0x80)
	}
}

func TestDecodeJXL_DisplayP3(t *testing.T) {
	// sRGB patches saved as Display P3
	srgb := []color.NRGBA{{230, 20, 20, 255}, {20, 200, 40, 255}, {30, 60, 230, 255}, {250, 200, 0, 255}}

	tests := []struct {
		name        string
		file        string
		isOriginal  bool
		wantConvert bool
	}{
		{name: "16-bit P3 preview", file: "p3_16bit.jxl", wantConvert: true},
		{name: "custom primaries original", file: "p3.jxl", isOriginal: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			imgBytes, err := os.ReadFile("testdata/" + tt.file)
			if err != nil {
				t.Fatal(err)
			}

			raw, err := jxl.Decode(bytes.NewReader(imgBytes))
			if err != nil {
				t.Fatal(err)
			}

			img, err := decodeJXL(imgBytes, tt.isOriginal)
			if err != nil {
				t.Fatalf("decodeJXL: %v", err)
			}

			for i, w := range srgb {
				x := i*64 + 32
				got := color.NRGBAModel.Convert(img.At(x, 32)).(color.NRGBA)
				want := w
				if !tt.wantConvert {
					want = color.NRGBAModel.Convert(raw.At(x, 32)).(color.NRGBA)
				}
				if diff(got.R, want.R) > 6 || diff(got.G, want.G) > 6 || diff(got.B, want.B) > 6 {
					t.Errorf("patch %d = %v, want about %v", i, got, want)
				}
			}
		})
	}
}

func TestDecodeJXL_HDRPQPreview(t *testing.T) {
	imgBytes, err := os.ReadFile("testdata/hdr_pq_preview.jxl")
	if os.IsNotExist(err) {
		t.Skip("testdata/hdr_pq_preview.jxl not present")
	}
	if err != nil {
		t.Fatal(err)
	}

	img, err := decodeJXL(imgBytes, false)
	if err != nil {
		t.Fatalf("decodeJXL: %v", err)
	}

	var total float64
	var count int
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			hi := max(c.R, c.G, c.B)
			if hi == 0 {
				continue
			}
			total += float64(hi-min(c.R, c.G, c.B)) / float64(hi)
			count++
		}
	}

	if avg := total / float64(max(count, 1)); avg <= 0.25 {
		t.Errorf("average saturation = %.3f, want > 0.25", avg)
	}
}
