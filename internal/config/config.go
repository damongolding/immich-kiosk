// Package config provides configuration management for the Immich Kiosk application.
//
// It includes structures and methods for loading, parsing, and managing
// configuration settings from various sources including YAML files,
// environment variables, and URL query parameters.
//
// The package offers functionality to:
// - Define default configuration values
// - Load configuration from files and environment variables
// - Override configuration with URL query parameters
// - Validate and process configuration settings
//
// Key types:
// - Config: The main configuration structure
// - KioskSettings: Settings specific to kiosk mode
//
// Key functions:
// - New: Creates a new Config instance with default values
// - Load: Loads configuration from a file and environment variables
// - ConfigWithOverrides: Applies overrides from URL queries to the configuration
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"charm.land/log/v2"
	"github.com/damongolding/immich-kiosk/internal/kiosk"
	"github.com/goodsign/monday"
	"github.com/mcuadros/go-defaults"
	"github.com/spf13/viper"
	"go.yaml.in/yaml/v3"

	"github.com/labstack/echo/v5"
)

const (
	defaultScheme     = "http://"
	DefaultDateLayout = "02/01/2006"

	AlbumOrderRandom     = "random"
	AlbumOrderAscending  = "ascending"
	AlbumOrderAsc        = "asc"
	AlbumOrderOldest     = "oldest"
	AlbumOrderDescending = "descending"
	AlbumOrderDesc       = "desc"
	AlbumOrderNewest     = "newest"

	redactedMarker = "REDACTED"

	// Secrets
	systemdCredDirEnv               = "CREDENTIALS_DIRECTORY"
	systemdCredAPIKeyFileEnv        = "kiosk_immich_api_key"
	systemdCredPasswordFileEnv      = "kiosk_password_file"
	systemdCredWeatherAPIKeyFileEnv = "kiosk_weather_api_key_file"

	apiKeyFileEnv        = "KIOSK_IMMICH_API_KEY_FILE"
	passwordFileEnv      = "KIOSK_PASSWORD_FILE"
	weatherAPIKeyFileEnv = "KIOSK_WEATHER_API_KEY_FILE"
)

type PostReloadFunc func(Config) error

type OfflineMode struct {
	// MaxSize specifies the maximum storage size for offline assets in a human-readable format e.g. "1GB", "2TB", "500MB"
	MaxSize string `yaml:"max_size" mapstructure:"max_size" default:"0"`
	// NumberOfAssets specifies the maximum number of assets to store in offline mode
	NumberOfAssets int `yaml:"number_of_assets" mapstructure:"number_of_assets" default:"100"`
	// ParallelDownloads specifies the maximum number of concurrent downloads in offline mode
	ParallelDownloads int `yaml:"parallel_downloads" mapstructure:"parallel_downloads" default:"1"`
	// ExpirationHours specifies how long offline assets should be kept before being considered expired (in hours)
	ExpirationHours int `yaml:"expiration_hours" mapstructure:"expiration_hours" default:"0"`
	// Enabled indicates whether offline mode is enabled
	Enabled bool `yaml:"enabled" mapstructure:"enabled" default:"false"`
}

type Redirects struct {
	ShowAlbums bool           `yaml:"show_albums" mapstructure:"show_albums" default:"false"`
	Items      []RedirectItem `yaml:"items" mapstructure:"items" default:"[]"`
}

// RedirectItem represents a URL redirection configuration with a friendly name.
type RedirectItem struct {
	// Name is the friendly identifier used to access the redirect
	Name string `yaml:"name" mapstructure:"name" redact:"true"`
	// URL is the destination address for the redirect
	URL string `yaml:"url" mapstructure:"url" redact:"true"`
	// Type specifies the redirect behaviour (e.g., "internal", "external")
	Type string `yaml:"type" mapstructure:"type"`
	// Category: an optional category for grouping redirects
	Category string `yaml:"category" mapstructure:"category" redact:"true"`
}

type MoreInfoShowOptions struct {
	AssetLink  bool `yaml:"asset_link" mapstructure:"asset_link" query:"more_info_show_asset_link" form:"more_info_show_asset_link" default:"true"`
	QRCode     bool `yaml:"qr_code" mapstructure:"qr_code" query:"more_info_show_qr_code" form:"more_info_show_qr_code" default:"true"`
	Rating     bool `yaml:"rating" mapstructure:"rating" query:"more_info_show_rating" form:"more_info_show_rating" default:"true"`
	LikeButton bool `yaml:"like_button" mapstructure:"like_button" query:"more_info_show_like_button" form:"more_info_show_like_button" default:"true"`
	HideButton bool `yaml:"hide_button" mapstructure:"hide_button" query:"more_info_show_hide_button" form:"more_info_show_hide_button" default:"true"`
}

type MoreInfo struct {
	Display bool `yaml:"display" mapstructure:"display" query:"more_info_display" form:"more_info_display" default:"true"`
	// LikeButtonAction indicates the action to take when the like button is clicked
	LikeButtonAction []string `json:"likeButtonAction" yaml:"like_button_action" mapstructure:"like_button_action" query:"more_info_like_button_action" form:"more_info_like_button_action" default:"[favorite]"`
	// HideButtonAction indicates the action to take when the hide button is clicked
	HideButtonAction []string            `json:"hideButtonAction" yaml:"hide_button_action" mapstructure:"hide_button_action" query:"more_info_hide_button_action" form:"more_info_hide_button_action" default:"[tag]"`
	Show             MoreInfoShowOptions `yaml:"show" mapstructure:"show"`
}

type KioskSettings struct {
	// Version
	Version string `json:"version" yaml:"version"`

	ConfigValidationLevel string `json:"configValidationLevel" yaml:"config_validation_level" mapstructure:"config_validation_level" default:"error" lowercase:"true"`

	// Password the password used to add authentication to the frontend
	Password string `json:"-" yaml:"password" mapstructure:"password" default:"" redact:"true"`

	RedirectsDeprecated []RedirectItem `json:"redirects" yaml:"redirects" mapstructure:"redirects"`

	// Port which port to use
	Port int `json:"port" yaml:"port" mapstructure:"port" default:"3000"`

	// FetchedAssetsSize the size of assets requests from Immich. min=1 max=1000
	FetchedAssetsSize int `json:"fetchedAssetsSize" yaml:"fetched_assets_size" mapstructure:"fetched_assets_size" default:"1000"`

	// HTTPTimeout time in seconds before an http request will timeout
	HTTPTimeout int `json:"httpTimeout" yaml:"http_timeout" mapstructure:"http_timeout" default:"20"`

	// VideoCacheDuration minutes a downloaded video is kept after it was last used
	VideoCacheDuration int `json:"videoCacheDuration" yaml:"video_cache_duration" mapstructure:"video_cache_duration" default:"10"`

	// ImmichOfflineGracePeriod minutes the current asset stays on screen while Immich is offline
	ImmichOfflineGracePeriod int `json:"immichOfflineGracePeriod" yaml:"immich_offline_grace_period" mapstructure:"immich_offline_grace_period" default:"5"`

	// BehindProxy specifies whether the kiosk is behind a proxy
	BehindProxy bool `json:"behindProxy" yaml:"behind_proxy" mapstructure:"behind_proxy" default:"false"`

	// DisableURLQueries disables the ability to override config via URL queries
	DisableURLQueries bool `json:"disableURLQueries" yaml:"disable_url_queries" mapstructure:"disable_url_queries" default:"false"`
	// DisableConfigEndpoint disables the config endpoint
	DisableConfigEndpoint bool `json:"disableConfigEndpoint"  yaml:"disable_config_endpoint" mapstructure:"disable_config_endpoint" default:"false"`

	// EnableURLBuilder enables the URL builder page and endpoints
	EnableURLBuilder bool `json:"enableURLBuilder" yaml:"enable_url_builder" mapstructure:"enable_url_builder" default:"false"`

	// WatchConfig if kiosk should watch config file for changes
	WatchConfig bool `json:"watchConfig" yaml:"watch_config" mapstructure:"watch_config" default:"false"`

	// MaintenanceFile setting this enables maintenance mode .e.g. "./config/MAINTENANCE"
	MaintenanceFile string `json:"maintenanceFile" yaml:"maintenance_file" mapstructure:"maintenance_file" default:""`

	// Cache enable/disable api call and image caching
	Cache bool `json:"cache" yaml:"cache" mapstructure:"cache" default:"true"`

	// PreFetch fetch and cache an image in the background
	PreFetch bool `json:"preFetch" yaml:"prefetch" mapstructure:"prefetch" default:"true"`

	// AssetWeighting use weighting when picking assets
	AssetWeighting bool `json:"assetWeighting" yaml:"asset_weighting" mapstructure:"asset_weighting" default:"true"`

	AllowedOrigins []string `json:"allowedOrigins" yaml:"allowed_origins" mapstructure:"allowed_origins" default:"[]"`

	// debug modes
	Debug        bool `json:"debug" yaml:"debug" mapstructure:"debug" default:"false"`
	DebugVerbose bool `json:"debugVerbose" yaml:"debug_verbose" mapstructure:"debug_verbose" default:"false"`

	DemoMode bool `json:"-" yaml:"-" mapstructure:"demo_mode" default:"false"`
}

type WeatherConfig struct {
	// Locations A list of locations to fetch and display weather data from. Each location
	Locations []WeatherLocation `json:"locations" yaml:"locations" mapstructure:"locations" default:"[]"`
	// RotationInterval The interval in seconds to rotate weather locations.
	RotationInterval int `json:"rotationInterval" yaml:"rotation_interval" mapstructure:"rotation_interval" query:"rotation_interval" form:"rotation_interval" default:"60"`
	// HasDefault indicates whether any weather location has been set as the default.
	HasDefault bool `json:"-" yaml:"-" default:"false"`
}

type WeatherLocationStatOptions struct {
	Humidity         bool `yaml:"humidity" mapstructure:"humidity" default:"false"`
	Wind             bool `yaml:"wind" mapstructure:"wind" default:"false"`
	WindDirection    bool `yaml:"wind_direction" mapstructure:"wind_direction" default:"false"`
	Visibility       bool `yaml:"visibility" mapstructure:"visibility" default:"false"`
	TemperatureRange bool `yaml:"temperature_range" mapstructure:"temperature_range" default:"false"`
}

type WeatherLocation struct {
	Name             string                     `yaml:"name" mapstructure:"name" redact:"true"`
	Lat              string                     `yaml:"lat" mapstructure:"lat" redact:"true"`
	Lon              string                     `yaml:"lon" mapstructure:"lon" redact:"true"`
	API              string                     `yaml:"api" mapstructure:"api" redact:"true" msgpack:"-"`
	Unit             string                     `yaml:"unit" mapstructure:"unit" redact:"true"`
	Lang             string                     `yaml:"lang" mapstructure:"lang" redact:"true"`
	Show             WeatherLocationStatOptions `yaml:"show" mapstructure:"show" default:""`
	Forecast         bool                       `yaml:"forecast" mapstructure:"forecast" default:"false"`
	RoundTemp        bool                       `yaml:"round_temperature" mapstructure:"round_temperature" default:"false"`
	CustomWeatherURL string                     `yaml:"custom_weather_url" mapstructure:"custom_weather_url" redact:"true"`
	Default          bool                       `yaml:"default" mapstructure:"default"`
}

type Webhook struct {
	URL    string `json:"url" yaml:"url" mapstructure:"url" redact:"true"`
	Event  string `json:"event" yaml:"event" mapstructure:"event"`
	Secret string `json:"secret" yaml:"secret" mapstructure:"secret" redact:"true"`
}

type Webhooks []Webhook

func (w Webhooks) ContainsEvent(event string) bool {
	for _, webhook := range w {
		if webhook.Event == event {
			return true
		}
	}
	return false
}

// ClientData represents the client-specific dimensions received from the frontend.
type ClientData struct {
	// FullyVersion stores the version info for Fully Kiosk Browser
	FullyVersion string `json:"fully_version" query:"fully_version" form:"fully_version"`
	// FullyWebviewVersion stores the webview version for Fully Kiosk Browser
	FullyWebviewVersion string `json:"fully_webview_version" query:"fully_webview_version" form:"fully_webview_version"`
	// FullyAndroidVersion stores the Android version for Fully Kiosk Browser
	FullyAndroidVersion string `json:"fully_android_version" query:"fully_android_version" form:"fully_android_version"`

	// ClientTime represents the client's current time
	ClientTime string `json:"client_time" query:"client_time" form:"client_time"`
	// Width represents the client's viewport width in pixels
	Width int `json:"client_width" query:"client_width" form:"client_width"`
	// Height represents the client's viewport height in pixels
	Height int `json:"client_height" query:"client_height" form:"client_height"`
	// MessageShown is true while the client shows an error page or message
	MessageShown bool `json:"client_message_shown" query:"client_message_shown" form:"client_message_shown"`

	// FullyScreenOrientation stores the screen orientation from Fully Kiosk Browser
	FullyScreenOrientation int `json:"fully_screen_orientation" query:"fully_screen_orientation" form:"fully_screen_orientation"`
	// FullyScreenBrightness stores the screen brightness level from Fully Kiosk Browser
	FullyScreenBrightness int `json:"fully_screen_brightness" query:"fully_screen_brightness" form:"fully_screen_brightness"`
}

type Videos struct {
	// Show whether to display videos
	Show bool `json:"show" yaml:"show" mapstructure:"show" query:"show_videos" form:"show_videos" default:"false"`
	// ExcludeOver excludes videos longer than the specified duration in seconds. 0 means no limit.
	ExcludeOver int `json:"excludeOver" yaml:"exclude_over" mapstructure:"exclude_over" query:"exclude_videos_over" form:"exclude_videos_over" default:"0"`
	// PlaybackLimit limits how many seconds of a video are played. 0 means play the whole video.
	PlaybackLimit int `json:"playbackLimit" yaml:"playback_limit" mapstructure:"playback_limit" query:"videos_playback_limit" form:"videos_playback_limit" default:"0"`
	// PlaybackStart where a limited playback starts: beginning or random.
	PlaybackStart string `json:"playbackStart" yaml:"playback_start" mapstructure:"playback_start" query:"videos_playback_start" form:"videos_playback_start" default:"beginning" lowercase:"true"`
}

type ImageLocation struct {
	// HideCity hide city from location UI
	HideCity bool `json:"hideCity" yaml:"hide_city" mapstructure:"hide_city" query:"image_location_hide_city" form:"image_location_hide_city" default:"false"`
	// HideState hide state from location UI
	HideState bool `json:"hideState" yaml:"hide_state" mapstructure:"hide_state" query:"image_location_hide_state" form:"image_location_hide_state" default:"false"`
	// HideCountry hide country from location UI
	HideCountry bool `json:"hideCountry" yaml:"hide_country" mapstructure:"hide_country" query:"image_location_hide_country" form:"image_location_hide_country" default:"false"`
}

type RawFilter struct {
	ID        string `json:"-" yaml:"-" mapstructure:"-"`
	Name      string `json:"name" yaml:"name" mapstructure:"name" default:"" redact:"true"`
	User      string `json:"user" yaml:"user" mapstructure:"user" default:"" redact:"true"`
	QueryOnly bool   `json:"queryOnly" yaml:"query_only" mapstructure:"query_only" default:"false"`
	Filter    string `json:"filter" yaml:"filter" mapstructure:"filter" default:"" redact:"true"`
}

type RawFilters []RawFilter

// GetByID returns the first filter with the given ID, or an error if none matches.
func (f RawFilters) GetByID(id string) (RawFilter, error) {
	for _, filter := range f {
		if filter.ID == id {
			return filter, nil
		}
	}

	return RawFilter{}, errors.New("filter not found")
}

// Config represents the main configuration structure for the Immich Kiosk application.
// It contains all the settings that control the behavior and appearance of the kiosk,
// including connection details, display options, image settings, and various feature toggles.
//
// The structure supports configuration through YAML files, environment variables,
// and URL query parameters. Many fields can be dynamically updated through URL queries
// during runtime.
//
// # Tags used in the configuration structure:
//   - mapstructure: field name from yaml file
//   - query: enables URL query parameter binding
//   - form: enables form parameter binding
//   - default: sets default value
//   - lowercase: converts string value to lowercase
type Config struct {
	// configLastModTime stores the last modification time of the configuration file
	configLastModTime time.Time `json:"-" yaml:"-"`
	// V is the viper instance used for configuration management
	V *viper.Viper `json:"-" yaml:"-"`
	// mu is a mutex used to ensure thread-safe access to the configuration
	mu *sync.RWMutex `json:"-" yaml:"-"`

	// ImmichUsersAPIKeys a map of usernames to their respective api keys for accessing Immich
	ImmichUsersAPIKeys map[string]string `json:"-" msgpack:"-" yaml:"immich_users_api_keys" mapstructure:"immich_users_api_keys" default:"{}" redact:"true"`
	// URLParamUsers the user(s) submitted via URL query parameter
	URLParamUsers []string `json:"user" yaml:"-" mapstructure:"-" query:"user" form:"user" default:"[]" redact:"true"`
	// ReloadTimeStamp timestamp for when the last client reload was called for
	ReloadTimeStamp string `json:"-" yaml:"-"`
	// configHash stores the SHA-256 hash of the configuration file
	configHash string `json:"-" yaml:"-"`
	// SystemLang the system language
	SystemLang monday.Locale `json:"-" yaml:"-" default:"en_GB"`

	// History past shown images
	History []string `json:"history" yaml:"-" form:"history" default:"[]"`

	// ClientData data sent from the client with data regarding itself
	ClientData ClientData `yaml:"-"`

	// ImmichAPIKey Immich key to access assets
	ImmichAPIKey string `json:"-" msgpack:"-" yaml:"immich_api_key" mapstructure:"immich_api_key" default:"" redact:"true"`
	// ImmichURL Immuch base url
	ImmichURL string `json:"-" yaml:"immich_url" mapstructure:"immich_url" default:"" redact:"true"`

	// ImmichExternalURL specifies an external URL for Immich access. This can be used when
	// the Immich instance is accessed through a different URL externally vs internally
	// (e.g., when using reverse proxies or different network paths)
	ImmichExternalURL string `json:"-" yaml:"immich_external_url" mapstructure:"immich_external_url" default:"" redact:"true"`

	// ShowTime whether to display clock
	ShowTime bool `json:"showTime" yaml:"show_time" mapstructure:"show_time" query:"show_time" form:"show_time" default:"false"`
	// TimeFormat whether to use 12 of 24 hour format for clock
	TimeFormat string `json:"timeFormat" yaml:"time_format" mapstructure:"time_format" query:"time_format" form:"time_format" default:"24"`
	// ShowAmPm whether to display am/pm when using 12 hour format
	ShowAmPm bool `json:"showAmPm" yaml:"show_am_pm" mapstructure:"show_am_pm" query:"show_am_pm" form:"show_am_pm" default:"true"`
	// ShowSeconds whether to display seconds on the clock
	ShowSeconds bool `json:"showSeconds" yaml:"show_seconds" mapstructure:"show_seconds" query:"show_seconds" form:"show_seconds" default:"false"`
	// ShowDate whether to display date
	ShowDate bool `json:"showDate" yaml:"show_date" mapstructure:"show_date" query:"show_date" form:"show_date" default:"false"`
	//  DateFormat format for date
	DateFormat string `json:"dateFormat" yaml:"date_format" mapstructure:"date_format" query:"date_format" form:"date_format" default:"DD/MM/YYYY"`
	// ClockSource source of clock time
	ClockSource string `json:"clockSource" yaml:"clock_source" mapstructure:"clock_source" query:"clock_source" form:"clock_source" default:"client" lowercase:"true"`

	// Duration in seconds to display assets
	Duration int `json:"duration" yaml:"duration" mapstructure:"duration" query:"duration" form:"duration" default:"60"`
	// DisableScreensaver asks browser to disable screensaver
	DisableScreensaver bool `json:"disableScreensaver" yaml:"disable_screensaver" mapstructure:"disable_screensaver" query:"disable_screensaver" form:"disable_screensaver" default:"false"`

	// SelectedUser selected user from User for the specific request
	SelectedUser string `json:"selectedUser" yaml:"-" default:""`
	// MenuPosition position of menu
	MenuPosition string `json:"menuPosition" yaml:"menu_position" mapstructure:"menu_position" query:"menu_position" form:"menu_position" default:"top"`
	// OptimizeImages tells Kiosk to optimize images
	OptimizeImages bool `json:"optimize_images" yaml:"optimize_images" mapstructure:"optimize_images" query:"optimize_images" form:"optimize_images" default:"false"`
	// ImageDelivery how images reach the browser: "inline" embeds them in the page as data URIs,
	// "url" serves them from short-lived URLs that are loaded before the slide is shown
	ImageDelivery string `json:"imageDelivery" yaml:"image_delivery" mapstructure:"image_delivery" query:"image_delivery" form:"image_delivery" default:"url" lowercase:"true"`
	// UseGpu tells Kiosk to use GPU where possible
	UseGpu bool `json:"useGpu" yaml:"use_gpu" mapstructure:"use_gpu" query:"use_gpu" form:"use_gpu" default:"true"`
	// BurnInInterval specifies (in minutes) the interval between burn-in cycles. 0 disables.
	BurnInInterval int `json:"burnInInterval" yaml:"burn_in_interval" mapstructure:"burn_in_interval" query:"burn_in_interval" form:"burn_in_interval" default:"0"`
	// BurnInDuration specifies how long (in seconds) the burn-in effect lasts
	BurnInDuration int `json:"burnInDuration" yaml:"burn_in_duration" mapstructure:"burn_in_duration" query:"burn_in_duration" form:"burn_in_duration" default:"30"`
	// BurnInOpacity specifies the opacity (0-100) of UI elements during burn-in shift
	BurnInOpacity int `json:"burnInOpacity" yaml:"burn_in_opacity" mapstructure:"burn_in_opacity" query:"burn_in_opacity" form:"burn_in_opacity" default:"70"`

	// ShowArchived allow archived image to be displayed
	ShowArchived bool `json:"showArchived" yaml:"show_archived" mapstructure:"show_archived" query:"show_archived" form:"show_archived" default:"false"`

	// IDs of people to display
	People           []string `json:"people" yaml:"people" mapstructure:"people" query:"person" form:"person" default:"[]" redact:"true"`
	RequireAllPeople bool     `json:"requireAllPeople" yaml:"require_all_people" mapstructure:"require_all_people" query:"require_all_people" form:"require_all_people" default:"false"`
	ExcludedPeople   []string `json:"excludedPeople" yaml:"excluded_people" mapstructure:"excluded_people" query:"exclude_person" form:"exclude_person" default:"[]" redact:"true"`

	// IDs of album(s) to display
	Albums []string `json:"albums" yaml:"albums" mapstructure:"albums" query:"album" form:"album" default:"[]" redact:"true"`
	// AlbumOrder specifies the order in which album assets are displayed.
	AlbumOrder     string   `json:"album_order" yaml:"album_order" mapstructure:"album_order" query:"album_order" form:"album_order" default:"random"`
	ExcludedAlbums []string `json:"excluded_albums" yaml:"excluded_albums" mapstructure:"excluded_albums" query:"exclude_album" form:"exclude_album" default:"[]" redact:"true"`

	// Dates date ranges
	Dates []string `json:"dates" yaml:"dates" mapstructure:"dates" query:"date" form:"date" default:"[]"`

	// Tags Name of tag to display
	Tags         []string `json:"tags" yaml:"tags" mapstructure:"tags" query:"tag" form:"tag" default:"[]" lowercase:"true" redact:"true"`
	ExcludedTags []string `json:"excluded_tags" yaml:"excluded_tags" mapstructure:"excluded_tags" query:"exclude_tag" form:"exclude_tag" default:"[]" lowercase:"true" redact:"true"`

	// Rating number representing stars
	Rating float32 `json:"rating" yaml:"rating" mapstructure:"rating" query:"rating" form:"rating" default:"-1"`

	// ExcludedPartners ID(s) of partner to exclude
	ExcludedPartners []string `json:"excluded_partners" yaml:"excluded_partners" mapstructure:"excluded_partners" query:"exclude_partner" form:"exclude_partner" default:"[]" redact:"true"`

	// Memories show memories
	Memories       bool    `json:"memories" yaml:"memories" mapstructure:"memories" query:"memories" form:"memories" default:"false"`
	MemoriesOnly   bool    `json:"memoriesOnly" yaml:"memories_only" mapstructure:"memories_only" query:"memories_only" form:"memories_only" default:"false"`
	PastMemoryDays int     `json:"pastMemoryDays" yaml:"past_memory_days" mapstructure:"past_memory_days" query:"past_memory_days" form:"past_memory_days" default:"0"`
	MemoryWeight   float64 `json:"memoryWeight" yaml:"memory_weight" mapstructure:"memory_weight" default:"1.0"`

	Timelines []string `json:"timelines" yaml:"timelines" mapstructure:"timelines" query:"timeline" form:"timeline" default:"[]" redact:"true"`

	// FilterDate filter certain asset bucket assets by date range
	FilterDate string `json:"filterDate" yaml:"filter_date" mapstructure:"filter_date" query:"filter_date" form:"filter_date" default:""`
	// FilterNewest filter certain asset bucket assets by the newest X assets
	FilterNewest int `json:"filterNewest" yaml:"filter_newest" mapstructure:"filter_newest" query:"filter_newest" form:"filter_newest" default:"0"`
	// FilterExcludeFaces filter certain asset bucket assets by the presence of faces
	FilterExcludeFaces bool `json:"filterExcludeFaces" yaml:"filter_exclude_faces" mapstructure:"filter_exclude_faces" query:"filter_exclude_faces" form:"filter_exclude_faces" default:"false"`
	// FilterFavorites filter certain asset bucket assets to only favorites
	FilterFavorites bool `json:"filterFavorites" yaml:"filter_favorites" mapstructure:"filter_favorites" query:"filter_favorites" form:"filter_favorites" default:"false"`

	// ShowClearCacheButton display a button to clear cache
	ShowClearCacheButton bool `json:"showClearCacheButton" yaml:"show_clear_cache_button" mapstructure:"show_clear_cache_button" query:"show_clear_cache_button" form:"show_clear_cache_button" default:"false"`
	// ShowProgressBar display a progress bar
	ShowProgressBar bool `json:"showProgressBar" yaml:"show_progress_bar" mapstructure:"show_progress_bar" query:"show_progress_bar" form:"show_progress_bar" default:"false"`
	// ProgressBarPosition
	ProgressBarPosition string `json:"progressBarPosition" yaml:"progress_bar_position" mapstructure:"progress_bar_position" query:"progress_bar_position" form:"progress_bar_position" default:"top"`
	// DisableUI a shortcut to disable ShowTime, ShowDate, ShowImageTime and ShowImageDate
	DisableUI bool `json:"disableUi" yaml:"disable_ui" mapstructure:"disable_ui" query:"disable_ui" form:"disable_ui" default:"false"`
	// DisableNavigation remove navigation
	DisableNavigation bool `json:"disableNavigation" yaml:"disable_navigation" mapstructure:"disable_navigation" query:"disable_navigation" form:"disable_navigation" default:"false"`
	// Frameless remove border on frames
	Frameless bool `json:"frameless" yaml:"frameless" mapstructure:"frameless" query:"frameless" form:"frameless" default:"false"`
	// FramePadding add padding to Kiosk
	FramePadding []int `json:"framePadding" yaml:"frame_padding" mapstructure:"frame_padding" query:"frame_padding" form:"frame_padding" default:"[]"`
	// HideCursor hide cursor via CSS
	HideCursor bool `json:"hideCursor" yaml:"hide_cursor" mapstructure:"hide_cursor" query:"hide_cursor" form:"hide_cursor" default:"false"`
	// FontSize the base font size as a percentage
	FontSize int `json:"fontSize" yaml:"font_size" mapstructure:"font_size" query:"font_size" form:"font_size" default:"100"`
	// BackgroundBlur whether to display blurred image as background
	BackgroundBlur bool `json:"backgroundBlur" yaml:"background_blur" mapstructure:"background_blur" query:"background_blur" form:"background_blur" default:"true"`
	// BackgroundBlurAmount the amount of blur to apply
	BackgroundBlurAmount int `json:"backgroundBlurAmount" yaml:"background_blur_amount" mapstructure:"background_blur_amount" query:"background_blur_amount" form:"background_blur_amount" default:"20"`
	// Theme which theme to use
	Theme string `json:"theme" yaml:"theme" mapstructure:"theme" query:"theme" form:"theme" default:"fade" lowercase:"true"`
	// Layout which layout to use
	Layout string `json:"layout" yaml:"layout" mapstructure:"layout" query:"layout" form:"layout" default:"single" lowercase:"true"`

	SplitviewSource string `json:"splitviewSource" yaml:"splitview_source" mapstructure:"splitview_source" query:"splitview_source" form:"splitview_source" default:"same" lowercase:"true"`
	CollageSource   string `json:"collageSource" yaml:"collage_source" mapstructure:"collage_source" query:"collage_source" form:"collage_source" default:"same" lowercase:"true"`
	// CollageLayouts the collage arrangements to pick from; empty means all
	CollageLayouts []string `json:"collageLayouts" yaml:"collage_layouts" mapstructure:"collage_layouts" query:"collage_layout" form:"collage_layout" default:"[]" lowercase:"true" choices:"true"`

	// UpArrowAction action to perform when up arrow is pressed
	UpArrowAction string `json:"upArrowAction" yaml:"up_arrow_action" mapstructure:"up_arrow_action" query:"up_arrow_action" form:"up_arrow_action" default:"" lowercase:"true"`
	// DownArrowAction action to perform when down arrow is pressed
	DownArrowAction string `json:"downArrowAction" yaml:"down_arrow_action" mapstructure:"down_arrow_action" query:"down_arrow_action" form:"down_arrow_action" default:"" lowercase:"true"`

	// SleepStart when to start sleep mode
	SleepStart string `json:"sleepStart" yaml:"sleep_start" mapstructure:"sleep_start" query:"sleep_start" form:"sleep_start" default:""`
	// SleepEnd when to exit sleep mode
	SleepEnd string `json:"sleepEnd" yaml:"sleep_end" mapstructure:"sleep_end" query:"sleep_end" form:"sleep_end" default:""`
	// SleepIcon display sleep icon
	SleepIcon bool `json:"sleepIcon" yaml:"sleep_icon" mapstructure:"sleep_icon" query:"sleep_icon" form:"sleep_icon" default:"true"`
	// SleepDimScreen dim screen when sleep mode is active (for Fully Kiosk Browser)
	SleepDimScreen bool `json:"sleepDimScreen" yaml:"sleep_dim_screen" mapstructure:"sleep_dim_screen" query:"sleep_dim_screen" form:"sleep_dim_screen" default:"false"`
	// SleepDisable disable sleep via url queries
	DisableSleep bool `json:"disableSleep" yaml:"disable_sleep" query:"disable_sleep" form:"disable_sleep" default:"false"`

	// Transition which transition to use none|fade|cross-fade|slide-(up|right|down|left|random)|push-(up|right|down|left|random)
	Transition string `json:"transition" yaml:"transition" mapstructure:"transition" query:"transition" form:"transition" default:"" lowercase:"true"`
	// FadeTransitionDuration sets the length of the fade transition
	FadeTransitionDuration float32 `json:"fadeTransitionDuration" yaml:"fade_transition_duration" mapstructure:"fade_transition_duration" query:"fade_transition_duration" form:"fade_transition_duration" default:"1"`
	// CrossFadeTransitionDuration sets the length of the cross-fade transition
	CrossFadeTransitionDuration float32 `json:"crossFadeTransitionDuration" yaml:"cross_fade_transition_duration" mapstructure:"cross_fade_transition_duration" query:"cross_fade_transition_duration" form:"cross_fade_transition_duration" default:"1"`
	// SlideTransitionDuration sets the length of the slide transition
	SlideTransitionDuration float32 `json:"slideTransitionDuration" yaml:"slide_transition_duration" mapstructure:"slide_transition_duration" query:"slide_transition_duration" form:"slide_transition_duration" default:"2"`
	// PushTransitionDuration sets the length of the push transition
	PushTransitionDuration float32 `json:"pushTransitionDuration" yaml:"push_transition_duration" mapstructure:"push_transition_duration" query:"push_transition_duration" form:"push_transition_duration" default:"3"`

	// ImageFit the fit style for main image
	ImageFit string `json:"imageFit" yaml:"image_fit" mapstructure:"image_fit" query:"image_fit" form:"image_fit" default:"contain" lowercase:"true"`
	// ImageEffect which effect to apply to image (if any)
	ImageEffect string `json:"imageEffect" yaml:"image_effect" mapstructure:"image_effect" query:"image_effect" form:"image_effect" default:"" lowercase:"true"`
	// ImageEffectAmount the amount of effect to apply
	ImageEffectAmount int `json:"imageEffectAmount" yaml:"image_effect_amount" mapstructure:"image_effect_amount" query:"image_effect_amount" form:"image_effect_amount" default:"120"`
	// UseOriginalImage use the original image
	UseOriginalImage bool `json:"useOriginalImage" yaml:"use_original_image" mapstructure:"use_original_image" query:"use_original_image" form:"use_original_image" default:"false"`

	// Videos video display and playback options
	Videos Videos `json:"videos" yaml:"videos" mapstructure:"videos"`
	// ShowVideosDeprecated replaced by videos.show
	ShowVideosDeprecated bool `json:"-" yaml:"-" mapstructure:"show_videos"`
	// ExcludeVideosOverDeprecated replaced by videos.exclude_over
	ExcludeVideosOverDeprecated int `json:"-" yaml:"-" mapstructure:"exclude_videos_over"`
	// LivePhotos show live photos
	LivePhotos         bool `json:"livePhotos" yaml:"live_photos" mapstructure:"live_photos" query:"live_photos" form:"live_photos" default:"false"`
	LivePhotoLoopDelay int  `json:"livePhotoLoopDelay" yaml:"live_photo_loop_delay" mapstructure:"live_photo_loop_delay" query:"live_photo_loop_delay" form:"live_photo_loop_delay" default:"0"`
	// ShowAnimatedGifs show animated gifs
	ShowAnimatedGifs bool `json:"showAnimatedGifs" yaml:"show_animated_gifs" mapstructure:"show_animated_gifs" query:"show_animated_gifs" form:"show_animated_gifs" default:"false"`

	// ShowImageRating display stars is image is rated
	ShowImageRating bool `json:"showImageRating" yaml:"show_image_rating" mapstructure:"show_image_rating" query:"show_image_rating" form:"show_image_rating" default:"false"`
	// ShowOwner whether to display owner
	ShowOwner bool `json:"showOwner" yaml:"show_owner" mapstructure:"show_owner" query:"show_owner" form:"show_owner" default:"false"`
	// ShowAlbumName whether to display the album name
	ShowAlbumName bool `json:"showAlbumName" yaml:"show_album_name" mapstructure:"show_album_name" query:"show_album_name" form:"show_album_name" default:"false"`
	// ShowPersonName whether to display the person name
	ShowPersonName bool `json:"showPersonName" yaml:"show_person_name" mapstructure:"show_person_name" query:"show_person_name" form:"show_person_name" default:"false"`
	// ShowPersonAge whether to display the person age
	ShowPersonAge bool `json:"showPersonAge" yaml:"show_person_age" mapstructure:"show_person_age" query:"show_person_age" form:"show_person_age" default:"false"`
	// ShowAgeYearUnit whether to show year unit
	ShowAgeYearUnit bool `json:"showAgeYearUnit" yaml:"show_age_year_unit" mapstructure:"show_age_year_unit" query:"show_age_year_unit" form:"show_age_year_unit" default:"false"`
	// AgeSwitchToYearsAfter when to switch from months to years
	AgeSwitchToYearsAfter int `json:"ageSwitchToYearsAfter" yaml:"age_switch_to_years_after" mapstructure:"age_switch_to_years_after" query:"age_switch_to_years_after" form:"age_switch_to_years_after" default:"1"`
	// ShowImageTime whether to display image time
	ShowImageTime bool `json:"showImageTime" yaml:"show_image_time" mapstructure:"show_image_time" query:"show_image_time" form:"show_image_time" default:"false"`
	// ImageTimeFormat  whether to use 12 of 24 hour format
	ImageTimeFormat string `json:"imageTimeFormat" yaml:"image_time_format" mapstructure:"image_time_format" query:"image_time_format" form:"image_time_format" default:""`
	// ShowImageDate whether to display image date
	ShowImageDate bool `json:"showImageDate" yaml:"show_image_date" mapstructure:"show_image_date" query:"show_image_date" form:"show_image_date"  default:"false"`
	// ImageDateFormat format for image date
	ImageDateFormat string `json:"imageDateFormat" yaml:"image_date_format" mapstructure:"image_date_format" query:"image_date_format" form:"image_date_format" default:""`
	// ShowImageDescription isplay image description
	ShowImageDescription bool `json:"showImageDescription" yaml:"show_image_description" mapstructure:"show_image_description" query:"show_image_description" form:"show_image_description" default:"false"`
	// ShowImageCamera display camera model
	ShowImageCamera bool `json:"showImageCamera" yaml:"show_image_camera" mapstructure:"show_image_camera" query:"show_image_camera" form:"show_image_camera" default:"false"`
	// ShowImageExif display image exif data (f number, iso, shutter speed, Focal length)
	ShowImageExif bool `json:"showImageExif" yaml:"show_image_exif" mapstructure:"show_image_exif" query:"show_image_exif" form:"show_image_exif" default:"false"`
	// ShowImageQR display image QR code
	ShowImageQR bool `json:"showImageQR" yaml:"show_image_qr" mapstructure:"show_image_qr" query:"show_image_qr" form:"show_image_qr" default:"false"`
	// ShowImageLocation display image location data
	ShowImageLocation bool          `json:"showImageLocation" yaml:"show_image_location" mapstructure:"show_image_location" query:"show_image_location" form:"show_image_location" default:"false"`
	ImageLocation     ImageLocation `json:"imageLocation" yaml:"image_location" mapstructure:"image_location" default:""`
	// HideCountries hide country names in location information
	HideCountries []string `json:"hideCountries" yaml:"hide_countries" mapstructure:"hide_countries" query:"hide_countries" form:"hide_countries" default:"[]"`
	// ShowImageID display image ID
	ShowImageID bool `json:"showImageID" yaml:"show_image_id" mapstructure:"show_image_id" query:"show_image_id" form:"show_image_id" default:"false"`
	// ShowUser whether to display user
	ShowUser bool `json:"showUser" yaml:"show_user" mapstructure:"show_user" query:"show_user" form:"show_user" default:"false"`

	MoreInfo MoreInfo `json:"moreInfo" yaml:"more_info" mapstructure:"more_info"`

	ButtonOpenInApp bool `json:"buttonOpenInApp" yaml:"button_open_in_app" mapstructure:"button_open_in_app" query:"button_open_in_app" form:"button_open_in_app" default:"false"`
	QrCodeOpenInApp bool `json:"qrCodeOpenInApp" yaml:"qr_code_open_in_app" mapstructure:"qr_code_open_in_app" query:"qr_code_open_in_app" form:"qr_code_open_in_app" default:"true"`

	Weather WeatherConfig `json:"weather" yaml:"weather" mapstructure:"weather"`

	// RedirectsMap provides O(1) lookup of redirect URLs by their friendly name
	RedirectsMap map[string]RedirectItem `json:"-" yaml:"-"`
	// Redirects defines a list of URL redirections with friendly names
	Redirects Redirects `yaml:"redirects" mapstructure:"redirects" default:"[]"`

	Iframe []string `json:"iframe" yaml:"iframe" mapstructure:"iframe" query:"iframe" form:"iframe" default:"[]"`

	// CustomCSSClass add a class to the body tag
	CustomCSSClass string `json:"customCSSClass" yaml:"custom_css_class" mapstructure:"custom_css_class" query:"custom_css_class" form:"custom_css_class" default:""`
	// CustomCSS use custom css file
	CustomCSS bool `json:"customCSS" yaml:"custom_css" mapstructure:"custom_css" query:"custom_css" form:"custom_css" default:"true"`

	// Webhooks defines a list of webhook endpoints and their associated events that should trigger notifications.
	Webhooks Webhooks `json:"webhooks" yaml:"webhooks" mapstructure:"webhooks" default:"[]"`

	// Blacklist define a list of assets to skip
	Blacklist []string `json:"blacklist" yaml:"blacklist" mapstructure:"blacklist" default:"[]" redact:"true"`

	OfflineMode    OfflineMode `json:"offlineMode" yaml:"offline_mode" mapstructure:"offline_mode"`
	UseOfflineMode bool        `json:"useOfflineMode" yaml:"use_offline_mode" mapstructure:"use_offline_mode" query:"use_offline_mode" form:"use_offline_mode" default:"false"`

	// CacheDuration user specified duration (in seconds) for which cache entries should be kept before expiring.
	CacheDuration int `json:"cacheDuration" yaml:"cache_duration" mapstructure:"cache_duration" query:"cache_duration" form:"cache_duration" default:"0"`

	RawFilters RawFilters `json:"rawFilters" yaml:"raw_filters" mapstructure:"raw_filters" default:"[]"`

	// Kiosk settings that are unable to be changed via URL queries
	Kiosk KioskSettings `json:"kiosk" yaml:"kiosk" mapstructure:"kiosk"`
}

// New returns a new config pointer instance
func New() *Config {
	c := &Config{
		V:               viper.NewWithOptions(viper.ExperimentalBindStruct()),
		mu:              &sync.RWMutex{},
		ReloadTimeStamp: time.Now().Format(time.RFC3339),
	}
	defaults.SetDefaults(c)
	return c
}

// bindEnvironmentVariables binds specific environment variables to their corresponding
// configuration keys in the Viper instance. This function allows for easy mapping
// between environment variables and configuration settings.
//
// It iterates through a predefined list of mappings between config keys and
// environment variable names, binding each pair using Viper's BindEnv method.
//
// If any errors occur during the binding process, they are collected and
// returned as a single combined error.
//
// Parameters:
//   - v: A pointer to a viper.Viper instance to which the environment variables will be bound.
//
// Returns:
//   - An error if any binding operations fail, or nil if all bindings are successful.
func bindEnvironmentVariables(v *viper.Viper) error {
	var errs []error

	bindVars := []struct {
		configKey string
		envVar    string
	}{
		{"image_location.hide_city", "KIOSK_IMAGE_LOCATION_HIDE_CITY"},
		{"image_location.hide_state", "KIOSK_IMAGE_LOCATION_HIDE_STATE"},
		{"image_location.hide_country", "KIOSK_IMAGE_LOCATION_HIDE_COUNTRY"},
		{"videos.show", "KIOSK_SHOW_VIDEOS"},
		{"videos.exclude_over", "KIOSK_EXCLUDE_VIDEOS_OVER"},
		{"videos.playback_limit", "KIOSK_VIDEOS_PLAYBACK_LIMIT"},
		{"videos.playback_start", "KIOSK_VIDEOS_PLAYBACK_START"},
		{"more_info.display", "KIOSK_MORE_INFO_DISPLAY"},
		{"more_info.like_button_action", "KIOSK_MORE_INFO_LIKE_BUTTON_ACTION"},
		{"more_info.hide_button_action", "KIOSK_MORE_INFO_HIDE_BUTTON_ACTION"},
		{"more_info.show.asset_link", "KIOSK_MORE_INFO_SHOW_ASSET_LINK"},
		{"more_info.show.qr_code", "KIOSK_MORE_INFO_SHOW_QR_CODE"},
		{"more_info.show.rating", "KIOSK_MORE_INFO_SHOW_RATING"},
		{"more_info.show.like_button", "KIOSK_MORE_INFO_SHOW_LIKE_BUTTON"},
		{"more_info.show.hide_button", "KIOSK_MORE_INFO_SHOW_HIDE_BUTTON"},
		{"kiosk.port", "KIOSK_PORT"},
		{"kiosk.behind_proxy", "KIOSK_BEHIND_PROXY"},
		{"kiosk.watch_config", "KIOSK_WATCH_CONFIG"},
		{"kiosk.disable_url_queries", "KIOSK_DISABLE_URL_QUERIES"},
		{"kiosk.disable_config_endpoint", "KIOSK_DISABLE_CONFIG_ENDPOINT"},
		{"kiosk.enable_url_builder", "KIOSK_ENABLE_URL_BUILDER"},
		{"kiosk.fetched_assets_size", "KIOSK_FETCHED_ASSETS_SIZE"},
		{"kiosk.http_timeout", "KIOSK_HTTP_TIMEOUT"},
		{"kiosk.video_cache_duration", "KIOSK_VIDEO_CACHE_DURATION"},
		{"kiosk.immich_offline_grace_period", "KIOSK_IMMICH_OFFLINE_GRACE_PERIOD"},
		{"kiosk.password", "KIOSK_PASSWORD"},
		{"kiosk.cache", "KIOSK_CACHE"},
		{"kiosk.prefetch", "KIOSK_PREFETCH"},
		{"kiosk.asset_weighting", "KIOSK_ASSET_WEIGHTING"},
		{"kiosk.debug", "KIOSK_DEBUG"},
		{"kiosk.debug_verbose", "KIOSK_DEBUG_VERBOSE"},
		{"kiosk.demo_mode", "KIOSK_DEMO_MODE"},
		{"kiosk.config_validation_level", "KIOSK_CONFIG_VALIDATION_LEVEL"},
		{"offline_mode.enabled", "KIOSK_OFFLINE_MODE_ENABLED"},
		{"offline_mode.number_of_assets", "KIOSK_OFFLINE_MODE_NUMBER_OF_ASSETS"},
		{"offline_mode.max_size", "KIOSK_OFFLINE_MODE_MAX_SIZE"},
		{"offline_mode.expiration_hours", "KIOSK_OFFLINE_MODE_EXPIRATION_HOURS"},
	}

	for _, bv := range bindVars {
		if err := v.BindEnv(bv.configKey, bv.envVar); err != nil {
			errs = append(errs, err)
		}
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	return nil
}

// isValidYAML checks if the given file is a valid YAML file.
func isValidYAML(filename string) error {
	content, err := os.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("reading file: %w", err)
	}

	var data any
	if err = yaml.Unmarshal(content, &data); err != nil {
		return fmt.Errorf("invalid YAML: %w", err)
	}

	return nil
}

func configErrCheck(readInConfigErr error, configFileUsed string) error {
	if readInConfigErr == nil {
		return nil
	}

	var configFileNotFoundErr viper.ConfigFileNotFoundError
	switch {
	case errors.As(readInConfigErr, &configFileNotFoundErr):
		err := configDirPermCheck()
		if err != nil {
			lowerErr := strings.ToLower(configFileNotFoundErr.Error())
			return errors.Join(err, errors.New(lowerErr))
		}

		log.Info("Not using config.yaml")

	case errors.Is(readInConfigErr, fs.ErrPermission):
		fileInfo, err := os.Stat(configFileUsed)
		if err != nil {
			return fmt.Errorf("getting config file info: %w", err)
		}

		mode := fmt.Sprintf("%o", fileInfo.Mode().Perm())
		return fmt.Errorf("config file permission is %s, it should be %o: %w", mode, os.FileMode(0o644), readInConfigErr)

	case isValidYAML(configFileUsed) != nil:
		return fmt.Errorf("invalid YAML: %w", readInConfigErr)
	}

	return nil
}

func configDirPermCheck() error {
	dirInfo, err := os.Stat("./config")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("getting config dir info: %w", err)
	}

	if !dirInfo.IsDir() {
		return errors.New("./config exists but is not a directory")
	}

	mode := fmt.Sprintf("%o", dirInfo.Mode().Perm())
	if mode != "755" {
		return fmt.Errorf("config directory permission is %s, it should be %o", mode, os.FileMode(0o755))
	}

	return nil
}

// load loads yaml config file into memory, then loads ENV vars. ENV vars overwrites yaml settings.
func (c *Config) Load() error {
	if bindErr := bindEnvironmentVariables(c.V); bindErr != nil {
		log.Error("binding environment variables", "err", bindErr)
	}

	c.V.SetConfigName("config")
	c.V.SetConfigType("yaml")

	// Add potential paths for the configuration file
	c.V.AddConfigPath(".")         // Look in the current directory
	c.V.AddConfigPath("./config/") // Look in the 'config/' subdirectory
	c.V.AddConfigPath("../../")    // Look in the parent directory for testing

	if os.Getenv("KIOSK_DEMO_MODE") != "" {
		c.V.SetConfigFile("./demo.config.yaml") // use demo config file
	}

	c.V.SetEnvPrefix("kiosk")

	c.V.AutomaticEnv()

	readInConfigErr := c.V.ReadInConfig()
	readInConfigErr = configErrCheck(readInConfigErr, c.V.ConfigFileUsed())
	if readInConfigErr != nil {
		return readInConfigErr
	}

	level := strings.ToLower(strings.TrimSpace(c.V.GetString("kiosk.config_validation_level")))
	if level != kiosk.ConfigValidationWarning && level != kiosk.ConfigValidationError && level != kiosk.ConfigValidationOff {
		level = kiosk.ConfigValidationError
	}

	valid := checkSchema(c.V.AllSettings(), level)
	if !valid && level != kiosk.ConfigValidationWarning {
		log.Fatal("Invalid configuration")
	}

	if err := c.V.Unmarshal(c); err != nil {
		log.Error("Environment can't be loaded", "err", err)
		return err
	}

	c.checkSecrets()
	c.checkRequiredFields()
	c.checkUsersAPIKeys()
	c.checkTimelines()
	c.checkLowercaseTaggedFields()
	c.checkAssetBuckets()
	c.checkIDs("blacklist", c.Blacklist, false, false)
	c.checkIDs("people", c.People, true, true)
	c.checkIDs("excluded_people", c.ExcludedPeople, false, true)
	c.checkIDs("albums", c.Albums, true, true)
	c.checkIDs("excluded_albums", c.ExcludedAlbums, false, false)
	c.checkIDs("excluded_partners", c.ExcludedPartners, false, false)
	c.checkRawFilters()
	c.checkAlbumOrder()
	c.checkExcludedAlbums()
	c.checkTags()
	c.checkRating()
	c.checkExcludedTags()
	c.checkURLScheme()
	c.checkHideCountries()
	c.checkWeatherLocations()
	c.checkWeatherRotationInterval()
	c.checkDebuging()
	c.checkFetchedAssetsSize()
	c.checkVideoCacheDuration()
	c.checkImmichOfflineGracePeriod()
	c.checkRedirects()
	c.checkOffline()
	c.checkBurnIn()
	c.checkImageDelivery()
	c.checkCollageSource()
	c.checkVideos()
	c.checkCollageLayouts()
	c.checkFilterNewest()

	return nil
}

// ResetBuckets clears all the asset bucket slice fields (Person, Album, Date)
// in the Config structure. This is typically used when applying new query parameters
// to ensure old values don't persist. When querying specific buckets, the previous
// values need to be cleared to avoid mixing unintended assets.
func (c *Config) ResetBuckets() {
	c.People = []string{}
	c.Albums = []string{}
	c.Dates = []string{}
	c.Tags = []string{}
	c.Timelines = []string{}
	c.Rating = -1
}

func getHistory(queries url.Values) []string {
	h := make([]string, 0, len(queries))

	for key, query := range queries {
		if key == "history" {
			h = append(h, query...)
		}
	}

	return h
}

// RawFilterURLQueries keeps filters whose names match q, in query order.
// Repeated names can repeat filters; an empty or unmatched q clears the filters.
func (c *Config) RawFilterURLQueries(q []string) {
	if len(q) == 0 || slices.Contains(q, "none") {
		c.RawFilters = []RawFilter{}
		return
	}

	o := make([]RawFilter, 0, len(c.RawFilters))

	for _, s := range q {
		for _, rf := range c.RawFilters {
			if s == rf.Name {
				rf.QueryOnly = false
				o = append(o, rf)
			}
		}
	}

	if len(o) == 0 {
		log.Warn("No Raw filters found with", "name", q)
	}

	c.RawFilters = o
}

// queryFormMergeKey stores the original multipart field names on the echo
// context so the query merge below runs once per request.
const queryFormMergeKey = "ucsurfQueryFormMerged"

// hasFoldKey reports whether m has a key equal to s, ignoring ASCII case.
func hasFoldKey(m map[string][]string, s string) bool {
	for k := range m {
		if strings.EqualFold(k, s) {
			return true
		}
	}
	return false
}

// bindQueryAndForm binds URL query and HTML form parameters only, ignoring
// JSON/XML request bodies so non-query fields such as Webhooks or Kiosk
// cannot be overwritten via request body mass assignment.
func bindQueryAndForm(e *echo.Context, target any) error {
	mediaType, _, _ := strings.Cut(e.Request().Header.Get(echo.HeaderContentType), ";")
	mediaType = strings.TrimSpace(strings.ToLower(mediaType))
	isForm := mediaType == echo.MIMEApplicationForm || mediaType == echo.MIMEMultipartForm

	// A form submission is bound from the merged query and form values in one
	// pass, so a form value replaces the query value it overrides instead of
	// that query value failing conversion on its own first.
	if isForm && e.Request().ContentLength != 0 {
		var formKeys map[string][]string
		if mediaType == echo.MIMEMultipartForm {
			// BindBody binds a multipart body from MultipartForm().Value, which
			// excludes URL query parameters, so query-only overrides would be
			// dropped. Merge them into the parsed form first: body values stay
			// first for a key the form also sends, so form values take
			// precedence, and query values only bind when the form omits the
			// key.
			form, err := e.MultipartForm()
			if err != nil {
				return err
			}
			// The parsed multipart form is cached on the request, so a
			// repeated bind must not append the query values to the merged
			// form again. formKeys keeps the original multipart field names so
			// query keys can be checked against them by case-insensitive match.
			if merged, ok := e.Get(queryFormMergeKey).(map[string][]string); ok {
				formKeys = merged
			} else {
				formKeys = make(map[string][]string, len(form.Value))
				for k, v := range form.Value {
					formKeys[k] = v
				}
				e.Set(queryFormMergeKey, formKeys)
			}
			for key, values := range e.QueryParams() {
				// Field matching is case-insensitive but prefers the exact
				// key, so only add a query value when no multipart field
				// matches it, in any case; otherwise the form value has to
				// win and the query value must not be added at all. Skipping
				// keys already present also keeps the merge idempotent on a
				// repeated bind of the same request.
				if form.Value[key] != nil || hasFoldKey(formKeys, key) {
					continue
				}
				form.Value[key] = values
			}
		}
		return echo.BindBody(e, target)
	}

	if err := echo.BindQueryParams(e, target); err != nil {
		return err
	}

	return nil
}

// ConfigWithOverrides overwrites base config with ones supplied via URL queries
// When URL queries are enabled and a source query is present, it resets the
// existing buckets and selects raw filters by name. It returns binding errors
// from the request context.
func (c *Config) ConfigWithOverrides(queries url.Values, e *echo.Context) error {
	if c.Kiosk.DisableURLQueries {
		c.History = getHistory(queries)
		// Client data describes the device rather than overriding config, and is needed by features like optimize_images.
		return bindQueryAndForm(e, &c.ClientData)
	}

	// check for person or album in quries and empty baseconfig slice if found
	if queries.Has("person") || queries.Has("album") || queries.Has("date") || queries.Has("tag") || queries.Has("memories") || queries.Has("rating") || queries.Has("timeline") || queries.Has("raw_filter") {
		c.ResetBuckets()
		c.RawFilterURLQueries(queries["raw_filter"])
	}

	const none = "none"

	if queries.Get("excluded_person") == none || queries.Get("excluded_people") == none {
		c.ExcludedPeople = []string{}
	}

	if queries.Get("excluded_album") == none || queries.Get("excluded_albums") == none {
		c.ExcludedAlbums = []string{}
	}

	if queries.Get("excluded_partner") == none || queries.Get("excluded_partners") == none {
		c.ExcludedPartners = []string{}
	}

	err := bindQueryAndForm(e, c)
	if err != nil {
		return err
	}

	c.checkFilterNewest()
	c.checkExcludedAlbums()
	c.checkTimelines()
	c.checkImageDelivery()
	c.checkCollageSource()
	c.checkVideos()
	c.checkCollageLayouts()

	// Disabled features in demo mode
	if c.Kiosk.DemoMode {
		c.Videos.Show = false
		c.UseOriginalImage = false
		c.OptimizeImages = false
		c.Memories = false
		c.Kiosk.FetchedAssetsSize = 100
	}

	return nil
}

// String returns a string representation of the Config structure.
// If debug_verbose is not enabled, it returns a message prompting to enable it.
// Otherwise, it returns a JSON-formatted string of the entire Config structure.
//
// This method is useful for debugging and logging purposes, providing a
// detailed view of the current configuration when verbose debugging is enabled.
//
// Returns:
//   - A string containing either a prompt to enable debug_verbose or
//     the JSON representation of the Config structure.
func (c *Config) String() string {
	if !c.Kiosk.DebugVerbose {
		return "use debug_verbose for more info"
	}

	out, err := json.MarshalIndent(c, "", " ")
	if err != nil {
		log.Error("", "err", err)
	}
	return string(out)
}

func (c *Config) SanitizedYaml(immichVersion string) string {
	red := RedactedCopy(*c) // deep redacted clone
	out, err := yaml.Marshal(red)
	if err != nil {
		log.Error("yaml marshal", "err", err)
		return ""
	}

	out = append(out, []byte("immich_version: "+immichVersion+"\n")...)
	return string(out)
}

// RedactedCopy returns a *new* value of the same concrete type as in,
// with any field tagged `redact:"true"` masked.  It never touches the
// original and uses only the standard library.
func RedactedCopy[T any](in T) T {
	src := reflect.ValueOf(in)
	dst := reflect.New(src.Type()).Elem()
	seen := make(map[unsafe.Pointer]reflect.Value) // cycle-guard
	copyRec(src, dst, seen)
	out, ok := reflect.TypeAssert[T](dst)
	if !ok {
		var zero T
		return zero
	}
	return out
}

func copyRec(src, dst reflect.Value, seen map[unsafe.Pointer]reflect.Value) {
	if !src.IsValid() {
		return
	}

	switch src.Kind() {

	case reflect.Pointer:
		if src.IsNil() {
			return
		}
		addr := unsafe.Pointer(src.Pointer())
		if v, ok := seen[addr]; ok {
			dst.Set(v)
			return
		}
		dst.Set(reflect.New(src.Elem().Type()))
		seen[addr] = dst
		copyRec(src.Elem(), dst.Elem(), seen)

	case reflect.Struct:
		for i := range src.NumField() {
			fsrc, fdst := src.Field(i), dst.Field(i)
			fieldInfo := src.Type().Field(i)
			if fieldInfo.Tag.Get("redact") == tagEnabled {
				maskValue(fsrc, fdst)
				continue
			}
			if fdst.CanSet() {
				copyRec(fsrc, fdst, seen)
			}
		}

	case reflect.Slice, reflect.Array:
		l := src.Len()
		dslice := reflect.MakeSlice(src.Type(), l, l)
		for i := range l {
			copyRec(src.Index(i), dslice.Index(i), seen)
		}
		dst.Set(dslice)

	case reflect.Map:
		dmap := reflect.MakeMapWithSize(src.Type(), src.Len())
		for _, k := range src.MapKeys() {
			v := reflect.New(src.Type().Elem()).Elem()
			copyRec(src.MapIndex(k), v, seen)
			dmap.SetMapIndex(k, v)
		}
		dst.Set(dmap)

	default: // primitives, interfaces, chans, funcs
		dst.Set(src)
	}
}

func maskValue(src, dst reflect.Value) {
	switch dst.Kind() {
	case reflect.String:
		if src.String() == "" {
			return
		}
		dst.SetString(redactedMarker)

	case reflect.Slice:
		if dst.Type().Elem().Kind() == reflect.String {
			if src.Len() == 0 {
				dst.Set(reflect.MakeSlice(src.Type(), 0, 0))
				return
			}
			out := reflect.MakeSlice(src.Type(), src.Len(), src.Len())
			for i := range src.Len() {
				out.Index(i).SetString(redactedMarker)
			}
			dst.Set(out)
			return
		}
		dst.Set(reflect.Zero(dst.Type()))

	case reflect.Map:
		if dst.Type().Key().Kind() == reflect.String && dst.Type().Elem().Kind() == reflect.String {
			if src.Len() == 0 {
				dst.Set(reflect.MakeMap(src.Type()))
				return
			}
			out := reflect.MakeMapWithSize(src.Type(), src.Len())
			i := 0
			for range src.MapKeys() {
				key := fmt.Sprintf("%s_%d", redactedMarker, i+1)
				out.SetMapIndex(reflect.ValueOf(key), reflect.ValueOf(redactedMarker))
				i++
			}
			dst.Set(out)
			return
		}
		dst.Set(reflect.Zero(dst.Type()))

	default:
		dst.Set(reflect.Zero(dst.Type()))
	}
}
