package components

import (
	"slices"
	"testing"

	"github.com/damongolding/immich-kiosk/internal/common"
	"github.com/damongolding/immich-kiosk/internal/immich"
)

func collageTestAsset(id string, portrait bool) common.ViewImageData {
	return common.ViewImageData{
		ImmichAsset: immich.Asset{ID: id, IsPortrait: portrait, IsLandscape: !portrait},
	}
}

func TestCollageArrangement(t *testing.T) {
	tests := []struct {
		name         string
		assets       []common.ViewImageData
		arrangements []string
		slots        []string
	}{
		{
			name:         "two assets",
			assets:       []common.ViewImageData{collageTestAsset("1", false), collageTestAsset("2", true)},
			arrangements: []string{CollagePair},
			slots:        []string{"a", "b"},
		},
		{
			name:         "three landscape",
			assets:       []common.ViewImageData{collageTestAsset("1", false), collageTestAsset("2", false), collageTestAsset("3", false)},
			arrangements: []string{CollageTop},
			slots:        []string{"a", "b", "c"},
		},
		{
			name:         "portrait first",
			assets:       []common.ViewImageData{collageTestAsset("1", true), collageTestAsset("2", false), collageTestAsset("3", false)},
			arrangements: collageTallArrangements,
			slots:        []string{"a", "b", "c"},
		},
		{
			name:         "portrait last",
			assets:       []common.ViewImageData{collageTestAsset("1", false), collageTestAsset("2", false), collageTestAsset("3", true)},
			arrangements: collageTallArrangements,
			slots:        []string{"b", "c", "a"},
		},
		{
			name:         "first portrait gets the tall slot",
			assets:       []common.ViewImageData{collageTestAsset("1", false), collageTestAsset("2", true), collageTestAsset("3", true)},
			arrangements: collageTallArrangements,
			slots:        []string{"b", "a", "c"},
		},
		{
			name:         "four assets",
			assets:       []common.ViewImageData{collageTestAsset("1", false), collageTestAsset("2", true), collageTestAsset("3", false), collageTestAsset("4", false)},
			arrangements: []string{CollageBrick},
			slots:        []string{"a", "b", "c", "d"},
		},
		{
			name:         "more than four uses the first four",
			assets:       []common.ViewImageData{collageTestAsset("1", false), collageTestAsset("2", false), collageTestAsset("3", false), collageTestAsset("4", false), collageTestAsset("5", false)},
			arrangements: []string{CollageBrick},
			slots:        []string{"a", "b", "c", "d"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			arrangement, slots := CollageArrangement(tt.assets)

			if !slices.Contains(tt.arrangements, arrangement) {
				t.Errorf("arrangement = %q, want one of %v", arrangement, tt.arrangements)
			}

			if !slices.Equal(slots, tt.slots) {
				t.Errorf("slots = %v, want %v", slots, tt.slots)
			}
		})
	}
}

func TestCollageArrangementIsStable(t *testing.T) {
	assets := []common.ViewImageData{collageTestAsset("x", true), collageTestAsset("y", false), collageTestAsset("z", false)}

	want, _ := CollageArrangement(assets)
	for range 10 {
		if got, _ := CollageArrangement(assets); got != want {
			t.Fatalf("arrangement changed from %q to %q for the same assets", want, got)
		}
	}
}

func TestCollageArrangementUsesAllTallArrangements(t *testing.T) {
	seen := map[string]bool{}
	ids := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p"}

	for _, id := range ids {
		arrangement, _ := CollageArrangement([]common.ViewImageData{
			collageTestAsset(id, true), collageTestAsset(id+"-2", false), collageTestAsset(id+"-3", false),
		})
		seen[arrangement] = true
	}

	for _, a := range collageTallArrangements {
		if !seen[a] {
			t.Errorf("arrangement %q never chosen across %d asset sets", a, len(ids))
		}
	}
}

func TestCollageSlotIsEnd(t *testing.T) {
	tests := []struct {
		arrangement, slot       string
		wantLandscape, wantPort bool
	}{
		{CollagePair, "a", false, false},
		{CollagePair, "b", true, false},
		{CollageTop, "a", false, false},
		{CollageTop, "b", false, true},
		{CollageTop, "c", true, true},
		{CollageLeft, "a", false, false},
		{CollageLeft, "b", true, false},
		{CollageLeft, "c", true, true},
		{CollageRight, "a", true, false},
		{CollageRight, "b", false, false},
		{CollageRight, "c", false, true},
		{CollageBrick, "a", false, false},
		{CollageBrick, "b", true, false},
		{CollageBrick, "c", false, true},
		{CollageBrick, "d", true, true},
		{"unknown", "a", false, false},
	}

	for _, tt := range tests {
		t.Run(tt.arrangement+"-"+tt.slot, func(t *testing.T) {
			landscape, portrait := CollageSlotIsEnd(tt.arrangement, tt.slot)
			if landscape != tt.wantLandscape || portrait != tt.wantPort {
				t.Errorf("CollageSlotIsEnd(%q, %q) = %v, %v; want %v, %v",
					tt.arrangement, tt.slot, landscape, portrait, tt.wantLandscape, tt.wantPort)
			}
		})
	}
}

func TestCollageSlotIsUnderWeather(t *testing.T) {
	for _, arrangement := range []string{CollagePair, CollageTop, CollageLeft, CollageRight, CollageBrick} {
		for _, slot := range []string{"a", "b", "c", "d"} {
			want := (arrangement == CollageLeft || arrangement == CollageBrick) && slot == "b"
			if got := CollageSlotIsUnderWeather(arrangement, slot); got != want {
				t.Errorf("CollageSlotIsUnderWeather(%q, %q) = %v, want %v", arrangement, slot, got, want)
			}
		}
	}
}
