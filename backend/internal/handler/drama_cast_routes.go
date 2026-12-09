package handler

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
)

// dramaCastService 是设定、参考图与造型路由消费的窄接口。

func registerDramaCastRoutes(r *gin.RouterGroup, svc DramaCastHTTPPort) {
	r = r.Group("", step14PortGuard(svc))
	r.DELETE("/dramas/:id/shots/:shotId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return gin.H{"deleted": true}, svc.DeleteDramaShot(userID, c.Param("id"), c.Param("shotId"))
	}))
	r.GET("/dramas/:id/cast", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		casts, err := svc.DramaCastsRaw(userID, c.Param("id"))
		return gin.H{"cast": casts}, err
	}))
	r.PATCH("/dramas/:id/cast/:castId", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		var req json.RawMessage
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		cast, err := svc.UpdateDramaCastRaw(userID, c.Param("id"), c.Param("castId"), req)
		return gin.H{"cast": cast}, err
	}))
	r.PUT("/dramas/:id/cast/:castId/image", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		var req json.RawMessage
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.SetDramaCastImageRaw(userID, c.Param("id"), c.Param("castId"), req)
	}))
	r.POST("/dramas/:id/cast/:castId/looks", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req json.RawMessage
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.AddDramaCastLookRaw(userID, c.Param("id"), c.Param("castId"), req)
	}))
	r.PATCH("/dramas/:id/looks/:lookId", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req json.RawMessage
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.UpdateDramaCastLookRaw(userID, c.Param("id"), c.Param("lookId"), req)
	}))
	r.DELETE("/dramas/:id/looks/:lookId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DeleteDramaCastLookRaw(userID, c.Param("id"), c.Param("lookId"), c.Query("restyleSegments") == "true")
	}))
}
