package partials

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/damongolding/immich-kiosk/internal/common"
	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/i18n"
	"github.com/damongolding/immich-kiosk/internal/immich"
)

func TestAssetLocationAbbreviateRegions(t *testing.T) {
	check := func(state, country string, settings config.ImageLocation, hideCountries []string, want string) {
		t.Helper()
		info := immich.ExifInfo{City: "Springfield", State: state, Country: country}
		if got := AssetLocation(info, settings, hideCountries); got != want {
			t.Errorf("AssetLocation(%q, %q) = %q, want %q", state, country, got, want)
		}
	}

	enabled := config.ImageLocation{AbbreviateRegions: true}
	noCountry := config.ImageLocation{AbbreviateRegions: true, HideCountry: true}
	stateOnly := config.ImageLocation{AbbreviateRegions: true, HideCity: true, HideCountry: true}
	cityOnly := config.ImageLocation{AbbreviateRegions: true, HideState: true, HideCountry: true}
	hideUS := []string{"united states"}

	check("Illinois", "United States", config.ImageLocation{}, hideUS, "Springfield, Illinois")
	check("Illinois", "United States", enabled, hideUS, "Springfield, IL")
	check(" massachusetts ", "USA", enabled, nil, `Springfield, MA, <br class="responsive-break"/>USA`)
	check("District of Columbia", "United States of America", stateOnly, nil, "DC")
	check("Illinois", " uS ", stateOnly, nil, "IL")
	check("Illinois", "United States", cityOnly, nil, "Springfield")
	check("Illinois", "United Kingdom", noCountry, nil, "Springfield, Illinois")
	check("Illinois", "Unknown", stateOnly, nil, "Illinois")
	check(" Unknown Region ", "US", stateOnly, nil, " Unknown Region ")
	check("Illinois", "", enabled, nil, "Springfield, Illinois")
	check("North & South", "US", noCountry, nil, "Springfield, North &amp; South")
	check("IL", "United States", noCountry, nil, "Springfield, IL")
}

func TestAssetCameraData(t *testing.T) {
	tests := []struct {
		name string
		exif immich.ExifInfo
		want string
	}{
		{
			name: "Make already in model (whole word)",
			exif: immich.ExifInfo{
				Make:  "Canon",
				Model: "Canon EOS 5D Mark IV",
			},
			want: "Canon EOS 5D Mark IV",
		},
		{
			name: "Make not in model",
			exif: immich.ExifInfo{
				Make:  "Canon",
				Model: "EOS 5D Mark IV",
			},
			want: "Canon EOS 5D Mark IV",
		},
		{
			name: "Make is substring but not whole word",
			exif: immich.ExifInfo{
				Make:  "Canon",
				Model: "Canonic EOS 5D Mark IV",
			},
			want: "Canon Canonic EOS 5D Mark IV",
		},
		{
			name: "Extra whitespace trimmed",
			exif: immich.ExifInfo{
				Make:  " Canon ",
				Model: " EOS 5D Mark IV ",
			},
			want: "Canon EOS 5D Mark IV",
		},
		{
			name: "Empty make",
			exif: immich.ExifInfo{
				Make:  "",
				Model: "EOS 5D Mark IV",
			},
			want: "EOS 5D Mark IV",
		},
		{
			name: "Empty model",
			exif: immich.ExifInfo{
				Make:  "Canon",
				Model: "",
			},
			want: "Canon",
		},
		{
			name: "Both empty",
			exif: immich.ExifInfo{
				Make:  "",
				Model: "",
			},
			want: "",
		},
		{
			name: "Case insensitive whole word match",
			exif: immich.ExifInfo{
				Make:  "canon",
				Model: "Canon EOS 5D Mark IV",
			},
			want: "Canon EOS 5D Mark IV",
		},
		{
			name: "My camera",
			exif: immich.ExifInfo{
				Make:  "NIKON CORPORATION",
				Model: "NIKON D90",
			},
			want: "NIKON CORPORATION NIKON D90",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := AssetCameraData(tt.exif)
			if got != tt.want {
				t.Errorf("AssetCameraData() = %q, want %q", got, tt.want)
			}
		})
	}
}

// Unit test for trimFloatToString
func TestTrimFloatToString(t *testing.T) {
	tests := []struct {
		input    float64
		expected string
	}{
		{123.456, "123.46"},
		{123.400, "123.4"},
		{123.004, "123"},
		{123.000, "123"},
		{0.004, "0"},
		{0.0, "0"},
		{-123.456, "-123.46"},
		{-123.400, "-123.4"},
		{-123.000, "-123"},
	}

	for _, test := range tests {
		t.Run(fmt.Sprintf("%f", test.input), func(t *testing.T) {
			result := trimFloatToString(test.input)
			if result != test.expected {
				t.Errorf("trimFloatToString(%f) = %s; expected %s", test.input, result, test.expected)
			}
		})
	}
}

func TestRenderMoreInfo_HasLayoutClass(t *testing.T) {
	i18n.LocaleFS = os.DirFS("../../..")
	if err := i18n.Init("en"); err != nil {
		t.Fatalf("i18n.Init: %v", err)
	}

	viewData := common.ViewData{
		Assets: []common.ViewImageData{{}, {}},
		Layout: "splitview-landscape",
	}

	var buf bytes.Buffer
	if err := RenderMoreInfo(viewData, "secret").Render(context.Background(), &buf); err != nil {
		t.Fatalf("RenderMoreInfo: %v", err)
	}

	if want := `id="more-info" class="more-info--layout-splitview-landscape"`; !strings.Contains(buf.String(), want) {
		t.Errorf("more-info container missing %q; got: %.200s", want, buf.String())
	}
}
