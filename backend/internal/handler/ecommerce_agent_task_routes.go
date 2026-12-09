package handler

import (
	"github.com/gin-gonic/gin"
)

func registerEcommerceAgentTaskRoutes(r *gin.RouterGroup, svc EcommerceAgentTaskPort) {
	r = r.Group("")
	r.Use(step13PortGuard(svc))
	r.GET("/task/:taskId", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		view, err := svc.EcommerceAgentTaskRaw(user.ID, c.Param("taskId"))
		if err != nil {
			ecommerceAgentFailure(c, err)
			return
		}
		ok(c, view)
	})
	r.GET("/agent/projects/:projectId/task", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		view, err := svc.LatestEcommerceAgentProjectTaskRaw(user.ID, c.Param("projectId"))
		if err != nil {
			ecommerceAgentFailure(c, err)
			return
		}
		ok(c, view)
	})
	r.POST("/task/:taskId/cancel", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		view, err := svc.CancelEcommerceAgentRaw(user.ID, c.Param("taskId"))
		if err != nil {
			ecommerceAgentFailure(c, err)
			return
		}
		ok(c, view)
	})
}
