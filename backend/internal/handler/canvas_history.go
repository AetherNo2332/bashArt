package handler

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/kernel"
)

func RegisterCanvasHistoryRoutes(r *gin.RouterGroup, identity CurrentUserReader, history CanvasHistoryPort, runtime RuntimePolicyReader) {
	r.GET("/canvas-projects/:id/history", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		result, err := history.CanvasHistory(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Cache-Control", "private, no-store")
		ok(c, result)
	})

	r.GET("/canvas-projects/:id/history/:snapshotId", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		snapshot, err := history.CanvasHistorySnapshot(user.ID, c.Param("id"), c.Param("snapshotId"))
		if err != nil {
			failService(c, err)
			return
		}
		// The response shape is unchanged: project is still a full document JSON.
		// Its source moves to the assembled+replayed projection; the compatibility
		// payload copy is used only when that projection is unavailable.
		project := json.RawMessage(snapshot.PayloadJSON)
		if snapshot.ProjectJSON != "" {
			project = json.RawMessage(snapshot.ProjectJSON)
		}
		c.Header("Cache-Control", "private, no-store")
		ok(c, gin.H{"snapshot": snapshot, "project": project})
	})

	r.POST("/canvas-projects/:id/history/:snapshotId/restore", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, runtime)
		if !available || !enforceRateLimit(c, "canvas-history-restore:"+user.ID, policy.Request.CanvasWritePerMinute, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
		var req struct {
			Revision *int64 `json:"revision"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, kernel.BadAuthRequest("历史恢复请求格式错误"))
			return
		}
		if _, err := history.RestoreCanvasHistory(user.ID, c.Param("id"), c.Param("snapshotId"), req.Revision); err != nil {
			failService(c, err)
			return
		}
		project, err := history.UserCanvasProject(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Cache-Control", "private, no-store")
		okCanvasProject(c, project)
	})
}
