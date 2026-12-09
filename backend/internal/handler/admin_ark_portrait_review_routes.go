package handler

import (
	"github.com/gin-gonic/gin"
)

func registerAdminArkPortraitReviewRoutes(r *gin.RouterGroup, ports ArkPorts, runtime RuntimePolicyReader) {
	r.GET("/admin/ark-portraits/reviews", arkPortGuard(ports.Review), func(c *gin.Context) {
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
		result, err := ports.Review.AdminArkReviewQueue(user, c.Query("status"), page, pageSize)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/admin/ark-portraits/reviews/approve", arkPortGuard(ports.Review), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceArkPortraitRate(c, runtime, "ark-portrait-review:"+user.ID) {
			return
		}
		var req struct {
			IDs []string `json:"ids"`
		}
		if !bindArkJSON(c, &req) {
			return
		}
		result, err := ports.Review.AdminApproveArkAssets(c.Request.Context(), user, req.IDs)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/admin/ark-portraits/reviews/reject", arkPortGuard(ports.Review), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req struct {
			IDs    []string `json:"ids"`
			Reason string   `json:"reason"`
		}
		if !bindArkJSON(c, &req) {
			return
		}
		result, err := ports.Review.AdminRejectArkAssets(user, req.IDs, req.Reason)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
}
