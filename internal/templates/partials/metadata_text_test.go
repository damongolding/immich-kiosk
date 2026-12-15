package partials

import (
	"testing"
	"time"

	"github.com/damongolding/immich-kiosk/internal/common"
	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/immich"
)

func TestAssetMetadataPlainText(t *testing.T) {
	taken := time.Date(2025, time.June, 14, 15, 4, 0, 0, time.UTC)

	viewData := common.ViewData{
		Config: *config.New(),
		Assets: []common.ViewImageData{{ImmichAsset: immich.Asset{
			LocalDateTime: taken,
			ExifInfo: immich.ExifInfo{
				City:         "London",
				Country:      "UK",
				FNumber:      1.8,
				ExposureTime: "1/100",
				FocalLength:  50,
				Iso:          200,
			},
			People:      []immich.Person{{Name: "Sam", BirthDate: "2020-01-01"}},
			MemoryTitle: "5 years ago",
		}}},
	}
	viewData.ShowImageDate = true
	viewData.ImageDateFormat = "DDDD D MMMM"
	viewData.ShowPersonName = true
	viewData.ShowPersonAge = true
	viewData.ShowAgeYearUnit = true
	viewData.ShowImageLocation = true
	viewData.ShowImageExif = true

	got := AssetMetadataPlainText(viewData, 0)

	if want := "Saturday 14 June"; got.Date != want {
		t.Errorf("Date = %q, want %q", got.Date, want)
	}
	if want := "Sam (5y)"; got.People != want {
		t.Errorf("People = %q, want %q", got.People, want)
	}
	if want := "London, UK"; got.Location != want {
		t.Errorf("Location = %q, want %q", got.Location, want)
	}
	if want := "ƒ/1.8 | 1/100s | 50mm | ISO 200"; got.Exif != want {
		t.Errorf("Exif = %q, want %q", got.Exif, want)
	}
	if want := "5 years ago"; got.Memory != want {
		t.Errorf("Memory = %q, want %q", got.Memory, want)
	}

	if empty := AssetMetadataPlainText(viewData, 3); empty != (AssetMetadataText{}) {
		t.Errorf("out of range index = %+v, want empty", empty)
	}
}
