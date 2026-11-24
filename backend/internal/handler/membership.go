package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"yingce/backend/internal/service"
)

func RegisterMembershipRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/membership", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		status, err := svc.Membership(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, status)
	})
	for _, admin := range []bool{false, true} {
		path := "/membership/contents"
		if admin {
			path = "/admin/membership/contents"
		}
		r.GET(path, func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			rows, err := svc.MembershipContents(user, admin)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, gin.H{"contents": rows})
		})
	}
	r.GET("/membership/contents/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		row, err := svc.MembershipContent(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		// 正文按会员等级分发，不进任何共享缓存。
		c.Header("Cache-Control", "private, no-store")
		ok(c, row)
	})
	save := func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 250000)
		var request service.MembershipContentRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		row, err := svc.SaveMembershipContent(user, c.Param("id"), request)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, row)
	}
	r.POST("/admin/membership/contents", save)
	r.PUT("/admin/membership/contents/:id", save)
}
