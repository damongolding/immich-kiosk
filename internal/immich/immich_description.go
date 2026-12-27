package immich

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
)

// UpdateDescription deliberately sends only description. An empty string clears
// it. UpdateAssetBody would omit it and include unrelated favourite/archive flags.
func (a *Asset) UpdateDescription(deviceID, description string) error {
	u, err := url.Parse(a.requestConfig.ImmichURL)
	if err != nil {
		return err
	}
	endpoint := url.URL{
		Scheme: u.Scheme,
		Host:   u.Host,
		Path:   path.Join("api", "assets", a.ID),
	}
	body, err := json.Marshal(map[string]string{"description": description})
	if err != nil {
		return err
	}
	data, _, _, err := a.immichAPICall(a.ctx, http.MethodPatch, endpoint.String(), body)
	if err != nil {
		return err
	}
	if cacheErr := a.RemoveAssetCache(deviceID); cacheErr != nil {
		return cacheErr
	}
	var saved struct {
		ID   string `json:"id"`
		Exif *struct {
			Description *string `json:"description"`
		} `json:"exifInfo"`
	}
	if unmarshalErr := json.Unmarshal(data, &saved); unmarshalErr != nil {
		return unmarshalErr
	}
	if saved.ID != a.ID || saved.Exif == nil {
		return errors.New("unexpected description response")
	}
	// Immich may return null for a cleared description.
	if saved.Exif.Description == nil && description != "" {
		return errors.New("missing saved description")
	}
	a.ExifInfo.Description = ""
	if saved.Exif.Description != nil {
		a.ExifInfo.Description = *saved.Exif.Description
	}
	return nil
}
