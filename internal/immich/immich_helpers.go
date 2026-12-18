package immich

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"charm.land/log/v2"
	"github.com/damongolding/immich-kiosk/internal/cache"
	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/demo"
	"github.com/damongolding/immich-kiosk/internal/kiosk"
	"github.com/damongolding/immich-kiosk/internal/utils"
	"github.com/google/go-querystring/query"
)

// immichAPIFail handles failures in Immich API calls by unmarshaling the error response,
// logging the error, and returning a formatted error along with the original value.
func immichAPIFail[T APIResponse](value T, err error, body []byte, apiURL string) (T, string, error) {
	var immichError ErrorResponse
	errorUnmarshalErr := json.Unmarshal(body, &immichError)
	if errorUnmarshalErr != nil {
		logRequestError(apiURL, "Couldn't read error", "err", errorUnmarshalErr, "body", string(body), "url", utils.TruncateAfter(apiURL, "?"))
		return value, apiURL, err
	}
	logRequestError(apiURL, fmt.Sprintf("%s : %v", immichError.Message, immichError.Errors))
	return value, apiURL, fmt.Errorf("%s : %v", immichError.Message, immichError.Errors)
}

// withImmichAPICache wraps an Immich API call with caching logic, returning cached responses when available.
// If caching is enabled and a cache hit occurs, returns the cached response data and an empty Content-Type.
// On a cache miss, performs the API call, unmarshals and re-marshals the response into a provided JSON shape for efficient storage, caches the result, and returns the data along with the Content-Type.
// Returns an error if unmarshaling, marshaling, or cache operations fail.
func withImmichAPICache[T APIResponse](immichAPICall apiCall, requestID, deviceID string, requestConfig config.Config, jsonShape T) apiCall {
	return func(ctx context.Context, method, apiURL string, body []byte, headers ...map[string]string) ([]byte, string, bool, error) {
		usingCache := false

		if !requestConfig.Kiosk.Cache {
			return immichAPICall(ctx, method, apiURL, body, headers...)
		}

		var contentType string

		apiCacheKey := cache.APICacheKey(apiURL, deviceID, requestConfig.SelectedUser)

		if apiData, found := cache.Get(apiCacheKey); found {
			log.Debug(strings.TrimSpace(requestID+" Cache hit"), "url", utils.TruncateAfter(apiURL, "?"))
			data, ok := apiData.([]byte)
			if !ok {
				return nil, contentType, usingCache, errors.New("withImmichAPICache: cache data type assertion failed")
			}
			usingCache = true
			return data, contentType, usingCache, nil
		}

		if requestConfig.Kiosk.DebugVerbose {
			log.Debug(requestID+" Cache miss", "url", apiURL)
		}

		apiBody, contentType, _, err := immichAPICall(ctx, method, apiURL, body)
		if err != nil {
			logRequestError(apiURL, err)
			return apiBody, contentType, usingCache, err
		}

		// Unpack api json into struct which discards data we don't use (for smaller cache size)
		err = json.Unmarshal(apiBody, &jsonShape)
		if err != nil {
			return apiBody, contentType, usingCache, err
		}

		// get bytes and store in cache
		jsonBytes, err := json.Marshal(jsonShape)
		if err != nil {
			log.Error(err)
			return apiBody, contentType, usingCache, err
		}

		cache.Set(apiCacheKey, jsonBytes, requestConfig.Duration, requestConfig.CacheDuration)
		if requestConfig.Kiosk.DebugVerbose {
			log.Debug(requestID+" Cache saved", "url", apiURL)
		}

		return jsonBytes, contentType, usingCache, nil
	}
}

// logRequestFailure logs a failed HTTP request, including the underlying
// operation when the error is a *url.Error.
func logRequestFailure(attempt int, apiURL, method string, err error) {
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		logRequestError(apiURL, "Request failed",
			"attempt", attempt,
			"URL", apiURL,
			"method", method,
			"operation", urlErr.Op,
			"error_type", fmt.Sprintf("%T", urlErr.Err),
			"error", urlErr.Err)
		return
	}

	logRequestError(apiURL, "Request failed",
		"attempt", attempt,
		"URL", apiURL,
		"method", method,
		"error_type", fmt.Sprintf("%T", err),
		"error", err)
}

// maxAPIRetries is the number of times immichAPICall will attempt a request.
const maxAPIRetries = 3

// retryBackoff returns how long immichAPICall waits before the next attempt
// after a transport error. It is a variable so tests can shorten it.
var retryBackoff = func(attempt int) time.Duration {
	return time.Duration(1<<attempt) * time.Second
}

// immichAPICall bootstrap for immich api call
func (a *Asset) immichAPICall(ctx context.Context, method, apiURL string, body []byte, headers ...map[string]string) ([]byte, string, bool, error) {
	var responseBody []byte
	var lastErr error
	var contentType string

	_, err := url.Parse(apiURL)
	if err != nil {
		log.Error("Invalid URL", "url", apiURL, "err", err)
		return responseBody, contentType, false, err
	}

	attemptLimit := apiAttempts(apiURL)

	for attempts := 0; attempts < attemptLimit; attempts++ {

		var bodyReader io.Reader
		if body != nil {
			bodyReader = bytes.NewReader(body)
		}

		req, reqErr := http.NewRequestWithContext(ctx, method, apiURL, bodyReader)
		if reqErr != nil {
			log.Error(reqErr)
			return responseBody, contentType, false, reqErr
		}

		req.Header.Set("Accept", "application/json")

		switch a.requestConfig.Kiosk.DemoMode {
		case true:
			token, demoLoginErr := demo.Login(ctx, false)
			if demoLoginErr != nil {
				log.Error(demoLoginErr)
				return responseBody, contentType, false, demoLoginErr
			}
			req.Header.Set("Authorization", "Bearer "+token)

		default:
			apiKey := a.requestConfig.ImmichAPIKey
			if a.requestConfig.SelectedUser != "" {
				if key, ok := a.requestConfig.ImmichUsersAPIKeys[a.requestConfig.SelectedUser]; ok {
					apiKey = key
				} else {
					return responseBody, contentType, false, fmt.Errorf("no API key found for user %s in the config", a.requestConfig.SelectedUser)
				}
			}

			req.Header.Set("x-api-key", apiKey)
		}

		if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch || method == http.MethodDelete {
			req.Header.Set("Content-Type", "application/json")
		}

		// Add any additional headers
		for _, header := range headers {
			for key, value := range header {
				req.Header.Set(key, value)
			}
		}

		res, resErr := HTTPClient.Do(req)
		if resErr != nil {
			lastErr = resErr
			logRequestFailure(attempts, apiURL, method, resErr)

			// no point backing off after the final attempt
			if attempts < attemptLimit-1 {
				if sleepErr := utils.SleepWithContext(ctx, retryBackoff(attempts)); sleepErr != nil {
					return responseBody, contentType, false, fmt.Errorf("request cancelled during retry: %w (last err=%w)", sleepErr, lastErr)
				}
			}
			continue
		}

		contentType = res.Header.Get("Content-Type")

		// in demo mode and unauthorized, attempt to login again
		if res.StatusCode == http.StatusUnauthorized && a.requestConfig.Kiosk.DemoMode {
			_, _ = io.Copy(io.Discard, res.Body)
			if !demo.ValidateToken(ctx, demo.DemoToken) {
				res.Body.Close()
				_, err = demo.Login(ctx, true)
				if err != nil {
					return responseBody, contentType, false, err
				}
				// replay with the new token without using up a transport retry
				attemptLimit = min(attemptLimit+1, maxAPIRetries+1)
				continue
			}
		}

		responseBody, err = io.ReadAll(res.Body)
		res.Body.Close()

		if res.StatusCode < 200 || res.StatusCode >= 300 {
			if err != nil {
				log.Error("reading unexpected response body", "method", method, "url", apiURL, "err", err)
				return responseBody, contentType, false, err
			}

			if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
				return responseBody, contentType, false, fmt.Errorf("received %d (unauthorised) code from Immich. Please check your Immich API is correct", res.StatusCode)
			}

			return responseBody, contentType, false, fmt.Errorf("HTTP %d: unexpected status code", res.StatusCode)
		}

		if err != nil {
			log.Error("reading response body", "method", method, "url", apiURL, "err", err)
			return responseBody, contentType, false, err
		}

		ReportOnline(apiURL)
		return responseBody, contentType, false, nil
	}

	if lastErr != nil {
		confirmOffline(ctx, apiURL, lastErr)
	}

	return responseBody, contentType, false, fmt.Errorf("request failed: max retries exceeded. last err=%w", lastErr)
}

// fetchAssets handles the API call and unmarshalling for both random and metadata endpoints.
// FilterDate is applied here.
// FilterNewest is applied here.
// filterFavorites is applied here.
func (a *Asset) fetchAssets(requestID, deviceID string, requestBody SearchRandomBody) ([]Asset, url.URL, error) {
	filterNewest := a.requestConfig.FilterNewest > 0

	var immichAssets []Asset

	u, err := url.Parse(a.requestConfig.ImmichURL)
	if err != nil {
		_, _, err = immichAPIFail(immichAssets, err, nil, "")
		return nil, url.URL{}, err
	}

	if filterNewest {
		requestBody.Size = a.requestConfig.FilterNewest
	}

	queries, _ := query.Values(requestBody)

	apiPath := SearchRandomEndpoint
	if filterNewest {
		apiPath = SearchMetadataEndpoint
	}

	apiURL := url.URL{
		Scheme:   u.Scheme,
		Host:     u.Host,
		Path:     apiPath,
		RawQuery: fmt.Sprintf("kiosk=%x", sha256.Sum256([]byte(queries.Encode()))),
	}

	jsonBody, err := json.Marshal(requestBody)
	if err != nil {
		_, _, err = immichAPIFail(immichAssets, err, nil, "")
		return nil, url.URL{}, err
	}

	var immichAPICall apiCall
	if filterNewest {
		immichAPICall = withImmichAPICache(a.immichAPICall, requestID, deviceID, a.requestConfig, SearchMetadataResponse{})
	} else {
		immichAPICall = withImmichAPICache(a.immichAPICall, requestID, deviceID, a.requestConfig, []Asset{})
	}

	apiBody, _, usingCache, err := immichAPICall(a.ctx, http.MethodPost, apiURL.String(), jsonBody)
	if err != nil {
		_, _, err = immichAPIFail(immichAssets, err, apiBody, apiURL.String())
		return nil, url.URL{}, err
	}

	if filterNewest && !usingCache {
		var searchMetadataResponse SearchMetadataResponse
		if err = json.Unmarshal(apiBody, &searchMetadataResponse); err != nil {
			log.Error("failed Unmarshal", "err", err)
			_, _, err = immichAPIFail(searchMetadataResponse, err, apiBody, apiURL.String())
			return nil, url.URL{}, err
		}
		immichAssets = searchMetadataResponse.Assets.Items
		rand.Shuffle(len(immichAssets), func(i, j int) {
			immichAssets[i], immichAssets[j] = immichAssets[j], immichAssets[i]
		})
	} else {
		if err = json.Unmarshal(apiBody, &immichAssets); err != nil {
			log.Error("failed Unmarshal", "err", err)
			_, _, err = immichAPIFail(immichAssets, err, apiBody, apiURL.String())
			return nil, url.URL{}, err
		}
	}

	return immichAssets, apiURL, nil
}

// ratioCheck checks if an image's orientation matches a desired ratio.
// First, it computes the image's ratio (portrait/landscape) by calling addRatio().
// Then it checks if the image matches any desired ratio requirements:
// - If no specific ratio is required (RatioWanted is empty), returns true
// - If RatioWanted is "portrait", returns true only if image is portrait
// - If RatioWanted is "landscape", returns true only if image is landscape
// - Otherwise returns false if orientations don't match
func (a *Asset) ratioCheck(wantedRatio ImageOrientation) bool {
	a.AddRatio()

	// specific ratio is not wanted
	if wantedRatio == "" {
		return true
	}

	if (wantedRatio == PortraitOrientation && a.IsPortrait) ||
		(wantedRatio == LandscapeOrientation && a.IsLandscape) {
		return true
	}

	return false
}

// AddRatio determines the ratio (portrait or landscape) of the image based on its EXIF information.
// It sets the Ratio field in ExifInfo and updates IsPortrait or IsLandscape accordingly.
// For orientations 5, 6, 7, and 8, it considers the image rotated by 90 degrees.
func (a *Asset) AddRatio() {
	switch a.ExifInfo.Orientation {
	case "5", "6", "7", "8":
		// For these orientations, the image is rotated, so we invert the height/width comparison
		if a.ExifInfo.ExifImageHeight < a.ExifInfo.ExifImageWidth {
			a.ExifInfo.ImageOrientation = PortraitOrientation
			a.IsPortrait = true
		} else {
			a.ExifInfo.ImageOrientation = LandscapeOrientation
			a.IsLandscape = true
		}
	default:
		// For all other orientations, including 1, 2, 3, 4, and any unknown orientations
		if a.ExifInfo.ExifImageHeight > a.ExifInfo.ExifImageWidth {
			a.ExifInfo.ImageOrientation = PortraitOrientation
			a.IsPortrait = true
		} else {
			a.ExifInfo.ImageOrientation = LandscapeOrientation
			a.IsLandscape = true
		}
	}
}

// mergeAssetInfo merges additional asset information into the current Asset.
// It uses reflection to examine each field of the current asset and updates
// field values based on the following rules:
// - For boolean fields: Always copies the value from additionalInfo
// - For all other fields: Only copies from additionalInfo if the current value is zero
//
// This allows for selective updating of asset information while preserving existing
// non-zero values for most fields, except booleans which are always updated.
//
// Parameters:
//   - additionalInfo: The Asset containing the additional information to merge
//
// Returns:
//   - error: If any field in additionalInfo is invalid during the merge process
func (a *Asset) mergeAssetInfo(additionalInfo Asset) error {
	v := reflect.ValueOf(a).Elem()
	d := reflect.ValueOf(additionalInfo)
	t := v.Type()

	for i := range v.NumField() {
		field := v.Field(i)
		fieldName := t.Field(i).Name
		if !field.CanSet() {
			continue
		}

		additionalField := d.FieldByName(fieldName)
		if !additionalField.IsValid() {
			return fmt.Errorf("invalid field: %s", fieldName)
		}

		if field.Kind() == reflect.Bool {
			field.Set(additionalField)
			continue
		}

		if field.Kind() == reflect.Slice {
			if field.Len() > 0 {
				continue // Don't overwrite non-empty slices
			}
			if !additionalField.IsNil() {
				field.Set(additionalField)
			}
			continue
		}

		if reflect.DeepEqual(field.Interface(), reflect.Zero(field.Type()).Interface()) {
			field.Set(additionalField)
		}
	}

	return nil
}

// AssetInfo fetches the image information from Immich
func (a *Asset) AssetInfo(requestID, deviceID string) error {
	var immichAsset Asset

	u, err := url.Parse(a.requestConfig.ImmichURL)
	if err != nil {
		return err
	}

	apiURL := url.URL{
		Scheme: u.Scheme,
		Host:   u.Host,
		Path:   path.Join("api", "assets", a.ID),
	}

	immichAPICall := withImmichAPICache(a.immichAPICall, requestID, deviceID, a.requestConfig, immichAsset)
	body, _, _, err := immichAPICall(a.ctx, http.MethodGet, apiURL.String(), nil)
	if err != nil {
		_, _, err = immichAPIFail(immichAsset, err, body, apiURL.String())
		return fmt.Errorf("fetching asset info, err=%w", err)
	}

	err = json.Unmarshal(body, &immichAsset)
	if err != nil {
		_, _, err = immichAPIFail(immichAsset, err, body, apiURL.String())
		return fmt.Errorf("unmarshal asset info, err=%w", err)
	}

	return a.mergeAssetInfo(immichAsset)
}

// ImagePreview fetches the raw image data from Immich
func (a *Asset) ImagePreview() ([]byte, string, error) {
	var bytes []byte

	u, err := url.Parse(a.requestConfig.ImmichURL)
	if err != nil {
		log.Error(err)
		return bytes, "", err
	}

	assetSize := AssetSizeThumbnail
	if a.requestConfig.UseOriginalImage && slices.Contains(kiosk.SupportedImageMimeTypes, a.OriginalMimeType) {
		assetSize = AssetSizeOriginal
	}

	apiURL := url.URL{
		Scheme:   u.Scheme,
		Host:     u.Host,
		Path:     path.Join("api", "assets", a.ID, assetSize),
		RawQuery: "size=preview",
	}

	if !a.requestConfig.UseOriginalImage {
		apiURL.RawQuery += "&edited=true"
	}

	b, s, _, e := a.immichAPICall(a.ctx, http.MethodGet, apiURL.String(), nil)

	return b, s, e
}

// FacesCenterPoint calculates the center point of all detected faces in an image as percentages.
// It analyzes both assigned (People) and unassigned faces, finding the bounding box that encompasses
// all faces and returning its center as x,y percentages relative to the image dimensions.
// Results are clamped to the range 0-100.
// Returns (0,0) if no faces are detected or if image dimensions are invalid.
// bool is false when no faces are detected or the image dimensions are invalid,
// so a valid 0% can be told apart from missing data.
func (a *Asset) FacesCenterPoint() (float64, float64, bool) {
	if len(a.People) == 0 && len(a.UnassignedFaces) == 0 {
		return 0, 0, false
	}

	var minX, minY, maxX, maxY int
	var imageWidth, imageHeight int
	initialized := false

	for _, person := range a.People {
		for _, face := range person.Faces {
			if face.BoundingBoxX1 == 0 && face.BoundingBoxY1 == 0 &&
				face.BoundingBoxX2 == 0 && face.BoundingBoxY2 == 0 {
				continue
			}

			if !initialized {
				minX, minY = face.BoundingBoxX1, face.BoundingBoxY1
				maxX, maxY = face.BoundingBoxX2, face.BoundingBoxY2
				imageWidth, imageHeight = face.ImageWidth, face.ImageHeight
				initialized = true
				continue
			}

			minX = min(minX, face.BoundingBoxX1)
			minY = min(minY, face.BoundingBoxY1)
			maxX = max(maxX, face.BoundingBoxX2)
			maxY = max(maxY, face.BoundingBoxY2)
		}
	}

	for _, face := range a.UnassignedFaces {
		if face.BoundingBoxX1 == 0 && face.BoundingBoxY1 == 0 &&
			face.BoundingBoxX2 == 0 && face.BoundingBoxY2 == 0 {
			continue
		}

		if !initialized {
			minX, minY = face.BoundingBoxX1, face.BoundingBoxY1
			maxX, maxY = face.BoundingBoxX2, face.BoundingBoxY2
			imageWidth, imageHeight = face.ImageWidth, face.ImageHeight
			initialized = true
			continue
		}

		minX = min(minX, face.BoundingBoxX1)
		minY = min(minY, face.BoundingBoxY1)
		maxX = max(maxX, face.BoundingBoxX2)
		maxY = max(maxY, face.BoundingBoxY2)
	}

	if !initialized || imageWidth == 0 || imageHeight == 0 {
		return 0, 0, false
	}

	centerX := float64(minX+maxX) / 2
	centerY := float64(minY+maxY) / 2

	percentX := centerX / float64(imageWidth) * 100
	percentY := centerY / float64(imageHeight) * 100

	return max(0, min(100, percentX)), max(0, min(100, percentY)), true
}

// FacesCenterPointPX calculates the center point of all detected faces in an image in pixels.
// It analyzes both assigned (People) and unassigned faces, finding the bounding box that encompasses
// all faces and returning its center as x,y pixel coordinates.
// Returns (0,0) if no faces are detected or if all bounding boxes are empty.
func (a *Asset) FacesCenterPointPX() (float64, float64) {
	if len(a.People) == 0 && len(a.UnassignedFaces) == 0 {
		return 0, 0
	}

	var minX, minY, maxX, maxY int
	initialized := false

	for _, person := range a.People {
		for _, face := range person.Faces {
			if face.BoundingBoxX1 == 0 && face.BoundingBoxY1 == 0 &&
				face.BoundingBoxX2 == 0 && face.BoundingBoxY2 == 0 {
				continue
			}

			if !initialized {
				minX, minY = face.BoundingBoxX1, face.BoundingBoxY1
				maxX, maxY = face.BoundingBoxX2, face.BoundingBoxY2
				initialized = true
				continue
			}

			minX = min(minX, face.BoundingBoxX1)
			minY = min(minY, face.BoundingBoxY1)
			maxX = max(maxX, face.BoundingBoxX2)
			maxY = max(maxY, face.BoundingBoxY2)
		}
	}

	for _, face := range a.UnassignedFaces {
		if face.BoundingBoxX1 == 0 && face.BoundingBoxY1 == 0 &&
			face.BoundingBoxX2 == 0 && face.BoundingBoxY2 == 0 {
			continue
		}

		if !initialized {
			minX, minY = face.BoundingBoxX1, face.BoundingBoxY1
			maxX, maxY = face.BoundingBoxX2, face.BoundingBoxY2
			initialized = true
			continue
		}

		minX = min(minX, face.BoundingBoxX1)
		minY = min(minY, face.BoundingBoxY1)
		maxX = max(maxX, face.BoundingBoxX2)
		maxY = max(maxY, face.BoundingBoxY2)
	}

	if !initialized {
		return 0, 0
	}

	centerX := float64(minX+maxX) / 2
	centerY := float64(minY+maxY) / 2

	return centerX, centerY
}

// containsTag checks if an asset has a specific tag (case-insensitive).
// It iterates through the asset's tags and compares the given tagValue
// with each tag's value, ignoring case.
//
// Parameters:
//   - tagValue: The name of the tag to search for (case-insensitive)
//
// Returns:
//   - bool: true if the tag is found, false otherwise
func (a *Asset) containsTag(tagValue string) bool {
	for _, tag := range a.Tags {
		if strings.EqualFold(tag.Value, tagValue) {
			return true
		}
	}
	return false
}

// isValidAsset checks if an asset meets all the required criteria for processing.
// It performs a series of validation checks including basic properties, date filters,
// album membership, people detection, and tag validation.
//
// Parameters:
//   - requestID: Unique identifier for the request
//   - deviceID: ID of the device making the request
//   - allowedTypes: Slice of allowed asset types
//   - wantedRatio: Desired image orientation ratio
//
// Returns:
//   - bool: true if asset meets all criteria, false otherwise
func (a *Asset) isValidAsset(requestID, deviceID string, allowedTypes []AssetType, wantedRatio ImageOrientation) bool {
	return a.hasValidBasicProperties(allowedTypes, wantedRatio) &&
		a.hasValidFilterDate() &&
		a.hasValidPartners() &&
		a.hasValidFilterExcludeFaces(requestID, deviceID) &&
		a.hasValidAlbums(requestID, deviceID) &&
		a.hasValidPeople(requestID, deviceID) &&
		a.hasValidTags(requestID, deviceID) &&
		a.isStackPrimary()
}

// isStackPrimary reports whether the asset is unstacked or its stack's primary.
// Needs AssetInfo, as search results don't include stacks.
func (a *Asset) isStackPrimary() bool {
	return a.Stack == nil || a.Stack.PrimaryAssetID == a.ID
}

// hasValidBasicProperties checks basic asset properties including type,
// trash status, archive status, aspect ratio and blacklist status.
//
// Parameters:
//   - allowedTypes: Slice of allowed asset types to check against
//   - wantedRatio: Desired image orientation ratio
//
// Returns:
//   - bool: true if basic properties are valid, false otherwise
func (a *Asset) hasValidBasicProperties(allowedTypes []AssetType, wantedRatio ImageOrientation) bool {
	if a.Visibility == Hidden || a.Visibility == Locked {
		return false
	}
	if !slices.Contains(allowedTypes, a.Type) {
		return false
	}
	if !a.requestConfig.ShowAnimatedGifs && a.isAnimatedGif() {
		return false
	}
	if a.Type == VideoType && !a.durationCheck() {
		return false
	}
	if a.IsTrashed {
		return false
	}
	if a.IsArchived && !a.requestConfig.ShowArchived {
		return false
	}
	if !a.ratioCheck(wantedRatio) {
		return false
	}
	if slices.Contains(a.requestConfig.Blacklist, a.ID) {
		return false
	}
	return true
}

// isAnimatedGif checks if the asset is an animated GIF.
// Has been substantially simplified from the original implementation but to Immich V3.
//
// Returns:
//   - bool: true if the asset is an animated GIF, false otherwise
func (a *Asset) isAnimatedGif() bool {
	if a.OriginalMimeType != kiosk.MimeTypeGif || a.Duration <= 0 {
		return false
	}
	return true
}

// hasValidFilterDate validates if the asset's date matches the configured date filter criteria.
// Assets from DateRange buckets bypass the date filter check.
//
// Returns:
//   - bool: true if date is valid or no filter set, false if outside filter range
func (a *Asset) hasValidFilterDate() bool {
	if a.requestConfig.FilterDate == "" || a.Bucket == kiosk.SourceDateRange {
		return true
	}

	dateStart, dateEnd, err := determineDateRange(a.requestConfig.FilterDate)
	if err != nil {
		log.Error("malformed filter", "err", err)
		return true // Continue processing if date filter is malformed
	}

	return utils.IsTimeBetween(a.LocalDateTime.Local(), dateStart, dateEnd)
}

// hasValidFilterExcludeFaces validates if the asset has no faces assigned.
//
// Returns:
//   - bool: true if no faces are assigned or no filter set, false otherwise
func (a *Asset) hasValidFilterExcludeFaces(requestID, deviceID string) bool {
	if !a.requestConfig.FilterExcludeFaces {
		return true
	}

	if len(a.People) == 0 {
		a.AddFaces(requestID, deviceID)
	}

	return len(a.People) == 0 && len(a.UnassignedFaces) == 0
}

// hasValidAlbums checks if the asset belongs to any excluded albums.
// If album data is missing, it fetches it first.
//
// Parameters:
//   - requestID: Unique identifier for the request
//   - deviceID: ID of the device making the request
//
// Returns:
//   - bool: true if asset is not in any excluded albums, false otherwise
func (a *Asset) hasValidAlbums(requestID, deviceID string) bool {
	if len(a.AppearsIn) == 0 {
		a.AlbumsThatContainAsset(requestID, deviceID)
	}

	return !slices.ContainsFunc(a.AppearsIn, func(album Album) bool {
		return slices.Contains(a.requestConfig.ExcludedAlbums, album.ID)
	})
}

// hasValidPeople checks if the asset contains any excluded people.
// If people data is missing and exclusions are configured, it fetches face data first.
//
// Parameters:
//   - requestID: Unique identifier for the request
//   - deviceID: ID of the device making the request
//
// Returns:
//   - bool: true if asset contains no excluded people, false otherwise
func (a *Asset) hasValidPeople(requestID, deviceID string) bool {
	if len(a.requestConfig.ExcludedPeople) > 0 && len(a.People) == 0 {
		a.AddFaces(requestID, deviceID)
	}

	return !slices.ContainsFunc(a.People, func(person Person) bool {
		return slices.Contains(a.requestConfig.ExcludedPeople, person.ID)
	})
}

func (a *Asset) hasValidPartners() bool {
	return !slices.Contains(a.requestConfig.ExcludedPartners, a.OwnerID)
}

// matchesTagPattern checks if a tag matches a given pattern using glob-style matching.
//
// Pattern syntax:
//   - "parent" matches exactly "parent" (case-insensitive)
//   - "parent/*" matches direct children only (e.g., "parent/child" but not "parent/child/grandchild")
//   - "parent/**" matches all descendants at any depth (e.g., "parent/child", "parent/child/grandchild", etc.)
//
// Note: Wildcards match descendants only, not the parent tag itself.
// Both tag and pattern are trimmed of leading/trailing slashes and compared case-insensitively.
//
// Examples:
//
//	matchesTagPattern("parent", "parent")                     // true
//	matchesTagPattern("parent/child", "parent")               // false
//	matchesTagPattern("parent/child", "parent/*")             // true
//	matchesTagPattern("parent/child/grandchild", "parent/*")  // false
//	matchesTagPattern("parent/child/grandchild", "parent/**") // true
//	matchesTagPattern("parent", "parent/**")                  // false
func matchesTagPattern(value, pattern string) bool {
	pattern = strings.Trim(strings.ToLower(pattern), "/")
	value = strings.Trim(strings.ToLower(value), "/")

	// Recursive wildcard: parent/** (descendants only, not parent itself)
	if base, ok := strings.CutSuffix(pattern, "/**"); ok {
		return strings.HasPrefix(value, base+"/")
	}

	// Single-level wildcard: parent/* (direct children only)
	if base, ok := strings.CutSuffix(pattern, "/*"); ok {
		// Check if value starts with base/ and has no additional slashes
		if !strings.HasPrefix(value, base+"/") {
			return false
		}
		remainder := strings.TrimPrefix(value, base+"/")
		return !strings.Contains(remainder, "/")
	}

	// Exact match
	return value == pattern
}

// hasValidTags checks if the asset has any tags that would exclude it from processing.
// It first fetches additional asset metadata via AssetInfo if needed. After getting
// the metadata, it restores the asset's orientation ratio since AssetInfo can override
// those values. Finally it checks if the asset has the special "skip" tag that
// indicates it should be excluded.
//
// Parameters:
//   - requestID: Unique identifier for the request, used for logging and caching
//   - deviceID: ID of the device making the request, used for caching
//
// Returns:
//   - bool: true if asset has no excluding tags (like "skip"), false if it should be excluded
func (a *Asset) hasValidTags(requestID, deviceID string) bool {
	if err := a.AssetInfo(requestID, deviceID); err != nil {
		log.Error("Failed to get additional asset data", "error", err)
	}

	// AssetInfo overrides IsPortrait and IsLandscape so lets add them back
	a.AddRatio()

	if a.containsTag(kiosk.TagSkip) {
		return false
	}

	return !slices.ContainsFunc(a.Tags, func(assetTag Tag) bool {
		return slices.ContainsFunc(a.requestConfig.ExcludedTags, func(excluded string) bool {
			return matchesTagPattern(assetTag.Value, excluded)
		})
	})
}

// PaginatedMetadataResponse
// Holds the response from a paginated (all pages combined) metadata request, including the assets and the URL of the request.
type PaginatedMetadataResponse struct {
	Assets    []Asset `json:"assets"`
	URL       string  `json:"url"`
	FromCache bool    `json:"-"`
}

// fetchPaginatedMetadata fetches metadata for a paginated request, combining fetched pages into a single response.
// runs synchronously.
// It stops at MaxPages; FromCache reports whether the last fetched page came from cache.
// On an encoding, request, or decoding error, it returns the pages collected so far and the error.
func (a *Asset) fetchPaginatedMetadata(u *url.URL, requestBody SearchRandomBody, requestID string, deviceID string) (PaginatedMetadataResponse, error) {
	res := PaginatedMetadataResponse{}

	page := 1

	for {

		if page > MaxPages {
			log.Warn(requestID + " Reached maximum page count when fetching Metadata")
			break
		}

		var response SearchMetadataResponse

		// convert body to queries so url is unique and can be cached
		queries, _ := query.Values(requestBody)

		apiURL := url.URL{
			Scheme:   u.Scheme,
			Host:     u.Host,
			Path:     SearchMetadataEndpoint,
			RawQuery: queries.Encode(),
		}

		jsonBody, err := json.Marshal(requestBody)
		if err != nil {
			_, _, err = immichAPIFail(res.Assets, err, nil, apiURL.String())
			return res, err
		}

		immichAPICall := withImmichAPICache(a.immichAPICall, requestID, deviceID, a.requestConfig, response)
		apiBody, _, fromCache, err := immichAPICall(a.ctx, http.MethodPost, apiURL.String(), jsonBody)
		if err != nil {
			_, _, err = immichAPIFail(response, err, apiBody, apiURL.String())
			return res, err
		}

		err = json.Unmarshal(apiBody, &response)
		if err != nil {
			_, _, err = immichAPIFail(response, err, apiBody, apiURL.String())
			return res, err
		}

		res.Assets = append(res.Assets, response.Assets.Items...)
		res.FromCache = fromCache

		if response.Assets.NextCursor == "" {
			break
		}

		requestBody.Cursor = response.Assets.NextCursor

		page++
	}

	return res, nil
}

// paginatedCache attempts to retrieve a PaginatedMetadataResponse from the cache.
// It temporarily sets PaginationComplete to true on the request body to generate
// the correct cache key URL, then restores it to false before returning.
// Returns the cached response, the API URL string, and a boolean indicating a cache hit.
func paginatedCache(u *url.URL, requestBody *SearchRandomBody, deviceID, selectedUser string) (PaginatedMetadataResponse, string, bool) {
	requestBody.PaginationComplete = true

	queries, _ := query.Values(requestBody)

	apiURL := url.URL{
		Scheme:   u.Scheme,
		Host:     u.Host,
		Path:     SearchMetadataEndpoint,
		RawQuery: queries.Encode(),
	}

	cacheKey := cache.APICacheKey(apiURL.String(), deviceID, selectedUser)

	data, cacheHit := cache.Get(cacheKey)
	if cacheHit {
		bytesData, ok := data.([]byte)
		if !ok {
			log.Error("Cache data is not a byte slice", "cacheKey", cacheKey)
			return PaginatedMetadataResponse{}, apiURL.String(), false
		}
		var res PaginatedMetadataResponse
		if err := json.Unmarshal(bytesData, &res); err != nil {
			log.Error("Failed to unmarshal cache data", "error", err)
			return PaginatedMetadataResponse{}, apiURL.String(), false
		}
		if len(res.Assets) != 0 {
			return res, apiURL.String(), true
		}
	}

	requestBody.PaginationComplete = false

	return PaginatedMetadataResponse{}, apiURL.String(), false
}

// fetchPaginatedMetadataWithCache fetches paginated asset metadata, using
// the cache where possible. On a miss it fetches page one synchronously
// and returns immediately; if more pages remain it continues fetching
// them in the background and amends the cache once the full set is in,
// under the same key a synchronous fetch would have used.
func (a *Asset) fetchPaginatedMetadataWithCache(u *url.URL, requestBody SearchRandomBody, requestID string, deviceID string) (PaginatedMetadataResponse, error) {
	cacheData, apiURL, cacheHit := paginatedCache(u, &requestBody, deviceID, a.requestConfig.SelectedUser)
	if cacheHit {
		return cacheData, nil
	}

	firstPageAssets, nextCursor, err := a.fetchMetadataPage(a.ctx, u, requestBody, requestID, deviceID)
	if err != nil {
		return PaginatedMetadataResponse{}, err
	}

	res := PaginatedMetadataResponse{
		Assets: firstPageAssets,
		URL:    apiURL,
	}

	a.cachePaginatedMetadata(apiURL, deviceID, res)

	if nextCursor == "" {
		return res, nil
	}

	fetcher := New(a.ctx, a.requestConfig)

	requestBody.Cursor = nextCursor
	go fetcher.backfillPaginatedMetadata(u, requestBody, requestID, deviceID, apiURL)

	return res, nil
}

// backfillPaginatedMetadata continues fetching remaining pages after the
// caller has already received page one, then writes the merged result to
// the cache.
func (a *Asset) backfillPaginatedMetadata(u *url.URL, requestBody SearchRandomBody, requestID string, deviceID string, apiURL string) {
	defer log.Debug(requestID+" backfillPaginatedMetadata completed", "album(s)", requestBody.Filter.AlbumIDs)

	page := 2

	assets := []Asset{}

	for {

		if page > MaxPages {
			log.Warn("reached maximum page count when backfilling Metadata")
			break
		}

		pageAssets, nextCursor, err := a.fetchMetadataPage(a.ctx, u, requestBody, requestID, deviceID)
		if err != nil {
			log.Warn("background pagination backfill: fetchMetadataPage", "page", page, "cursor", requestBody.Cursor, "album(s)", requestBody.Filter.AlbumIDs, "error", err)
			return
		}

		assets = append(assets, pageAssets...)

		if nextCursor == "" {
			break
		}

		requestBody.Cursor = nextCursor
		page++
	}

	a.cachePaginatedMetadata(apiURL, deviceID, PaginatedMetadataResponse{
		Assets: assets,
		URL:    apiURL,
	})
}

// fetchMetadataPage fetches a single page of metadata.
func (a *Asset) fetchMetadataPage(ctx context.Context, u *url.URL, requestBody SearchRandomBody, requestID string, deviceID string) ([]Asset, string, error) {
	var response SearchMetadataResponse

	// convert body to queries so url is unique and can be cached
	queries, _ := query.Values(requestBody)

	apiURL := url.URL{
		Scheme:   u.Scheme,
		Host:     u.Host,
		Path:     SearchMetadataEndpoint,
		RawQuery: queries.Encode(),
	}

	jsonBody, err := json.Marshal(requestBody)
	if err != nil {
		_, _, err = immichAPIFail([]Asset(nil), err, nil, apiURL.String())
		return nil, "", err
	}

	immichAPICall := withImmichAPICache(a.immichAPICall, requestID, deviceID, a.requestConfig, response)
	apiBody, _, _, err := immichAPICall(ctx, http.MethodPost, apiURL.String(), jsonBody)
	if err != nil {
		_, _, err = immichAPIFail(response, err, apiBody, apiURL.String())
		return nil, "", err
	}

	if err = json.Unmarshal(apiBody, &response); err != nil {
		_, _, err = immichAPIFail(response, err, apiBody, apiURL.String())
		return nil, "", err
	}

	return response.Assets.Items, response.Assets.NextCursor, nil
}

// cachePaginatedMetadata marshals and stores a PaginatedMetadataResponse
// under an already-computed cache key (see paginatedCache — apiURL here
// is expected to already have PaginationComplete=true baked in).
func (a *Asset) cachePaginatedMetadata(apiURL string, deviceID string, res PaginatedMetadataResponse) {
	paginationCacheMutex.Lock()
	defer paginationCacheMutex.Unlock()

	cacheKey := cache.APICacheKey(apiURL, deviceID, a.requestConfig.SelectedUser)

	err := appendToPaginatedCache(cacheKey, res, a.requestConfig.Duration, a.requestConfig.CacheDuration)
	if err != nil {

		jsonBytes, marshalErr := json.Marshal(res)
		if marshalErr != nil {
			log.Error("marshal assetsToCache", "error", err)
			return
		}

		cache.Set(cacheKey, jsonBytes, a.requestConfig.Duration, a.requestConfig.CacheDuration)
	}
}

func (a *Asset) updateAsset(deviceID string, requestBody UpdateAssetBody) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	var res Asset

	u, err := url.Parse(a.requestConfig.ImmichURL)
	if err != nil {
		_, _, err = immichAPIFail(res, err, nil, "")
		return err
	}

	apiURL := url.URL{
		Scheme: u.Scheme,
		Host:   u.Host,
		Path:   path.Join("api", "assets", a.ID),
	}

	jsonBody, marshalErr := json.Marshal(requestBody)
	if marshalErr != nil {
		return fmt.Errorf("marshaling request body: %w", marshalErr)
	}

	apiBody, _, _, err := a.immichAPICall(a.ctx, http.MethodPut, apiURL.String(), jsonBody)
	if err != nil {
		_, _, err = immichAPIFail(res, err, apiBody, apiURL.String())
		return err
	}

	err = json.Unmarshal(apiBody, &res)
	if err != nil {
		_, _, err = immichAPIFail(res, err, apiBody, apiURL.String())
		return err
	}

	// remove asset data from cache as we've changed its data
	cacheErr := a.RemoveAssetCache(deviceID)
	if cacheErr != nil {
		log.Error("error removing asset from cache", "assetID", a.ID, "error", cacheErr)
	}

	mergErr := a.mergeAssetInfo(res)
	if mergErr != nil {
		log.Error("error merging asset info", "assetID", a.ID, "error", mergErr)
	}

	return nil
}

func AlbumOrder(albumAssetsOrder string) AssetOrder {
	switch albumAssetsOrder {
	case config.AlbumOrderDescending, config.AlbumOrderDesc, config.AlbumOrderNewest:
		return Desc
	case config.AlbumOrderAscending, config.AlbumOrderAsc, config.AlbumOrderOldest:
		return Asc
	default:
		return Rand
	}
}

var paginationCacheMutex = &sync.Mutex{}

func removeAssetFromPaginatedCache(key string, assetID string, deviceDuration, cacheDuration int) error {
	paginationCacheMutex.Lock()
	defer paginationCacheMutex.Unlock()

	c := PaginatedMetadataResponse{}

	var data any
	var found bool

	if data, found = cache.Get(key); !found {
		return errors.New("cache item not found")
	}

	bytesData, ok := data.([]byte)
	if !ok {
		return errors.New("cache data is not a byte slice")
	}
	if err := json.Unmarshal(bytesData, &c); err != nil {
		return errors.New("unmarshal cache data")
	}

	for i, asset := range c.Assets {
		if asset.ID == assetID {
			c.Assets = slices.Delete(c.Assets, i, i+1)
			break
		}
	}

	jsonBytes, marshalErr := json.Marshal(c)
	if marshalErr != nil {
		return marshalErr
	}

	// replace with cache minus used asset
	cache.Set(key, jsonBytes, deviceDuration, cacheDuration)

	return nil
}

func appendToPaginatedCache(key string, dataToAdd PaginatedMetadataResponse, deviceDuration, cacheDuration int) error {
	c := PaginatedMetadataResponse{}

	var data any
	var found bool

	if data, found = cache.Get(key); !found {
		return errors.New("cache item not found")
	}

	bytesData, ok := data.([]byte)
	if !ok {
		return errors.New("cache data is not a byte slice")
	}
	if err := json.Unmarshal(bytesData, &c); err != nil {
		return errors.New("unmarshal cache data")
	}

	c.Assets = append(c.Assets, dataToAdd.Assets...)

	jsonBytes, marshalErr := json.Marshal(c)
	if marshalErr != nil {
		return marshalErr
	}

	// replace with cache minus used asset
	cache.Set(key, jsonBytes, deviceDuration, cacheDuration)

	return nil
}
