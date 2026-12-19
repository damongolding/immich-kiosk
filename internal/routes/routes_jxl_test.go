package routes

import (
	"os"
	"strings"
	"testing"

	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/immich"
)

func TestPrepareImageForView_JXL(t *testing.T) {
	imgBytes, err := os.ReadFile("../utils/testdata/codestream.jxl")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name        string
		supportsJXL bool
		wantPrefix  string
	}{
		{name: "client without JXL support", wantPrefix: "data:image/jpeg;base64,"},
		{name: "client with JXL support", supportsJXL: true, wantPrefix: "data:image/jxl;base64,"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg config.Config
			cfg.ClientData.SupportsJXL = tt.supportsJXL

			asset := immich.Asset{Type: immich.ImageType}
			imgString, _, _, prepErr := prepareImageForView(imgBytes, &asset, cfg, requestMetadata{}, false)
			if prepErr != nil {
				t.Fatalf("prepareImageForView: %v", prepErr)
			}

			if !strings.HasPrefix(imgString, tt.wantPrefix) {
				t.Errorf("image data starts %q, want prefix %q", imgString[:min(len(imgString), 30)], tt.wantPrefix)
			}
		})
	}
}
