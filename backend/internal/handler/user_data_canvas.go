package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/kernel"
)

func RegisterUserCanvasRoutes(r *gin.RouterGroup, identity CurrentUserReader, port UserCanvasPort, runtime RuntimePolicyReader) {
	registerUserCanvasReads(r, identity, port)
	registerUserCanvasEdits(r, identity, port, runtime)
	registerUserCanvasReferenceMigration(r, identity, port, runtime)
}

func registerUserCanvasReads(r *gin.RouterGroup, identity CurrentUserReader, port UserCanvasPort) {
	r.GET("/canvas-projects", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		if c.Query("page") != "" {
			page, pageSize, pageErr := parsePaginationQuery(c, 40)
			if pageErr != nil {
				fail(c, http.StatusBadRequest, pageErr)
				return
			}
			result, pageErr := port.UserCanvasProjectsPage(user.ID, page, pageSize, c.Query("projectId"), c.Query("q"), c.Query("sort"))
			if pageErr != nil {
				failService(c, pageErr)
				return
			}
			ok(c, result)
			return
		}
		projects, err := port.UserCanvasProjectSummaries(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"projects": projects})
	})
	r.GET("/canvas-projects/:id", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		metadata, err := port.UserCanvasProjectMetadata(user.ID, c.Param("id"))
		if err != nil {
			fail(c, http.StatusNotFound, err)
			return
		}
		etag := canvasProjectResponseETag(metadata)
		c.Header("ETag", etag)
		c.Header("Cache-Control", "private, no-cache")
		addVaryHeader(c, "Accept-Encoding")
		if ifNoneMatch(c.GetHeader("If-None-Match"), etag) {
			c.Status(http.StatusNotModified)
			return
		}
		project, err := port.UserCanvasProject(user.ID, c.Param("id"))
		if err != nil {
			fail(c, http.StatusNotFound, err)
			return
		}
		okCanvasProject(c, project)
	})
	r.GET("/canvas-projects/:id/sync-status", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		status, err := port.UserCanvasSyncStatus(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		ok(c, status)
	})
}

func registerUserCanvasEdits(r *gin.RouterGroup, identity CurrentUserReader, port UserCanvasPort, runtime RuntimePolicyReader) {
	r.POST("/canvas-projects/:id/edit-lease", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceRateLimit(c, "canvas-lease:"+user.ID, 240, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
		var req canvas.CanvasEditLeaseRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, kernel.BadAuthRequest("编辑租约请求格式错误"))
			return
		}
		result, err := port.ChangeUserCanvasEditLease(user.ID, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		ok(c, result)
	})
	r.PATCH("/canvas-projects/:id/operations", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, runtime)
		if !available || !enforceRateLimit(c, "canvas-write:"+user.ID, policy.Request.CanvasWritePerMinute, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 5<<20)
		var req canvas.CanvasOperationsRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, kernel.BadAuthRequest("画布操作请求格式错误"))
			return
		}
		project, err := port.ApplyUserCanvasOperations(user.ID, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"project": project, "mutationId": req.MutationID, "receipt": project.Receipt})
	})
}

func registerUserCanvasReferenceMigration(r *gin.RouterGroup, identity CurrentUserReader, port UserCanvasPort, runtime RuntimePolicyReader) {
	// 旧版画布的一次性引用规范化：GET 预览冲突，POST 按选择写入（整份保存并留历史快照）。
	r.GET("/canvas-projects/:id/reference-migration", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		preview, err := port.PreviewCanvasReferenceMigration(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, preview)
	})
	r.POST("/canvas-projects/:id/reference-migration", func(c *gin.Context) {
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
		var req canvas.CanvasReferenceMigrationRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, kernel.BadAuthRequest("引用迁移请求格式错误"))
			return
		}
		project, err := port.MigrateCanvasReferences(user.ID, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"project": project})
	})
	r.DELETE("/canvas-projects/:id", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		if err := port.DeleteUserCanvasProject(user.ID, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": c.Param("id")})
	})
}
