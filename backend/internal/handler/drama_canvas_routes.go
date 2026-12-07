package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// dramaCanvasService 是精修画布、素材登记、产物版本与镜头编辑路由消费的窄接口。
type dramaCanvasService interface {
	dramaAuth
	DramaCanvas(userID, projectID string) (map[string]any, error)
	DramaCanvasAssets(userID, projectID string, req service.DramaCanvasAssetsRequest) (map[string]any, error)
	DramaTakes(userID, projectID, ownerID, kind string) (map[string]any, error)
	UpdateDramaShot(userID, projectID, shotID string, req service.UpdateDramaShotRequest) (model.DramaShot, error)
	InsertDramaShot(userID, projectID, shotID string, req service.InsertDramaShotRequest) (model.DramaShot, error)
}

func registerDramaCanvasRoutes(r *gin.RouterGroup, svc dramaCanvasService) {
	r.GET("/dramas/:id/canvas", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaCanvas(userID, c.Param("id"))
	}))
	// 为投送到画布的短剧媒体登记素材记录（只建入口，不复制媒体）。
	r.POST("/dramas/:id/canvas-assets", dramaRoute(svc, 32<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.DramaCanvasAssetsRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.DramaCanvasAssets(userID, c.Param("id"), req)
	}))
	// 产物版本：kind=cast|video|final，ownerId 为设定、剧情段或集 ID。
	r.GET("/dramas/:id/takes", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaTakes(userID, c.Param("id"), c.Query("ownerId"), c.Query("kind"))
	}))
	r.PATCH("/dramas/:id/shots/:shotId", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.UpdateDramaShotRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		shot, err := svc.UpdateDramaShot(userID, c.Param("id"), c.Param("shotId"), req)
		return gin.H{"shot": shot}, err
	}))
	r.POST("/dramas/:id/shots/:shotId/insert", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.InsertDramaShotRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		shot, err := svc.InsertDramaShot(userID, c.Param("id"), c.Param("shotId"), req)
		return gin.H{"shot": shot}, err
	}))
	// 导出剪映草稿：表单字段 draftRoot 是用户本机的剪映草稿目录，captions=1 时附带台词字幕轨。
	// 用表单 POST 而不是 GET，避免本机路径进入访问日志与浏览器历史。
}
