package routes

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/damongolding/immich-kiosk/internal/common"
	"github.com/damongolding/immich-kiosk/internal/config"
	"github.com/damongolding/immich-kiosk/internal/immich"
	"github.com/damongolding/immich-kiosk/internal/templates/partials"
	"github.com/damongolding/immich-kiosk/internal/utils"
)

func TestEditDescription(t *testing.T) {
	const id = "aad52d6f-6dca-49a4-9037-996b8d61fa21"
	const path = "/api/assets/" + id
	const original = "Old"
	for _, tc := range []struct {
		name, text string
		want       int
		patch      bool
	}{
		{"add", "A new caption", 200, true},
		{"url with path", "A new caption", 200, true},
		{"edit", "Eén <foto> & \"twee\"\n📷", 200, true},
		{"clear", "", 200, true},
		{"unchanged", original, 200, false},
		{"missing", "", 400, false},
		{"disabled", "test", 403, false},
		{"demo", "test", 403, false},
		{"offline", "test", 403, false},
		{"unavailable", "test", 502, false},
		{"wrong account", "test", 403, false},
		{"other owner", "test", 403, false},
		{"conflict", "test", 409, false},
		{"upstream denied", "test", 502, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := newRouteTest(t)
			if tc.name == "url with path" {
				rt.cfg.ImmichURL += "/api"
			}
			if rt.cfg.MoreInfo.AllowEditDescription {
				t.Fatal("editing must be opt-in")
			}
			rt.cfg.MoreInfo.AllowEditDescription = tc.name != "disabled"
			rt.cfg.Kiosk.DemoMode = tc.name == "demo"
			rt.cfg.UseOfflineMode = tc.name == "offline"
			rt.cfg.ImmichUsersAPIKeys = map[string]string{"alice": "alice-key"}
			before, owner := original, "owner"
			if tc.name == "add" {
				before = ""
			}
			if tc.name == "other owner" {
				owner = "someone-else"
			}
			photo := func(text string) string {
				data, _ := json.Marshal(map[string]any{
					"id": id, "type": "IMAGE", "ownerId": owner,
					"exifInfo": map[string]string{"description": text},
				})
				return string(data)
			}
			if tc.name == "unavailable" {
				rt.immich.Handle("GET "+path, respondJSON(http.StatusServiceUnavailable, `{}`))
			} else {
				rt.immich.Handle("GET "+path, respondJSON(200, photo(before)))
			}
			rt.immich.Handle("GET /api/users/me", respondJSON(200, `{"id":"owner"}`))
			status := http.StatusOK
			if tc.name == "upstream denied" {
				status = http.StatusForbidden
			}
			rt.immich.Handle("PATCH "+path, respondJSON(status, photo(tc.text)))
			if tc.name == "conflict" {
				before = "Stale"
			}
			edit := descriptionEdit{ID: id, User: "alice", Device: "tablet", Original: &before, Description: &tc.text}
			if tc.name == "missing" {
				edit.Description = nil
			}
			if tc.name == "wrong account" {
				edit.User = ""
			}
			data, _ := json.Marshal(edit)
			req := httptest.NewRequest(http.MethodPost, "/asset/description?more_info_allow_edit_description=true", bytes.NewReader(data))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Kiosk-Edit", utils.DescriptionSignature(rt.com.Secret(), id, "alice", "tablet"))
			rec := httptest.NewRecorder()
			err := EditAssetDescription(rt.cfg, rt.com)(echo.New().NewContext(req, rec))
			if err != nil || rec.Code != tc.want {
				t.Fatalf("status %d, want %d, handler error %v", rec.Code, tc.want, err)
			}
			calls := rt.immich.RequestsTo("PATCH", path)
			if !tc.patch && len(calls) != 0 {
				t.Fatal("unexpected write")
			}
			if tc.patch {
				want, _ := json.Marshal(map[string]string{"description": tc.text})
				if len(calls) != 1 || !bytes.Equal(calls[0].Body, want) || calls[0].Header.Get("X-Api-Key") != "alice-key" {
					t.Fatal("expected one description-only update using Alice's API key")
				}
			}
			if tc.want == 200 {
				var saved string
				if json.Unmarshal(rec.Body.Bytes(), &saved) != nil || saved != tc.text {
					t.Fatalf("wrong caption: %s", rec.Body.String())
				}
			}
		})
	}
}

func TestEditDescriptionMarkup(t *testing.T) {
	rt := newRouteTest(t)
	rt.immich.Handle("GET /api/users/me", respondJSON(200, `{"id":"owner"}`))
	rt.cfg.MoreInfo.Show = config.MoreInfoShowOptions{}
	rt.cfg.ShowImageDescription = true
	asset := immich.New(rt.com.Context(), *rt.cfg)
	asset.ID, asset.Type, asset.OwnerID = "aad52d6f-6dca-49a4-9037-996b8d61fa21", immich.ImageType, "owner"
	asset.ExifInfo.Description = `" <script>alert(1)</script>`
	view := common.ViewData{Config: *rt.cfg, DeviceID: "tablet", Assets: []common.ViewImageData{{ImmichAsset: asset}}}
	for _, enabled := range []bool{false, true} {
		view.MoreInfo.AllowEditDescription = enabled
		var b bytes.Buffer
		if err := partials.RenderMoreInfo(view, rt.com.Secret()).Render(rt.com.Context(), &b); err != nil {
			t.Fatal(err)
		}
		if err := partials.AssetMetadata(view, 0).Render(rt.com.Context(), &b); err != nil {
			t.Fatal(err)
		}
		s := b.String()
		if strings.Contains(s, "<script>alert") || strings.Contains(s, rt.cfg.ImmichAPIKey) || !strings.Contains(s, "&lt;script&gt;") {
			t.Fatal("unsafe or missing description")
		}
		token := utils.DescriptionSignature(rt.com.Secret(), asset.ID, "", "tablet")
		if strings.Contains(s, token) != enabled || strings.Contains(s, "description-open") != enabled {
			t.Fatal("unexpected description editor state")
		}
	}
}
