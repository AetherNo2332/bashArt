package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/ark"
)

func registerAdminArkPortraitGroupRoutes(r *gin.RouterGroup, ports ArkPorts) {
	r.GET("/admin/ark-portraits/groups", arkPortGuard(ports.AdminGroups), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		page, pageSize, err := parsePaginationQuery(c, 20)
		if err != nil {
			failService(c, err)
			return
		}
		result, err := ports.AdminGroups.AdminArkGroups(user, ark.AdminArkGroupQuery{
			Kind: c.Query("kind"), Scope: c.Query("scope"), Expiry: c.Query("expiry"), Keyword: c.Query("keyword"), Page: page, PageSize: pageSize,
		})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/admin/ark-portraits/groups", arkPortGuard(ports.AdminGroups), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req ark.AdminArkGroupCreateRequest
		if !bindArkJSON(c, &req) {
			return
		}
		group, err := ports.AdminGroups.AdminCreateArkGroup(c.Request.Context(), user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"group": group})
	})
	r.GET("/admin/ark-portraits/groups/:id", arkPortGuard(ports.AdminGroups), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		group, err := ports.AdminGroups.AdminArkGroup(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"group": group})
	})
	r.PATCH("/admin/ark-portraits/groups/:id", arkPortGuard(ports.AdminGroups), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req ark.AdminArkGroupUpdateRequest
		if !bindArkJSON(c, &req) {
			return
		}
		group, err := ports.AdminGroups.AdminUpdateArkGroup(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"group": group})
	})
	r.DELETE("/admin/ark-portraits/groups/:id", arkPortGuard(ports.AdminGroups), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if err := ports.AdminGroups.AdminDeleteArkGroup(c.Request.Context(), user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": c.Param("id")})
	})
}
