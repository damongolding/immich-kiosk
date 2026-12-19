package utils

import (
	"bytes"
	"image"
	"math"

	"github.com/gen2brain/jxl"
)

const (
	jxlPrimariesCustom = 2
	jxlPrimariesP3     = 11
	jxlTransferSRGB    = 13
)

var (
	srgbToLinear = buildSRGBToLinear()
	linearToSRGB = buildLinearToSRGB()
)

// buildSRGBToLinear returns the linear value of each 8-bit sRGB value.
func buildSRGBToLinear() [256]float32 {
	var lut [256]float32
	for i := range lut {
		v := float64(i) / 255
		if v <= 0.04045 {
			v /= 12.92
		} else {
			v = math.Pow((v+0.055)/1.055, 2.4)
		}
		lut[i] = float32(v)
	}
	return lut
}

// buildLinearToSRGB returns the 8-bit sRGB value of linear values from 0 to 1.
func buildLinearToSRGB() [4096]uint8 {
	var lut [4096]uint8
	for i := range lut {
		v := float64(i) / float64(len(lut)-1)
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		lut[i] = uint8(math.Round(v * 255))
	}
	return lut
}

// decodeJXL decodes a JXL image, converting Display P3 to sRGB
// since the decoder returns samples in the image's own color space.
func decodeJXL(imgBytes []byte) (image.Image, error) {
	img, info, err := jxl.DecodeColor(bytes.NewReader(imgBytes))
	if err != nil {
		return nil, err
	}

	if nrgba, ok := img.(*image.NRGBA); ok && isDisplayP3(info) {
		displayP3ToSRGB(nrgba)
	}

	return img, nil
}

// isDisplayP3 reports whether info is Display P3.
// Immich only makes sRGB or Display P3 previews, and libjxl stores some P3 profiles as custom primaries.
func isDisplayP3(info jxl.ColorInfo) bool {
	return len(info.ICCP) == 0 &&
		info.Transfer == jxlTransferSRGB &&
		(info.Primaries == jxlPrimariesP3 || info.Primaries == jxlPrimariesCustom)
}

// displayP3ToSRGB converts img from Display P3 to sRGB in place, clipping colors outside sRGB.
func displayP3ToSRGB(img *image.NRGBA) {
	encode := func(v float32) uint8 {
		v = min(max(v, 0), 1)
		return linearToSRGB[int(v*float32(len(linearToSRGB)-1)+0.5)]
	}

	width := img.Bounds().Dx()
	for y := range img.Bounds().Dy() {
		row := img.Pix[y*img.Stride : y*img.Stride+width*4]
		for i := 0; i < len(row); i += 4 {
			r, g, b := srgbToLinear[row[i]], srgbToLinear[row[i+1]], srgbToLinear[row[i+2]]
			row[i] = encode(1.2249401*r - 0.2249404*g)
			row[i+1] = encode(-0.0420569*r + 1.0420571*g)
			row[i+2] = encode(-0.0196376*r - 0.0786361*g + 1.0982735*b)
		}
	}
}
