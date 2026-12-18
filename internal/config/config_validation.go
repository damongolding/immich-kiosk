package config

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"charm.land/log/v2"
	"github.com/damongolding/immich-kiosk/internal/kiosk"
	"github.com/google/uuid"
	"github.com/xeipuuv/gojsonschema"
)

// tagEnabled is the value of a struct tag that switches a behaviour on.
const tagEnabled = "true"

const uuidPattern = `[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`

var (
	uuidRe           = regexp.MustCompile(`^` + uuidPattern + `$`)
	uuidWithSuffixRe = regexp.MustCompile(`^` + uuidPattern + `(@.+)?$`)

	SchemaJSON string

	ValidateRawFilter func(string) error
)

// IsSchemaLoaded returns true if the schema has been initialized
func IsSchemaLoaded() bool {
	return SchemaJSON != ""
}

// validateConfigFile checks if the given file path is valid and not a directory.
// It returns an error if the file is a directory, and nil if the file doesn't exist.
func validateConfigFile(path string) error {
	fileInfo, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if fileInfo.IsDir() {
		return fmt.Errorf("config file is a directory: %s", path)
	}
	return nil
}

// checkURLScheme checks given url has correct scheme and adds http:// if none is found.
// The function checks for http:// and https:// prefixes in a case-insensitive way.
// If neither prefix is found, it prepends the default scheme (http://).
func (c *Config) checkURLScheme() {
	// check for correct scheme
	switch {
	case strings.HasPrefix(strings.ToLower(c.ImmichURL), "http://"):
		break
	case strings.HasPrefix(strings.ToLower(c.ImmichURL), "https://"):
		break
	default:
		c.ImmichURL = defaultScheme + c.ImmichURL
	}
}

// checkLowercaseTaggedFields processes struct fields tagged with `lowercase:"true"`.
// It uses reflection to identify string fields with this tag, lowercases them
// and trims surrounding spaces. String slices are lowercased only. This lets
// case-insensitive values like layout or theme be written in any case.
func (c *Config) checkLowercaseTaggedFields() {
	val := reflect.ValueOf(c).Elem()
	typ := val.Type()

	for i := range val.NumField() {
		field := val.Field(i)
		fieldType := typ.Field(i)

		if hasLowercaseTag(fieldType) && field.CanSet() {
			switch field.Kind() {
			case reflect.String:
				field.SetString(normaliseLowercaseValue(field.String()))

			case reflect.Slice:
				if field.Type().Elem().Kind() == reflect.String {
					sliceLen := field.Len()
					for j := range sliceLen {
						field.Index(j).SetString(strings.ToLower(field.Index(j).String()))
					}
				}
			}
		}
	}
}

// normaliseLowercaseValue is how a `lowercase:"true"` string field is stored.
func normaliseLowercaseValue(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// hasLowercaseTag reports whether a config field is tagged `lowercase:"true"`.
func hasLowercaseTag(field reflect.StructField) bool {
	return field.Tag.Get("lowercase") == tagEnabled
}

// hasChoicesTag reports whether a config list only takes values from a fixed set.
func hasChoicesTag(field reflect.StructField) bool {
	return field.Tag.Get("choices") == tagEnabled
}

// loadSecretFromFile attempts to read and return a secret from the specified file
func loadSecretFromFile(filePath string) (string, bool) {
	data, readErr := os.ReadFile(filePath)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			log.Warn("Secret file not found", "file", filePath)
		} else {
			log.Error("Failed to read secret file", "file", filePath, "error", readErr)
		}
		return "", false
	}

	value := strings.TrimSpace(string(data))
	if value == "" {
		log.Warn("Secret file is empty", "file", filePath)
		return "", false
	}

	return value, true
}

func (c *Config) checkSecrets() {
	apiKeyFile := os.Getenv(apiKeyFileEnv)
	if apiKeyFile != "" {
		apiKeyFile = filepath.Clean(apiKeyFile)
		if apiKey, ok := loadSecretFromFile(apiKeyFile); ok {
			log.Info("Loaded Immich API key", "source", "docker secret")
			c.ImmichAPIKey = apiKey
		}
	}

	passwordFile := os.Getenv(passwordFileEnv)
	if passwordFile != "" {
		passwordFile = filepath.Clean(passwordFile)
		if password, ok := loadSecretFromFile(passwordFile); ok {
			log.Info("Loaded password", "source", "docker secret")
			c.Kiosk.Password = password
		}
	}

	weatherAPIFile := os.Getenv(weatherAPIKeyFileEnv)
	if weatherAPIFile != "" {
		weatherAPIFile = filepath.Clean(weatherAPIFile)
		if weatherAPIKey, ok := loadSecretFromFile(weatherAPIFile); ok {
			log.Info("Loaded weather API key", "source", "docker secret")
			for i, location := range c.Weather.Locations {
				if location.API == "" {
					log.Info("Added weather API key to", "location", location.Name)
					c.Weather.Locations[i].API = weatherAPIKey
				}
			}
		}
	}

	credsDir := os.Getenv(systemdCredDirEnv)
	if credsDir == "" {
		// Not using systemD creds
		return
	}

	systemdAPIFile := filepath.Clean(filepath.Join(credsDir, systemdCredAPIKeyFileEnv))
	if apiKey, ok := loadSecretFromFile(systemdAPIFile); ok {
		log.Info("Loaded Immich API key", "source", "systemd credential")
		c.ImmichAPIKey = apiKey
	}

	systemdPasswordFile := filepath.Clean(filepath.Join(credsDir, systemdCredPasswordFileEnv))
	if password, ok := loadSecretFromFile(systemdPasswordFile); ok {
		log.Info("Loaded password", "source", "systemd credential")
		c.Kiosk.Password = password
	}

	systemdWeatherAPIFile := filepath.Clean(filepath.Join(credsDir, systemdCredWeatherAPIKeyFileEnv))
	if weatherAPIKey, ok := loadSecretFromFile(systemdWeatherAPIFile); ok {
		log.Info("Loaded weather API key", "source", "systemd credential")
		for i, location := range c.Weather.Locations {
			if location.API == "" {
				log.Info("Added weather API key to", "location", location.Name)
				c.Weather.Locations[i].API = weatherAPIKey
			}
		}
	}
}

// checkRequiredFields verifies that all required configuration fields are set.
// Currently checks for:
// - ImmichUrl: The base URL for the Immich server
// - ImmichApiKey: The API key for authentication
// If any required field is missing, the function logs a fatal error and exits.
func (c *Config) checkRequiredFields() {
	switch {
	case c.ImmichURL == "":
		log.Fatal("Immich URL is missing")
	case c.ImmichAPIKey == "":
		log.Fatal("Immich API key is missing")
	}
}

// checkDebuging enables the debug flag if verbose debugging is enabled.
// This ensures that verbose debugging also triggers regular debugging output.
func (c *Config) checkDebuging() {
	if c.Kiosk.DebugVerbose {
		c.Kiosk.Debug = true
	}
}

// cleanupSlice removes empty strings and placeholder values from a slice,
// and trims whitespace from remaining values.
func (c *Config) cleanupSlice(slice []string, placeholders ...string) []string {
	cleaned := make([]string, 0, len(slice))
	for _, item := range slice {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		isPlaceholder := false
		for _, placeholder := range placeholders {
			if strings.EqualFold(trimmed, placeholder) {
				isPlaceholder = true
				break
			}
		}
		if !isPlaceholder {
			cleaned = append(cleaned, trimmed)
		}
	}
	return cleaned
}

// checkAssetBuckets validates and cleans up various asset filter lists in the Config.
// It processes Album, ExcludedAlbums, Person, and Date slices by:
// - Removing empty strings and placeholder values like "ALBUM_ID", "PERSON_ID", etc.
// - Trimming whitespace from all remaining values
// - Filtering out invalid date range formats
// The cleaned lists are then stored back in their respective Config fields.
func (c *Config) checkAssetBuckets() {
	c.Albums = c.cleanupSlice(c.Albums, "ALBUM_ID")
	c.ExcludedAlbums = c.cleanupSlice(c.ExcludedAlbums, "ALBUM_ID")

	c.People = c.cleanupSlice(c.People, "PERSON_ID")
	c.ExcludedPeople = c.cleanupSlice(c.ExcludedPeople, "PERSON_ID")

	c.Tags = c.cleanupSlice(c.Tags, "TAG_VALUE")
	c.ExcludedTags = c.cleanupSlice(c.ExcludedTags, "TAG_VALUE")

	c.Dates = c.cleanupSlice(c.Dates, "DATE_RANGE", "YYYY-MM-DD_to_YYYY-MM-DD")

	c.ExcludedPartners = c.cleanupSlice(c.ExcludedPartners, "PARTNER_ID")
}

// checkExcludedAlbums filters out any albums from c.Album that are present in
// c.ExcludedAlbums. It uses a map for O(1) lookups of excluded album IDs and
// filters in-place to avoid unnecessary allocations. If the resulting slice's
// capacity is significantly larger than its length, a new slice is allocated
// to prevent memory leaks.
func (c *Config) checkExcludedAlbums() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.ExcludedAlbums) == 0 || len(c.Albums) == 0 {
		return
	}

	excludeMap := make(map[string]struct{}, len(c.ExcludedAlbums))
	for _, id := range c.ExcludedAlbums {
		excludeMap[id] = struct{}{}
	}

	filtered := c.Albums[:0]
	for _, album := range c.Albums {
		if _, excluded := excludeMap[album]; !excluded {
			filtered = append(filtered, album)
		}
	}

	c.Albums = filtered

	if excess := cap(c.Albums) - len(c.Albums); excess > len(c.Albums) {
		c.Albums = append(make([]string, 0, len(c.Albums)), c.Albums...)
	}
}

func (c *Config) checkTags() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.Tags) == 0 {
		return
	}

	for i := range c.Tags {
		t, err := url.QueryUnescape(c.Tags[i])
		if err != nil {
			log.Error("Failed to unescape", "tag", c.Tags[i])
			continue
		}

		c.Tags[i] = t
	}
}

func (c *Config) checkExcludedTags() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.ExcludedTags) == 0 {
		return
	}

	for i := range c.ExcludedTags {
		t, err := url.QueryUnescape(c.ExcludedTags[i])
		if err != nil {
			log.Error("Failed to unescape", "tag", c.ExcludedTags[i])
			continue
		}

		c.ExcludedTags[i] = t
	}
}

// checkWeatherLocations validates the WeatherLocations in the Config.
// It checks each WeatherLocation for required fields (name, latitude, longitude, and API key),
// and logs an error message if any required fields are missing.
func (c *Config) checkWeatherLocations() {
	var validLocations []WeatherLocation

	for _, w := range c.Weather.Locations {
		usingCustomWeatherURL := strings.TrimSpace(w.CustomWeatherURL) != ""

		missingFields := []string{}
		if w.Name == "" {
			missingFields = append(missingFields, "name")
		}
		if w.Lat == "" && !usingCustomWeatherURL {
			missingFields = append(missingFields, "latitude")
		}
		if w.Lon == "" && !usingCustomWeatherURL {
			missingFields = append(missingFields, "longitude")
		}
		if w.API == "" && !usingCustomWeatherURL {
			missingFields = append(missingFields, "API key")
		}
		if w.Default {
			if c.Weather.HasDefault {
				log.Warn("Multiple default weather locations found.")
				w.Default = false
			} else {
				c.Weather.HasDefault = true
			}
		}
		if len(missingFields) == 0 {
			validLocations = append(validLocations, w)
		} else {
			log.Warn("Weather location is missing required fields. Ignoring this location.",
				"missing fields", strings.Join(missingFields, ", "), "name", w.Name)
		}
	}

	c.Weather.Locations = validLocations
}

func (c *Config) checkWeatherRotationInterval() {
	if c.Weather.RotationInterval != 0 && c.Weather.RotationInterval < 10 {
		log.Warn("Weather rotation_interval too low, setting to minimum", "value", c.Weather.RotationInterval)
		c.Weather.RotationInterval = 10
	}
}

// checkHideCountries processes the list of countries to hide in location information
// by converting all country names to lowercase for case-insensitive matching.
// If the HideCountries slice is empty, the function returns early without making
// any modifications.
//
// This normalization ensures consistent matching of country names regardless of
// the casing used in the configuration or location data.
func (c *Config) checkHideCountries() {
	if len(c.HideCountries) == 0 {
		return
	}

	for i, country := range c.HideCountries {
		c.HideCountries[i] = strings.ToLower(country)
	}
}

// checkFetchedAssetsSize validates and adjusts the FetchedAssetsSize setting.
// It ensures the value stays within acceptable bounds:
// - Minimum: 1
// - Maximum: 1000
// If the value is outside these bounds, it is clamped to the nearest valid value
// and a warning is logged.
func (c *Config) checkFetchedAssetsSize() {
	if c.Kiosk.FetchedAssetsSize < 1 {
		log.Warn("FetchedAssetsSize too small, setting to minimum value", "value", 1)
		c.Kiosk.FetchedAssetsSize = 1
	} else if c.Kiosk.FetchedAssetsSize > 1000 {
		log.Warn("FetchedAssetsSize too large, setting to maximum value", "value", 1000)
		c.Kiosk.FetchedAssetsSize = 1000
	}
}

// checkImmichOfflineGracePeriod allows -1 (no limit), 0 and whole minutes up
// to what a time.Duration can hold.
func (c *Config) checkImmichOfflineGracePeriod() {
	switch {
	case c.Kiosk.ImmichOfflineGracePeriod < kiosk.ImmichOfflineGracePeriodForever:
		log.Warn("immich_offline_grace_period must be -1 or more, using default", "value", c.Kiosk.ImmichOfflineGracePeriod, "default", kiosk.DefaultImmichOfflineGracePeriod)
		c.Kiosk.ImmichOfflineGracePeriod = kiosk.DefaultImmichOfflineGracePeriod
	case c.Kiosk.ImmichOfflineGracePeriod > kiosk.MaxImmichOfflineGracePeriod:
		log.Warn("immich_offline_grace_period too large, setting to maximum value", "value", c.Kiosk.ImmichOfflineGracePeriod, "max", kiosk.MaxImmichOfflineGracePeriod)
		c.Kiosk.ImmichOfflineGracePeriod = kiosk.MaxImmichOfflineGracePeriod
	}
}

// checkVideoCacheDuration makes sure downloaded videos are kept for at least
// a minute, and for no longer than a time.Duration can hold.
func (c *Config) checkVideoCacheDuration() {
	switch {
	case c.Kiosk.VideoCacheDuration < 1:
		log.Warn("video_cache_duration must be at least 1 minute, using default", "value", c.Kiosk.VideoCacheDuration, "default", kiosk.DefaultVideoCacheDuration)
		c.Kiosk.VideoCacheDuration = kiosk.DefaultVideoCacheDuration
	case c.Kiosk.VideoCacheDuration > kiosk.MaxVideoCacheDuration:
		log.Warn("video_cache_duration too large, setting to maximum value", "value", c.Kiosk.VideoCacheDuration, "max", kiosk.MaxVideoCacheDuration)
		c.Kiosk.VideoCacheDuration = kiosk.MaxVideoCacheDuration
	}
}

// checkRedirects validates and processes the configured redirects in the Config.
// It performs several checks and validations:
// - Skips redirects with empty names or URLs
// - Ensures redirect names are unique
// - Validates URLs are properly formatted
// - Handles relative redirects starting with "?"
// - Detects and removes circular redirects
// - Builds a map for O(1) redirect lookups
//
// The function updates the Config's RedirectsMap field with valid redirects.
// Invalid redirects are logged as warnings and excluded from the final map.
func (c *Config) checkRedirects() {
	redirects := make(map[string]RedirectItem)
	seen := make(map[string]bool)

	if len(c.Kiosk.RedirectsDeprecated) > 0 && len(c.Redirects.Items) == 0 {
		log.Warn("Redirects in the kiosk object are deprecated. See https://docs.immichkiosk.app/configuration/redirects for new configuration details.")
		c.Redirects.Items = c.Kiosk.RedirectsDeprecated
		c.Kiosk.RedirectsDeprecated = nil
	}

	for _, r := range c.Redirects.Items {
		if r.Name == "" {
			log.Warn("Skipping redirect with empty name", "url", r.URL)
			continue
		}
		if r.URL == "" {
			log.Warn("Skipping redirect with empty URL", "name", r.Name)
			continue
		}

		if seen[r.Name] {
			log.Warn("Duplicate redirect name found", "name", r.Name)
			continue
		}
		if _, err := url.Parse(r.URL); err != nil {
			log.Warn("Invalid redirect URL", "name", r.Name, "url", r.URL, "error", err)
			continue
		}
		seen[r.Name] = true

		if strings.HasPrefix(r.URL, "?") {
			r.URL = "/" + r.URL
		}
		redirects[r.Name] = RedirectItem{
			URL:  r.URL,
			Type: r.Type,
		}

		if c.Kiosk.Debug {
			log.Debug("Registered redirect", "name", r.Name, "url", r.URL)
		}

	}

	for name, targetURL := range redirects {
		visited := make(map[string]bool)
		current := name

		for {
			if visited[current] {
				log.Warn("Circular redirect detected",
					"starting_point", name,
					"current", current,
					"url", targetURL.URL)
				delete(redirects, name)
				break
			}

			visited[current] = true

			// Check if the URL points to another internal redirect
			if nextRedirect, ok := strings.CutPrefix(targetURL.URL, "/"); ok {
				nextURL, exists := redirects[nextRedirect]
				if !exists {
					break
				}
				current = nextRedirect
				targetURL = nextURL
			} else {
				break
			}
		}
	}

	c.RedirectsMap = redirects
}

// checkAlbumOrder validates the album order value and sets it to the default if invalid.
// The valid values are:
// - "random": Random order (default) - Display albums in random order
// - "asc"/"ascending"/"oldest": Ascending chronological order - Display albums from oldest to newest
// - "desc"/"descending"/"newest": Descending chronological order - Display albums from newest to oldest
// If an invalid value is provided, it will be set to "random" and a warning will be logged.
func (c *Config) checkAlbumOrder() {
	validOrders := []string{
		AlbumOrderRandom,
		AlbumOrderAsc,
		AlbumOrderAscending,
		AlbumOrderOldest,
		AlbumOrderDesc,
		AlbumOrderDescending,
		AlbumOrderNewest,
	}

	isValid := slices.Contains(validOrders, c.AlbumOrder)

	if !isValid {
		log.Warnf("Invalid album_order value: %s. Using default: random", c.AlbumOrder)
		c.AlbumOrder = AlbumOrderRandom
	}
}

func (c *Config) checkOffline() {
	if c.OfflineMode.Enabled {
		if c.OfflineMode.NumberOfAssets <= 0 {
			log.Warn("Invalid number_of_assets value. Using default: 100", "number_of_assets", c.OfflineMode.NumberOfAssets)
			c.OfflineMode.NumberOfAssets = 100
		}

		if c.OfflineMode.MaxSize == "" {
			log.Warn("Invalid max_size value. Using default: 1GB", "max_size", c.OfflineMode.MaxSize)
			c.OfflineMode.MaxSize = "1GB"
		}

		if c.OfflineMode.ParallelDownloads <= 0 {
			log.Warn("Invalid parallel_downloads value. Using default: 1", "parallel_downloads", c.OfflineMode.ParallelDownloads)
			c.OfflineMode.ParallelDownloads = 1
		}

		if c.OfflineMode.ExpirationHours < 0 {
			log.Warn("Invalid expiration_hours value. Using default: 72", "expiration_hours", c.OfflineMode.ExpirationHours)
			c.OfflineMode.ExpirationHours = 72
		}
	}
}

func checkSchema(config map[string]any, level string) bool {
	if strings.EqualFold(level, kiosk.ConfigValidationOff) {
		log.Info("Config validation disabled")
		return true
	}

	if !IsSchemaLoaded() {
		log.Warn("Schema not loaded, skipping validation")
		return true
	}

	// if we are using a config.yaml file but supplying immich_api_key || immich_url via ENVs get them
	if v, ok := config["immich_api_key"]; !ok || v == "" {
		config["immich_api_key"] = os.Getenv("KIOSK_IMMICH_API_KEY")
	}

	if v, ok := config["immich_url"]; !ok || v == "" {
		config["immich_url"] = os.Getenv("KIOSK_IMMICH_URL")
	}

	typed := ConfigTypes(config, Config{})
	for k, v := range config {
		if _, ok := typed[k]; !ok {
			typed[k] = v
		}
	}

	// Load JSON Schema from file
	schemaLoader := gojsonschema.NewStringLoader(SchemaJSON)
	docLoader := gojsonschema.NewGoLoader(typed)

	// Validate
	result, err := gojsonschema.Validate(schemaLoader, docLoader)
	if err != nil {
		log.Error("Schema validation setup failed: validate", "err", err)
		return false
	}

	if !result.Valid() {
		switch strings.ToLower(level) {
		case "warning":
			log.Warn("Config validation failed:")
			for _, desc := range result.Errors() {
				log.Warnf("- %s", desc)
			}
		default:
			log.Error("Config validation failed:")
			for _, desc := range result.Errors() {
				log.Errorf("- %s", desc)
			}
		}
		return false
	}

	return true
}

// checkImageDelivery normalises image_delivery to one of the supported modes,
// falling back to url for unknown values.
func (c *Config) checkImageDelivery() {
	c.ImageDelivery = normaliseLowercaseValue(c.ImageDelivery)

	switch c.ImageDelivery {
	case kiosk.ImageDeliveryInline, kiosk.ImageDeliveryURL:
	default:
		log.Warn("Invalid image_delivery value, using default", "value", c.ImageDelivery, "default", kiosk.ImageDeliveryURL)
		c.ImageDelivery = kiosk.ImageDeliveryURL
	}
}

// checkCollageSource falls back to same-source collages for unknown values.
func (c *Config) checkCollageSource() {
	c.CollageSource = normaliseLowercaseValue(c.CollageSource)

	switch c.CollageSource {
	case kiosk.CollageSourceSame, kiosk.CollageSourceRandom:
	default:
		log.Warn("Invalid collage_source value, using default", "value", c.CollageSource, "default", kiosk.CollageSourceSame)
		c.CollageSource = kiosk.CollageSourceSame
	}
}

// checkVideos moves deprecated top-level video keys into videos, unless the
// grouped key was set, and falls back to beginning for unknown
// videos.playback_start values.
func (c *Config) checkVideos() {
	if c.ShowVideosDeprecated && !c.isSet("videos.show") {
		log.Warn("show_videos is deprecated, use videos.show instead")
		c.Videos.Show = true
	}
	c.ShowVideosDeprecated = false

	if c.ExcludeVideosOverDeprecated > 0 && !c.isSet("videos.exclude_over") {
		log.Warn("exclude_videos_over is deprecated, use videos.exclude_over instead")
		c.Videos.ExcludeOver = c.ExcludeVideosOverDeprecated
	}
	c.ExcludeVideosOverDeprecated = 0

	c.Videos.PlaybackStart = normaliseLowercaseValue(c.Videos.PlaybackStart)

	switch c.Videos.PlaybackStart {
	case kiosk.VideoPlaybackStartBeginning, kiosk.VideoPlaybackStartRandom:
	default:
		log.Warn("Invalid videos.playback_start value, using default", "value", c.Videos.PlaybackStart, "default", kiosk.VideoPlaybackStartBeginning)
		c.Videos.PlaybackStart = kiosk.VideoPlaybackStartBeginning
	}
}

// isSet reports whether key was set in the config file or environment.
func (c *Config) isSet(key string) bool {
	return c.V != nil && c.V.IsSet(key)
}

// checkCollageLayouts drops unknown and repeated collage layouts.
func (c *Config) checkCollageLayouts() {
	valid := make([]string, 0, len(c.CollageLayouts))
	for _, layout := range c.CollageLayouts {
		layout = normaliseLowercaseValue(layout)
		if layout == "" || slices.Contains(valid, layout) {
			continue
		}
		if !slices.Contains(kiosk.CollageLayouts, layout) {
			log.Warn("Invalid collage_layouts value, ignoring", "value", layout)
			continue
		}
		valid = append(valid, layout)
	}

	if len(c.CollageLayouts) > 0 && len(valid) == 0 {
		log.Warn("No valid collage_layouts, using all layouts")
	}

	c.CollageLayouts = valid
}

// checkBurnIn validates burn-in prevention configuration values
func (c *Config) checkBurnIn() {
	if c.BurnInOpacity < 0 || c.BurnInOpacity > 100 {
		log.Warn("BurnInOpacity must be between 0 and 100, using default", "value", c.BurnInOpacity)
		c.BurnInOpacity = 70
	}
	if c.BurnInDuration < 1 {
		log.Warn("BurnInDuration must be at least 1 second, using default", "value", c.BurnInDuration)
		c.BurnInDuration = 30
	}
	if c.BurnInInterval < 0 {
		log.Warn("BurnInInterval cannot be negative, disabling", "value", c.BurnInInterval)
		c.BurnInInterval = 0
	}
}

func (c *Config) checkUsersAPIKeys() {
	if c.ImmichUsersAPIKeys == nil {
		c.ImmichUsersAPIKeys = make(map[string]string)
	}
	c.ImmichUsersAPIKeys["default"] = c.ImmichAPIKey
}

func ConfigTypes(settings map[string]any, cfgStruct any) map[string]any {
	return convertConfigTypes(reflect.TypeOf(cfgStruct), settings)
}

func convertConfigTypes(typ reflect.Type, settings map[string]any) map[string]any {
	result := make(map[string]any)

	// If pointer, get the element
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}

	for field := range typ.Fields() {
		tag := field.Tag.Get("mapstructure")
		if tag == "" {
			tag = field.Name
		}

		raw, rawFound := settings[tag]
		if !rawFound {
			continue
		}

		switch field.Type.Kind() {
		case reflect.Struct:
			if nestedMap, ok := raw.(map[string]any); ok {
				result[tag] = convertConfigTypes(field.Type, nestedMap)
			}
		case reflect.Int:
			switch v := raw.(type) {
			case string:
				if n, err := strconv.Atoi(v); err == nil {
					result[tag] = n
				}
			default:
				result[tag] = v
			}
		case reflect.Bool:
			switch v := raw.(type) {
			case string:
				if b, err := strconv.ParseBool(v); err == nil {
					result[tag] = b
				}
			case float64:
				result[tag] = v != 0
			default:
				result[tag] = v
			}
		case reflect.Float32, reflect.Float64:
			switch v := raw.(type) {
			case string:
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					if field.Type.Kind() == reflect.Float32 {
						result[tag] = float32(f)
					} else {
						result[tag] = f
					}
				}
			case float64:
				if field.Type.Kind() == reflect.Float32 {
					result[tag] = float32(v)
				} else {
					result[tag] = v
				}
			default:
				result[tag] = v
			}
		case reflect.String:
			if s, ok := raw.(string); ok {
				if hasLowercaseTag(field) {
					s = normaliseLowercaseValue(s)
				}
				result[tag] = s
			}
		case reflect.Slice:
			result[tag] = raw
			if hasLowercaseTag(field) && hasChoicesTag(field) {
				result[tag] = normaliseLowercaseItems(raw)
			}
		default:
			result[tag] = raw
		}
	}

	return result
}

// normaliseLowercaseItems normalises the strings in a config list.
func normaliseLowercaseItems(raw any) any {
	items, ok := raw.([]any)
	if !ok {
		return raw
	}
	lowered := make([]any, len(items))
	for i, item := range items {
		if s, isString := item.(string); isString {
			item = normaliseLowercaseValue(s)
		}
		lowered[i] = item
	}
	return lowered
}

func (c *Config) checkRating() {
	if c.Rating < -1 || c.Rating > 5 {
		log.Warn("Rating must be -1 (disabled) or 0–5; disabling rating", "value", c.Rating)
		c.Rating = -1
	}
}

func (c *Config) checkFilterNewest() {
	if c.FilterNewest < 0 {
		log.Warn("FilterNewest must be 0 or greater; setting to 0", "value", c.FilterNewest)
		c.FilterNewest = 0
	}

	if c.FilterNewest > 1000 {
		log.Warn("FilterNewest must be 1000 or less; setting to 1000", "value", c.FilterNewest)
		c.FilterNewest = 1000
	}
}

func (c *Config) checkIDs(key string, s []string, allowSuffix, allowKeywords bool) {
	re := uuidRe
	if allowSuffix {
		re = uuidWithSuffixRe
	}

	for _, id := range s {
		if allowKeywords {

			base := id
			var user string
			var found bool
			if allowSuffix {
				base, user, found = strings.Cut(id, kiosk.MultipleUserIndicator)
				if found && user == "" {
					log.Warn("User should not be empty", "type", key, "value", id)
				}
			}

			switch base {
			case kiosk.AlbumKeywordAll, kiosk.AlbumKeywordOwned,
				kiosk.AlbumKeywordShared, kiosk.AlbumKeywordFavourites,
				kiosk.AlbumKeywordFavorites:
				continue
			}
		}

		if !re.MatchString(id) {
			log.Warn("Invalid ID format", "type", key, "value", id)
		}
	}
}

func (c *Config) checkTimelines() {
	if len(c.Timelines) == 0 {
		return
	}

	t := make([]string, 0, len(c.Timelines))

	for _, user := range c.Timelines {
		if api, found := c.ImmichUsersAPIKeys[user]; found && api != "" {
			t = append(t, user)
		} else {
			log.Warn("Timeline: user not found in immich_users_api_keys", "user", user)
		}
	}

	c.Timelines = t
}

// checkRawFilters removes filters rejected by the validator and assigns IDs to
// the remaining filters. If no validator is configured, it leaves them unchanged.
func (c *Config) checkRawFilters() {
	if ValidateRawFilter == nil {
		return
	}

	valid := make(RawFilters, 0, len(c.RawFilters))
	for _, f := range c.RawFilters {

		err := ValidateRawFilter(f.Filter)
		if err != nil {
			log.Warn("Skipping invalid raw filter", "name", f.Name, "err", err)
			continue
		}

		f.ID = uuid.NewSHA1(
			uuid.NameSpaceURL,
			[]byte(f.Name+"\x00"+f.User+"\x00"+f.Filter),
		).String()

		valid = append(valid, f)
	}
	c.RawFilters = valid
}
