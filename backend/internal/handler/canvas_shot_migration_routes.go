package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"yingce/backend/internal/canvas"
	"yingce/backend/internal/kernel"
)

// 旧分镜行一次性切换为镜头 submap：预览只读，应用会检查在途任务、留历史前像并按 revision CAS 写入。
func RegisterCanvasShotMigrationRoutes(r *gin.RouterGroup, identity CurrentUserReader, shots CanvasShotMigrationPort, runtime RuntimePolicyReader) {
	r.GET("/canvas-projects/:id/shot-migration", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		preview, err := shots.PreviewCanvasShotMigration(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, preview)
	})
	r.POST("/canvas-projects/:id/shot-migration", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, runtime)
		if !available || !enforceRateLimit(c, "canvas-write:"+user.ID, policy.Request.CanvasWritePerMinute, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
		var req canvas.CanvasShotMigrationRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, kernel.BadAuthRequest("分镜迁移请求格式错误"))
			return
		}
		result, err := shots.MigrateCanvasShots(user.ID, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/canvas-projects/:id/shot-migration/rollback", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, runtime)
		if !available || !enforceRateLimit(c, "canvas-write:"+user.ID, policy.Request.CanvasWritePerMinute, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req canvas.CanvasShotMigrationRollbackRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, kernel.BadAuthRequest("分镜迁移回退请求格式错误"))
			return
		}
		result, err := shots.RollbackCanvasShots(user.ID, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
}
