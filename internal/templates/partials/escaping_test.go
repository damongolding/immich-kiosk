package partials

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/damongolding/immich-kiosk/internal/common"
	"github.com/damongolding/immich-kiosk/internal/i18n"
	"github.com/damongolding/immich-kiosk/internal/immich"
)

func xssPayload(field string) string {
	return "<img src=x onerror=alert(" + field + ")>"
}

func xssViewData() common.ViewData {
	asset := immich.Asset{
		ID:          "asset-id",
		Owner:       immich.Owner{Name: xssPayload("owner")},
		MemoryTitle: xssPayload("memory"),
		People:      []immich.Person{{Name: xssPayload("person")}},
		AppearsIn:   immich.Albums{{AlbumName: xssPayload("album")}},
		ExifInfo: immich.ExifInfo{
			Description: xssPayload("description"),
			Make:        xssPayload("make"),
			Model:       "Model",
			City:        xssPayload("city"),
			State:       xssPayload("state"),
			Country:     xssPayload("country"),
		},
	}

	viewData := common.ViewData{
		Assets:               []common.ViewImageData{{ImmichAsset: asset}},
		ShowOwner:            true,
		ShowImageDescription: true,
		ShowPersonName:       true,
		ShowAlbumName:        true,
		ShowImageCamera:      true,
		ShowImageLocation:    true,
	}
	return viewData
}

func renderForXSS(t *testing.T, c templ.Component) string {
	t.Helper()

	var buf bytes.Buffer
	if err := c.Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	return buf.String()
}

func TestAssetMetadata_EscapesImmichText(t *testing.T) {
	html := renderForXSS(t, AssetMetadata(xssViewData(), 0))

	if strings.Contains(html, "<img src=x") {
		t.Errorf("unescaped markup in metadata: %s", html)
	}

	for _, field := range []string{"owner", "memory", "person", "album", "description", "make", "city", "state", "country"} {
		if want := templ.EscapeString(xssPayload(field)); !strings.Contains(html, want) {
			t.Errorf("%s not rendered escaped, want %q", field, want)
		}
	}
}

func TestRenderMoreInfo_EscapesImmichText(t *testing.T) {
	i18n.LocaleFS = os.DirFS("../../..")
	if err := i18n.Init("en"); err != nil {
		t.Fatalf("i18n.Init: %v", err)
	}

	html := renderForXSS(t, RenderMoreInfo(xssViewData(), "secret"))

	if strings.Contains(html, "<img src=x") {
		t.Errorf("unescaped markup in more info: %s", html)
	}

	for _, field := range []string{"person", "make", "city"} {
		if want := templ.EscapeString(xssPayload(field)); !strings.Contains(html, want) {
			t.Errorf("%s not rendered escaped, want %q", field, want)
		}
	}
}

func TestAssetMetadataPlainText_UnescapesImmichText(t *testing.T) {
	m := AssetMetadataPlainText(xssViewData(), 0)

	if want := xssPayload("city"); !strings.Contains(m.Location, want) {
		t.Errorf("Location = %q, want it to contain %q", m.Location, want)
	}
	if want := xssPayload("person"); m.People != want {
		t.Errorf("People = %q, want %q", m.People, want)
	}
}
