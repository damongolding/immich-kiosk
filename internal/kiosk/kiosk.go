// kiosk constants
package kiosk

import (
	"math"
	"time"

	"charm.land/lipgloss/v2"
)

type Source string

const (
	GlobalCache = "kiosk-cache"

	ConfigValidationWarning string = "warning"
	ConfigValidationError   string = "error"
	ConfigValidationOff     string = "off"

	AlbumKeywordAll        string = "all"
	AlbumKeywordOwned      string = "owned"
	AlbumKeywordShared     string = "shared"
	AlbumKeywordFavourites string = "favourites"
	AlbumKeywordFavorites  string = "favorites"

	PersonKeywordAll string = "all"

	SourceAlbum     Source = "ALBUM"
	SourceDateRange Source = "DATE_RANGE_ALBUM"
	SourcePerson    Source = "PERSON"
	SourceRandom    Source = "RANDOM"
	SourceTag       Source = "TAG"
	SourceTimeline  Source = "TIMELINE"
	SourceRating    Source = "RATING"
	SourceMemories  Source = "MEMORIES"
	SourceRawFilter Source = "RAW_FILTER"

	LayoutLandscape          string = "landscape"
	LayoutPortrait           string = "portrait"
	LayoutSplitview          string = "splitview"
	LayoutSplitviewLandscape string = "splitview-landscape"
	LayoutCollage            string = "collage"

	SplitviewSourceSame   string = "same"
	SplitviewSourceRandom string = "random"

	CollageSourceSame   string = "same"
	CollageSourceRandom string = "random"

	VideoPlaybackStartBeginning string = "beginning"
	VideoPlaybackStartRandom    string = "random"

	CollageLayoutSideBySide string = "2-side-by-side"
	CollageLayoutWideTop    string = "3-wide-top"
	CollageLayoutTallLeft   string = "3-tall-left"
	CollageLayoutTallRight  string = "3-tall-right"
	CollageLayoutBrick      string = "4-brick"
	CollageLayoutColumns    string = "3-columns"

	ImageDeliveryInline string = "inline"
	ImageDeliveryURL    string = "url"

	DefaultVideoCacheDuration int = 10
	MaxVideoCacheDuration     int = int(math.MaxInt64 / int64(time.Minute))

	DefaultImmichOfflineGracePeriod int = 5
	ImmichOfflineGracePeriodForever int = -1
	MaxImmichOfflineGracePeriod     int = int(math.MaxInt64 / int64(time.Minute))

	PortraitOrientation  string = LayoutPortrait
	LandscapeOrientation string = LayoutLandscape
	SquareOrientation    string = "square"

	RedirectExternal string = "EXTERNAL"
	RedirectInternal string = "INTERNAL"

	FavoriteAlbumName = "Kiosk Favorites"

	TagSkip string = "kiosk-skip"

	LikeButtonActionFavorite string = "favorite"
	LikeButtonActionAlbum    string = "album"
	HideButtonActionTag      string = "tag"
	HideButtonActionArchive  string = "archive"
	ButtonActionBoth         string = "both"

	HistoryIndicator string = "*"
	HistoryLimit     int    = 20

	MultipleUserIndicator string = "@"

	ThemeFade   string = "fade"
	ThemeSolid  string = "solid"
	ThemeBubble string = "bubble"
	ThemeBlur   string = "blur"

	Client string = "client"
	Server string = "server"

	MimeTypeJpeg string = "image/jpeg"
	MimeTypeJpg  string = "image/jpg"
	MimeTypePng  string = "image/png"
	MimeTypeGif  string = "image/gif"
	MimeTypeWebp string = "image/webp"
	MimeTypeJxl  string = "image/jxl"
	MimeTypeAvif string = "image/avif" // currently unsupported
	MimeTypeBmp  string = "image/bmp"  // currently unsupported

	StatusStopHTMXPolling = 286

	SSEMainenance string = "maintenance"
	SSEClock      string = "clock"
)

var (
	SupportedImageMimeTypes = []string{
		MimeTypeJpeg,
		MimeTypeJpg,
		MimeTypeJxl,
		MimeTypePng,
		MimeTypeGif,
		MimeTypeWebp,
	}

	DebugID = lipgloss.NewStyle().Bold(true).Padding(0, 1).Foreground(lipgloss.Color("#000000")).Background(lipgloss.Color("#1ed2bb")).Render("KIOSK")
)

// CollageLayouts lists every collage layout name.
var CollageLayouts = []string{
	CollageLayoutSideBySide,
	CollageLayoutWideTop,
	CollageLayoutTallLeft,
	CollageLayoutTallRight,
	CollageLayoutBrick,
	CollageLayoutColumns,
}
