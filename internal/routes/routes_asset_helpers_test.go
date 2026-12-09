package routes

import (
	"testing"

	"github.com/damongolding/immich-kiosk/internal/common"
	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/kiosk"
)

// TestHandleRelativeAssetConfig_Rating checks that follow-up splitview and
// collage tiles keep the rating filter only when the first asset came from
// the rating bucket.
func TestHandleRelativeAssetConfig_Rating(t *testing.T) {
	tests := []struct {
		name       string
		bucket     kiosk.Source
		bucketID   string
		wantRating float32
		wantAlbums int
	}{
		{name: "rating keeps rating", bucket: kiosk.SourceRating, wantRating: 4, wantAlbums: 0},
		{name: "album drops rating", bucket: kiosk.SourceAlbum, bucketID: "album-1", wantRating: -1, wantAlbums: 1},
		{name: "random drops rating", bucket: kiosk.SourceRandom, wantRating: -1, wantAlbums: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := config.New()
			c.Rating = 4
			c.Albums = []string{"album-1", "album-2"}
			c.People = []string{"person-1"}
			c.Memories = true

			handleRelativeAssetConfig(c, common.ViewImageDataOptions{
				RelativeAssetWanted:   true,
				RelativeAssetBucket:   tt.bucket,
				RelativeAssetBucketID: tt.bucketID,
			})

			if c.Rating != tt.wantRating {
				t.Errorf("Rating = %v, want %v", c.Rating, tt.wantRating)
			}
			if len(c.Albums) != tt.wantAlbums {
				t.Errorf("Albums = %v, want %d", c.Albums, tt.wantAlbums)
			}
			if len(c.People) != 0 {
				t.Errorf("People = %v, want none", c.People)
			}
			if c.Memories {
				t.Error("Memories = true, want false")
			}
		})
	}
}
