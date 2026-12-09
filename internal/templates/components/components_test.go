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
			arrangements: []string{CollageSideBySide},
			slots:        []string{"a", "b"},
		},
		{
			name:         "three landscape",
			assets:       []common.ViewImageData{collageTestAsset("1", false), collageTestAsset("2", false), collageTestAsset("3", false)},
			arrangements: []string{CollageWideTop},
			slots:        []string{"a", "b", "c"},
		},
		{
			name:         "portrait first",
			assets:       []common.ViewImageData{collageTestAsset("1", true), collageTestAsset("2", false), collageTestAsset("3", false)},
			arrangements: []string{CollageTallLeft, CollageTallRight},
			slots:        []string{"a", "b", "c"},
		},
		{
			name:         "portrait last",
			assets:       []common.ViewImageData{collageTestAsset("1", false), collageTestAsset("2", false), collageTestAsset("3", true)},
			arrangements: []string{CollageTallLeft, CollageTallRight},
			slots:        []string{"b", "c", "a"},
		},
		{
			name:         "first portrait gets the tall slot",
			assets:       []common.ViewImageData{collageTestAsset("1", false), collageTestAsset("2", true), collageTestAsset("3", true)},
			arrangements: []string{CollageTallLeft, CollageTallRight},
			slots:        []string{"b", "a", "c"},
		},
		{
			name:         "three portrait",
			assets:       []common.ViewImageData{collageTestAsset("1", true), collageTestAsset("2", true), collageTestAsset("3", true)},
			arrangements: []string{CollageColumns},
			slots:        []string{"a", "b", "c"},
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
			arrangement, slots := CollageArrangement(tt.assets, nil)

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

	want, _ := CollageArrangement(assets, nil)
	for range 10 {
		if got, _ := CollageArrangement(assets, nil); got != want {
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
		}, nil)
		seen[arrangement] = true
	}

	for _, a := range []string{CollageTallLeft, CollageTallRight} {
		if !seen[a] {
			t.Errorf("arrangement %q never chosen across %d asset sets", a, len(ids))
		}
	}
}

func TestCollageArrangementAllowedLayouts(t *testing.T) {
	portraitFirst := []common.ViewImageData{collageTestAsset("1", true), collageTestAsset("2", false), collageTestAsset("3", false)}
	twoLandscape := []common.ViewImageData{collageTestAsset("1", false), collageTestAsset("2", false)}

	tests := []struct {
		name    string
		assets  []common.ViewImageData
		allowed []string
		want    string
		slots   []string
	}{
		{name: "only right", assets: portraitFirst, allowed: []string{CollageTallRight}, want: CollageTallRight, slots: []string{"a", "b", "c"}},
		{name: "only left", assets: portraitFirst, allowed: []string{CollageTallLeft}, want: CollageTallLeft, slots: []string{"a", "b", "c"}},
		{name: "best allowed fit", assets: portraitFirst, allowed: []string{CollageWideTop, CollageBrick}, want: CollageWideTop, slots: []string{"a", "b", "c"}},
		{name: "no allowed layout of that size", assets: twoLandscape, allowed: []string{CollageWideTop}, want: CollageSideBySide, slots: []string{"a", "b"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, slots := CollageArrangement(tt.assets, tt.allowed)
			if got != tt.want {
				t.Errorf("arrangement = %q, want %q", got, tt.want)
			}
			if !slices.Equal(slots, tt.slots) {
				t.Errorf("slots = %v, want %v", slots, tt.slots)
			}
		})
	}
}

func TestCollageTilePatterns(t *testing.T) {
	if got := CollageTilePatterns(nil); len(got) != 5 {
		t.Errorf("all layouts give %d patterns, want 5 (left and right share one)", len(got))
	}

	got := CollageTilePatterns([]string{CollageTallLeft, CollageTallRight})
	want := []immich.ImageOrientation{immich.PortraitOrientation, immich.LandscapeOrientation, immich.LandscapeOrientation}
	if len(got) != 1 || !slices.Equal(got[0], want) {
		t.Errorf("left and right give %v, want [%v]", got, want)
	}
}

func TestCollageSlotIsEnd(t *testing.T) {
	tests := []struct {
		arrangement, slot       string
		wantLandscape, wantPort bool
	}{
		{CollageSideBySide, "a", false, false},
		{CollageSideBySide, "b", true, false},
		{CollageWideTop, "a", false, false},
		{CollageWideTop, "b", false, true},
		{CollageWideTop, "c", true, true},
		{CollageTallLeft, "a", false, false},
		{CollageTallLeft, "b", true, false},
		{CollageTallLeft, "c", true, true},
		{CollageTallRight, "a", true, false},
		{CollageTallRight, "b", false, false},
		{CollageTallRight, "c", false, true},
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
	for _, arrangement := range []string{CollageSideBySide, CollageWideTop, CollageTallLeft, CollageTallRight, CollageBrick} {
		for _, slot := range []string{"a", "b", "c", "d"} {
			want := (arrangement == CollageTallLeft || arrangement == CollageBrick) && slot == "b"
			if got := CollageSlotIsUnderWeather(arrangement, slot); got != want {
				t.Errorf("CollageSlotIsUnderWeather(%q, %q) = %v, want %v", arrangement, slot, got, want)
			}
		}
	}
}
