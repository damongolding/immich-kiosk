package utils

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"net/url"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/damongolding/immich-kiosk/internal/kiosk"
	"github.com/disintegration/imaging"
)

// TestCombineQueries test to see if referer queries overwrite url queries
func TestCombineQueries(t *testing.T) {
	baseQueries := url.Values{}
	baseQueries.Set("duration", "60")
	baseQueries.Set("transition", "fade")
	baseQueries.Set("raw", "false")

	refererQueries := "/demo-url?transition=none&image_fit=cover&raw=true"

	q, err := CombineQueries(baseQueries, refererQueries)
	if err != nil {
		t.Errorf("CombineQueries() error = %v", err)
	}

	if want := []string{"fade", "none"}; !reflect.DeepEqual(q["transition"], want) {
		t.Errorf("transition = %#v, want %#v", q["transition"], want)
	}
	if got := q.Get("image_fit"); got != "cover" {
		t.Errorf("image_fit = %q, want %q", got, "cover")
	}
	if got := q.Get("duration"); got != "60" {
		t.Errorf("duration = %q, want %q", got, "60")
	}
	if !q.Has("raw") {
		t.Error("expected raw query to be present")
	}
}

// TestRandomSingleItem test a single item
func TestRandomSingleItem(t *testing.T) {
	s := []string{"cheese"}

	out := RandomItem(s)

	if out != "cheese" {
		t.Errorf("RandomItem() = %q, want %q (the only item in a single-item slice)", out, "cheese")
	}
}

// TestRandomSingleItem test a single item
func TestRandomEmptyItem(t *testing.T) {
	s := []string{}

	out := RandomItem(s)

	if out != "" {
		t.Errorf("RandomItem() = %q, want empty string for an empty string slice", out)
	}

	n := []int{}

	out2 := RandomItem(n)

	if out2 != 0 {
		t.Errorf("RandomItem() = %d, want 0 for an empty int slice", out2)
	}

	i := []any{}

	out3 := RandomItem(i)

	if out3 != nil {
		t.Errorf("RandomItem() = %#v, want nil for an empty interface slice", out3)
	}
}

// TestRandomMutate tests that RandomItem does not modify the original slice.
// Ensures the function operates non-destructively on input slices.
func TestRandomMutate(t *testing.T) {
	original := []int{1, 2, 3, 4}
	originalCopy := []int{1, 2, 3, 4}

	RandomItem(original)

	if !reflect.DeepEqual(original, originalCopy) {
		t.Errorf("RandomItem mutated the original slice: got %v, want %v", original, originalCopy)
	}
}

// TestRandomStruct get out what we expect
func TestRandomStruct(t *testing.T) {
	type RendomStructDemo struct {
		name string
		age  int
	}

	s := []RendomStructDemo{
		{name: "John", age: 20},
		{name: "Clara", age: 34},
	}

	out := RandomItem(s)

	if got := reflect.TypeFor[RendomStructDemo]().String(); got != "utils.RendomStructDemo" {
		t.Errorf("type = %q, want %q", got, "utils.RendomStructDemo")
	}

	if !slices.Contains(s, out) {
		t.Errorf("RandomItem() = %#v, not an item from the input slice", out)
	}
}

// TestDateToLayout tests the DateToLayout function with various input formats.
// It verifies that the function correctly converts date format strings to Go layout strings.
func TestDateToLayout(t *testing.T) {
	tests := []struct {
		In   string
		Want string
	}{
		{"YYYY-MM-DD", "2006-01-02"},
		{"YYYY/MM/DD", "2006/01/02"},
		{"YYYY:MM:DD", "2006:01:02"},
		{"YYYY MM DD", "2006 01 02"},
		{"YY M DDD", "06 1 Mon"},
		{"YY MMM DDDD", "06 Jan Monday"},
		{"YYYY MMMM DDDD", "2006 January Monday"},
		{"YYYYYY-MM-DD", "200606-01-02"},
		{"YYYY MM DD additional text", "2006 01 02 additional text"},
		{"", ""},
	}

	for _, test := range tests {
		result := DateToLayout(test.In)
		if result != test.Want {
			t.Errorf("DateToLayout(%q) = %q, want %q", test.In, result, test.Want)
		}
	}
}

// TestStringToColor checks if the StringToColor function consistently
// produces the same color for a given input string.
func TestStringToColor(t *testing.T) {
	in := "a sample string"

	a := StringToColor(in)
	b := StringToColor(in)

	if a.Hex != b.Hex {
		t.Errorf("colors differ for the same input: %q vs %q", a.Hex, b.Hex)
	}
	if len(a.Hex) != 7 {
		t.Fatalf("color = %q, want '#RRGGBB' format (7 chars)", a.Hex)
	}
	if a.Hex[:1] != "#" {
		t.Errorf("color = %q, want it to start with '#'", a.Hex)
	}
}

// TestColorContrast checks the contrast ratio calculation between different colors
// and verifies that the maximum contrast ratio is achieved between black and white.
func TestColorContrast(t *testing.T) {
	white := Color{R: 255, G: 255, B: 255}
	black := Color{R: 0, G: 0, B: 0}

	maxRatio := calculateContrastRatio(white, black)
	if maxRatio != 21 {
		t.Errorf("contrast ratio white/black = %v, want 21", maxRatio)
	}

	textWhite := calculateContrastRatio(white, black)
	textBlack := calculateContrastRatio(black, black)

	if textWhite <= textBlack {
		t.Errorf("white-on-black contrast (%v) should exceed black-on-black (%v)", textWhite, textBlack)
	}
}

// TestScaleBrightnessClamps checks that factors pushing channels outside 0-255
// are clamped rather than wrapping around.
func TestScaleBrightnessClamps(t *testing.T) {
	in := color.NRGBA{R: 200, G: 100, B: 0, A: 77}

	tests := []struct {
		name   string
		factor float64
		want   color.NRGBA
	}{
		{
			name:   "Above 255 clamps to 255",
			factor: 2,
			want:   color.NRGBA{R: 255, G: 200, B: 0, A: 77},
		},
		{
			name:   "Below 0 clamps to 0",
			factor: -1,
			want:   color.NRGBA{R: 0, G: 0, B: 0, A: 77},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := scaleBrightness(imaging.New(1, 1, in), tt.factor).NRGBAAt(0, 0)
			if got != tt.want {
				t.Errorf("scaleBrightness(%v, %v) = %v, want %v", in, tt.factor, got, tt.want)
			}
		})
	}
}

// TestBlurImageDims blurs a single-color image so every output pixel should be
// the input dimmed by blurredImageBrightnessFactor with alpha untouched.
func TestBlurImageDims(t *testing.T) {
	in := color.NRGBA{R: 255, G: 128, B: 3, A: 200}
	dim := func(v uint8) uint8 { return uint8(math.Round(float64(v) * blurredImageBrightnessFactor)) }
	want := color.NRGBA{R: dim(in.R), G: dim(in.G), B: dim(in.B), A: in.A}

	got, err := BlurImage(imaging.New(8, 8, in), 10, 0, 0)
	if err != nil {
		t.Fatalf("BlurImage returned error: %v", err)
	}

	bounds := got.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			c := color.NRGBAModel.Convert(got.At(x, y)).(color.NRGBA)
			if c != want {
				t.Fatalf("pixel (%d, %d) = %v, want %v", x, y, c, want)
			}
		}
	}
}

func TestIsSleepTime(t *testing.T) {
	tests := []struct {
		name           string
		sleepStartTime string
		sleepEndTime   string
		currentTime    time.Time
		want           bool
		wantErr        bool
	}{
		{
			name:           "Within sleep time",
			sleepStartTime: "2200",
			sleepEndTime:   "0600",
			currentTime:    time.Date(2023, 1, 1, 23, 0, 0, 0, time.UTC), // 23:00
			want:           true,
			wantErr:        false,
		},
		{
			name:           "Outside sleep time",
			sleepStartTime: "2200",
			sleepEndTime:   "0600",
			currentTime:    time.Date(2023, 1, 1, 12, 0, 0, 0, time.UTC), // 12:00
			want:           false,
			wantErr:        false,
		},
		{
			name:           "Invalid start time",
			sleepStartTime: "2500",
			sleepEndTime:   "0600",
			currentTime:    time.Date(2023, 1, 1, 12, 0, 0, 0, time.UTC),
			want:           false,
			wantErr:        true,
		},
		{
			name:           "Invalid end time",
			sleepStartTime: "2200",
			sleepEndTime:   "2500",
			currentTime:    time.Date(2023, 1, 1, 12, 0, 0, 0, time.UTC),
			want:           false,
			wantErr:        true,
		},
		{
			name:           "At start time",
			sleepStartTime: "2200",
			sleepEndTime:   "0600",
			currentTime:    time.Date(2023, 1, 1, 22, 0, 0, 0, time.UTC), // 22:00
			want:           true,
			wantErr:        false,
		},
		{
			name:           "At end time",
			sleepStartTime: "2200",
			sleepEndTime:   "0600",
			currentTime:    time.Date(2023, 1, 2, 6, 0, 0, 0, time.UTC), // 06:00 next day
			want:           false,
			wantErr:        false,
		},
		{
			name:           "outside of sleep time",
			sleepStartTime: "1000",
			sleepEndTime:   "1022",
			currentTime:    time.Date(2023, 1, 2, 10, 23, 0, 0, time.UTC), // 10:23
			want:           false,
			wantErr:        false,
		},
		{
			name:           "inside of sleep time",
			sleepStartTime: "1000",
			sleepEndTime:   "1022",
			currentTime:    time.Date(2023, 1, 2, 10, 21, 0, 0, time.UTC), // 10:21
			want:           true,
			wantErr:        false,
		},
		{
			name:           "overnight: in sleep time",
			sleepStartTime: "22",
			sleepEndTime:   "7",
			currentTime:    time.Date(2023, 1, 2, 2, 0o0, 0, 0, time.UTC), // 02:00
			want:           true,
			wantErr:        false,
		},

		{
			name:           "overnight: out of sleep time",
			sleepStartTime: "22",
			sleepEndTime:   "7",
			currentTime:    time.Date(2023, 1, 2, 8, 0o0, 0, 0, time.UTC), // 08:00
			want:           false,
			wantErr:        false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := IsSleepTime(test.sleepStartTime, test.sleepEndTime, test.currentTime)
			if (err != nil) != test.wantErr {
				t.Errorf("IsSleepTime() error = %v, wantErr %v", err, test.wantErr)
			}
			if got != test.want {
				t.Errorf("IsSleepTime() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestParseTimeString(t *testing.T) {
	tests := []struct {
		input    string
		expected string
		hasError bool
	}{
		{"1230", "12:30", false},
		{"0130", "01:30", false},
		{"2359", "23:59", false},
		{"0000", "00:00", false},
		{"130", "01:30", false},
		{"12:30", "12:30", false},
		{"1-30", "01:30", false},
		{"25:00", "", true},
		{"12:60", "", true},
		{"abcd", "", true},
		{"", "", true},
		{" ", "", true},
		{"730", "07:30", false},
		{"9:30", "09:30", false},
		{"19:30", "19:30", false},
		{"0930", "09:30", false},
		{"18", "18:00", false},
		{"5", "05:00", false},
		{"23", "23:00", false},
		{"9", "09:00", false},
		{"93015", "09:30", true},
		{"24", "", true},
		{"960", "09:60", true},
	}

	for _, test := range tests {
		parsed, err := parseTimeString(test.input)
		if test.hasError {
			if err == nil {
				t.Errorf("Expected error for input %s, but got none", test.input)
			}
		} else {
			if err != nil {
				t.Errorf("Unexpected error for input %s: %v", test.input, err)
			} else if parsed.Format("15:04") != test.expected {
				t.Errorf("For input %s, expected %s, but got %s", test.input, test.expected, parsed.Format("15:04"))
			}
		}
	}
}

// TestMergeQueries tests the MergeQueries function
func TestMergeQueries(t *testing.T) {
	// Test cases
	tests := []struct {
		name     string
		queryA   url.Values
		queryB   url.Values
		expected url.Values
	}{
		{
			name:     "Empty queries",
			queryA:   url.Values{},
			queryB:   url.Values{},
			expected: url.Values{},
		},
		{
			name:     "One empty query",
			queryA:   url.Values{"key": []string{"value"}},
			queryB:   url.Values{},
			expected: url.Values{"key": []string{"value"}},
		},
		{
			name:     "Distinct keys",
			queryA:   url.Values{"keyA": []string{"valueA"}},
			queryB:   url.Values{"keyB": []string{"valueB"}},
			expected: url.Values{"keyA": []string{"valueA"}, "keyB": []string{"valueB"}},
		},
		{
			name:     "Same keys",
			queryA:   url.Values{"key": []string{"valueA"}},
			queryB:   url.Values{"key": []string{"valueB"}},
			expected: url.Values{"key": []string{"valueB", "valueA"}},
		},
		{
			name:     "Multiple values per key",
			queryA:   url.Values{"key": []string{"valueA1", "valueA2"}},
			queryB:   url.Values{"key": []string{"valueB1", "valueB2"}},
			expected: url.Values{"key": []string{"valueB1", "valueB2", "valueA1", "valueA2"}},
		},
	}

	// Run tests
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := MergeQueries(tt.queryA, tt.queryB)

			// Compare lengths
			if len(result) != len(tt.expected) {
				t.Errorf("MergeQueries() got length %v, want %v", len(result), len(tt.expected))
			}

			// Compare values
			for key, expectedVals := range tt.expected {
				resultVals, exists := result[key]
				if !exists {
					t.Errorf("MergeQueries() missing key %v", key)
				}
				if len(resultVals) != len(expectedVals) {
					t.Errorf("MergeQueries() key %v got %v values, want %v", key, len(resultVals), len(expectedVals))
					continue
				}

				for i, val := range expectedVals {
					if resultVals[i] != val {
						t.Errorf("MergeQueries() key %v index %v got %v, want %v", key, i, resultVals[i], val)
					}
				}
			}
		})
	}
}

func TestParseSize(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    int64
		wantErr bool
	}{
		{
			name:    "Valid bytes",
			input:   "1024B",
			want:    1024,
			wantErr: false,
		},
		{
			name:    "Valid kilobytes",
			input:   "1KB",
			want:    1024,
			wantErr: false,
		},
		{
			name:    "Valid megabytes",
			input:   "1MB",
			want:    1024 * 1024,
			wantErr: false,
		},
		{
			name:    "Valid gigabytes",
			input:   "1GB",
			want:    1024 * 1024 * 1024,
			wantErr: false,
		},
		{
			name:    "Invalid format",
			input:   "1XB",
			wantErr: true,
		},
		{
			name:    "Empty string",
			input:   "",
			wantErr: true,
		},
		{
			name:    "Invalid number",
			input:   "abcKB",
			wantErr: true,
		},
		{
			name:    "With space",
			input:   "1 KB",
			want:    1024,
			wantErr: false,
		},
		{
			name:    "Lowercase units",
			input:   "1kb",
			want:    1024,
			wantErr: false,
		},
		{
			name:    "Mixed case",
			input:   "1Kb",
			want:    1024,
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseSize(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseSize() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("ParseSize() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAssetWeight(t *testing.T) {
	tests := []struct {
		name      string
		asset     AssetWithWeighting
		wantRatio float64 // relative to base (Penalty=1)
	}{
		{
			name: "Normal penalty",
			asset: AssetWithWeighting{
				Weight:  100,
				Penalty: 1.0,
			},
			wantRatio: 1.0,
		},
		{
			name: "Half penalty",
			asset: AssetWithWeighting{
				Weight:  100,
				Penalty: 0.5,
			},
			wantRatio: 0.5,
		},
		{
			name: "Double penalty",
			asset: AssetWithWeighting{
				Weight:  100,
				Penalty: 2.0,
			},
			wantRatio: 2.0,
		},
		{
			name: "Zero penalty defaults",
			asset: AssetWithWeighting{
				Weight:  100,
				Penalty: 0,
			},
			wantRatio: 1.0,
		},
		{
			name: "Negative penalty defaults",
			asset: AssetWithWeighting{
				Weight:  100,
				Penalty: -1,
			},
			wantRatio: 1.0,
		},
	}

	base := assetWeight(AssetWithWeighting{
		Weight:  100,
		Penalty: 1.0,
	})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := assetWeight(tt.asset)
			want := base * tt.wantRatio

			if math.Abs(got-want) > 0.0001 {
				t.Errorf("assetWeight() = %f, want %f", got, want)
			}
		})
	}
}

func TestCalculateTotalWeight(t *testing.T) {
	tests := []struct {
		name   string
		assets []AssetWithWeighting
	}{
		{
			name: "Single asset",
			assets: []AssetWithWeighting{
				{Weight: 10, Penalty: 1.0},
			},
		},
		{
			name: "Multiple assets equal weight",
			assets: []AssetWithWeighting{
				{Weight: 10, Penalty: 1.0},
				{Weight: 10, Penalty: 1.0},
				{Weight: 10, Penalty: 1.0},
			},
		},
		{
			name: "Mixed penalties",
			assets: []AssetWithWeighting{
				{Weight: 10, Penalty: 1.0},
				{Weight: 10, Penalty: 0.5},
				{Weight: 10, Penalty: 2.0},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var expected float64
			for _, a := range tt.assets {
				expected += assetWeight(a)
			}

			got := calculateTotalWeight(tt.assets)

			if math.Abs(got-expected) > 0.0001 {
				t.Errorf("calculateTotalWeight() = %f, want %f", got, expected)
			}
		})
	}
}

func TestWeightedRandomItem(t *testing.T) {
	tests := []struct {
		name       string
		assets     []AssetWithWeighting
		expectMore string
		expectLess string
	}{
		{
			name: "Penalty reduces selection",
			assets: []AssetWithWeighting{
				{
					Asset:   WeightedAsset{ID: "A"},
					Weight:  100,
					Penalty: 1.0,
				},
				{
					Asset:   WeightedAsset{ID: "B"},
					Weight:  100,
					Penalty: 0.25,
				},
			},
			expectMore: "A",
			expectLess: "B",
		},
		{
			name: "Higher penalty increases selection",
			assets: []AssetWithWeighting{
				{
					Asset:   WeightedAsset{ID: "A"},
					Weight:  100,
					Penalty: 2.0,
				},
				{
					Asset:   WeightedAsset{ID: "B"},
					Weight:  100,
					Penalty: 1.0,
				},
			},
			expectMore: "A",
			expectLess: "B",
		},
	}

	const iterations = 50_000

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			counts := make(map[string]int)

			for range iterations {
				a := WeightedRandomItem(tt.assets)
				counts[a.ID]++
			}

			if counts[tt.expectMore] <= counts[tt.expectLess] {
				t.Errorf(
					"expected %s to be selected more often than %s (%d vs %d)",
					tt.expectMore,
					tt.expectLess,
					counts[tt.expectMore],
					counts[tt.expectLess],
				)
			}
		})
	}
}

func TestWeightedRandomItem_EdgeCases(t *testing.T) {
	tests := []struct {
		name   string
		assets []AssetWithWeighting
		wantID string
	}{
		{
			name:   "Empty slice",
			assets: nil,
			wantID: "",
		},
		{
			name: "Single asset",
			assets: []AssetWithWeighting{
				{
					Asset:   WeightedAsset{ID: "only"},
					Weight:  1,
					Penalty: 1.0,
				},
			},
			wantID: "only",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := WeightedRandomItem(tt.assets)
			if got.ID != tt.wantID {
				t.Errorf("WeightedRandomItem() = %q, want %q", got.ID, tt.wantID)
			}
		})
	}
}

func TestSanitizeClassName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "Empty string",
			input:    "",
			expected: "",
		},
		{
			name:     "Whitespace only",
			input:    "   ",
			expected: "",
		},
		{
			name:     "Leading and trailing whitespace",
			input:    "  valid-class-name  ",
			expected: "valid-class-name",
		},
		{
			name:     "Multiple internal spaces",
			input:    "parent   child",
			expected: "parent---child", // multiple hyphens expected with current implementation
		},
		{
			name:     "Uppercase is lowercased",
			input:    "ParentChild",
			expected: "parentchild",
		},
		{
			name:     "Valid class name",
			input:    "valid-class-name",
			expected: "valid-class-name",
		},
		{
			name:     "Valid class name with slashes",
			input:    "parent/child/grandchild",
			expected: "parent/child/grandchild",
		},
		{
			name:     "Valid class name with slashes and spaces",
			input:    "parent/child/grand child",
			expected: "parent/child/grand-child",
		},
		{
			name:     "Class name with special characters, slashes and spaces",
			input:    "parent/!child/grand@c$$$$$hild",
			expected: "parent/child/grandchild",
		},
		{
			name:     "Consecutive slashes preserved",
			input:    "a//b///c",
			expected: "a//b///c",
		},
		{
			name:     "Mixed separators",
			input:    "foo_bar/baz-qux",
			expected: "foo_bar/baz-qux",
		},
		{
			name:     "Leading digits",
			input:    "123abc",
			expected: "123abc",
		},
		{
			name:     "Digits and special characters",
			input:    "123!@#abc",
			expected: "123abc",
		},
		{
			name:     "Emoji and unicode removed",
			input:    "hello🌟world",
			expected: "helloworld",
		},
		{
			name:     "Accented characters removed",
			input:    "niño/ação",
			expected: "nio/ao",
		},
		{
			name:     "Everything invalid collapses to empty",
			input:    "!@#$%^&*()",
			expected: "",
		},
		{
			name:     "Leading and trailing hyphens removed",
			input:    "-parent-child-",
			expected: "parent-child",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SanitizeClassName(tt.input)
			if got != tt.expected {
				t.Errorf("SanitizeClassName(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestContainsWholeWord(t *testing.T) {
	tests := []struct {
		name string
		a    string
		b    string
		want bool
	}{
		{
			name: "Exact match",
			a:    "Canon",
			b:    "Canon",
			want: true,
		},
		{
			name: "Whole word at start",
			a:    "Canon",
			b:    "Canon D90 X",
			want: true,
		},
		{
			name: "Whole word in middle",
			a:    "D90",
			b:    "Canon D90 X",
			want: true,
		},
		{
			name: "Whole word at end",
			a:    "X",
			b:    "Canon D90 X",
			want: true,
		},
		{
			name: "Case insensitive match",
			a:    "canon",
			b:    "Canon D90",
			want: true,
		},
		{
			name: "Substring only (not whole word)",
			a:    "Canon",
			b:    "Canonic D90",
			want: false,
		},
		{
			name: "Substring inside word",
			a:    "D9",
			b:    "D90",
			want: false,
		},
		{
			name: "Word followed by punctuation",
			a:    "Canon",
			b:    "Canon, D90",
			want: true,
		},
		{
			name: "Word preceded by punctuation",
			a:    "Canon",
			b:    "(Canon) D90",
			want: true,
		},
		{
			name: "Hyphenated word (boundary break)",
			a:    "Canon",
			b:    "Canon-D90",
			want: true,
		},
		{
			name: "Underscore treated as word char",
			a:    "Canon",
			b:    "Canon_D90",
			want: false,
		},
		{
			name: "Multiple occurrences",
			a:    "Canon",
			b:    "Canon D90 Canon",
			want: true,
		},
		{
			name: "No match at all",
			a:    "Nikon",
			b:    "Canon D90",
			want: false,
		},
		{
			name: "Empty search string",
			a:    "",
			b:    "Canon D90",
			want: false,
		},
		{
			name: "Empty target string",
			a:    "Canon",
			b:    "",
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ContainsWholeWord(tt.a, tt.b)
			if got != tt.want {
				t.Errorf(
					"ContainsWholeWord(%q, %q) = %v, want %v",
					tt.a, tt.b, got, tt.want,
				)
			}
		})
	}
}

func TestBlurImageSize(t *testing.T) {
	tests := []struct {
		name   string
		size   image.Point
		amount int
		client image.Point
		want   image.Point
	}{
		{name: "strong blur", size: image.Pt(720, 540), amount: 10, want: image.Pt(312, 234)},
		{name: "stronger blur shrinks more", size: image.Pt(720, 540), amount: 20, want: image.Pt(156, 117)},
		{name: "larger image shrinks to the same size", size: image.Pt(1440, 1080), amount: 20, want: image.Pt(156, 117)},
		{name: "portrait", size: image.Pt(540, 720), amount: 20, want: image.Pt(117, 156)},
		{name: "strong blur, smaller than the client", size: image.Pt(720, 540), amount: 20, client: image.Pt(360, 270), want: image.Pt(156, 117)},
		{name: "strong blur, already fits the client", size: image.Pt(360, 270), amount: 20, client: image.Pt(480, 270), want: image.Pt(156, 117)},
		{name: "weak blur", size: image.Pt(720, 540), amount: 2, want: image.Pt(720, 540)},
		{name: "weak blur, larger than the client, wide", size: image.Pt(720, 540), amount: 2, client: image.Pt(360, 300), want: image.Pt(360, 270)},
		{name: "weak blur, larger than the client, tall", size: image.Pt(720, 1280), amount: 2, client: image.Pt(1920, 1080), want: image.Pt(608, 1080)},
		{name: "smaller than the client", size: image.Pt(120, 90), amount: 10, client: image.Pt(1920, 1080), want: image.Pt(120, 90)},
		{name: "no blur", size: image.Pt(720, 540), amount: 0, want: image.Pt(720, 540)},
		{name: "negative blur", size: image.Pt(720, 540), amount: -10, want: image.Pt(720, 540)},
		{name: "extremely tall image", size: image.Pt(10, 10_000), amount: 10, client: image.Pt(1920, 1080), want: image.Pt(1, 390)},
		{name: "extremely wide image", size: image.Pt(10_000, 10), amount: 10, client: image.Pt(1920, 1080), want: image.Pt(390, 1)},
		{name: "extreme blur", size: image.Pt(720, 540), amount: 1_000_000, want: image.Pt(1, 1)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			img := image.NewNRGBA(image.Rectangle{Max: tt.size})

			blurred, err := BlurImage(img, tt.amount, tt.client.X, tt.client.Y)
			if err != nil {
				t.Fatalf("BlurImage() error = %v", err)
			}

			if got := blurred.Bounds().Size(); got != tt.want {
				t.Errorf("size = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCanSendUnmodified(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))

	var jpegImg, pngImg bytes.Buffer
	if err := jpeg.Encode(&jpegImg, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&pngImg, img); err != nil {
		t.Fatal(err)
	}

	jxlImg, err := os.ReadFile("testdata/codestream.jxl")
	if err != nil {
		t.Fatal(err)
	}
	webpImg, err := os.ReadFile("testdata/preview.webp")
	if err != nil {
		t.Fatal(err)
	}

	jxl, webp := []string{kiosk.MimeTypeJxl}, []string{kiosk.MimeTypeWebp}

	tests := []struct {
		name       string
		imgBytes   []byte
		isOriginal bool
		extra      []string
		want       bool
	}{
		{name: "JPEG preview", imgBytes: jpegImg.Bytes(), want: true},
		{name: "PNG preview", imgBytes: pngImg.Bytes()},
		{name: "JPEG original", imgBytes: jpegImg.Bytes(), isOriginal: true},
		{name: "JXL preview", imgBytes: jxlImg},
		{name: "JXL preview to a client that supports JXL", imgBytes: jxlImg, extra: jxl, want: true},
		{name: "JXL original to a client that supports JXL", imgBytes: jxlImg, isOriginal: true, extra: jxl},
		{name: "WebP preview", imgBytes: webpImg},
		{name: "WebP preview to a client that supports WebP", imgBytes: webpImg, extra: webp, want: true},
		{name: "WebP original to a client that supports WebP", imgBytes: webpImg, isOriginal: true, extra: webp},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, imageMime, decodeErr := BytesToImage(tt.imgBytes, tt.isOriginal)
			if decodeErr != nil {
				t.Fatalf("BytesToImage() error = %v", decodeErr)
			}

			if got := CanSendUnmodified(imageMime, tt.isOriginal, tt.extra); got != tt.want {
				t.Errorf("CanSendUnmodified(%q, %v, %q) = %v, want %v", imageMime, tt.isOriginal, tt.extra, got, tt.want)
			}
		})
	}
}

func TestCanSendWithoutDecoding(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))

	var jpegImg, pngImg bytes.Buffer
	if err := jpeg.Encode(&jpegImg, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&pngImg, img); err != nil {
		t.Fatal(err)
	}
	full := jpegImg.Bytes()

	jxlImg, err := os.ReadFile("testdata/codestream.jxl")
	if err != nil {
		t.Fatal(err)
	}
	webpImg, err := os.ReadFile("testdata/preview.webp")
	if err != nil {
		t.Fatal(err)
	}

	jxl, webp := []string{kiosk.MimeTypeJxl}, []string{kiosk.MimeTypeWebp}

	tests := []struct {
		name       string
		imgBytes   []byte
		isOriginal bool
		extra      []string
		client     image.Point
		want       bool
	}{
		{name: "JPEG preview", imgBytes: full, want: true},
		{name: "JPEG preview that fits the client", imgBytes: full, client: image.Pt(8, 8), want: true},
		{name: "JPEG preview larger than the client", imgBytes: full, client: image.Pt(4, 4)},
		{name: "truncated JPEG preview", imgBytes: full[:len(full)-10]},
		{name: "JPEG original", imgBytes: full, isOriginal: true},
		{name: "PNG preview", imgBytes: pngImg.Bytes()},
		{name: "JXL preview", imgBytes: jxlImg},
		{name: "JXL preview to a client that supports JXL", imgBytes: jxlImg, extra: jxl, want: true},
		{name: "JXL preview that fits the client", imgBytes: jxlImg, extra: jxl, client: image.Pt(64, 43), want: true},
		{name: "JXL preview larger than the client", imgBytes: jxlImg, extra: jxl, client: image.Pt(32, 32)},
		{name: "WebP preview", imgBytes: webpImg},
		{name: "WebP preview to a client that supports WebP", imgBytes: webpImg, extra: webp, want: true},
		{name: "WebP preview larger than the client", imgBytes: webpImg, extra: webp, client: image.Pt(32, 32)},
		{name: "truncated WebP preview", imgBytes: webpImg[:len(webpImg)-10], extra: webp},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, got := CanSendWithoutDecoding(tt.imgBytes, tt.isOriginal, tt.extra, tt.client.X, tt.client.Y); got != tt.want {
				t.Errorf("CanSendWithoutDecoding() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestOptimizeImage(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 720, 540))

	tests := []struct {
		name   string
		client image.Point
		want   image.Point
	}{
		{name: "no client size", client: image.Pt(0, 0), want: image.Pt(720, 540)},
		{name: "no client width", client: image.Pt(0, 270), want: image.Pt(720, 540)},
		{name: "negative client size", client: image.Pt(-360, -270), want: image.Pt(720, 540)},
		{name: "smaller than the client", client: image.Pt(1920, 1080), want: image.Pt(720, 540)},
		{name: "same size as the client", client: image.Pt(720, 540), want: image.Pt(720, 540)},
		{name: "wider than the client", client: image.Pt(360, 1080), want: image.Pt(360, 270)},
		{name: "taller than the client", client: image.Pt(1920, 270), want: image.Pt(360, 270)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := OptimizeImage(img, tt.client.X, tt.client.Y)
			if err != nil {
				t.Fatalf("OptimizeImage() error = %v", err)
			}

			if size := got.Bounds().Size(); size != tt.want {
				t.Errorf("size = %v, want %v", size, tt.want)
			}

			wantSame := tt.want == img.Bounds().Size()
			if same := got == img; same != wantSame {
				t.Errorf("returned the input image = %v, want %v", same, wantSame)
			}
		})
	}
}
