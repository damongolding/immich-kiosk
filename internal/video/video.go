package video

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"charm.land/log/v2"
	"github.com/damongolding/immich-kiosk/internal/cache"
	"github.com/damongolding/immich-kiosk/internal/common"
	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/immich"
	"github.com/damongolding/immich-kiosk/internal/kiosk"
	"github.com/damongolding/immich-kiosk/internal/utils"
)

var customTempVideoDir = filepath.Join(os.TempDir(), "immich-kiosk", "videos")

// Video represents a downloaded video file and its metadata
type Video struct {
	ID           string
	LastAccessed time.Time
	FileName     string
	FilePath     string
	ContentType  string
	ImmichAsset  immich.Asset
}

// Manager handles downloading and managing video files
type Manager struct {
	DownloadQueue []string

	Videos []Video
	maxAge time.Duration
	mu     sync.RWMutex
}

// New creates a new VideoManager instance
func New(ctx context.Context) (*Manager, error) {
	if err := initialise(); err != nil {
		return nil, err
	}

	v := &Manager{maxAge: time.Duration(kiosk.DefaultVideoCacheDuration) * time.Minute}
	go v.VideoCleanup(ctx)

	return v, nil
}

// initialise initializes the video temp directory
func initialise() error {
	// Create custom temp directory if it doesn't exist
	err := os.MkdirAll(customTempVideoDir, 0o755)
	if err != nil {
		log.Error("Error creating custom temp directory", "err", err)
		return err
	}

	log.Info("Created video tmp dir", "path", customTempVideoDir)

	return nil
}

// SetMaxAge sets how long a downloaded video is kept after it was last used.
func (v *Manager) SetMaxAge(maxAge time.Duration) {
	v.mu.Lock()
	defer v.mu.Unlock()

	v.maxAge = maxAge
}

// VideoCleanup runs periodic cleanup of old video files
func (v *Manager) VideoCleanup(ctx context.Context) {
	// Run cleanup every minute
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	// Add cleanup on function exit
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			v.cleanup()
		}
	}
}

// DeleteTmpDir removes the video temp directory and all its contents
func DeleteTmpDir() {
	log.Debug("Remove custom temp video directory")
	err := os.RemoveAll(customTempVideoDir)
	if err != nil {
		log.Error("Error removing custom temp directory", "err", err)
	}
}

// RemoveVideo deletes a video file and removes it from the manager
func (v *Manager) RemoveVideo(id string) {
	for i, video := range v.Videos {
		if video.ID == id {
			filePath := filepath.Join(customTempVideoDir, video.FileName)
			if _, err := os.Stat(filePath); err == nil {
				fileRemoveErr := os.Remove(filePath)
				if fileRemoveErr != nil {
					log.Error("deleting video", "video", filePath, "err", fileRemoveErr)
					continue
				}

				v.Videos = slices.Delete(v.Videos, i, i+1)

				log.Debug("deleted video", "video", filePath, "err", err)

			} else {
				log.Debug("video file not found", "video", filePath)
				v.Videos = slices.Delete(v.Videos, i, i+1)
			}

		}
	}
}

// cleanup removes videos that have exceeded their maximum age
func (v *Manager) cleanup() {
	v.mu.Lock()
	defer v.mu.Unlock()

	now := time.Now()

	for _, v0 := range slices.Backward(v.Videos) {
		if now.Sub(v0.LastAccessed) > v.maxAge {
			v.RemoveVideo(v0.ID)
		}
	}
}

// IsDownloaded checks if a video has already been downloaded
func (v *Manager) IsDownloaded(id string) bool {
	if _, err := v.GetVideo(id); err == nil {
		return true
	}

	return false
}

// IsDownloading checks if a video is currently being downloaded
func (v *Manager) IsDownloading(id string) bool {
	v.mu.RLock()
	defer v.mu.RUnlock()

	return slices.Contains(v.DownloadQueue, id)
}

// GetVideo retrieves a video by ID
func (v *Manager) GetVideo(id string) (Video, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	for i := range v.Videos {
		if v.Videos[i].ID == id {
			v.Videos[i].LastAccessed = time.Now()
			return v.Videos[i], nil
		}
	}

	return Video{}, errors.New("video not found")
}

// addVideoToViewCache adds a downloaded video to the cache
func addVideoToViewCache(requestConfig *config.Config, deviceID, requestURL string, immichAsset immich.Asset, imageData, imageBlurData string) {
	viewDataToAdd := common.ViewData{
		DeviceID: deviceID,
		Config:   *requestConfig,
		Assets: []common.ViewImageData{
			{
				ImmichAsset:   immichAsset,
				ImageData:     imageData,
				ImageBlurData: imageBlurData,
			},
		},
	}

	cache.AssetToCacheWithPosition(viewDataToAdd, requestConfig, deviceID, requestURL, cache.PREPEND)
}

// addVideo marks a video as downloaded
func (v *Manager) addVideo(video Video) {
	v.mu.Lock()
	defer v.mu.Unlock()

	v.Videos = append(v.Videos, video)
}

// removeFromQueue removes a video ID from the download queue
func (v *Manager) removeFromQueue(id string) {
	v.mu.Lock()
	defer v.mu.Unlock()

	for i, videoID := range v.DownloadQueue {
		if videoID == id {
			v.DownloadQueue = slices.Delete(v.DownloadQueue, i, i+1)
			break
		}
	}
}

// addToQueue adds a video ID to the download queue
func (v *Manager) addToQueue(id string) {
	v.mu.Lock()
	defer v.mu.Unlock()

	v.DownloadQueue = append(v.DownloadQueue, id)
}

// DownloadVideo downloads a video file and (if prefetching is enabled) adds it to the cache
func (v *Manager) DownloadVideo(immichAsset immich.Asset, requestConfig config.Config, deviceID string, requestURL string) {
	videoID := immichAsset.ID

	v.addToQueue(videoID)
	defer v.removeFromQueue(videoID)

	// Get the video data
	videoBytes, contentType, videoBytesErr := immichAsset.Video()
	if videoBytesErr != nil {
		log.Error("getting video", "err", videoBytesErr)
		return
	}

	ext := filepath.Ext(immichAsset.OriginalFileName)
	if strings.HasPrefix(contentType, "video/") {
		immichAsset.ServedMimeType = contentType
		mediaType, _, _ := strings.Cut(contentType, ";")
		parts := strings.Split(mediaType, "/")
		if len(parts) == 2 && parts[1] != "" {
			ext = "." + parts[1]
		}
	}

	filename := videoID + ext
	filePath := filepath.Join(customTempVideoDir, filename)

	// Create a file to save the video
	videoFile, videoFileErr := os.Create(filePath)
	if videoFileErr != nil {
		log.Error("Error creating video file", "err", videoFileErr)
		return
	}
	defer videoFile.Close()

	// Write the video data to the file
	_, videoFileErr = videoFile.Write(videoBytes)
	if videoFileErr != nil {
		log.Error("Error writing video file", "err", videoFileErr)
		return
	}

	video := Video{
		ID:           videoID,
		LastAccessed: time.Now(),
		FileName:     filename,
		FilePath:     filePath,
		ContentType:  contentType,
		ImmichAsset:  immichAsset,
	}
	log.Debug(kiosk.DebugID+" Downloaded video", "path", filePath)

	// Only generate and cache the preview and blurred image if prefetching is enabled
	if !requestConfig.Kiosk.PreFetch || requestURL == "" {
		v.addVideo(video)
		return
	}

	var imageData, imageBlurData string

	defer func() {
		addVideoToViewCache(&requestConfig, deviceID, requestURL, immichAsset, imageData, imageBlurData)
		video.LastAccessed = time.Now()
		v.addVideo(video)
	}()

	imgBytes, _, imgBytesErr := immichAsset.ImagePreview()
	if imgBytesErr != nil {
		log.Debug("Getting image preview for video", "id", videoID, "err", imgBytesErr)
		return
	}

	var width, height int
	if requestConfig.OptimizeImages {
		width, height = requestConfig.ClientData.Width, requestConfig.ClientData.Height
	}

	mimeType, sendAsIs := utils.CanSendWithoutDecoding(imgBytes, false, width, height)
	if sendAsIs {
		var imageDataErr error
		imageData, imageDataErr = utils.BytesToBase64(imgBytes, mimeType)
		if imageDataErr != nil {
			log.Error("Converting image to base64", "err", imageDataErr)
		}

		// Without a blurred image to make, there's no need to decode the image
		if !requestConfig.BackgroundBlur {
			return
		}
	}

	img, _, imgErr := utils.BytesToImage(imgBytes, false)
	if imgErr != nil {
		log.Error("Image BytesToImage", "err", imgErr)
		return
	}

	img, imgErr = utils.OptimizeImage(img, width, height)
	if imgErr != nil {
		log.Error("OptimizeImages", "err", imgErr)
		return
	}

	if !sendAsIs {
		var imageDataErr error
		imageData, imageDataErr = utils.ImageToBase64(img, kiosk.MimeTypeJpeg)
		if imageDataErr != nil {
			log.Error("Converting image to base64", "err", imageDataErr)
		}
	}

	if !requestConfig.BackgroundBlur {
		return
	}

	imgBlur, imgBlurErr := utils.BlurImage(img, requestConfig.BackgroundBlurAmount, false, 0, 0)
	if imgBlurErr != nil {
		log.Error("Getting blurred image preview", "err", imgBlurErr)
		return
	}

	imageBlurData, err := utils.ImageToBase64(imgBlur, kiosk.MimeTypeJpeg)
	if err != nil {
		log.Error("Converting blurred image to base64", "err", err)
	}
}
