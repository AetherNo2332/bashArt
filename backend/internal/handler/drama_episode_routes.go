package handler

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
)

// dramaEpisodeService 是分集路由消费的窄接口。

func registerDramaEpisodeRoutes(r *gin.RouterGroup, svc DramaEpisodeHTTPPort) {
	r = r.Group("", step14PortGuard(svc))
	r.POST("/dramas/:id/episodes", dramaRoute(svc, 1<<20, func(c *gin.Context, userID string) (any, error) {
		var req json.RawMessage
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.AddDramaEpisodeRaw(userID, c.Param("id"), req)
	}))
	r.GET("/dramas/:id/episodes/:episodeId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaEpisodeDetailRaw(userID, c.Param("id"), c.Param("episodeId"))
	}))
	// confirm 是用户输入的确认文字；本集生成过视频时必须是“第 N 集”。
	r.DELETE("/dramas/:id/episodes/:episodeId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return gin.H{"deleted": true}, svc.DeleteDramaEpisode(userID, c.Param("id"), c.Param("episodeId"), c.Query("confirm"))
	}))
	r.PATCH("/dramas/:id/episodes/:episodeId", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req json.RawMessage
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		episode, err := svc.UpdateDramaEpisodeRaw(userID, c.Param("id"), c.Param("episodeId"), req)
		return gin.H{"episode": episode}, err
	}))
	r.POST("/dramas/:id/episodes/:episodeId/approve", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.ApproveDramaEpisodeRaw(userID, c.Param("id"), c.Param("episodeId"))
	}))
	r.POST("/dramas/:id/episodes/:episodeId/rescript", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.RescriptDramaEpisodeRaw(userID, c.Param("id"), c.Param("episodeId"))
	}))
}
