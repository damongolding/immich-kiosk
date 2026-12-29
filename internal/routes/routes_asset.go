package routes

import (
	"bytes"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"charm.land/log/v2"
	"github.com/labstack/echo/v5"

	"github.com/damongolding/immich-kiosk/internal/cache"
	"github.com/damongolding/immich-kiosk/internal/common"
	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/i18n"
	"github.com/damongolding/immich-kiosk/internal/imagestore"
	"github.com/damongolding/immich-kiosk/internal/immich"
	"github.com/damongolding/immich-kiosk/internal/kiosk"
	imageComponent "github.com/damongolding/immich-kiosk/internal/templates/components/image"
	videoComponent "github.com/damongolding/immich-kiosk/internal/templates/components/video"
	"github.com/damongolding/immich-kiosk/internal/templates/partials"
	"github.com/damongolding/immich-kiosk/internal/templates/views"
	"github.com/damongolding/immich-kiosk/internal/utils"
	"github.com/damongolding/immich-kiosk/internal/webhooks"
)

// NewAsset returns an echo.HandlerFunc that handles requests fogr new assets.
// It manages image processing, caching, and prefetching based on the configuration.
func NewAsset(baseConfig *config.Config, com *common.Common) echo.HandlerFunc {
	return func(c *echo.Context) error {
		requestData, err := InitializeRequestData(c, baseConfig)
		if err != nil {
			return err
		}

		if requestData == nil {
			log.Info("Refreshing clients")
			return nil
		}

		requestConfig := requestData.RequestConfig
		requestID := requestData.RequestID
		deviceID := requestData.DeviceID

		log.Debug(
			requestID,
			"method", c.Request().Method,
			"deviceID", deviceID,
			"path", c.Request().URL.String(),
			"requestConfig", requestConfig.String(),
		)

		if !requestConfig.DisableSleep && isSleepMode(requestConfig) {
			return c.NoContent(http.StatusNoContent)
		}

		// use history
		if len(requestConfig.History) > 1 && !strings.HasPrefix(requestConfig.History[len(requestConfig.History)-1], "*") {
			return NextHistoryAsset(baseConfig, com, c)
		}

		requestCtx := common.CopyContext(c, com.Context())
		requestCtx.Ctx = com.Context()

		// get and use prefetch data (if found)
		if requestConfig.Kiosk.PreFetch {
			// Pop atomically before starting the next prefetch, so the asset shown
			// here can't be re-queued or overwritten by a concurrent cache write.
			cachedViewData, ok := cache.PopView[common.ViewData](&requestConfig, deviceID, requestCtx.URL.String())
			if ok && requestConfig.Videos.Show && cachedViewData.Assets[0].ImmichAsset.Type == immich.VideoType {
				// The video may have been cleaned up since its view was cached
				ok = videosAvailable() && VideoManager.IsDownloaded(cachedViewData.Assets[0].ImmichAsset.ID)
			}
			if ok {
				go assetPreFetch(com, requestData, requestCtx)
				go webhooks.Trigger(com.Context(), requestData, KioskVersion, webhooks.NewAsset, cachedViewData)

				return renderCachedViewData(c, cachedViewData, &requestConfig, requestID, deviceID, com.Secret())
			}
			log.Debug(requestID, "deviceID", deviceID, "cache miss for new image")
		}

		viewData, err := generateViewData(requestConfig, requestCtx, requestID, deviceID, false)
		if err != nil {
			t := i18n.T()
			return renderAssetError(c, requestConfig, err, t("retrieving_asset"))
		}

		if requestConfig.Kiosk.PreFetch {
			go assetPreFetch(com, requestData, requestCtx)
		}

		go webhooks.Trigger(com.Context(), requestData, KioskVersion, webhooks.NewAsset, viewData)

		if len(viewData.Assets) > 0 && requestConfig.Videos.Show && viewData.Assets[0].ImmichAsset.Type == immich.VideoType {
			return Render(c, http.StatusOK, videoComponent.Video(viewData, com.Secret()))
		}

		return Render(c, http.StatusOK, imageComponent.Image(viewData, com.Secret()))
	}
}

// pickedImage is the image picked for /image and /image/data.
type pickedImage struct {
	imgBytes      []byte // always a JPEG
	asset         immich.Asset
	requestConfig config.Config
	requestID     string
}

var errRefreshingClients = errors.New("refreshing clients")

// pickImage returns errRefreshingClients when clients are being refreshed.
func pickImage(c *echo.Context, baseConfig *config.Config, com *common.Common) (*pickedImage, error) {
	requestData, err := InitializeRequestData(c, baseConfig)
	if err != nil {
		return nil, err
	}

	if requestData == nil {
		log.Info("Refreshing clients")
		return nil, errRefreshingClients
	}

	requestConfig := requestData.RequestConfig
	requestID := requestData.RequestID

	requestConfig.Videos.Show = false
	requestConfig.LivePhotos = false

	layout := strings.ToLower(strings.TrimSpace(c.QueryParam("layout")))

	log.Debug(
		requestID,
		"method", c.Request().Method,
		"path", c.Request().URL.String(),
		"requestConfig", requestConfig.String(),
	)

	pick := func(pickConfig config.Config, maxRetries int) (immich.Asset, []byte, error) {
		immichAsset := immich.New(com.Context(), pickConfig)

		switch layout {
		case kiosk.PortraitOrientation:
			immichAsset.RatioWanted = immich.PortraitOrientation
		case kiosk.LandscapeOrientation:
			immichAsset.RatioWanted = immich.LandscapeOrientation
		default:
		}

		fakeDeviceID := requestID

		imgBytes, pickErr := processAsset(&immichAsset, pickConfig, requestID, fakeDeviceID, "", false, maxRetries)
		return immichAsset, imgBytes, pickErr
	}

	seenIDs := historyAssetIDs(c.QueryParams()["history"])

	unseenConfig := requestConfig
	maxRetries := maxProcessAssetRetries
	if len(seenIDs) > 0 {
		// skip history assets
		unseenConfig.Blacklist = slices.Concat(requestConfig.Blacklist, seenIDs)
		maxRetries = maxUnseenAssetRetries
	}

	immichAsset, imgBytes, err := pick(unseenConfig, maxRetries)
	if errors.Is(err, errMaxRetries) && len(seenIDs) > 0 && !immich.IsMarkedOffline(requestConfig.ImmichURL) {
		log.Debug(requestID+" No unseen image found, ignoring history", "err", err)
		immichAsset, imgBytes, err = pick(requestConfig, maxProcessAssetRetries)
	}
	if err != nil {
		return nil, err
	}

	imgBytes, err = prepareRawImage(imgBytes, requestConfig)
	if err != nil {
		return nil, err
	}

	return &pickedImage{imgBytes: imgBytes, asset: immichAsset, requestConfig: requestConfig, requestID: requestID}, nil
}

// historyAssetIDs returns the asset IDs in history entries. An entry is one or
// more comma-separated IDs, or kiosk's own "*id:user,id:user" format.
func historyAssetIDs(history []string) []string {
	var ids []string
	for _, entry := range history {
		for item := range strings.SplitSeq(entry, ",") {
			id, _, _ := strings.Cut(item, ":")
			id = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(id), kiosk.HistoryIndicator))
			if id != "" {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// Image returns an echo.HandlerFunc that handles requests for raw images.
// It processes the image without any additional transformations and returns it as a blob.
func Image(baseConfig *config.Config, com *common.Common) echo.HandlerFunc {
	return func(c *echo.Context) error {
		picked, err := pickImage(c, baseConfig, com)
		if errors.Is(err, errRefreshingClients) {
			return nil
		}
		if err != nil {
			return err
		}

		c.Response().Header().Set("X-Immich-Asset-ID", picked.asset.ID)

		return c.Blob(http.StatusOK, kiosk.MimeTypeJpeg, picked.imgBytes)
	}
}

// ImageDataResponse is the JSON /image/data responds with.
type ImageDataResponse struct {
	ID  string `json:"id"`
	URL string `json:"url"`
	partials.AssetMetadataText

	// Focus is only set when image_effect is smart-zoom and the image has faces.
	Focus *ImageFocus `json:"focus,omitempty"`
}

// ImageFocus is the center point of an image's faces, as percentages of the
// image's width and height.
type ImageFocus struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// imageFocus returns nil when smart-zoom is off or the asset has no faces.
// It takes a copy of the asset, as AddFaces replaces the people the caption shows.
func imageFocus(asset immich.Asset, imageEffect, requestID string) *ImageFocus {
	if !strings.EqualFold(imageEffect, "smart-zoom") {
		return nil
	}

	asset.AddFaces(requestID, requestID)

	x, y, found := asset.FacesCenterPoint()
	if !found {
		return nil
	}

	return &ImageFocus{X: x, Y: y}
}

// ImageData returns a random image's URL and its metadata as plain text.
func ImageData(baseConfig *config.Config, com *common.Common) echo.HandlerFunc {
	return func(c *echo.Context) error {
		picked, err := pickImage(c, baseConfig, com)
		if errors.Is(err, errRefreshingClients) {
			return nil
		}
		if err != nil {
			return err
		}

		viewData := common.ViewData{
			Config: picked.requestConfig,
			Assets: []common.ViewImageData{{ImmichAsset: picked.asset, User: picked.asset.SelectedUser()}},
		}

		return c.JSON(http.StatusOK, ImageDataResponse{
			ID:                picked.asset.ID,
			URL:               imagestore.PublishBytes(picked.imgBytes, kiosk.MimeTypeJpeg),
			AssetMetadataText: partials.AssetMetadataPlainText(viewData, 0),
			Focus:             imageFocus(picked.asset, picked.requestConfig.ImageEffect, picked.requestID),
		})
	}
}

func ImageWithReload(baseConfig *config.Config) echo.HandlerFunc {
	return func(c *echo.Context) error {
		requestData, err := InitializeRequestData(c, baseConfig)
		if err != nil {
			return err
		}

		if requestData == nil {
			log.Info("Refreshing clients")
			return nil
		}

		requestConfig := requestData.RequestConfig
		requestID := requestData.RequestID

		log.Debug(
			requestID,
			"method", c.Request().Method,
			"path", c.Request().URL.String(),
			"requestConfig", requestConfig.String(),
		)

		queries := c.Request().URL.Query().Encode()

		return Render(c, http.StatusOK, views.ImageWithReload(requestConfig, queries, KioskVersion))
	}
}

// ImageWithID handles HTTP requests to retrieve an image preview by its image ID and returns the image as a blob with the correct MIME type.
// Returns HTTP 400 if the image ID is missing or if the image cannot be retrieved.
func ImageWithID(baseConfig *config.Config, com *common.Common) echo.HandlerFunc {
	return func(c *echo.Context) error {
		requestData, err := InitializeRequestData(c, baseConfig)
		if err != nil {
			return err
		}

		requestConfig := requestData.RequestConfig
		requestID := requestData.RequestID

		log.Debug(
			requestID,
			"method", c.Request().Method,
			"path", c.Request().URL.String(),
			"requestConfig", requestConfig.String(),
		)

		imageID := c.Param("imageID")
		if imageID == "" {
			return echo.NewHTTPError(http.StatusBadRequest, "Image ID is required")
		}

		immichAsset := immich.New(com.Context(), requestConfig)
		immichAsset.ID = imageID

		if requestConfig.UseOriginalImage {
			if assetInfoErr := immichAsset.AssetInfo(requestID, ""); assetInfoErr != nil {
				log.Error(requestID, "getting asset info", "imageID", imageID, "error", assetInfoErr)
				return assetInfoErr
			}
		}

		imgBytes, _, previewErr := immichAsset.ImagePreview()
		if previewErr != nil {
			log.Error(requestID, "getting image preview", "imageID", imageID, "error", previewErr)
			return echo.NewHTTPError(http.StatusBadRequest, "unable to retrieve image")
		}

		imageMime := utils.ImageMimeType(bytes.NewReader(imgBytes))

		return c.Blob(http.StatusOK, imageMime, imgBytes)
	}
}

// TagAsset returns an echo.HandlerFunc that handles requests to add tags to assets.
// It validates the asset ID and tag name parameters, then adds the specified tag to the asset.
// Returns HTTP 200 on success or appropriate error codes if validation fails or tag addition fails.
func TagAsset(baseConfig *config.Config, com *common.Common) echo.HandlerFunc {
	return func(c *echo.Context) error {
		requestData, err := InitializeRequestData(c, baseConfig)
		if err != nil {
			return err
		}

		requestConfig := requestData.RequestConfig
		requestID := requestData.RequestID

		log.Debug(
			requestID,
			"method", c.Request().Method,
			"path", c.Request().URL.String(),
			"requestConfig", requestConfig.String(),
		)

		assetID := c.FormValue("assetID")
		tagName := c.FormValue("tagName")

		if assetID == "" {
			log.Error("Asset ID is required")
			return echo.NewHTTPError(http.StatusBadRequest, "Asset ID is required")
		}

		if tagName == "" {
			log.Error("Tag name is required")
			return echo.NewHTTPError(http.StatusBadRequest, "Tag name is required")
		}

		immichAsset := immich.New(com.Context(), requestConfig)
		immichAsset.ID = assetID

		tag := immich.Tag{
			Name: tagName,
		}

		addTagErr := immichAsset.AddTag(tag)
		if addTagErr != nil {
			log.Error("adding tag", "assetID", assetID, "tagName", tagName, "error", addTagErr)
			return echo.NewHTTPError(http.StatusInternalServerError, "unable to add tag")
		}

		// remove asset data from cache as we've changed its tags
		cacheErr := immichAsset.RemoveAssetCache(requestData.DeviceID)
		if cacheErr != nil {
			log.Error("removing asset from cache", "assetID", assetID, "error", cacheErr)
		}

		return c.String(http.StatusOK, "SUCCESS")
	}
}

// LikeAsset returns an echo.HandlerFunc that handles requests to favorite/unfavorite assets.
// It validates the asset ID parameter and updates the favorite status of the specified asset
// based on the configured favorite button action (either mark as favorite or add to album).
//
// Parameters:
//   - baseConfig: Pointer to the global configuration object containing core settings
//   - com: Common module containing context and utility functions
//   - setAssetAsLiked: If true, marks the asset as favorite/adds to album. If false, unfavorites/removes from album
//
// Returns:
//   - An echo.HandlerFunc that processes the favorite/unfavorite request and handles errors
//   - HTTP 200 with updated like button HTML on success
//   - HTTP 400 if required asset ID parameter is missing
//   - HTTP 500 if favorite/album operations fail
//   - Fresh like button HTML is returned regardless of success/failure
func LikeAsset(baseConfig *config.Config, com *common.Common, setAssetAsLiked bool) echo.HandlerFunc {
	return func(c *echo.Context) error {
		requestData, err := InitializeRequestData(c, baseConfig)
		if err != nil {
			return err
		}

		requestConfig := requestData.RequestConfig
		requestID := requestData.RequestID

		log.Debug(
			requestID,
			"method", c.Request().Method,
			"path", c.Request().URL.String(),
			"requestConfig", requestConfig.String(),
		)

		assetID := c.FormValue("assetID")
		user := strings.TrimSpace(c.FormValue("user"))
		if user != "" {
			requestConfig.SelectedUser = user
		}

		if assetID == "" {
			log.Error("Asset ID is required")
			return echo.NewHTTPError(http.StatusBadRequest, "Asset ID is required")
		}

		if baseConfig.Kiosk.DemoMode {
			return Render(c, http.StatusOK, partials.LikeButton(assetID, user, true, true, true, com.Secret()))
		}

		immichAsset := immich.New(com.Context(), requestConfig)
		immichAsset.ID = assetID
		infoErr := immichAsset.AssetInfo(requestID, requestData.DeviceID)
		if infoErr != nil {
			log.Error("getting asset info", "assetID", assetID, "error", infoErr)
			return infoErr
		}

		var eg error

		if slices.Contains(requestConfig.MoreInfo.LikeButtonAction, kiosk.ButtonActionBoth) {
			requestConfig.MoreInfo.LikeButtonAction = []string{kiosk.LikeButtonActionAlbum, kiosk.LikeButtonActionFavorite}
		}

		// Favourite Asset
		if slices.Contains(requestConfig.MoreInfo.LikeButtonAction, kiosk.LikeButtonActionFavorite) {
			favouriteErr := immichAsset.FavouriteStatus(requestData.DeviceID, setAssetAsLiked)
			if favouriteErr != nil {
				log.Error("favouriting asset", "assetID", assetID, "error", favouriteErr)
				eg = errors.Join(eg, favouriteErr)
			}
		}

		// add asset to kiosk liked album
		if slices.Contains(requestConfig.MoreInfo.LikeButtonAction, kiosk.LikeButtonActionAlbum) {
			switch setAssetAsLiked {
			case true:
				addErr := immichAsset.AddToKioskLikedAlbum(requestID, requestData.DeviceID)
				if addErr != nil {
					log.Error("adding asset to kiosk liked album", "assetID", assetID, "error", addErr)
					eg = errors.Join(eg, addErr)
				}
			case false:
				rmErr := immichAsset.RemoveFromKioskLikedAlbum(requestID, requestData.DeviceID)
				if rmErr != nil {
					log.Error("removing asset from kiosk liked album", "assetID", assetID, "error", rmErr)
					eg = errors.Join(eg, rmErr)
				}
			}
		}

		// handle error
		if eg != nil {
			return Render(c, http.StatusInternalServerError, partials.LikeButton(assetID, user, !setAssetAsLiked, false, true, com.Secret()))
		}

		return Render(c, http.StatusOK, partials.LikeButton(assetID, user, setAssetAsLiked, setAssetAsLiked, true, com.Secret()))
	}
}

// HideAsset returns an echo.HandlerFunc that handles requests to hide/unhide assets via tags.
// It adds or removes a tag from an asset based on the hideAsset parameter.
// Parameters:
//   - baseConfig: Pointer to the global configuration
//   - com: Common utility functions and dependencies
//   - hideAsset: Boolean indicating whether to hide (true) or unhide (false) the asset
//
// Returns:
//   - An echo.HandlerFunc that processes the hide/unhide request
//   - HTTP 200 with updated hide button HTML on success
//   - HTTP 400 if asset ID or tag name is missing
//   - HTTP 500 if tag addition/removal fails
func HideAsset(baseConfig *config.Config, com *common.Common, hideAsset bool) echo.HandlerFunc {
	return func(c *echo.Context) error {
		requestData, err := InitializeRequestData(c, baseConfig)
		if err != nil {
			return err
		}

		requestConfig := requestData.RequestConfig
		requestID := requestData.RequestID

		log.Debug(
			requestID,
			"method", c.Request().Method,
			"path", c.Request().URL.String(),
			"requestConfig", requestConfig.String(),
		)

		assetID := c.FormValue("assetID")
		tagName := c.FormValue("tagName")
		user := strings.TrimSpace(c.FormValue("user"))
		if user != "" {
			requestConfig.SelectedUser = user
		}

		if assetID == "" {
			log.Error("Asset ID is required")
			return echo.NewHTTPError(http.StatusBadRequest, "Asset ID is required")
		}

		if tagName == "" {
			log.Error("Tag name is required")
			return echo.NewHTTPError(http.StatusBadRequest, "Tag name is required")
		}

		if baseConfig.Kiosk.DemoMode {
			return Render(c, http.StatusOK, partials.HideButton(assetID, user, !hideAsset, true, com.Secret()))
		}

		immichAsset := immich.New(com.Context(), requestConfig)
		immichAsset.ID = assetID
		infoErr := immichAsset.AssetInfo(requestID, requestData.DeviceID)
		if infoErr != nil {
			log.Error("getting asset info", "assetID", assetID, "error", infoErr)
			return infoErr
		}

		var eg error

		if slices.Contains(requestConfig.MoreInfo.HideButtonAction, kiosk.ButtonActionBoth) {
			requestConfig.MoreInfo.HideButtonAction = []string{kiosk.HideButtonActionTag, kiosk.HideButtonActionArchive}
		}

		if slices.Contains(requestConfig.MoreInfo.HideButtonAction, kiosk.HideButtonActionTag) {
			tag := immich.Tag{
				Name: tagName,
			}

			switch hideAsset {
			case true:
				addTagErr := immichAsset.AddTag(tag)
				if addTagErr != nil {
					log.Error("adding tag to asset", "assetID", assetID, "error", addTagErr)
					eg = errors.Join(eg, addTagErr)
				}
			case false:
				rmTagErr := immichAsset.RemoveTag(tag)
				if rmTagErr != nil {
					log.Error("removing tag from asset", "assetID", assetID, "error", rmTagErr)
					eg = errors.Join(eg, rmTagErr)
				}
			}
		}

		if slices.Contains(requestConfig.MoreInfo.HideButtonAction, kiosk.HideButtonActionArchive) {
			archivedErr := immichAsset.ArchiveStatus(requestData.DeviceID, hideAsset)
			if archivedErr != nil {
				log.Error("archiving asset", "assetID", assetID, "error", archivedErr)
				eg = errors.Join(eg, archivedErr)
			}
		}

		if eg != nil {
			return Render(c, http.StatusOK, partials.HideButton(assetID, user, !hideAsset, true, com.Secret()))
		}

		return Render(c, http.StatusOK, partials.HideButton(assetID, user, hideAsset, true, com.Secret()))
	}
}

func RatingAsset(baseConfig *config.Config, com *common.Common) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if baseConfig.Kiosk.DemoMode {
			return nil
		}

		requestData, err := InitializeRequestData(c, baseConfig)
		if err != nil {
			return err
		}

		requestConfig := requestData.RequestConfig
		requestID := requestData.RequestID

		log.Debug(
			requestID,
			"method", c.Request().Method,
			"path", c.Request().URL.String(),
			"requestConfig", requestConfig.String(),
		)

		assetID := c.FormValue("assetID")
		ratingStr := c.FormValue("rating")
		allowEdit, _ := strconv.ParseBool(c.FormValue("allowEdit"))
		user := strings.TrimSpace(c.FormValue("user"))
		if user != "" {
			requestConfig.SelectedUser = user
		}

		if assetID == "" {
			log.Error("Asset ID is required")
			return echo.NewHTTPError(http.StatusBadRequest, "Asset ID is required")
		}

		if ratingStr == "" {
			log.Error("Rating is required")
			return echo.NewHTTPError(http.StatusBadRequest, "Rating is required")
		}

		rating, err := strconv.Atoi(ratingStr)
		if err != nil {
			log.Error("Invalid rating", "rating", ratingStr, "error", err)
			return echo.NewHTTPError(http.StatusBadRequest, "Invalid rating")
		}

		if rating < 0 || rating > 5 {
			log.Error("Rating out of range", "rating", ratingStr)
			return echo.NewHTTPError(http.StatusBadRequest, "Invalid rating")
		}

		immichAsset := immich.New(com.Context(), requestConfig)
		immichAsset.ID = assetID
		infoErr := immichAsset.AssetInfo(requestID, requestData.DeviceID)
		if infoErr != nil {
			log.Error("getting asset info", "assetID", assetID, "error", infoErr)
			return infoErr
		}

		// Update Asset Rating
		ratingErr := immichAsset.UpdateRating(requestData.DeviceID, rating)
		if ratingErr != nil {
			log.Error("changing asset rating", "assetID", assetID, "error", ratingErr)
			return nil
		}

		return Render(c, http.StatusOK, partials.RatingStars(assetID, user, rating, allowEdit, true))
	}
}

func ClearRatingAsset(baseConfig *config.Config, com *common.Common) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if baseConfig.Kiosk.DemoMode {
			return nil
		}

		requestData, err := InitializeRequestData(c, baseConfig)
		if err != nil {
			return err
		}

		requestConfig := requestData.RequestConfig
		requestID := requestData.RequestID

		log.Debug(
			requestID,
			"method", c.Request().Method,
			"path", c.Request().URL.String(),
			"requestConfig", requestConfig.String(),
		)

		assetID := c.FormValue("assetID")
		allowEdit, _ := strconv.ParseBool(c.FormValue("allowEdit"))
		user := strings.TrimSpace(c.FormValue("user"))
		if user != "" {
			requestConfig.SelectedUser = user
		}

		if assetID == "" {
			log.Error("Asset ID is required")
			return echo.NewHTTPError(http.StatusBadRequest, "Asset ID is required")
		}

		immichAsset := immich.New(com.Context(), requestConfig)
		immichAsset.ID = assetID
		infoErr := immichAsset.AssetInfo(requestID, requestData.DeviceID)
		if infoErr != nil {
			log.Error("getting asset info", "assetID", assetID, "error", infoErr)
			return infoErr
		}

		var eg error

		// Update Asset Rating
		ratingErr := immichAsset.UpdateRating(requestData.DeviceID, -1)
		if ratingErr != nil {
			log.Error("changing asset rating", "assetID", assetID, "error", ratingErr)
			eg = errors.Join(eg, ratingErr)
		}

		if eg != nil {
			log.Error("changing asset rating", "assetID", assetID, "error", eg)
			return nil
		}

		return Render(c, http.StatusOK, partials.RatingStars(assetID, user, 0, allowEdit, true))
	}
}
