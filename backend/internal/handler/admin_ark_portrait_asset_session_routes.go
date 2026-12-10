package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/ark"
)

func registerAdminArkPortraitAssetSessionRoutes(r *gin.RouterGroup, ports ArkPorts, runtime RuntimePolicyReader) {
	r.POST("/admin/ark-portraits/groups/:id/assets", arkPortGuard(ports.AdminGroups), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceArkPortraitRate(c, runtime, "ark-portrait-admin-asset:"+user.ID) {
			return
		}
		var req ark.ArkAssetUploadInput
		if !bindArkJSON(c, &req) {
			return
		}
		asset, err := ports.AdminGroups.AdminCreateArkPortraitAsset(c.Request.Context(), user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"asset": asset})
	})
	r.DELETE("/admin/ark-portraits/assets/:id", arkPortGuard(ports.AdminGroups), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if err := ports.AdminGroups.AdminDeleteArkPortraitAsset(c.Request.Context(), user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": c.Param("id")})
	})
	r.POST("/admin/ark-portraits/sessions", arkPortGuard(ports.AdminGroups), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceArkPortraitRate(c, runtime, "ark-portrait-session:"+user.ID) {
			return
		}
		var req struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Lang        string `json:"lang"`
		}
		if !bindArkJSON(c, &req) {
			return
		}
		session, err := ports.AdminGroups.AdminCreateArkPortraitSession(c.Request.Context(), user, req.Name, req.Description, req.Lang)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"session": session})
	})
}
