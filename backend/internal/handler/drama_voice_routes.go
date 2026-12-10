package handler

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
)

// dramaVoiceService 是声音绑定、影响面与重生成路由消费的窄接口。

func registerDramaVoiceRoutes(r *gin.RouterGroup, svc DramaVoiceHTTPPort) {
	r = r.Group("", step14PortGuard(svc))
	r.PUT("/dramas/:id/cast/:castId/voice", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		var req json.RawMessage
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.SetDramaCastVoiceRaw(userID, c.Param("id"), c.Param("castId"), req, false)
	}))
	r.DELETE("/dramas/:id/cast/:castId/voice", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		req, err := json.Marshal(struct {
			RestyleSegments bool `json:"restyleSegments"`
		}{c.Query("restyleSegments") == "true"})
		if err != nil {
			return nil, err
		}
		return svc.SetDramaCastVoiceRaw(userID, c.Param("id"), c.Param("castId"), req, true)
	}))
	r.GET("/dramas/:id/cast/:castId/impact", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaCastImpactRaw(userID, c.Param("id"), c.Param("castId"))
	}))
	r.POST("/dramas/:id/cast/:castId/regenerate", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req struct {
			RestyleSegments bool `json:"restyleSegments"`
		}
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.RegenerateDramaCastRaw(userID, c.Param("id"), c.Param("castId"), req.RestyleSegments)
	}))
}
