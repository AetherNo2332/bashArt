package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

// dramaLifecycleService 是启动/暂停、队列与放行路由消费的窄接口。
type dramaLifecycleService interface {
	dramaAuth
	SetDramaRunning(userID string, projectID string, running bool) (service.DramaSummary, error)
	RetryFailedDrama(userID, projectID string) (map[string]any, error)
	DramaJobs(userID string, projectID string, limit int) ([]service.DramaJobView, error)
	ReleaseDramaMedia(userID string, projectID string, req service.ReleaseDramaMediaRequest) (service.DramaSummary, error)
	DramaJobDetail(userID string, projectID string, jobID string) (service.DramaJobDetail, error)
	RegenerateDramaCasts(userID, projectID string, req service.RegenerateDramaCastsRequest) (map[string]any, error)
}

func registerDramaLifecycleRoutes(r *gin.RouterGroup, svc dramaLifecycleService) {
	r.POST("/dramas/:id/start", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.SetDramaRunning(userID, c.Param("id"), true)
	}))
	r.POST("/dramas/:id/pause", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.SetDramaRunning(userID, c.Param("id"), false)
	}))
	r.POST("/dramas/:id/retry-failed", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.RetryFailedDrama(userID, c.Param("id"))
	}))
	r.GET("/dramas/:id/jobs", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		limit, err := parsePositiveQueryInt(c.Query("limit"), 60)
		if err != nil {
			return nil, service.BadAuthRequest("数量无效")
		}
		jobs, err := svc.DramaJobs(userID, c.Param("id"), limit)
		return gin.H{"jobs": jobs}, err
	}))
	r.POST("/dramas/:id/media/release", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.ReleaseDramaMediaRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.ReleaseDramaMedia(userID, c.Param("id"), req)
	}))
	r.GET("/dramas/:id/jobs/:jobId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaJobDetail(userID, c.Param("id"), c.Param("jobId"))
	}))
	r.POST("/dramas/:id/cast/regenerate-all", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.RegenerateDramaCastsRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.RegenerateDramaCasts(userID, c.Param("id"), req)
	}))
}
