package handler

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
)

// dramaCanvasService 是精修画布、素材登记、产物版本与镜头编辑路由消费的窄接口。

func registerDramaCanvasRoutes(r *gin.RouterGroup, svc DramaCanvasHTTPPort) {
	r = r.Group("", step14PortGuard(svc))
	r.GET("/dramas/:id/canvas", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaCanvasRaw(userID, c.Param("id"))
	}))
	// 为投送到画布的短剧媒体登记素材记录（只建入口，不复制媒体）。
	r.POST("/dramas/:id/canvas-assets", dramaRoute(svc, 32<<10, func(c *gin.Context, userID string) (any, error) {
		var req json.RawMessage
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.DramaCanvasAssetsRaw(userID, c.Param("id"), req)
	}))
	// 产物版本：kind=cast|video|final，ownerId 为设定、剧情段或集 ID。
	r.GET("/dramas/:id/takes", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaTakesRaw(userID, c.Param("id"), c.Query("ownerId"), c.Query("kind"))
	}))
	r.PATCH("/dramas/:id/shots/:shotId", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		var req json.RawMessage
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		shot, err := svc.UpdateDramaShotRaw(userID, c.Param("id"), c.Param("shotId"), req)
		return gin.H{"shot": shot}, err
	}))
	r.POST("/dramas/:id/shots/:shotId/insert", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		var req json.RawMessage
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		shot, err := svc.InsertDramaShotRaw(userID, c.Param("id"), c.Param("shotId"), req)
		return gin.H{"shot": shot}, err
	}))
	// 导出剪映草稿：表单字段 draftRoot 是用户本机的剪映草稿目录，captions=1 时附带台词字幕轨。
	// 用表单 POST 而不是 GET，避免本机路径进入访问日志与浏览器历史。
}
