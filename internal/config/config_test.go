package config

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"charm.land/log/v2"

	"github.com/damongolding/immich-kiosk/internal/kiosk"
	"github.com/labstack/echo/v5"
)

// TestConfigWithOverrides testing whether ImmichURL and ImmichApiKey are immutable
func TestImmichURLImmichApiKeyImmutability(t *testing.T) {
	originalURL := "https://my-server.com"
	originalAPI := "123456"
	originalUsersAPIKeys := map[string]string{"default": "123456"}

	c := New()
	c.ImmichURL = originalURL
	c.ImmichAPIKey = originalAPI
	c.ImmichUsersAPIKeys = originalUsersAPIKeys

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	q := req.URL.Query()
	q.Add("immich_url", "https://my-new-server.com")
	q.Add("immich_api_key", "9999")
	q.Add("immich_users_api_keys", "{\"user1\": \"9999\"}")

	req.URL.RawQuery = q.Encode()

	rec := httptest.NewRecorder()

	echoContenx := e.NewContext(req, rec)

	err := c.ConfigWithOverrides(echoContenx.QueryParams(), echoContenx)
	if err != nil {
		t.Errorf("ConfigWithOverrides should not return an error: %v", err)
	}

	if c.ImmichURL != originalURL {
		t.Errorf("ImmichURL field was allowed to be changed: got %q, want %q", c.ImmichURL, originalURL)
	}
	if c.ImmichAPIKey != originalAPI {
		t.Errorf("ImmichAPIKey field was allowed to be changed: got %q, want %q", c.ImmichAPIKey, originalAPI)
	}
	if !reflect.DeepEqual(c.ImmichUsersAPIKeys, originalUsersAPIKeys) {
		t.Errorf("ImmichUsersAPIKeys field was allowed to be changed: got %v, want %v", c.ImmichUsersAPIKeys, originalUsersAPIKeys)
	}
}

// TestImmichURLImmichMultiplePerson tests the addition of multiple persons to the config
func TestImmichURLImmichMultiplePerson(t *testing.T) {
	c := New()

	e := echo.New()

	q := make(url.Values)
	q.Add("person", "bea")
	q.Add("person", "laura")

	req := httptest.NewRequest(http.MethodGet, "/?"+q.Encode(), nil)
	rec := httptest.NewRecorder()

	echoContenx := e.NewContext(req, rec)

	t.Log("Trying to add:", echoContenx.QueryParams())

	err := c.ConfigWithOverrides(echoContenx.QueryParams(), echoContenx)
	if err != nil {
		t.Errorf("ConfigWithOverrides should not return an error: %v", err)
	}

	if got := len(c.People); got != 2 {
		t.Errorf("Expected 2 people to be added: got %d, want 2 (%v)", got, c.People)
	}
	if !slices.Contains(c.People, "bea") {
		t.Errorf("Expected 'bea' to be added to Person slice: got %v", c.People)
	}
	if !slices.Contains(c.People, "laura") {
		t.Errorf("Expected 'laura' to be added to Person slice: got %v", c.People)
	}
}

// TestMalformedURLs testing urls without scheme or ports
func TestMalformedURLs(t *testing.T) {
	tests := []struct {
		URL  string
		Want string
	}{
		{URL: "nope", Want: defaultScheme + "nope"},
		{URL: "192.168.1.1", Want: defaultScheme + "192.168.1.1"},
		{URL: "192.168.1.1:1234", Want: defaultScheme + "192.168.1.1:1234"},
		{URL: "https://192.168.1.1:1234", Want: "https://192.168.1.1:1234"},
		{URL: "nope:32", Want: defaultScheme + "nope:32"},
	}

	for _, test := range tests {
		t.Run(test.URL, func(t *testing.T) {
			t.Setenv("KIOSK_IMMICH_URL", test.URL)
			t.Setenv("KIOSK_IMMICH_API_KEY", "12345")

			c := New()

			err := c.Load()
			if err != nil {
				t.Errorf("Config load should not return an error: %v", err)
			}

			if c.ImmichURL != test.Want {
				t.Errorf("ImmichURL = %q, want %q", c.ImmichURL, test.Want)
			}
		})
	}
}

// TestImmichURLImmichMultipleAlbum tests the addition and overriding of multiple albums in the config
func TestImmichURLImmichMultipleAlbum(t *testing.T) {
	// configWithBase
	configWithBase := New()
	configWithBase.Albums = []string{"BASE_ALBUM"}

	e := echo.New()

	q := make(url.Values)
	q.Add("album", "ALBUM_1")
	q.Add("album", "ALBUM_2")

	req := httptest.NewRequest(http.MethodGet, "/?"+q.Encode(), nil)
	rec := httptest.NewRecorder()

	echoContenx := e.NewContext(req, rec)

	t.Log("Trying to add:", echoContenx.QueryParams())

	err := configWithBase.ConfigWithOverrides(echoContenx.QueryParams(), echoContenx)
	if err != nil {
		t.Errorf("ConfigWithOverrides should not return an error: %v", err)
	}

	t.Log("album", configWithBase.Albums)

	if slices.Contains(configWithBase.Albums, "BASE_ALBUM") {
		t.Errorf("BASE_ALBUM should not be present: got %v", configWithBase.Albums)
	}
	if got := len(configWithBase.Albums); got != 2 {
		t.Errorf("Expected 2 albums to be added: got %d, want 2 (%v)", got, configWithBase.Albums)
	}
	if !slices.Contains(configWithBase.Albums, "ALBUM_1") {
		t.Errorf("ALBUM_1 should be present: got %v", configWithBase.Albums)
	}
	if !slices.Contains(configWithBase.Albums, "ALBUM_2") {
		t.Errorf("ALBUM_2 should be present: got %v", configWithBase.Albums)
	}

	// configWithoutBase
	configWithoutBase := New()

	q = make(url.Values)
	q.Add("album", "ALBUM_1")
	q.Add("album", "ALBUM_2")

	req = httptest.NewRequest(http.MethodGet, "/?"+q.Encode(), nil)
	rec = httptest.NewRecorder()

	echoContenx = e.NewContext(req, rec)

	t.Log("Trying to add:", echoContenx.QueryParams())

	err = configWithoutBase.ConfigWithOverrides(echoContenx.QueryParams(), echoContenx)
	if err != nil {
		t.Errorf("ConfigWithOverrides should not return an error: %v", err)
	}

	t.Log("album", configWithoutBase.Albums)

	if got := len(configWithoutBase.Albums); got != 2 {
		t.Errorf("Expected 2 albums to be added: got %d, want 2 (%v)", got, configWithoutBase.Albums)
	}
	if !slices.Contains(configWithoutBase.Albums, "ALBUM_1") {
		t.Errorf("ALBUM_1 should be present: got %v", configWithoutBase.Albums)
	}
	if !slices.Contains(configWithoutBase.Albums, "ALBUM_2") {
		t.Errorf("ALBUM_2 should be present: got %v", configWithoutBase.Albums)
	}

	// configWithBaseOnly
	configWithBaseOnly := New()
	configWithBaseOnly.Albums = []string{"BASE_ALBUM_1", "BASE_ALBUM_2"}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	rec = httptest.NewRecorder()

	echoContenx = e.NewContext(req, rec)

	err = configWithBaseOnly.ConfigWithOverrides(echoContenx.QueryParams(), echoContenx)
	if err != nil {
		t.Errorf("ConfigWithOverrides should not return an error: %v", err)
	}

	t.Log("album", configWithBaseOnly.Albums)

	if got := len(configWithBaseOnly.Albums); got != 2 {
		t.Errorf("Base albums should persist: got %d, want 2 (%v)", got, configWithBaseOnly.Albums)
	}
	if !slices.Contains(configWithBaseOnly.Albums, "BASE_ALBUM_1") {
		t.Errorf("BASE_ALBUM_1 should be present: got %v", configWithBaseOnly.Albums)
	}
	if !slices.Contains(configWithBaseOnly.Albums, "BASE_ALBUM_2") {
		t.Errorf("BASE_ALBUM_2 should be present: got %v", configWithBaseOnly.Albums)
	}
}

func TestAlbumAndPerson(t *testing.T) {
	testCases := []struct {
		name           string
		inputAlbum     []string
		inputPerson    []string
		expectedAlbum  []string
		expectedPerson []string
	}{
		{
			name:           "No empty values",
			inputAlbum:     []string{"album1", "album2"},
			inputPerson:    []string{"person1", "person2"},
			expectedAlbum:  []string{"album1", "album2"},
			expectedPerson: []string{"person1", "person2"},
		},
		{
			name:           "Empty values in album",
			inputAlbum:     []string{"album1", "", "album2", ""},
			inputPerson:    []string{"person1", "person2"},
			expectedAlbum:  []string{"album1", "album2"},
			expectedPerson: []string{"person1", "person2"},
		},
		{
			name:           "Empty values in person",
			inputAlbum:     []string{"album1", "album2"},
			inputPerson:    []string{"", "person1", "", "person2"},
			expectedAlbum:  []string{"album1", "album2"},
			expectedPerson: []string{"person1", "person2"},
		},
		{
			name:           "Empty values in both",
			inputAlbum:     []string{"", "album1", "", "album2"},
			inputPerson:    []string{"person1", "", "", "person2"},
			expectedAlbum:  []string{"album1", "album2"},
			expectedPerson: []string{"person1", "person2"},
		},
		{
			name:           "All empty values",
			inputAlbum:     []string{"", "", ""},
			inputPerson:    []string{"", "", ""},
			expectedAlbum:  []string{},
			expectedPerson: []string{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			c := &Config{
				Albums: tc.inputAlbum,
				People: tc.inputPerson,
			}

			c.checkAssetBuckets()

			if !reflect.DeepEqual(c.Albums, tc.expectedAlbum) {
				t.Errorf("Albums = %#v, want %#v", c.Albums, tc.expectedAlbum)
			}
			if !reflect.DeepEqual(c.People, tc.expectedPerson) {
				t.Errorf("People = %#v, want %#v", c.People, tc.expectedPerson)
			}
		})
	}
}

// TestDisableURLQueriesStillBindsClientData tests that client data is bound when URL queries are disabled
func TestDisableURLQueriesStillBindsClientData(t *testing.T) {
	c := New()
	c.Duration = 600
	c.Kiosk.DisableURLQueries = true

	e := echo.New()

	form := make(url.Values)
	form.Add("client_width", "1280")
	form.Add("client_height", "800")
	form.Add("duration", "5")

	req := httptest.NewRequest(http.MethodPost, "/asset/new", strings.NewReader(form.Encode()))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	rec := httptest.NewRecorder()

	echoContenx := e.NewContext(req, rec)

	formValues, err := echoContenx.FormValues()
	if err != nil {
		t.Errorf("FormValues should not return an error: %v", err)
	}

	err = c.ConfigWithOverrides(formValues, echoContenx)
	if err != nil {
		t.Errorf("ConfigWithOverrides should not return an error: %v", err)
	}

	if c.ClientData.Width != 1280 {
		t.Errorf("ClientData.Width = %d, want 1280 (client width should be bound)", c.ClientData.Width)
	}
	if c.ClientData.Height != 800 {
		t.Errorf("ClientData.Height = %d, want 800 (client height should be bound)", c.ClientData.Height)
	}
	if c.Duration != 600 {
		t.Errorf("Duration = %d, want 600 (should not be overridden)", c.Duration)
	}
}

func TestCheckWeatherLocations(t *testing.T) {
	tests := []struct {
		name     string
		config   *Config
		expected string
	}{
		{
			name: "All fields present",
			config: &Config{
				Weather: WeatherConfig{
					Locations: []WeatherLocation{
						{Name: "City", Lat: "123", Lon: "456", API: "abc123"},
					},
				},
			},
			expected: "",
		},
		{
			name: "Missing name",
			config: &Config{
				Weather: WeatherConfig{
					Locations: []WeatherLocation{
						{Lat: "123", Lon: "456", API: "abc123"},
					},
				},
			},
			expected: "Weather location is missing required fields: name",
		},
		{
			name: "Missing latitude",
			config: &Config{
				Weather: WeatherConfig{
					Locations: []WeatherLocation{
						{Name: "City", Lon: "456", API: "abc123"},
					},
				},
			},
			expected: "Weather location is missing required fields: latitude",
		},
		{
			name: "Missing longitude",
			config: &Config{
				Weather: WeatherConfig{
					Locations: []WeatherLocation{{Name: "City", Lat: "123", API: "abc123"}},
				},
			},
			expected: "Weather location is missing required fields: longitude",
		},
		{
			name: "Missing API key",
			config: &Config{
				Weather: WeatherConfig{
					Locations: []WeatherLocation{{Name: "City", Lat: "123", Lon: "456"}},
				},
			},
			expected: "Weather location is missing required fields: API key",
		},
		{
			name: "Multiple missing fields",
			config: &Config{
				Weather: WeatherConfig{
					Locations: []WeatherLocation{{Name: "City"}},
				},
			},
			expected: "Weather location is missing required fields: latitude, longitude, API key",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			log.SetOutput(&buf)
			defer log.SetOutput(os.Stderr)

			tt.config.checkWeatherLocations()

			output := strings.TrimSpace(buf.String())
			if tt.expected == "" && output != "" {
				t.Errorf("expected no log output, got %q", output)
			}
			if tt.expected != "" && output == "" {
				t.Error("expected log output, got none")
			}
		})
	}
}

func TestConfig_checkIDs(t *testing.T) {
	tests := []struct {
		name          string
		key           string
		ids           []string
		allowSuffix   bool
		allowKeywords bool
		wantWarn      bool
		wantValues    []string // ids expected to appear in the warning output
	}{
		{
			name:          "valid uuid",
			key:           "album_ids",
			ids:           []string{"550e8400-e29b-41d4-a716-446655440000"},
			allowSuffix:   true,
			allowKeywords: true,
			wantWarn:      false,
		},
		{
			name:          "valid uuid with suffix",
			key:           "album_ids",
			ids:           []string{"550e8400-e29b-41d4-a716-446655440000@user"},
			allowSuffix:   true,
			allowKeywords: true,
			wantWarn:      false,
		},
		{
			name:          "valid uuid with invalid suffix",
			key:           "album_ids",
			ids:           []string{"550e8400-e29b-41d4-a716-446655440000@"},
			allowSuffix:   true,
			allowKeywords: true,
			wantWarn:      true,
		},
		{
			name:          "keyword all",
			key:           "album_ids",
			ids:           []string{kiosk.AlbumKeywordAll},
			allowSuffix:   true,
			allowKeywords: true,
			wantWarn:      false,
		},
		{
			name: "keyword owned/shared/favourites/favorites",
			key:  "album_ids",
			ids: []string{
				kiosk.AlbumKeywordOwned,
				kiosk.AlbumKeywordShared,
				kiosk.AlbumKeywordFavourites,
				kiosk.AlbumKeywordFavorites,
			},
			allowSuffix:   true,
			allowKeywords: true,
			wantWarn:      false,
		},
		{
			name:          "invalid id",
			key:           "album_ids",
			ids:           []string{"not-a-uuid"},
			allowSuffix:   true,
			allowKeywords: true,
			wantWarn:      true,
			wantValues:    []string{"not-a-uuid"},
		},
		{
			name:          "mixed valid and invalid",
			key:           "person_ids",
			ids:           []string{"550e8400-e29b-41d4-a716-446655440000", "garbage", kiosk.AlbumKeywordAll},
			allowSuffix:   true,
			allowKeywords: true,
			wantWarn:      true,
			wantValues:    []string{"garbage"},
		},
		{
			name: "keywords",
			key:  "albums",
			ids: []string{
				kiosk.AlbumKeywordAll,
				kiosk.AlbumKeywordFavorites,
				kiosk.AlbumKeywordFavourites,
				kiosk.AlbumKeywordOwned,
				kiosk.AlbumKeywordShared,
				kiosk.PersonKeywordAll,
			},
			allowSuffix:   true,
			allowKeywords: true,
			wantWarn:      false,
		},
		{
			name: "keywords with suffix",
			key:  "albums",
			ids: []string{
				kiosk.AlbumKeywordAll + "@user",
				kiosk.AlbumKeywordFavorites + "@user",
				kiosk.AlbumKeywordFavourites + "@user",
				kiosk.AlbumKeywordOwned + "@user",
				kiosk.AlbumKeywordShared + "@user",
				kiosk.PersonKeywordAll + "@user",
			},
			allowSuffix:   true,
			allowKeywords: true,
			wantWarn:      false,
		},
		{
			name: "keywords with suffix but no user",
			key:  "albums",
			ids: []string{
				kiosk.AlbumKeywordAll + "@",
				kiosk.AlbumKeywordFavorites + "@",
				kiosk.AlbumKeywordFavourites + "@",
				kiosk.AlbumKeywordOwned + "@",
				kiosk.AlbumKeywordShared + "@",
				kiosk.PersonKeywordAll + "@",
			},
			allowSuffix:   true,
			allowKeywords: true,
			wantWarn:      true,
		},
		{
			name: "keywords with suffix",
			key:  "albums",
			ids: []string{
				kiosk.AlbumKeywordAll + "@user",
				kiosk.AlbumKeywordFavorites + "@user",
				kiosk.AlbumKeywordFavourites + "@user",
				kiosk.AlbumKeywordOwned + "@user",
				kiosk.AlbumKeywordShared + "@user",
				kiosk.PersonKeywordAll + "@user",
			},
			allowSuffix:   true,
			allowKeywords: true,
			wantWarn:      false,
		},

		{
			name:          "empty slice",
			key:           "album_ids",
			ids:           []string{},
			allowSuffix:   true,
			allowKeywords: true,
			wantWarn:      false,
		},
		{
			name:          "excluded album with suffix",
			key:           "excluded_albums",
			ids:           []string{"550e8400-e29b-41d4-a716-446655440000@user"},
			allowSuffix:   false,
			allowKeywords: false,
			wantWarn:      true,
		},
		{
			name:          "keyword rejected when keywords disallowed",
			key:           "excluded_albums",
			ids:           []string{kiosk.AlbumKeywordAll},
			allowSuffix:   false,
			allowKeywords: false,
			wantWarn:      true,
			wantValues:    []string{kiosk.AlbumKeywordAll},
		},
		{
			name:          "person keyword rejected when keywords disallowed",
			key:           "excluded_people",
			ids:           []string{kiosk.PersonKeywordAll},
			allowSuffix:   false,
			allowKeywords: false,
			wantWarn:      true,
			wantValues:    []string{kiosk.PersonKeywordAll},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			log.SetOutput(&buf)
			defer log.SetOutput(os.Stderr)

			c := &Config{}
			c.checkIDs(tt.key, tt.ids, tt.allowSuffix, tt.allowKeywords)

			out := buf.String()

			if tt.wantWarn && !strings.Contains(out, "WARN") {
				t.Errorf("expected warning log, got none. output: %q", out)
			}
			if !tt.wantWarn && strings.Contains(out, "WARN") {
				t.Errorf("expected no warning log, got: %q", out)
			}
			for _, v := range tt.wantValues {
				if !strings.Contains(out, v) {
					t.Errorf("expected log output to contain %q, got: %q", v, out)
				}
			}
		})
	}
}

func TestCheckTimelines(t *testing.T) {
	tests := []struct {
		name      string
		timelines []string
		apiKeys   map[string]string
		want      []string
	}{
		{
			name:      "nil timelines is a no-op",
			timelines: nil,
			apiKeys:   map[string]string{"alice": "key-a"},
			want:      nil,
		},
		{
			name:      "empty timelines is a no-op",
			timelines: []string{},
			apiKeys:   map[string]string{"alice": "key-a"},
			want:      []string{},
		},
		{
			name:      "all users valid",
			timelines: []string{"alice", "bob"},
			apiKeys:   map[string]string{"alice": "key-a", "bob": "key-b"},
			want:      []string{"alice", "bob"},
		},
		{
			name:      "unknown user is removed",
			timelines: []string{"alice", "ghost"},
			apiKeys:   map[string]string{"alice": "key-a"},
			want:      []string{"alice"},
		},
		{
			name:      "user with empty api key is removed",
			timelines: []string{"alice", "bob"},
			apiKeys:   map[string]string{"alice": "key-a", "bob": ""},
			want:      []string{"alice"},
		},
		{
			name:      "all users invalid leaves empty list",
			timelines: []string{"ghost", "phantom"},
			apiKeys:   map[string]string{"alice": "key-a"},
			want:      []string{},
		},
		{
			name:      "nil api key map removes everyone",
			timelines: []string{"alice"},
			apiKeys:   nil,
			want:      []string{},
		},
		{
			name:      "order is preserved",
			timelines: []string{"carol", "alice", "bob"},
			apiKeys:   map[string]string{"alice": "a", "bob": "b", "carol": "c"},
			want:      []string{"carol", "alice", "bob"},
		},
		{
			name:      "usernames are case sensitive",
			timelines: []string{"Alice"},
			apiKeys:   map[string]string{"alice": "key-a"},
			want:      []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Config{
				Timelines:          tt.timelines,
				ImmichUsersAPIKeys: tt.apiKeys,
			}

			c.checkTimelines()

			if !slices.Equal(c.Timelines, tt.want) {
				t.Errorf("Timelines = %v, want %v", c.Timelines, tt.want)
			}
		})
	}
}

func TestCheckImageDelivery(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "inline", want: kiosk.ImageDeliveryInline},
		{in: "url", want: kiosk.ImageDeliveryURL},
		{in: " URL ", want: kiosk.ImageDeliveryURL},
		{in: " INLINE ", want: kiosk.ImageDeliveryInline},
		{in: "", want: kiosk.ImageDeliveryURL},
		{in: "base64", want: kiosk.ImageDeliveryURL},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			c := New()
			c.ImageDelivery = tt.in
			c.checkImageDelivery()
			if c.ImageDelivery != tt.want {
				t.Errorf("checkImageDelivery(%q) = %q, want %q", tt.in, c.ImageDelivery, tt.want)
			}
		})
	}
}

func TestImageDeliveryQueryOverride(t *testing.T) {
	tests := []struct {
		query string
		want  string
	}{
		{query: "url", want: kiosk.ImageDeliveryURL},
		{query: "inline", want: kiosk.ImageDeliveryInline},
		{query: "nonsense", want: kiosk.ImageDeliveryURL},
	}

	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			c := New()

			req := httptest.NewRequest(http.MethodGet, "/?image_delivery="+url.QueryEscape(tt.query), nil)
			ctx := echo.New().NewContext(req, httptest.NewRecorder())

			if err := c.ConfigWithOverrides(ctx.QueryParams(), ctx); err != nil {
				t.Fatalf("ConfigWithOverrides error: %v", err)
			}
			if c.ImageDelivery != tt.want {
				t.Errorf("image_delivery = %q, want %q", c.ImageDelivery, tt.want)
			}
		})
	}
}

// TestCheckLowercaseTaggedFields checks that lowercase-tagged strings are
// lowercased and trimmed, and string slices only lowercased.
func TestCheckLowercaseTaggedFields(t *testing.T) {
	c := New()
	c.Layout = " Collage "
	c.SplitviewSource = "RANDOM "
	c.Tags = []string{" Family "}

	c.checkLowercaseTaggedFields()

	if c.Layout != "collage" {
		t.Errorf("Layout = %q, want %q", c.Layout, "collage")
	}
	if c.SplitviewSource != "random" {
		t.Errorf("SplitviewSource = %q, want %q", c.SplitviewSource, "random")
	}
	if want := []string{" family "}; !slices.Equal(c.Tags, want) {
		t.Errorf("Tags = %q, want %q", c.Tags, want)
	}
}

func TestCheckCollageSource(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "same", want: kiosk.CollageSourceSame},
		{in: "random", want: kiosk.CollageSourceRandom},
		{in: " RANDOM ", want: kiosk.CollageSourceRandom},
		{in: "", want: kiosk.CollageSourceSame},
		{in: "other", want: kiosk.CollageSourceSame},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			c := New()
			c.CollageSource = tt.in
			c.checkCollageSource()
			if c.CollageSource != tt.want {
				t.Errorf("checkCollageSource(%q) = %q, want %q", tt.in, c.CollageSource, tt.want)
			}
		})
	}
}

func TestCheckVideoPlaybackStart(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "beginning", want: kiosk.VideoPlaybackStartBeginning},
		{in: "random", want: kiosk.VideoPlaybackStartRandom},
		{in: " RandoM ", want: kiosk.VideoPlaybackStartRandom},
		{in: "", want: kiosk.VideoPlaybackStartBeginning},
		{in: "start", want: kiosk.VideoPlaybackStartBeginning},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			c := New()
			c.Videos.PlaybackStart = tt.in
			c.checkVideos()
			if c.Videos.PlaybackStart != tt.want {
				t.Errorf("checkVideos(%q) = %q, want %q", tt.in, c.Videos.PlaybackStart, tt.want)
			}
		})
	}
}

func TestCheckVideos_Deprecated(t *testing.T) {
	tests := []struct {
		name        string
		yaml        string
		wantShow    bool
		wantExclude int
	}{
		{name: "deprecated keys", yaml: "show_videos: true\nexclude_videos_over: 60\n", wantShow: true, wantExclude: 60},
		{name: "grouped keys", yaml: "videos:\n  show: true\n  exclude_over: 60\n", wantShow: true, wantExclude: 60},
		{name: "grouped keys win", yaml: "exclude_videos_over: 60\nvideos:\n  exclude_over: 30\n", wantExclude: 30},
		{name: "explicit false and zero win", yaml: "show_videos: true\nexclude_videos_over: 60\nvideos:\n  show: false\n  exclude_over: 0\n"},
		{name: "neither", yaml: "duration: 10\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := New()
			c.V.SetConfigType("yaml")
			if err := c.V.ReadConfig(strings.NewReader(tt.yaml)); err != nil {
				t.Fatalf("ReadConfig: %v", err)
			}
			if err := c.V.Unmarshal(c); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			c.checkVideos()

			if c.Videos.Show != tt.wantShow || c.Videos.ExcludeOver != tt.wantExclude {
				t.Errorf("videos = {show: %v, exclude_over: %d}, want {show: %v, exclude_over: %d}",
					c.Videos.Show, c.Videos.ExcludeOver, tt.wantShow, tt.wantExclude)
			}
		})
	}
}

func TestVideosEnv(t *testing.T) {
	t.Setenv("KIOSK_SHOW_VIDEOS", "true")
	t.Setenv("KIOSK_EXCLUDE_VIDEOS_OVER", "60")
	t.Setenv("KIOSK_VIDEOS_PLAYBACK_LIMIT", "30")
	t.Setenv("KIOSK_VIDEOS_PLAYBACK_START", "random")

	c := New()
	if err := bindEnvironmentVariables(c.V); err != nil {
		t.Fatalf("bindEnvironmentVariables: %v", err)
	}
	c.V.SetEnvPrefix("kiosk")
	c.V.AutomaticEnv()
	if err := c.V.Unmarshal(c); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	c.checkVideos()

	want := Videos{Show: true, ExcludeOver: 60, PlaybackLimit: 30, PlaybackStart: kiosk.VideoPlaybackStartRandom}
	if c.Videos != want {
		t.Errorf("videos = %+v, want %+v", c.Videos, want)
	}
}

func TestVideosQueryOverride(t *testing.T) {
	c := New()

	req := httptest.NewRequest(http.MethodGet, "/?show_videos=true&exclude_videos_over=60&videos_playback_limit=30&videos_playback_start=RandoM", nil)
	ctx := echo.New().NewContext(req, httptest.NewRecorder())

	if err := c.ConfigWithOverrides(ctx.QueryParams(), ctx); err != nil {
		t.Fatalf("ConfigWithOverrides error: %v", err)
	}

	want := Videos{Show: true, ExcludeOver: 60, PlaybackLimit: 30, PlaybackStart: kiosk.VideoPlaybackStartRandom}
	if c.Videos != want {
		t.Errorf("videos = %+v, want %+v", c.Videos, want)
	}
}

func TestCheckCollageLayouts(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{name: "empty", in: nil, want: []string{}},
		{name: "valid", in: []string{"3-wide-top", "4-brick"}, want: []string{"3-wide-top", "4-brick"}},
		{name: "case and spaces", in: []string{" 3-Wide-TOP ", "3-Tall-Left"}, want: []string{"3-wide-top", "3-tall-left"}},
		{name: "unknown dropped", in: []string{"3-wide-top", "spiral"}, want: []string{"3-wide-top"}},
		{name: "repeats dropped", in: []string{"3-wide-top", "3-wide-top"}, want: []string{"3-wide-top"}},
		{name: "all unknown", in: []string{"spiral"}, want: []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := New()
			c.CollageLayouts = tt.in
			c.checkCollageLayouts()
			if !slices.Equal(c.CollageLayouts, tt.want) {
				t.Errorf("checkCollageLayouts(%q) = %q, want %q", tt.in, c.CollageLayouts, tt.want)
			}
		})
	}
}

func TestCollageLayoutsQueryOverride(t *testing.T) {
	c := New()
	c.CollageLayouts = []string{"2-side-by-side"}

	req := httptest.NewRequest(http.MethodGet, "/?collage_layout=3-WIDE-TOP&collage_layout=4-brick&collage_layout=spiral", nil)
	ctx := echo.New().NewContext(req, httptest.NewRecorder())

	if err := c.ConfigWithOverrides(ctx.QueryParams(), ctx); err != nil {
		t.Fatalf("ConfigWithOverrides() error = %v", err)
	}
	if want := []string{"3-wide-top", "4-brick"}; !slices.Equal(c.CollageLayouts, want) {
		t.Errorf("collage_layouts = %q, want %q", c.CollageLayouts, want)
	}
}

func TestCollageSourceQueryOverride(t *testing.T) {
	if got := New().CollageSource; got != kiosk.CollageSourceSame {
		t.Fatalf("default collage_source = %q, want %q", got, kiosk.CollageSourceSame)
	}

	tests := []struct {
		query string
		want  string
	}{
		{query: "same", want: kiosk.CollageSourceSame},
		{query: "random", want: kiosk.CollageSourceRandom},
		{query: "nonsense", want: kiosk.CollageSourceSame},
	}

	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			c := New()

			req := httptest.NewRequest(http.MethodGet, "/?collage_source="+url.QueryEscape(tt.query), nil)
			ctx := echo.New().NewContext(req, httptest.NewRecorder())

			if err := c.ConfigWithOverrides(ctx.QueryParams(), ctx); err != nil {
				t.Fatalf("ConfigWithOverrides error: %v", err)
			}
			if c.CollageSource != tt.want {
				t.Errorf("collage_source = %q, want %q", c.CollageSource, tt.want)
			}
		})
	}
}

// TestCheckSchemaCaseInsensitive checks that schema validation accepts the
// casing Kiosk accepts for lowercase-tagged fields, and still rejects
// values that are not in the enum.
func TestCheckSchemaCaseInsensitive(t *testing.T) {
	schema, err := os.ReadFile("../../config.schema.json")
	if err != nil {
		t.Fatalf("reading schema: %v", err)
	}
	prev := SchemaJSON
	SchemaJSON = string(schema)
	t.Cleanup(func() { SchemaJSON = prev })

	tests := []struct {
		name  string
		key   string
		value any
		want  bool
	}{
		{name: "image_delivery url", key: "image_delivery", value: "url", want: true},
		{name: "image_delivery inline", key: "image_delivery", value: "inline", want: true},
		{name: "image_delivery padded upper", key: "image_delivery", value: " URL ", want: true},
		{name: "image_delivery mixed case", key: "image_delivery", value: "Inline", want: true},
		{name: "image_delivery invalid", key: "image_delivery", value: "base64", want: false},
		{name: "splitview_source mixed case", key: "splitview_source", value: "Same", want: true},
		{name: "splitview_source upper", key: "splitview_source", value: "RANDOM", want: true},
		{name: "splitview_source padded", key: "splitview_source", value: " same ", want: true},
		{name: "splitview_source invalid", key: "splitview_source", value: "other", want: false},
		{name: "collage_source padded mixed case", key: "collage_source", value: " Random ", want: true},
		{name: "collage_source invalid", key: "collage_source", value: "other", want: false},
		{name: "collage_layouts mixed case", key: "collage_layouts", value: []any{" 3-Wide-Top ", "4-BRICK"}, want: true},
		{name: "collage_layouts invalid", key: "collage_layouts", value: []any{"3-wide-top", "spiral"}, want: false},
		{name: "tags differing only in case", key: "tags", value: []any{"Holiday", "holiday"}, want: true},
		{name: "excluded_tags differing only in case", key: "excluded_tags", value: []any{"Holiday", "holiday"}, want: true},
		{name: "up_arrow_action mixed case", key: "up_arrow_action", value: "More-Info", want: true},
		{name: "up_arrow_action invalid", key: "up_arrow_action", value: "jump", want: false},
		{name: "videos playback_start mixed case", key: "videos", value: map[string]any{"playback_start": " RandoM "}, want: true},
		{name: "videos playback_start invalid", key: "videos", value: map[string]any{"playback_start": "middle"}, want: false},
		{name: "deprecated show_videos", key: "show_videos", value: true, want: true},
		{name: "config_validation_level mixed case", key: "kiosk", value: map[string]any{"config_validation_level": "Warning"}, want: true},
		{name: "config_validation_level invalid", key: "kiosk", value: map[string]any{"config_validation_level": "loud"}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings := map[string]any{
				"immich_api_key": "key",
				"immich_url":     "http://immich.local",
				tt.key:           tt.value,
			}
			if got := checkSchema(settings, kiosk.ConfigValidationError); got != tt.want {
				t.Errorf("checkSchema(%s=%v) = %v, want %v", tt.key, tt.value, got, tt.want)
			}
		})
	}
}

// TestCheckSchemaVideoCacheDuration checks that schema validation lets values
// below 1 through to checkVideoCacheDuration's fallback.
func TestCheckSchemaVideoCacheDuration(t *testing.T) {
	schema, err := os.ReadFile("../../config.schema.json")
	if err != nil {
		t.Fatalf("reading schema: %v", err)
	}
	prev := SchemaJSON
	SchemaJSON = string(schema)
	t.Cleanup(func() { SchemaJSON = prev })

	for _, value := range []any{1440, 10, 0, -5, int64(9000000000000000000), "0", "-5", "1440", "9000000000000000000"} {
		t.Run(fmt.Sprintf("%T %v", value, value), func(t *testing.T) {
			settings := map[string]any{
				"immich_api_key": "key",
				"immich_url":     "http://immich.local",
				"kiosk":          map[string]any{"video_cache_duration": value},
			}
			if !checkSchema(settings, kiosk.ConfigValidationError) {
				t.Errorf("checkSchema(video_cache_duration=%v) = false, want true", value)
			}
		})
	}
}

// TestImmichOfflineGracePeriod checks the default, -1, 0 and the limits.
func TestImmichOfflineGracePeriod(t *testing.T) {
	tests := []struct {
		name string
		env  string
		want int
	}{
		{name: "default", env: "", want: kiosk.DefaultImmichOfflineGracePeriod},
		{name: "env", env: "60", want: 60},
		{name: "zero", env: "0", want: 0},
		{name: "minus one keeps the asset", env: "-1", want: kiosk.ImmichOfflineGracePeriodForever},
		{name: "below minus one uses default", env: "-5", want: kiosk.DefaultImmichOfflineGracePeriod},
		{name: "too large is clamped", env: "9000000000000000000", want: kiosk.MaxImmichOfflineGracePeriod},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("KIOSK_IMMICH_URL", "http://immich.local")
			t.Setenv("KIOSK_IMMICH_API_KEY", "12345")
			t.Setenv("KIOSK_IMMICH_OFFLINE_GRACE_PERIOD", tt.env)
			if tt.env == "" {
				if err := os.Unsetenv("KIOSK_IMMICH_OFFLINE_GRACE_PERIOD"); err != nil {
					t.Fatalf("Unsetenv() error = %v", err)
				}
			}

			c := New()
			if err := c.Load(); err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if c.Kiosk.ImmichOfflineGracePeriod != tt.want {
				t.Errorf("ImmichOfflineGracePeriod = %d, want %d", c.Kiosk.ImmichOfflineGracePeriod, tt.want)
			}
		})
	}
}

// TestVideoCacheDuration checks the default, the env var and the minimum.
func TestVideoCacheDuration(t *testing.T) {
	tests := []struct {
		name string
		env  string
		want int
	}{
		{name: "default", env: "", want: kiosk.DefaultVideoCacheDuration},
		{name: "env", env: "1440", want: 1440},
		{name: "zero uses default", env: "0", want: kiosk.DefaultVideoCacheDuration},
		{name: "negative uses default", env: "-5", want: kiosk.DefaultVideoCacheDuration},
		{name: "maximum", env: strconv.Itoa(kiosk.MaxVideoCacheDuration), want: kiosk.MaxVideoCacheDuration},
		{name: "too large is clamped", env: strconv.Itoa(kiosk.MaxVideoCacheDuration + 1), want: kiosk.MaxVideoCacheDuration},
		{name: "huge is clamped", env: "9000000000000000000", want: kiosk.MaxVideoCacheDuration},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("KIOSK_IMMICH_URL", "http://immich.local")
			t.Setenv("KIOSK_IMMICH_API_KEY", "12345")
			if tt.env != "" {
				t.Setenv("KIOSK_VIDEO_CACHE_DURATION", tt.env)
			}

			c := New()
			if err := c.Load(); err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if c.Kiosk.VideoCacheDuration != tt.want {
				t.Errorf("VideoCacheDuration = %d, want %d", c.Kiosk.VideoCacheDuration, tt.want)
			}
			if d := time.Duration(c.Kiosk.VideoCacheDuration) * time.Minute; d <= 0 {
				t.Errorf("VideoCacheDuration %d overflows time.Duration to %v", c.Kiosk.VideoCacheDuration, d)
			}
		})
	}
}

func TestConfigWithOverridesIgnoresJSONBody(t *testing.T) {
	c := New()
	e := echo.New()

	body := `{"webhooks":[{"url":"http://127.0.0.1:45073/internal-target","event":"cache.flush"}],"kiosk":{"cache":false,"fetchedAssetsSize":99999}}`
	req := httptest.NewRequest(http.MethodPost, "/cache/flush?theme=solid", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	ctx := e.NewContext(req, httptest.NewRecorder())

	if err := c.ConfigWithOverrides(ctx.QueryParams(), ctx); err != nil {
		t.Fatalf("ConfigWithOverrides() error = %v", err)
	}
	if len(c.Webhooks) != 0 {
		t.Errorf("Webhooks overwritten via JSON body: %+v", c.Webhooks)
	}
	if !c.Kiosk.Cache {
		t.Errorf("Kiosk.Cache overwritten via JSON body: got false, want true")
	}
	if c.Kiosk.FetchedAssetsSize != 1000 {
		t.Errorf("Kiosk.FetchedAssetsSize overwritten via JSON body: got %d, want 1000", c.Kiosk.FetchedAssetsSize)
	}
	if c.Theme != "solid" {
		t.Errorf("Theme query override lost: got %q, want %q", c.Theme, "solid")
	}

	// Verify query + HTML form submissions still bind normally
	c2 := New()
	formReq := httptest.NewRequest(http.MethodPost, "/asset/new?theme=blur", strings.NewReader("image_delivery=inline"))
	formReq.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	formCtx := e.NewContext(formReq, httptest.NewRecorder())
	fv, err := formCtx.FormValues()
	if err != nil {
		t.Fatalf("FormValues() error = %v", err)
	}
	if err = c2.ConfigWithOverrides(fv, formCtx); err != nil {
		t.Fatalf("ConfigWithOverrides(form) error = %v", err)
	}
	if c2.Theme != "blur" || c2.ImageDelivery != "inline" {
		t.Errorf("query/form binding broken: theme=%q image_delivery=%q", c2.Theme, c2.ImageDelivery)
	}

	// A form value replaces the query value it overrides, so a query value that
	// cannot be converted does not fail binding when the form sends a valid one.
	c3 := New()
	c3.Kiosk.DisableURLQueries = true
	overrideReq := httptest.NewRequest(http.MethodPost, "/asset/new?client_width=abc", strings.NewReader("client_width=1920"))
	overrideReq.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	overrideCtx := e.NewContext(overrideReq, httptest.NewRecorder())
	if err = c3.ConfigWithOverrides(overrideCtx.QueryParams(), overrideCtx); err != nil {
		t.Fatalf("ConfigWithOverrides(form overriding query) error = %v", err)
	}
	if c3.ClientData.Width != 1920 {
		t.Errorf("form value did not override query value: client_width=%d, want 1920", c3.ClientData.Width)
	}
}

// TestConfigWithOverridesMultipartKeepsQueryOverrides checks that query-only
// overrides survive a multipart form submission and that form values take
// precedence over query values for the same key.
func TestConfigWithOverridesMultipartKeepsQueryOverrides(t *testing.T) {
	e := echo.New()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	field, err := mw.CreateFormField("image_delivery")
	if err != nil {
		t.Fatalf("CreateFormField() error = %v", err)
	}
	if _, err = field.Write([]byte("inline")); err != nil {
		t.Fatalf("field.Write() error = %v", err)
	}
	if err = mw.Close(); err != nil {
		t.Fatalf("multipart Close() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/?theme=solid", &body)
	req.Header.Set(echo.HeaderContentType, mw.FormDataContentType())
	ctx := e.NewContext(req, httptest.NewRecorder())

	c := New()
	if err = c.ConfigWithOverrides(ctx.QueryParams(), ctx); err != nil {
		t.Fatalf("ConfigWithOverrides() error = %v", err)
	}
	if c.Theme != "solid" {
		t.Errorf("Theme query override lost with multipart body: got %q, want %q", c.Theme, "solid")
	}
	if c.ImageDelivery != "inline" {
		t.Errorf("multipart form value not bound: got %q, want %q", c.ImageDelivery, "inline")
	}

	// A query value that cannot be converted does not fail binding when the
	// form sends a valid one for the same key.
	c2 := New()
	c2.Kiosk.DisableURLQueries = true
	var body2 bytes.Buffer
	mw2 := multipart.NewWriter(&body2)
	field2, err := mw2.CreateFormField("client_width")
	if err != nil {
		t.Fatalf("CreateFormField() error = %v", err)
	}
	if _, err = field2.Write([]byte("1920")); err != nil {
		t.Fatalf("field2.Write() error = %v", err)
	}
	if err = mw2.Close(); err != nil {
		t.Fatalf("multipart Close() error = %v", err)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/?client_width=abc", &body2)
	req2.Header.Set(echo.HeaderContentType, mw2.FormDataContentType())
	ctx2 := e.NewContext(req2, httptest.NewRecorder())

	if err = c2.ConfigWithOverrides(ctx2.QueryParams(), ctx2); err != nil {
		t.Fatalf("ConfigWithOverrides(multipart overriding query) error = %v", err)
	}
	if c2.ClientData.Width != 1920 {
		t.Errorf("form value did not override query value: client_width=%d, want 1920", c2.ClientData.Width)
	}
}

// TestConfigWithOverridesMultipartMixedCaseFieldKeepsFormValue checks that a
// query key does not override a multipart field whose name differs only in
// case: field matching is case-insensitive but prefers the exact key, so the
// added query entry would otherwise win and fail conversion.
func TestConfigWithOverridesMultipartMixedCaseFieldKeepsFormValue(t *testing.T) {
	e := echo.New()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	field, err := mw.CreateFormField("CLIENT_WIDTH")
	if err != nil {
		t.Fatalf("CreateFormField() error = %v", err)
	}
	if _, err = field.Write([]byte("1920")); err != nil {
		t.Fatalf("field.Write() error = %v", err)
	}
	if err = mw.Close(); err != nil {
		t.Fatalf("multipart Close() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/asset/new?client_width=abc", &body)
	req.Header.Set(echo.HeaderContentType, mw.FormDataContentType())
	ctx := e.NewContext(req, httptest.NewRecorder())

	c := New()
	c.Kiosk.DisableURLQueries = true
	if err = c.ConfigWithOverrides(ctx.QueryParams(), ctx); err != nil {
		t.Fatalf("ConfigWithOverrides(mixed-case form field) error = %v", err)
	}
	if c.ClientData.Width != 1920 {
		t.Errorf("mixed-case form field lost to query value: client_width=%d, want 1920", c.ClientData.Width)
	}
}

// TestConfigWithOverridesMultipartRepeatedBindDoesNotDuplicateQueryValues
// checks that binding the same multipart request twice does not append the
// query values to the cached multipart form again.
func TestConfigWithOverridesMultipartRepeatedBindDoesNotDuplicateQueryValues(t *testing.T) {
	e := echo.New()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	field, err := mw.CreateFormField("image_delivery")
	if err != nil {
		t.Fatalf("CreateFormField() error = %v", err)
	}
	if _, err = field.Write([]byte("inline")); err != nil {
		t.Fatalf("field.Write() error = %v", err)
	}
	if err = mw.Close(); err != nil {
		t.Fatalf("multipart Close() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/asset/new?person=alice", &body)
	req.Header.Set(echo.HeaderContentType, mw.FormDataContentType())
	ctx := e.NewContext(req, httptest.NewRecorder())

	c := New()
	queries := ctx.QueryParams()
	for i := range 2 {
		if err = c.ConfigWithOverrides(queries, ctx); err != nil {
			t.Fatalf("ConfigWithOverrides() pass %d error = %v", i+1, err)
		}
	}
	if !slices.Equal(c.People, []string{"alice"}) {
		t.Errorf("repeated bind duplicated query values: person=%v, want [alice]", c.People)
	}
}
