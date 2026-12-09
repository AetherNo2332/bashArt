package handler

import (
	"context"
	"net/url"
	"reflect"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/ark"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

type ArkOverviewPort interface {
	ArkPortraitOverview(context.Context, *model.User) (*ark.ArkPortraitOverview, error)
}

type ArkGroupPort interface {
	CreateArkVirtualGroup(context.Context, *model.User, ark.ArkGroupInput) (*ark.ArkPortraitGroupView, error)
	UpdateArkGroup(*model.User, string, ark.ArkGroupInput) (*ark.ArkPortraitGroupView, error)
	DeleteArkGroup(context.Context, *model.User, string) error
}

type ArkAssetPort interface {
	CreateArkPortraitAsset(context.Context, *model.User, string, ark.ArkAssetUploadInput) (*ark.ArkPortraitAssetView, error)
	RefreshArkPortraitAsset(context.Context, *model.User, string) (*ark.ArkPortraitAssetView, error)
	DeleteArkPortraitAsset(context.Context, *model.User, string) error
	AddArkPortraitAssetToLibrary(*model.User, string) (string, error)
	PrepareArkPortraitAssetDelivery(*model.User, string, assets.AccessOptions, string) (*assets.ResourceDelivery, error)
}

type ArkSessionPort interface {
	CreateArkPortraitSession(context.Context, *model.User, string, string) (*ark.ArkPortraitSessionView, error)
	ArkPortraitSessionStatus(*model.User, string) (*ark.ArkPortraitSessionView, error)
	CheckArkPortraitSession(context.Context, *model.User, string) (*ark.ArkPortraitSessionView, error)
	CancelArkPortraitSession(*model.User, string) (*ark.ArkPortraitSessionView, error)
	HandleArkPortraitCallback(context.Context, string, url.Values) string
}

type ArkAdminGroupPort interface {
	AdminArkGroups(*model.User, ark.AdminArkGroupQuery) (*ark.AdminArkGroupPage, error)
	AdminArkGroup(*model.User, string) (*ark.ArkPortraitGroupView, error)
	AdminCreateArkGroup(context.Context, *model.User, ark.AdminArkGroupCreateRequest) (*ark.ArkPortraitGroupView, error)
	AdminCreateArkPortraitSession(context.Context, *model.User, string, string, string) (*ark.ArkPortraitSessionView, error)
	AdminUpdateArkGroup(*model.User, string, ark.AdminArkGroupUpdateRequest) (*ark.ArkPortraitGroupView, error)
	AdminDeleteArkGroup(context.Context, *model.User, string) error
	AdminCreateArkPortraitAsset(context.Context, *model.User, string, ark.ArkAssetUploadInput) (*ark.ArkPortraitAssetView, error)
	AdminDeleteArkPortraitAsset(context.Context, *model.User, string) error
}

type ArkReviewPort interface {
	AdminArkReviewQueue(*model.User, string, int, int) (*ark.AdminArkReviewPage, error)
	AdminApproveArkAssets(context.Context, *model.User, []string) (*ark.AdminArkReviewResult, error)
	AdminRejectArkAssets(*model.User, []string, string) (*ark.AdminArkReviewResult, error)
}

type ArkSettingsPort interface {
	AdminSetting(*model.User) (*ark.PublicSetting, error)
	UpdateSetting(*model.User, ark.SettingRequest) (*ark.PublicSetting, error)
}

type ArkPorts struct {
	Identity    CurrentUserReader
	Overview    ArkOverviewPort
	Groups      ArkGroupPort
	Assets      ArkAssetPort
	Sessions    ArkSessionPort
	AdminGroups ArkAdminGroupPort
	Review      ArkReviewPort
	Settings    ArkSettingsPort
}

func arkCurrentUser(c *gin.Context, identity CurrentUserReader) (*model.User, error) {
	if arkPortMissing(identity) {
		return nil, ark.ErrUnavailable
	}
	return currentUser(c, identity)
}

// Guard belongs to the consuming HTTP boundary, so a missing or typed-nil port
// returns 503 rather than reaching a method value or redirecting to an empty URL.
func arkPortGuard(port any) gin.HandlerFunc {
	return func(c *gin.Context) {
		if arkPortMissing(port) {
			failService(c, ark.ErrUnavailable)
			c.Abort()
			return
		}
		if ready, ok := port.(interface{ Ready() error }); ok {
			if err := ready.Ready(); err != nil {
				failService(c, err)
				c.Abort()
				return
			}
		}
		c.Next()
	}
}

func arkPortMissing(port any) bool {
	if port == nil {
		return true
	}
	value := reflect.ValueOf(port)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
