package routes

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"time"

	"charm.land/log/v2"
	"github.com/damongolding/immich-kiosk/internal/cache"
	"github.com/damongolding/immich-kiosk/internal/common"
	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/i18n"
	"github.com/damongolding/immich-kiosk/internal/immich"
	"github.com/damongolding/immich-kiosk/internal/kiosk"
	"github.com/damongolding/immich-kiosk/internal/templates/components"
	imageComponent "github.com/damongolding/immich-kiosk/internal/templates/components/image"
	videoComponent "github.com/damongolding/immich-kiosk/internal/templates/components/video"
	"github.com/damongolding/immich-kiosk/internal/utils"
	"github.com/damongolding/immich-kiosk/internal/webhooks"
	"github.com/fogleman/gg"
	"github.com/labstack/echo/v5"
)

type gatherData struct {
	assets        *[]utils.AssetWithWeighting
	filterNewest  bool
	requestID     string
	deviceID      string
	immichAsset   *immich.Asset
	requestConfig config.Config
}

type gatherPeopleAlbumsConfig struct {
	sourceType    kiosk.Source
	items         []string
	countFn       func(id, requestID, deviceID string) (int, error)
	notFoundMsg   string
	userErrorFmt  string
	countErrorFmt string
}

var (
	errVideoNotReady    = errors.New("video not ready")
	errVideoUnavailable = errors.New("video playback unavailable")
)

// gatherAssetBuckets collects configured asset sources and their selection weights.
// Raw filters are weighted by their fetched asset counts; date ranges use the
// configured fetch size or FilterNewest. Errors gathering people, albums, raw
// filters, or tags are returned; rating count errors are logged and skipped.
func gatherAssetBuckets(immichAsset *immich.Asset, requestConfig config.Config, requestID, deviceID string) ([]utils.AssetWithWeighting, error) {
	assets := []utils.AssetWithWeighting{}

	filterNewest := requestConfig.FilterNewest > 0

	d := gatherData{
		assets:        &assets,
		filterNewest:  filterNewest,
		requestID:     requestID,
		deviceID:      deviceID,
		immichAsset:   immichAsset,
		requestConfig: requestConfig,
	}

	// People bucket
	err := gatherPeople(&d)
	if err != nil {
		return nil, err
	}

	// Albums bucket
	err = gatherAlbums(&d)
	if err != nil {
		return nil, err
	}

	// RawFilters
	err = gatherRawFilters(&d)
	if err != nil {
		return nil, err
	}

	// Use the default user for the rest of the request (tags, dates, memories)
	d.immichAsset.ApplyDefaultUser()

	gatherTimelines(&d)

	// Tags bucket
	err = gatherTags(&d)
	if err != nil {
		return nil, err
	}

	// Dates bucket
	gatherDates(&d)

	// Rating bucket
	if requestConfig.Rating > -1 {
		err = gatherRatedAssets(&d)
		if err != nil {
			log.Error(err)
		}
	}

	sourcesEmpty := len(assets) == 0 && hasConfiguredSources(requestConfig)

	// Memories bucket
	if requestConfig.Memories {
		memoriesConfig := requestConfig
		if sourcesEmpty {
			// Don't fall back to the whole library
			memoriesConfig.MemoriesOnly = true
		}
		getMemoriesAssetsCount(immichAsset, memoriesConfig, requestID, deviceID, &assets)
	}

	if sourcesEmpty && len(assets) == 0 {
		return nil, errors.New(i18n.T()("error_message_no_source_assets"))
	}

	return assets, nil
}

// hasConfiguredSources reports whether any asset source other than memories is set.
func hasConfiguredSources(c config.Config) bool {
	if hasSourceIDs(c.People) || hasSourceIDs(c.Albums) || hasSourceIDs(c.Dates) ||
		hasSourceIDs(c.Tags) || len(c.Timelines) > 0 || c.Rating > -1 {
		return true
	}
	return slices.ContainsFunc(c.RawFilters, func(rf config.RawFilter) bool {
		return !rf.QueryOnly
	})
}

// hasSourceIDs reports whether ids has an entry other than "" or "none".
func hasSourceIDs(ids []string) bool {
	return slices.ContainsFunc(ids, func(id string) bool {
		return id != "" && !strings.EqualFold(id, "none")
	})
}

func gatherPeopleAlbums(d *gatherData, config gatherPeopleAlbumsConfig) error {
	for _, item := range config.items {
		if item == "" || strings.EqualFold(item, "none") {
			continue
		}

		// Read user to see if asset has a selected user (a fix for second splitview items)
		if d.immichAsset.SelectedUser() != "" && !strings.Contains(item, kiosk.MultipleUserIndicator) {
			item = fmt.Sprintf("%s%s%s", item, kiosk.MultipleUserIndicator, d.immichAsset.SelectedUser())
		}

		itemTmp, _ := d.immichAsset.ApplyUserFromAssetID(item)

		assetCount := d.requestConfig.FilterNewest
		if !d.filterNewest {
			var countErr error
			assetCount, countErr = config.countFn(itemTmp, d.requestID, d.deviceID)
			if countErr != nil {
				if usedUser := d.immichAsset.SelectedUser(); usedUser != "" {
					d.immichAsset.ApplyDefaultUser()
					return fmt.Errorf(config.userErrorFmt, usedUser, itemTmp, countErr)
				}
				d.immichAsset.ApplyDefaultUser()
				return fmt.Errorf(config.countErrorFmt, countErr)
			}
		}

		if assetCount == 0 {
			d.immichAsset.ApplyDefaultUser()
			log.Error("No assets found for", config.notFoundMsg, itemTmp)
			continue
		}

		*d.assets = append(*d.assets, utils.AssetWithWeighting{
			Asset:  utils.WeightedAsset{Type: config.sourceType, ID: item},
			Weight: assetCount,
		})

		d.immichAsset.ApplyDefaultUser()
	}
	return nil
}

func gatherPeople(d *gatherData) error {
	return gatherPeopleAlbums(d, gatherPeopleAlbumsConfig{
		sourceType:    kiosk.SourcePerson,
		items:         d.requestConfig.People,
		countFn:       d.immichAsset.PersonAssetCount,
		notFoundMsg:   "person",
		userErrorFmt:  "user '%s' has no Person '%s'. error='%w'",
		countErrorFmt: "getting person image count: %w",
	})
}

func gatherAlbums(d *gatherData) error {
	return gatherPeopleAlbums(d, gatherPeopleAlbumsConfig{
		sourceType:    kiosk.SourceAlbum,
		items:         d.requestConfig.Albums,
		countFn:       d.immichAsset.AlbumImageCount,
		notFoundMsg:   "album",
		userErrorFmt:  "user '%s' has no Album '%s'. error='%w'",
		countErrorFmt: "getting album asset count: %w",
	})
}

func gatherTimelines(d *gatherData) {
	for _, user := range d.requestConfig.Timelines {
		au := d.immichAsset.ApplyUser(user)
		if user != au {
			log.Warn("could not apply", "user", user, "au", au)
			continue
		}

		c := d.immichAsset.TotalAssetCount()

		if c == 0 {
			log.Error("No assets found for users timeline", "user", user)
			continue
		}

		*d.assets = append(*d.assets, utils.AssetWithWeighting{
			Asset:  utils.WeightedAsset{Type: kiosk.SourceTimeline, ID: user},
			Weight: c,
		})
	}

	d.immichAsset.ApplyDefaultUser()
}

// gatherRawFilters appends a weighted source for each raw filter with matches.
// It skips zero counts and returns the first count error, retaining earlier entries.
func gatherRawFilters(d *gatherData) error {
	if len(d.requestConfig.RawFilters) == 0 {
		return nil
	}

	for _, rf := range d.requestConfig.RawFilters {

		if rf.QueryOnly {
			continue
		}

		rawCount, err := d.immichAsset.RawFilterCount(d.requestID, d.deviceID, rf.ID)
		if err != nil {
			return err
		}

		if rawCount == 0 {
			log.Error("No assets found for raw filter", "name", rf.Name)
			continue
		}

		*d.assets = append(*d.assets, utils.AssetWithWeighting{
			Asset:  utils.WeightedAsset{Type: kiosk.SourceRawFilter, ID: rf.ID},
			Weight: rawCount,
		})

	}

	return nil
}

func gatherTags(d *gatherData) error {
	d.requestConfig.Tags = d.immichAsset.ExpandTagPatterns(d.requestConfig.Tags, d.requestID, d.deviceID)

	for _, tag := range d.requestConfig.Tags {
		if tag == "" || strings.EqualFold(tag, "none") {
			continue
		}

		if strings.Contains(tag, kiosk.MultipleUserIndicator) {
			log.Warn("Tags with multi user information are not currently supported")
			tag, _, _ = strings.Cut(tag, kiosk.MultipleUserIndicator)
		}

		tags, _, tagsErr := d.immichAsset.AllTags(d.requestID, d.deviceID)
		if tagsErr != nil {
			log.Error("getting tags", "err", tagsErr)
			continue
		}

		tagData, tagErr := tags.Get(tag)
		if tagErr != nil {
			log.Error("getting tag from tags", "tag", tag, "err", tagErr)
			continue
		}

		taggedAssetsCount := d.requestConfig.FilterNewest
		var tagCountErr error

		if !d.filterNewest {
			taggedAssetsCount, tagCountErr = d.immichAsset.AssetsWithTagCount(tagData.ID, d.requestID, d.deviceID)
			if tagCountErr != nil {
				if d.requestConfig.SelectedUser != "" {
					return fmt.Errorf("user '%s' has no assets with tag '%s'. error='%w'", d.requestConfig.SelectedUser, tagData.Value, tagCountErr)
				}
				return fmt.Errorf("getting tagged asset count: %w", tagCountErr)
			}
		}

		if taggedAssetsCount == 0 {
			log.Error("No assets found with", "tag", tagData.Value)
			continue
		}

		*d.assets = append(*d.assets, utils.AssetWithWeighting{
			Asset:  utils.WeightedAsset{Type: kiosk.SourceTag, ID: tagData.ID},
			Weight: taggedAssetsCount,
		})
	}

	return nil
}

func gatherDates(d *gatherData) {
	for _, date := range d.requestConfig.Dates {
		if date == "" || strings.EqualFold(date, "none") {
			continue
		}

		if strings.Contains(date, kiosk.MultipleUserIndicator) {
			log.Warn("Dates with multi user information are not currently supported")
			date, _, _ = strings.Cut(date, kiosk.MultipleUserIndicator)
		}

		dateWeight := d.requestConfig.Kiosk.FetchedAssetsSize
		if d.filterNewest {
			dateWeight = d.requestConfig.FilterNewest
		}

		// use FetchedAssetsSize as a weighting for date ranges
		*d.assets = append(*d.assets, utils.AssetWithWeighting{
			Asset:  utils.WeightedAsset{Type: kiosk.SourceDateRange, ID: date},
			Weight: dateWeight,
		})
	}
}

func gatherRatedAssets(d *gatherData) error {
	wantedRating := d.requestConfig.Rating

	ratedAssetsCount := d.requestConfig.FilterNewest
	var ratedCountErr error

	if !d.filterNewest {
		ratedAssetsCount, ratedCountErr = d.immichAsset.AssetsWithRatingCount(wantedRating, d.requestID, d.deviceID)
		if ratedCountErr != nil {
			if d.requestConfig.SelectedUser != "" {
				return fmt.Errorf("user '%s' has no assets with rating '%f'. error='%w'", d.requestConfig.SelectedUser, wantedRating, ratedCountErr)
			}
			return fmt.Errorf("getting rated asset count: %w", ratedCountErr)
		}
	}

	if ratedAssetsCount > 0 {
		*d.assets = append(*d.assets, utils.AssetWithWeighting{
			Asset:  utils.WeightedAsset{Type: kiosk.SourceRating, ID: fmt.Sprintf("rating-%.2f", d.requestConfig.Rating)},
			Weight: ratedAssetsCount,
		})
	} else {
		log.Error("No assets found with", "rating", wantedRating)
	}

	return nil
}

func getMemoriesAssetsCount(immichAsset *immich.Asset, requestConfig config.Config, requestID, deviceID string, assets *[]utils.AssetWithWeighting) {
	if len(*assets) == 0 && !requestConfig.MemoriesOnly {
		// add all assets as random source
		*assets = append(*assets, utils.AssetWithWeighting{
			Asset:  utils.WeightedAsset{Type: kiosk.SourceRandom, ID: string(kiosk.SourceRandom)},
			Weight: immichAsset.TotalAssetCount(),
		})
	}

	memories := immichAsset.MemoriesAssetsCount(requestID, deviceID)
	if memories == 0 {
		log.Warn("No assets found for memories")
	} else {
		*assets = append(*assets, utils.AssetWithWeighting{
			Asset:   utils.WeightedAsset{Type: kiosk.SourceMemories, ID: string(kiosk.SourceMemories)},
			Weight:  memories,
			Penalty: requestConfig.MemoryWeight,
		})
	}
}

// isSleepMode checks if the kiosk should currently be in sleep mode based on configured sleep times
func isSleepMode(requestConfig config.Config) bool {
	if requestConfig.SleepStart == "" || requestConfig.SleepEnd == "" {
		return false
	}

	if isSleepTime, _ := utils.IsSleepTime(requestConfig.SleepStart, requestConfig.SleepEnd, time.Now()); isSleepTime {
		return isSleepTime
	}

	return false
}

// retrieveImage fetches a random image based on the picked image type.
// It returns an error if the image retrieval fails.
func retrieveImage(immichAsset *immich.Asset, pickedAsset utils.WeightedAsset, excludedAlbums []string, requestID, deviceID string, isPrefetch bool) error {
	switch pickedAsset.Type {

	case kiosk.SourceAlbum:
		switch pickedAsset.ID {
		case kiosk.AlbumKeywordAll:
			pickedAlbumID, err := immichAsset.RandomAlbumFromAllAlbums(requestID, deviceID, excludedAlbums)
			if err != nil {
				return err
			}
			pickedAsset.ID = pickedAlbumID
		case kiosk.AlbumKeywordOwned:
			pickedAlbumID, err := immichAsset.RandomAlbumFromOwnedAlbums(requestID, deviceID, excludedAlbums)
			if err != nil {
				return err
			}
			pickedAsset.ID = pickedAlbumID
		case kiosk.AlbumKeywordShared:
			pickedAlbumID, err := immichAsset.RandomAlbumFromSharedAlbums(requestID, deviceID, excludedAlbums)
			if err != nil {
				return err
			}
			pickedAsset.ID = pickedAlbumID
		case kiosk.AlbumKeywordFavourites, kiosk.AlbumKeywordFavorites:
			return immichAsset.RandomAssetFromFavourites(requestID, deviceID, isPrefetch)
		}

		return immichAsset.AssetFromAlbum(pickedAsset.ID, requestID, deviceID)

	case kiosk.SourceDateRange:
		return immichAsset.RandomAssetInDateRange(pickedAsset.ID, requestID, deviceID, isPrefetch)

	case kiosk.SourcePerson:
		if pickedAsset.ID == kiosk.PersonKeywordAll {
			pickedPersonID, err := immichAsset.RandomPersonFromAllPeople(requestID, deviceID, true)
			if err != nil {
				return err
			}
			pickedAsset.ID = pickedPersonID
		}

		return immichAsset.RandomAssetOfPerson(pickedAsset.ID, requestID, deviceID, isPrefetch)

	case kiosk.SourceMemories:
		return immichAsset.RandomMemoryAsset(requestID, deviceID)

	case kiosk.SourceTag:
		return immichAsset.RandomAssetWithTag(pickedAsset.ID, requestID, deviceID, isPrefetch)

	case kiosk.SourceRating:
		return immichAsset.RandomAssetWithRating(pickedAsset.ID, requestID, deviceID, isPrefetch)

	case kiosk.SourceRawFilter:
		return immichAsset.RandomAssetFromRawFilter(requestID, deviceID, pickedAsset.ID)

	case kiosk.SourceTimeline:
		immichAsset.ApplyUser(pickedAsset.ID)
		immichAsset.Bucket = kiosk.SourceTimeline
		fallthrough

	case kiosk.SourceRandom:
		fallthrough

	default:
		return immichAsset.RandomAsset(requestID, deviceID, isPrefetch)
	}
}

// fetchImagePreview retrieves an image preview from the given Immich asset.
// Returns the image bytes or an error if retrieval fails.
func fetchImagePreview(immichAsset *immich.Asset, requestID, deviceID string, isPrefetch bool) ([]byte, error) {
	imageGet := time.Now()

	imgBytes, _, err := immichAsset.ImagePreview()
	if err != nil {
		return nil, fmt.Errorf("getting image preview: %w", err)
	}

	if isPrefetch {
		log.Debug(requestID, "PREFETCH", deviceID, "Got image in", time.Since(imageGet).Seconds())
	} else {
		log.Debug(requestID, "Got image in", time.Since(imageGet).Seconds())
	}

	return imgBytes, nil
}

// processAsset handles the entire process of selecting and retrieving an image.
// It returns the image bytes and an error if any step fails.
func processAsset(asset *immich.Asset, requestConfig config.Config, requestID string, deviceID string, requestURL string, isPrefetch bool) ([]byte, error) {
	var err error

	assets, assetsErr := gatherAssetBuckets(asset, requestConfig, requestID, deviceID)
	if assetsErr != nil {
		return nil, assetsErr
	}

	for range maxProcessAssetRetries {

		pickedAsset := utils.PickRandomImageType(requestConfig.Kiosk.AssetWeighting, assets)

		if pickedAsset.Type != kiosk.SourceTimeline {
			pickedAsset.ID, _ = asset.ApplyUserFromAssetID(pickedAsset.ID)
		}

		err = retrieveImage(asset, pickedAsset, requestConfig.ExcludedAlbums, requestID, deviceID, isPrefetch)
		if err != nil {
			continue
		}

		//  At this point immichAsset could be a video or an image
		if requestConfig.Videos.Show && asset.Type == immich.VideoType {
			var imgBytes []byte
			imgBytes, err = processVideo(asset, requestConfig, requestID, deviceID, requestURL, isPrefetch)
			if err == nil {
				return imgBytes, nil
			}
			if errors.Is(err, errVideoNotReady) || errors.Is(err, errVideoUnavailable) {
				// try another asset
				log.Debug(requestID+" Video can't be shown yet, trying another asset", "video", asset.ID, "reason", err)
				continue
			}
			return nil, err
		}

		return processImage(asset, requestConfig, requestID, deviceID, isPrefetch)
	}

	return nil, fmt.Errorf("%w: max retries exceeded", err)
}

// processVideo handles retrieving and processing video assets.
// It downloads videos if needed and returns a preview image.
func processVideo(immichAsset *immich.Asset, requestConfig config.Config, requestID string, deviceID string, requestURL string, isPrefetch bool) ([]byte, error) {
	// We need to see if the video has been downloaded
	// if so, return nil
	// if it hasn't been downloaded, download it and return a image

	if !videosAvailable() {
		return nil, errVideoUnavailable
	}

	// Video is available
	if VideoManager.IsDownloaded(immichAsset.ID) {
		return fetchImagePreview(immichAsset, requestID, deviceID, isPrefetch)
	}

	//  video is not available, is video downloading?
	if !VideoManager.IsDownloading(immichAsset.ID) {
		go VideoManager.DownloadVideo(*immichAsset, requestConfig, deviceID, requestURL)
	}

	// video not ready yet; signal caller to pick another asset
	return nil, errVideoNotReady
}

// processImage prepares an image asset for display by setting its source type and retrieving a preview
func processImage(immichAsset *immich.Asset, requestConfig config.Config, requestID string, deviceID string, isPrefetch bool) ([]byte, error) {
	// Without a video manager, live photos fall back to their still image.
	if !requestConfig.LivePhotos || immichAsset.LivePhotoVideoID == "" || !videosAvailable() {
		return fetchImagePreview(immichAsset, requestID, deviceID, isPrefetch)
	}

	videoID := immichAsset.LivePhotoVideoID
	if VideoManager.IsDownloaded(videoID) || VideoManager.IsDownloading(videoID) {
		return fetchImagePreview(immichAsset, requestID, deviceID, isPrefetch)
	}

	livePhoto := immich.New(immichAsset.Context(), requestConfig)
	livePhoto.ID = videoID

	if user := immichAsset.SelectedUser(); user != "" && !strings.Contains(videoID, kiosk.MultipleUserIndicator) {
		_, _ = livePhoto.ApplyUserFromAssetID(fmt.Sprintf("%s%s%s", videoID, kiosk.MultipleUserIndicator, user))
	}

	if err := livePhoto.AssetInfo(requestID, deviceID); err != nil {
		return nil, err
	}

	go VideoManager.DownloadVideo(livePhoto, requestConfig, deviceID, "")

	return fetchImagePreview(immichAsset, requestID, deviceID, isPrefetch)
}

// imageToBase64 converts image bytes to a base64 string and logs the processing time.
// It returns the base64 string and an error if conversion fails.
func imageToBase64(img image.Image, mimeType string, verboseLogging bool, requestID, deviceID string, action string, isPrefetch bool) (string, error) {
	startTime := time.Now()

	imgBytes, err := utils.ImageToBase64(img, mimeType)
	if err != nil {
		return "", fmt.Errorf("converting image to base64: %w", err)
	}

	logImageProcessing(verboseLogging, requestID, deviceID, isPrefetch, action, startTime)
	return imgBytes, nil
}

// shouldSkipBlur determines whether background blur should be skipped.
// - Blur is skipped when BackgroundBlur is disabled.
// - Blur is skipped for images when ImageFit is "cover" and LivePhotos is disabled (videos ignore ImageFit).
func shouldSkipBlur(config config.Config, assetType immich.AssetType) bool {
	if !config.BackgroundBlur {
		return true
	}

	isImage := assetType == immich.ImageType
	usingImageCover := strings.EqualFold(config.ImageFit, "cover")

	// Skip if using image cover with live photos off
	if isImage && usingImageCover && !config.LivePhotos {
		return true
	}

	return false
}

// processBlurredImage applies a blur effect to the image if required by the configuration.
// It returns the blurred image as a base64 string and an error if any occurs.
func processBlurredImage(img image.Image, assetType immich.AssetType, config config.Config, requestID, deviceID string, isPrefetch bool) (string, error) {
	if shouldSkipBlur(config, assetType) {
		return "", nil
	}

	startTime := time.Now()
	imgBlur, err := utils.BlurImage(img, config.BackgroundBlurAmount, config.ClientData.Width, config.ClientData.Height)
	if err != nil {
		return "", fmt.Errorf("blurring image: %w", err)
	}

	logImageProcessing(config.Kiosk.DebugVerbose, requestID, deviceID, isPrefetch, "Blurred", startTime)

	return imageToBase64(imgBlur, kiosk.MimeTypeJpeg, config.Kiosk.DebugVerbose, requestID, deviceID, "Converted blurred", isPrefetch)
}

// logImageProcessing logs the time taken for image processing if debug verbose is enabled.
func logImageProcessing(verboseLogging bool, requestID, deviceID string, isPrefetch bool, action string, startTime time.Time) {
	if !verboseLogging {
		return
	}

	duration := time.Since(startTime).Seconds()
	if isPrefetch {
		log.Debug(requestID, "PREFETCH", deviceID, action+" image in", duration)
	} else {
		log.Debug(requestID, action+" image in", duration)
	}
}

// DrawFaceOnImage draws bounding boxes around detected faces in an image
func DrawFaceOnImage(img image.Image, i *immich.Asset) image.Image {
	if len(i.People) == 0 && len(i.UnassignedFaces) == 0 {
		log.Debug("no people found")
		return img
	}

	dc := gg.NewContext(img.Bounds().Dx(), img.Bounds().Dy())

	dc.DrawImage(img, 0, 0)

	for _, person := range i.People {
		for _, face := range person.Faces {
			width := face.BoundingBoxX2 - face.BoundingBoxX1
			height := face.BoundingBoxY2 - face.BoundingBoxY1

			dc.DrawRectangle(float64(face.BoundingBoxX1), float64(face.BoundingBoxY1), float64(width), float64(height))
			dc.SetHexColor("#990000")
			dc.Fill()
		}
	}

	for _, face := range i.UnassignedFaces {
		width := face.BoundingBoxX2 - face.BoundingBoxX1
		height := face.BoundingBoxY2 - face.BoundingBoxY1

		dc.DrawRectangle(float64(face.BoundingBoxX1), float64(face.BoundingBoxY1), float64(width), float64(height))
		dc.SetHexColor("#000099")
		dc.Fill()
	}

	facesBoundX, facesBoundY := i.FacesCenterPointPX()
	dc.DrawRectangle(facesBoundX-10, facesBoundY-10, 20, 20)
	dc.SetHexColor("#889900")
	dc.Fill()

	return dc.Image()
}

// processViewImageData processes an image request and returns view data for display.
// It handles the complete workflow from selecting an image to preparing it for display,
// including face detection, optimization, and format conversion.
//
// Parameters:
//   - requestConfig: Configuration settings for the request
//   - c: Copy of the request context
//   - isPrefetch: Whether this is a prefetch request
//   - options: Additional options for image processing
//
// Returns:
//   - ViewImageData containing the processed image and metadata
//   - Error if any step fails
func processViewImageData(requestConfig config.Config, c common.ContextCopy, isPrefetch bool, options common.ViewImageDataOptions) (common.ViewImageData, error) {
	// Initialize request metadata
	metadata := requestMetadata{
		requestID: utils.ColorizeRequestID(c.ResponseHeader.Get(echo.HeaderXRequestID)),
		deviceID:  c.RequestHeader.Get("kiosk-device-id"),
		urlString: c.URL.String(),
	}

	requestConfig = withoutUnavailableVideos(requestConfig)

	immichAsset := setupImmichAsset(c.Ctx, requestConfig, options.ImageOrientation)

	// Handle relative asset configuration if needed
	if options.RelativeAssetWanted {
		handleRelativeAssetConfig(&requestConfig, options)
	}

	// Process asset
	imgBytes, err := processAsset(&immichAsset, requestConfig, metadata.requestID, metadata.deviceID, metadata.urlString, isPrefetch)
	if err != nil {
		return common.ViewImageData{}, fmt.Errorf("selecting asset: %w", err)
	}

	imgString, imgBlurString, dominantColor, err := prepareImageForView(imgBytes, &immichAsset, requestConfig, metadata, isPrefetch)
	if err != nil {
		return common.ViewImageData{}, err
	}

	return common.ViewImageData{
		ImmichAsset:        immichAsset,
		ImageData:          imgString,
		ImageBlurData:      imgBlurString,
		ImageDominantColor: dominantColor,
		User:               immichAsset.SelectedUser(),
	}, nil
}

// setupImmichAsset creates and configures a new ImmichAsset based on the provided config
// and orientation settings
func setupImmichAsset(ctx context.Context, config config.Config, orientation immich.ImageOrientation) immich.Asset {
	asset := immich.New(ctx, config)
	if orientation == immich.PortraitOrientation || orientation == immich.LandscapeOrientation {
		asset.RatioWanted = orientation
	}
	return asset
}

// handleRelativeAssetConfig updates the config buckets based on the relative asset options.
// Resets existing buckets and configures the appropriate bucket based on the asset source type.
// The rating filter is kept only when the asset came from the rating bucket.
// A missing raw filter ID leaves a single zero-value filter in the config.
func handleRelativeAssetConfig(c *config.Config, options common.ViewImageDataOptions) {
	rating := c.Rating
	c.ResetBuckets()
	c.Memories = false

	if options.RelativeAssetBucket != kiosk.SourceRawFilter {
		c.RawFilters = config.RawFilters{}
	}

	switch options.RelativeAssetBucket {
	case kiosk.SourceAlbum:
		c.Albums = append(c.Albums, options.RelativeAssetBucketID)
	case kiosk.SourcePerson:
		c.People = append(c.People, options.RelativeAssetBucketID)
	case kiosk.SourceDateRange:
		c.Dates = append(c.Dates, options.RelativeAssetBucketID)
	case kiosk.SourceTag:
		c.Tags = append(c.Tags, options.RelativeAssetBucketID)
	case kiosk.SourceTimeline:
		c.Timelines = append(c.Timelines, options.RelativeAssetBucketID)
	case kiosk.SourceRawFilter:
		f, err := c.RawFilters.GetByID(options.RelativeAssetBucketID)
		if err != nil {
			log.Error("handleRelativeAssetConfig", "err", err)
		}
		c.RawFilters = config.RawFilters{f}
	case kiosk.SourceRating:
		c.Rating = rating
	case kiosk.SourceMemories:
		c.Memories = true
		c.MemoriesOnly = true
	case kiosk.SourceRandom:
	}
}

// handleFaceProcessing processes face detection and drawing for an image.
// Checks for faces if smart-zoom is enabled and draws faces if configured.
// Returns the processed image.
func handleFaceProcessing(img image.Image, asset *immich.Asset, config config.Config, metadata requestMetadata) image.Image {
	if strings.EqualFold(config.ImageEffect, "smart-zoom") || (strings.EqualFold(config.ImageFit, "cover") && !strings.EqualFold(config.ImageEffect, "zoom")) {
		asset.AddFaces(metadata.requestID, metadata.deviceID)
	}

	if ShouldDrawFacesOnImages() {
		return DrawFaceOnImage(img, asset)
	}
	return img
}

// prepareImageForView prepares an image for view. When possible it passes original bytes through
// (preferred for JPEG/JPEG XL) to avoid unnecessary decode/re-encode; otherwise it decodes,
// applies face processing, optimizes, and re-encodes.
func prepareImageForView(imgBytes []byte, asset *immich.Asset, requestConfig config.Config, metadata requestMetadata, isPrefetch bool) (string, string, color.RGBA, error) {
	var width, height int
	if requestConfig.OptimizeImages {
		width, height = requestConfig.ClientData.Width, requestConfig.ClientData.Height
	}

	imageMime, sendAsIs := utils.CanSendWithoutDecoding(imgBytes, requestConfig.UseOriginalImage, width, height)
	sendAsIs = sendAsIs && !ShouldDrawFacesOnImages()

	needsImage := !sendAsIs || requestConfig.BackgroundBlur || requestConfig.Theme == kiosk.ThemeBubble || requestConfig.UseOfflineMode
	var img image.Image
	var err error
	if needsImage {
		img, _, err = utils.BytesToImage(imgBytes, requestConfig.UseOriginalImage)
		if err != nil {
			return "", "", color.RGBA{}, err
		}

		if !sendAsIs {
			img = handleFaceProcessing(img, asset, requestConfig, metadata)

			img, err = utils.OptimizeImage(img, width, height)
			if err != nil {
				return "", "", color.RGBA{}, err
			}
		}
	}

	var unmodifiedBytes []byte
	mimeType := outputMimeType(requestConfig, asset)
	if sendAsIs {
		unmodifiedBytes = imgBytes
		mimeType = imageMime
	}

	return convertImages(img, unmodifiedBytes, asset.Type, mimeType, requestConfig, metadata, isPrefetch)
}

// prepareRawImage returns the image bytes to send for a raw image request.
// JPEG/JPEG XL are passed through as-is when safe; otherwise the image is decoded,
// optimized (if wanted), and re-encoded as JPEG.
func prepareRawImage(imgBytes []byte, requestConfig config.Config) ([]byte, error) {
	isOriginal := requestConfig.UseOriginalImage

	var width, height int
	if requestConfig.OptimizeImages {
		width, height = requestConfig.ClientData.Width, requestConfig.ClientData.Height
	}

	if _, ok := utils.CanSendWithoutDecoding(imgBytes, isOriginal, width, height); ok {
		return imgBytes, nil
	}

	img, _, err := utils.BytesToImage(imgBytes, isOriginal)
	if err != nil {
		return nil, err
	}

	img, err = utils.OptimizeImage(img, width, height)
	if err != nil {
		return nil, err
	}

	return utils.ImageToBytes(img)
}

// outputMimeType returns the format a processed image is encoded in: JPEG,
// unless original images are requested and the original's format is one we
// can encode. JPEG XL is passed through only via the unmodified-bytes path;
// when re-encoding is required we fall back to JPEG.
func outputMimeType(requestConfig config.Config, asset *immich.Asset) string {
	if requestConfig.UseOriginalImage && slices.Contains(kiosk.SupportedImageMimeTypes, asset.OriginalMimeType) {
		switch asset.OriginalMimeType {
		case kiosk.MimeTypeJpeg, kiosk.MimeTypeJpg, kiosk.MimeTypePng, kiosk.MimeTypeGif, kiosk.MimeTypeWebp:
			return asset.OriginalMimeType
		default:
			return kiosk.MimeTypeJpeg
		}
	}
	return kiosk.MimeTypeJpeg
}

// convertImages converts the provided image to base64 strings for both normal and blurred versions.
// If unmodifiedBytes isn't nil, it's used as the normal version instead of encoding img.
// Returns the base64 encoded normal image, blurred image, and any error that occurred.
func convertImages(img image.Image, unmodifiedBytes []byte, assetType immich.AssetType, mimeType string, config config.Config, metadata requestMetadata, isPrefetch bool) (string, string, color.RGBA, error) {
	var dominantColor color.RGBA

	var imgString string
	var err error
	if unmodifiedBytes != nil {
		imgString = utils.BytesToBase64(unmodifiedBytes, mimeType)
	} else {
		imgString, err = imageToBase64(img, mimeType, config.Kiosk.DebugVerbose, metadata.requestID, metadata.deviceID, "Converted", isPrefetch)
	}
	if err != nil {
		return "", "", dominantColor, err
	}

	// If we passed the original bytes through (e.g. JPEG XL) but still need a blurred image
	// or dominant color, decode lazily so we don't pay decode cost when not needed.
	if (config.BackgroundBlur || config.Theme == kiosk.ThemeBubble || config.UseOfflineMode) && img == nil {
		img, _, err = utils.BytesToImage(unmodifiedBytes, false)
		if err != nil {
			return "", "", dominantColor, err
		}
	}

	imgBlurString, err := processBlurredImage(img, assetType, config, metadata.requestID, metadata.deviceID, isPrefetch)
	if err != nil {
		return "", "", dominantColor, err
	}

	if config.Theme == kiosk.ThemeBubble || config.UseOfflineMode {
		dominantColor, err = utils.ExtractDominantColor(img)
		if err != nil {
			return "", "", dominantColor, err
		}
	}

	return imgString, imgBlurString, dominantColor, nil
}

// ProcessViewImageData processes view data for an image without orientation constraints
func ProcessViewImageData(requestConfig config.Config, c common.ContextCopy, isPrefetch bool) (common.ViewImageData, error) {
	return processViewImageData(requestConfig, c, isPrefetch, common.ViewImageDataOptions{})
}

func ProcessViewImageDataWithOptions(requestConfig config.Config, c common.ContextCopy, isPrefetch bool, options common.ViewImageDataOptions) (common.ViewImageData, error) {
	return processViewImageData(requestConfig, c, isPrefetch, options)
}

// assetToCache stores view data in the cache and triggers prefetch webhooks
func assetToCache(ctx context.Context, viewDataToAdd common.ViewData, requestConfig *config.Config, deviceID string, requestData *common.RouteRequestData, c common.ContextCopy) {
	cache.AssetToCache(viewDataToAdd, requestConfig, deviceID, c.URL.String())

	go webhooks.Trigger(ctx, requestData, KioskVersion, webhooks.PrefetchAsset, viewDataToAdd)
}

// assetPreFetch handles prefetching assets for the current request
func assetPreFetch(common *common.Common, requestData *common.RouteRequestData, c common.ContextCopy) {
	requestConfig := requestData.RequestConfig
	requestID := requestData.RequestID
	deviceID := requestData.DeviceID

	viewDataToAdd, err := generateViewData(requestConfig, c, requestID, deviceID, true)
	if err != nil {
		log.Error("generateViewData", "prefetch", true, "err", err)
		return
	}

	assetToCache(common.Context(), viewDataToAdd, &requestConfig, deviceID, requestData, c)
}

// renderCachedViewData renders view data that has already been popped from
// the prefetch cache (see cache.PopView).
func renderCachedViewData(c *echo.Context, viewDataToRender common.ViewData, requestConfig *config.Config, requestID, deviceID, secret string) error {
	log.Debug(requestID, "deviceID", deviceID, "cache hit for new image", true)

	// Update history which will be outdated in cache
	utils.TrimHistory(&requestConfig.History, kiosk.HistoryLimit)
	viewDataToRender.History = requestConfig.History

	if requestConfig.Videos.Show && viewDataToRender.Assets[0].ImmichAsset.Type == immich.VideoType {
		return Render(c, http.StatusOK, videoComponent.Video(viewDataToRender, secret))
	}

	return Render(c, http.StatusOK, imageComponent.Image(viewDataToRender, secret))
}

// fetchSecondSplitViewAsset attempts to retrieve a second asset for split view layouts that is different from the first asset.
// It tries up to three times to obtain a unique asset and appends it to the provided ViewData if successful.
// Returns an error if asset retrieval fails.
func fetchSecondSplitViewAsset(viewData *common.ViewData, viewDataSplitView common.ViewImageData, requestConfig config.Config, c common.ContextCopy, isPrefetch bool, options common.ViewImageDataOptions) error {
	const maxImageRetrievalAttempts = 3

	requestConfig.SelectedUser = viewDataSplitView.User // use same user
	requestConfig.Videos.Show = false

	for range maxImageRetrievalAttempts {
		viewDataSplitViewSecond, err := ProcessViewImageDataWithOptions(requestConfig, c, isPrefetch, options)
		if err != nil {
			return err
		}

		if viewDataSplitViewSecond.ImmichAsset.Type != immich.ImageType {
			continue
		}

		if options.RelativeAssetWanted && viewDataSplitViewSecond.ImmichAsset.Bucket != options.RelativeAssetBucket {
			continue
		}

		if viewDataSplitView.ImmichAsset.ID != viewDataSplitViewSecond.ImmichAsset.ID {
			viewData.Assets = append(viewData.Assets, viewDataSplitViewSecond)
			return nil
		}
	}

	return nil
}

// determineLayoutMode returns the appropriate layout mode based on the requested layout and client display dimensions.
// If the requested layout is split view and the client height exceeds the width, it switches to landscape split view mode.
func determineLayoutMode(layout string, clientHeight, clientWidth int) string {
	if layout == kiosk.LayoutSplitview && clientHeight > clientWidth {
		return kiosk.LayoutSplitviewLandscape
	}
	return layout
}

// generateViewData prepares view data for a kiosk page request based on the specified layout and client display dimensions.
// It selects and processes one or two assets as needed for the layout, handling orientation and split view logic, and returns the resulting ViewData or an error.
func generateViewData(requestConfig config.Config, c common.ContextCopy, requestID, deviceID string, isPrefetch bool) (common.ViewData, error) {
	viewData := common.ViewData{
		RequestID: requestID,
		DeviceID:  deviceID,
		Config:    requestConfig,
	}

	requestConfig.Layout = determineLayoutMode(requestConfig.Layout, requestConfig.ClientData.Height, requestConfig.ClientData.Width)

	switch requestConfig.Layout {
	case kiosk.LayoutLandscape, kiosk.LayoutPortrait:
		options := common.ViewImageDataOptions{
			ImageOrientation: immich.LandscapeOrientation,
		}
		if requestConfig.Layout == kiosk.LayoutPortrait {
			options.ImageOrientation = immich.PortraitOrientation
		}
		viewDataSingle, err := ProcessViewImageDataWithOptions(requestConfig, c, isPrefetch, options)
		if err != nil {
			return viewData, err
		}
		viewData.Assets = append(viewData.Assets, viewDataSingle)

	case kiosk.LayoutSplitview:
		viewDataSplitView, err := ProcessViewImageData(requestConfig, c, isPrefetch)
		if err != nil {
			return viewData, err
		}
		viewData.Assets = append(viewData.Assets, viewDataSplitView)

		if viewDataSplitView.ImmichAsset.Type == immich.VideoType || viewDataSplitView.ImmichAsset.IsLandscape {
			return viewData, nil
		}

		options := common.ViewImageDataOptions{
			RelativeAssetWanted:   requestConfig.SplitviewSource == kiosk.SplitviewSourceSame,
			RelativeAssetBucket:   viewDataSplitView.ImmichAsset.Bucket,
			RelativeAssetBucketID: viewDataSplitView.ImmichAsset.BucketID,
			ImageOrientation:      immich.PortraitOrientation,
		}

		// Second image
		if secondAssetErr := fetchSecondSplitViewAsset(&viewData, viewDataSplitView, requestConfig, c, isPrefetch, options); secondAssetErr != nil {
			log.Error("retrieving second asset for split view", "err", secondAssetErr)
			return viewData, nil
		}

	case kiosk.LayoutSplitviewLandscape:
		viewDataSplitView, err := ProcessViewImageData(requestConfig, c, isPrefetch)
		if err != nil {
			return viewData, err
		}
		viewData.Assets = append(viewData.Assets, viewDataSplitView)

		if viewDataSplitView.ImmichAsset.IsPortrait {
			return viewData, nil
		}

		options := common.ViewImageDataOptions{
			RelativeAssetWanted:   requestConfig.SplitviewSource == kiosk.SplitviewSourceSame,
			RelativeAssetBucket:   viewDataSplitView.ImmichAsset.Bucket,
			RelativeAssetBucketID: viewDataSplitView.ImmichAsset.BucketID,
			ImageOrientation:      immich.LandscapeOrientation,
		}

		// Second image
		if secondAssetErr := fetchSecondSplitViewAsset(&viewData, viewDataSplitView, requestConfig, c, isPrefetch, options); secondAssetErr != nil {
			log.Error("retrieving second asset for split view", "err", secondAssetErr)
			return viewData, nil
		}

	case kiosk.LayoutCollage:
		patterns := components.CollageTilePatterns(requestConfig.CollageLayouts)

		viewDataFirst, err := fetchFirstCollageAsset(patterns, requestConfig, c, isPrefetch)
		if err != nil {
			return viewData, err
		}
		viewData.Assets = append(viewData.Assets, viewDataFirst)

		if viewDataFirst.ImmichAsset.Type == immich.VideoType {
			return viewData, nil
		}

		options := common.ViewImageDataOptions{
			RelativeAssetWanted:   requestConfig.CollageSource == kiosk.CollageSourceSame,
			RelativeAssetBucket:   viewDataFirst.ImmichAsset.Bucket,
			RelativeAssetBucketID: viewDataFirst.ImmichAsset.BucketID,
			ImageOrientation:      immich.LandscapeOrientation,
		}

		complete, collageErr := fetchCollageAssets(&viewData, patterns, requestConfig, c, isPrefetch, options)
		if collageErr != nil {
			log.Error("retrieving collage assets", "err", collageErr)
		}
		if !complete {
			// Not enough different assets: show the first on its own.
			viewData.Assets = viewData.Assets[:1]
		}

	default:
		viewDataSingle, err := ProcessViewImageData(requestConfig, c, isPrefetch)
		if err != nil {
			return viewData, err
		}
		viewData.Assets = append(viewData.Assets, viewDataSingle)
	}

	return viewData, nil
}

// fetchFirstCollageAsset fetches the first tile, in the orientation all patterns start with if possible.
func fetchFirstCollageAsset(patterns [][]immich.ImageOrientation, requestConfig config.Config, c common.ContextCopy, isPrefetch bool) (common.ViewImageData, error) {
	if orientation := nextCollageOrientation(patterns, 0); orientation != "" {
		first, err := ProcessViewImageDataWithOptions(requestConfig, c, isPrefetch, common.ViewImageDataOptions{ImageOrientation: orientation})
		if err == nil {
			return first, nil
		}
		log.Debug("no first collage tile in the wanted orientation", "orientation", orientation, "err", err)
	}
	return ProcessViewImageData(requestConfig, c, isPrefetch)
}

// collagePatternsFor returns the patterns that fit assets so far.
func collagePatternsFor(patterns [][]immich.ImageOrientation, assets []common.ViewImageData) [][]immich.ImageOrientation {
	return slices.DeleteFunc(slices.Clone(patterns), func(p []immich.ImageOrientation) bool {
		if len(p) < len(assets) {
			return true
		}
		for i, a := range assets {
			if components.CollageOrientation(a.ImmichAsset) != p[i] {
				return true
			}
		}
		return false
	})
}

// nextCollageOrientation returns the orientation the patterns agree on for tile next, or "".
func nextCollageOrientation(patterns [][]immich.ImageOrientation, next int) immich.ImageOrientation {
	var want immich.ImageOrientation
	for _, p := range patterns {
		if len(p) <= next {
			continue
		}
		if want != "" && p[next] != want {
			return ""
		}
		want = p[next]
	}
	return want
}

// pinUser makes lookups made with requestConfig use user's library. Asset IDs
// without a user suffix otherwise go to a random URL user, or the default
// user. An empty user is the default user.
func pinUser(requestConfig *config.Config, user string) {
	requestConfig.SelectedUser = user
	if user == "" {
		requestConfig.URLParamUsers = nil
		return
	}
	requestConfig.URLParamUsers = []string{user}
}

// fetchCollageAssets adds tiles until one of patterns is filled, and reports whether one was.
func fetchCollageAssets(viewData *common.ViewData, patterns [][]immich.ImageOrientation, requestConfig config.Config, c common.ContextCopy, isPrefetch bool, options common.ViewImageDataOptions) (bool, error) {
	requestConfig.Videos.Show = false

	candidates := collagePatternsFor(patterns, viewData.Assets)
	if len(candidates) == 0 {
		return false, nil
	}
	rand.Shuffle(len(candidates), func(i, j int) {
		candidates[i], candidates[j] = candidates[j], candidates[i]
	})

	filled := func() bool {
		return slices.ContainsFunc(candidates, func(p []immich.ImageOrientation) bool {
			return len(p) == len(viewData.Assets)
		})
	}

	maxAttempts := len(slices.MaxFunc(candidates, func(a, b []immich.ImageOrientation) int {
		return len(a) - len(b)
	})) * 3

	firstUser := viewData.Assets[0].User
	if options.RelativeAssetWanted {
		pinUser(&requestConfig, firstUser)
	}

	for range maxAttempts {
		if len(viewData.Assets) >= len(candidates[0]) {
			return true, nil
		}

		tileOptions := options
		tileOptions.ImageOrientation = nextCollageOrientation(candidates, len(viewData.Assets))

		candidate, err := ProcessViewImageDataWithOptions(requestConfig, c, isPrefetch, tileOptions)
		if err != nil {
			return filled(), err
		}

		if candidate.ImmichAsset.Type != immich.ImageType {
			continue
		}

		if options.RelativeAssetWanted && (candidate.ImmichAsset.Bucket != options.RelativeAssetBucket || candidate.User != firstUser) {
			continue
		}

		isDuplicate := slices.ContainsFunc(viewData.Assets, func(a common.ViewImageData) bool {
			return isSameAsset(a.ImmichAsset, candidate.ImmichAsset)
		})
		if isDuplicate {
			continue
		}

		next := collagePatternsFor(candidates, append(slices.Clone(viewData.Assets), candidate))
		if len(next) == 0 {
			continue
		}

		viewData.Assets = append(viewData.Assets, candidate)
		candidates = next
	}

	return len(viewData.Assets) >= len(candidates[0]) || filled(), nil
}

// isSameAsset reports whether a and b are the same image: the same asset, or
// the same file stored twice in Immich (e.g. uploaded by two users).
func isSameAsset(a, b immich.Asset) bool {
	return a.ID == b.ID || (a.Checksum != "" && a.Checksum == b.Checksum)
}
