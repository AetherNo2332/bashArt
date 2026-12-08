package handler

import (
	"net/http"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func registerTaskReadRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/tasks/:id", handleTaskDetailRoute(svc))
	r.GET("/tasks/:id/media/:outputId/key", handleTaskMediaKeyRoute(svc))
}

func handleTaskListRoute(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		pageSize, err := parsePositiveQueryInt(c.Query("pageSize"), 50)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if pageSize > 100 {
			pageSize = 100
		}
		if taskCenterQuery == nil {
			fail(c, http.StatusServiceUnavailable, errTaskCenterUnavailable)
			return
		}
		principal, err := taskCenterQuery.PrincipalForUser(user)
		if err != nil {
			failService(c, err)
			return
		}
		tasks, err := taskCenterQuery.ListSummaries(c.Request.Context(), principal, pageSize, c.Query("projectId"), c.Query("activeOnly") == "true")
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, tasks)
	}
}

func handleTaskDetailRoute(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if taskCenterQuery == nil {
			fail(c, http.StatusServiceUnavailable, errTaskCenterUnavailable)
			return
		}
		principal, err := taskCenterQuery.PrincipalForUser(user)
		if err != nil {
			failService(c, err)
			return
		}
		task, err := taskCenterQuery.Detail(c.Request.Context(), principal, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, task)
	}
}

func handleTaskMediaKeyRoute(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if !sameSiteResourceRequest(c.Request) {
			failService(c, service.Forbidden("禁止跨站读取资源"))
			return
		}
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		key, err := svc.BrowserTaskMediaKey(user.ID, c.Param("id"), c.Param("outputId"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"key": key})
	}
}
