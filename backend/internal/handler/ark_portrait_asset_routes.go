package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/ark"
)

func registerArkPortraitAssetRoutes(r *gin.RouterGroup, ports ArkPorts, runtime RuntimePolicyReader) {
	r.POST("/ark-portraits/groups/:id/assets", arkPortGuard(ports.Assets), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceArkPortraitRate(c, runtime, "ark-portrait-asset:"+user.ID) {
			return
		}
		var req ark.ArkAssetUploadInput
		if !bindArkJSON(c, &req) {
			return
		}
		asset, err := ports.Assets.CreateArkPortraitAsset(c.Request.Context(), user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"asset": asset})
	})
	r.POST("/ark-portraits/assets/:id/refresh", arkPortGuard(ports.Assets), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceArkPortraitRate(c, runtime, "ark-portrait-refresh:"+user.ID) {
			return
		}
		asset, err := ports.Assets.RefreshArkPortraitAsset(c.Request.Context(), user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"asset": asset})
	})
	r.DELETE("/ark-portraits/assets/:id", arkPortGuard(ports.Assets), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if err := ports.Assets.DeleteArkPortraitAsset(c.Request.Context(), user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": c.Param("id")})
	})
	r.POST("/ark-portraits/assets/:id/library", arkPortGuard(ports.Assets), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		assetID, err := ports.Assets.AddArkPortraitAssetToLibrary(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"assetId": assetID})
	})
	r.GET("/ark-portraits/assets/:id/file", arkPortGuard(ports.Assets), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		delivery, err := ports.Assets.PrepareArkPortraitAssetDelivery(user, c.Param("id"), resourceAccessOptions(c), c.GetHeader("Range"))
		if err != nil {
			failService(c, err)
			return
		}
		serveResourceDelivery(c, delivery, "private, no-cache", "")
	})
	registerAdminArkPortraitRoutes(r, ports, runtime)
}
