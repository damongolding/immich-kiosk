package routes

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"

	"github.com/damongolding/immich-kiosk/internal/common"
	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/immich"
	"github.com/damongolding/immich-kiosk/internal/utils"
)

type descriptionEdit struct {
	ID          string  `json:"id"`
	User        string  `json:"user"`
	Device      string  `json:"device"`
	Original    *string `json:"original"`
	Description *string `json:"description"`
}

// EditAssetDescription uses only server configuration, never client config overrides.
func EditAssetDescription(baseConfig *config.Config, com *common.Common) echo.HandlerFunc {
	return func(c *echo.Context) error {
		requestConfig := *baseConfig
		if !requestConfig.MoreInfo.AllowEditDescription || requestConfig.Kiosk.DemoMode || requestConfig.UseOfflineMode {
			return c.NoContent(http.StatusForbidden)
		}
		request := c.Request()
		var editRequest descriptionEdit
		const maxDescriptionRequestBytes = 1 << 20
		body, err := io.ReadAll(io.LimitReader(request.Body, maxDescriptionRequestBytes+1))
		if err != nil || len(body) > maxDescriptionRequestBytes || json.Unmarshal(body, &editRequest) != nil ||
			editRequest.Description == nil || editRequest.Original == nil || uuid.Validate(editRequest.ID) != nil {
			return c.NoContent(http.StatusBadRequest)
		}
		calculatedSignature := utils.DescriptionSignature(com.Secret(), editRequest.ID, editRequest.User, editRequest.Device)
		if !utils.IsValidSignature(request.Header.Get("X-Kiosk-Edit"), calculatedSignature) {
			return c.NoContent(http.StatusForbidden)
		}

		// Read directly from Immich to avoid overwriting changes since display.
		requestConfig.SelectedUser = editRequest.User
		requestConfig.Kiosk.Cache = false
		immichAsset := immich.New(request.Context(), requestConfig)
		immichAsset.ID = editRequest.ID
		requestID := c.Response().Header().Get(echo.HeaderXRequestID)
		if infoErr := immichAsset.AssetInfo(requestID, editRequest.Device); infoErr != nil {
			return c.NoContent(http.StatusBadGateway)
		}
		if immichAsset.Type != immich.ImageType || immichAsset.OwnerID == "" || !immichAsset.UserOwnsAsset(requestID, editRequest.Device) {
			return c.NoContent(http.StatusForbidden)
		}
		currentDescription := strings.ReplaceAll(immichAsset.ExifInfo.Description, "\r\n", "\n")
		if currentDescription != *editRequest.Original && currentDescription != *editRequest.Description {
			return c.JSON(http.StatusConflict, currentDescription)
		}
		if currentDescription != *editRequest.Description {
			if updateErr := immichAsset.UpdateDescription(editRequest.Device, *editRequest.Description); updateErr != nil {
				return c.NoContent(http.StatusBadGateway)
			}
		}
		return c.JSON(http.StatusOK, immichAsset.ExifInfo.Description)
	}
}
