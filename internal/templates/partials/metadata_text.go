package partials

import (
	"html"
	"regexp"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"github.com/damongolding/immich-kiosk/internal/common"
)

// AssetMetadataText is AssetMetadata as plain text.
type AssetMetadataText struct {
	Date        string `json:"date,omitempty"`
	Location    string `json:"location,omitempty"`
	People      string `json:"people,omitempty"`
	Albums      string `json:"albums,omitempty"`
	Description string `json:"description,omitempty"`
	Camera      string `json:"camera,omitempty"`
	Exif        string `json:"exif,omitempty"`
	Memory      string `json:"memory,omitempty"`
}

var htmlTag = regexp.MustCompile(`<[^>]*>`)

func plainText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(htmlTag.ReplaceAllString(s, ""))), " ")
}

// AssetMetadataPlainText returns what AssetMetadata shows for the asset, as plain text.
func AssetMetadataPlainText(viewData common.ViewData, assetIndex int) AssetMetadataText {
	var m AssetMetadataText

	if assetIndex < 0 || assetIndex >= len(viewData.Assets) {
		return m
	}

	asset := viewData.Assets[assetIndex].ImmichAsset
	exif := asset.ExifInfo

	if viewData.ShowImageDate || viewData.ShowImageTime {
		m.Date = cases.Title(language.Und, cases.NoLower).String(AssetDateTime(viewData, assetIndex, false))
	}

	if viewData.ShowImageLocation {
		m.Location = plainText(AssetLocation(exif, viewData.ImageLocation, viewData.HideCountries))
	}

	if viewData.ShowPersonName || viewData.ShowPersonAge {
		m.People = plainText(peopleNames(asset.People, viewData.ShowPersonName, viewData.ShowPersonAge,
			viewData.ShowAgeYearUnit, viewData.AgeSwitchToYearsAfter, asset.LocalDateTime))
	}

	if viewData.ShowAlbumName {
		m.Albums = joinAlbumNames(asset.AppearsIn, viewData.HideAlbumNames)
	}

	if viewData.ShowImageDescription {
		m.Description = strings.TrimSpace(exif.Description)
	}

	if viewData.ShowImageCamera {
		m.Camera = AssetCameraData(exif)
	}

	if viewData.ShowImageExif {
		m.Exif = strings.ReplaceAll(plainText(AssetExif(exif)), "|", " | ")
	}

	m.Memory = asset.MemoryTitle

	return m
}
