package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/ark"
	"yingce/backend/internal/kernel"
)

func registerArkPortraitGroupRoutes(r *gin.RouterGroup, ports ArkPorts, runtime RuntimePolicyReader) {
	r.POST("/ark-portraits/groups", arkPortGuard(ports.Groups), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceArkPortraitRate(c, runtime, "ark-portrait-group:"+user.ID) {
			return
		}
		var req struct {
			Kind        string `json:"kind"`
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if !bindArkJSON(c, &req) {
			return
		}
		if req.Kind != "virtual" {
			failService(c, kernel.BadAuthRequest("真人素材组需要通过 H5 认证创建，版权 IP 由管理员分配"))
			return
		}
		group, err := ports.Groups.CreateArkVirtualGroup(c.Request.Context(), user, ark.ArkGroupInput{Name: req.Name, Description: req.Description})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"group": group})
	})
	r.PATCH("/ark-portraits/groups/:id", arkPortGuard(ports.Groups), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req ark.ArkGroupInput
		if !bindArkJSON(c, &req) {
			return
		}
		group, err := ports.Groups.UpdateArkGroup(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"group": group})
	})
	r.DELETE("/ark-portraits/groups/:id", arkPortGuard(ports.Groups), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if err := ports.Groups.DeleteArkGroup(c.Request.Context(), user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": c.Param("id")})
	})
}
