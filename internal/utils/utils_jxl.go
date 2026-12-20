package utils

import (
	"bytes"
	"image"
	"image/draw"
	"math"

	"github.com/gen2brain/jxl"
)

const (
	jxlPrimariesCustom = 2
	jxlPrimariesBT2100 = 9
	jxlPrimariesP3     = 11
	jxlTransferSRGB    = 13
	jxlTransferPQ      = 16

	// hdrRefWhite is the HDR reference white in nits (BT.2408).
	hdrRefWhite = 203.0
	// hdrPeak is the brightest HDR level in nits kept apart from white when tone mapping.
	hdrPeak = 600.0
)

var (
	srgbToLinear = buildSRGBToLinear()
	linearToSRGB = buildLinearToSRGB()
	pqToLinear   = buildPQToLinear()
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

// buildPQToLinear returns the light level of each 16-bit PQ value (SMPTE ST 2084), relative to hdrRefWhite.
func buildPQToLinear() [65536]float32 {
	const (
		m1 = 2610.0 / 16384
		m2 = 2523.0 / 4096 * 128
		c1 = 3424.0 / 4096
		c2 = 2413.0 / 4096 * 32
		c3 = 2392.0 / 4096 * 32
	)

	var lut [65536]float32
	for i := range lut {
		p := math.Pow(float64(i)/65535, 1/m2)
		nits := 10000 * math.Pow(max(p-c1, 0)/(c2-c3*p), 1/m1)
		lut[i] = float32(nits / hdrRefWhite)
	}
	return lut
}

// decodeJXL decodes a JXL image, tone mapping HDR PQ and converting Display P3 to sRGB
// since the decoder returns samples in the image's own color space.
func decodeJXL(imgBytes []byte, isOriginal bool) (image.Image, error) {
	img, info, err := jxl.DecodeColor(bytes.NewReader(imgBytes))
	if err != nil {
		return nil, err
	}

	if isHDRPQ(info) {
		return pqToSDR(img), nil
	}

	if isDisplayP3(info, isOriginal) {
		nrgba, ok := img.(*image.NRGBA)
		if !ok {
			nrgba = image.NewNRGBA(img.Bounds())
			draw.Draw(nrgba, nrgba.Bounds(), img, img.Bounds().Min, draw.Src)
		}
		displayP3ToSRGB(nrgba)
		return nrgba, nil
	}

	return img, nil
}

// isHDRPQ reports whether info is BT.2100 PQ.
func isHDRPQ(info jxl.ColorInfo) bool {
	return len(info.ICCP) == 0 &&
		info.Primaries == jxlPrimariesBT2100 &&
		info.Transfer == jxlTransferPQ
}

// isDisplayP3 reports whether info is Display P3.
// Immich only makes sRGB or Display P3 previews, and libjxl stores some P3 profiles as custom primaries,
// so custom primaries count as P3 for previews only.
func isDisplayP3(info jxl.ColorInfo, isOriginal bool) bool {
	return len(info.ICCP) == 0 &&
		info.Transfer == jxlTransferSRGB &&
		(info.Primaries == jxlPrimariesP3 || (info.Primaries == jxlPrimariesCustom && !isOriginal))
}

// pqToSDR tone maps a BT.2100 PQ image to sRGB.
// It uses extended Reinhard on luminance so hues stay put, and clips colors outside sRGB.
func pqToSDR(img image.Image) *image.NRGBA {
	src, ok := img.(*image.NRGBA64)
	if !ok {
		src = image.NewNRGBA64(img.Bounds())
		draw.Draw(src, src.Bounds(), img, img.Bounds().Min, draw.Src)
	}

	encode := func(v float32) uint8 {
		v = min(max(v, 0), 1)
		return linearToSRGB[int(v*float32(len(linearToSRGB)-1)+0.5)]
	}

	const lw2 = float32(hdrPeak / hdrRefWhite * hdrPeak / hdrRefWhite)

	width, height := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))

	for y := range height {
		srcRow := src.Pix[y*src.Stride : y*src.Stride+width*8]
		dstRow := dst.Pix[y*dst.Stride : y*dst.Stride+width*4]
		for x := range width {
			s, d := srcRow[x*8:x*8+8], dstRow[x*4:x*4+4]

			r := pqToLinear[uint16(s[0])<<8|uint16(s[1])]
			g := pqToLinear[uint16(s[2])<<8|uint16(s[3])]
			b := pqToLinear[uint16(s[4])<<8|uint16(s[5])]

			lum := 0.2627*r + 0.6780*g + 0.0593*b
			k := (1 + lum/lw2) / (1 + lum)
			r, g, b = r*k, g*k, b*k

			d[0] = encode(1.6605*r - 0.5876*g - 0.0728*b)
			d[1] = encode(-0.1246*r + 1.1329*g - 0.0083*b)
			d[2] = encode(-0.0182*r - 0.1006*g + 1.1187*b)
			d[3] = s[6]
		}
	}

	return dst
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
