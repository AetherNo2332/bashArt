package handler

import (
	"net/http"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func registerTaskReadRoutes(r *gin.RouterGroup, ports TaskReadPorts, runtime RuntimePolicyReader) {
	r.GET("/task-media/:outputId", handleDirectOutputMediaState(ports.Identity, ports.Media))
	r.GET("/tasks/:id", handleTaskDetailRoute(ports.Identity))
	r.GET("/tasks/:id/media/:outputId/key", handleTaskMediaKeyRoute(ports.Identity, ports.Media))
	r.GET("/tasks/:id/media-sync", handleTaskMediaScopes(ports.Identity, ports.Media))
	r.GET("/tasks/:id/media-sync/:scope/:scopeId/backfill", handleTaskMediaSyncBatch(ports.Identity, ports.Media))
	r.Match([]string{http.MethodGet, http.MethodPut}, "/tasks/:id/media-sync/:scope/:scopeId", handleTaskMediaSyncRule(ports.Identity, ports.Media))
	r.Match([]string{http.MethodGet, http.MethodPost, http.MethodDelete}, "/tasks/:id/media/:outputId/mirror", handleTaskMediaMirror(ports.Identity, ports.Media, runtime))
}

func handleDirectOutputMediaState(users CurrentUserReader, svc TaskMediaPort) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if !sameSiteResourceRequest(c.Request) {
			failService(c, service.Forbidden("禁止跨站读取作品"))
			return
		}
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		state, err := svc.DirectOutputMediaState(user.ID, c.Param("outputId"), c.Query("taskId"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, state)
	}
}

func handleTaskMediaSyncBatch(users CurrentUserReader, svc TaskMediaPort) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		rule := assets.MediaSyncRule{Scope: assets.MediaSyncScope(c.Param("scope")), ID: c.Param("scopeId")}
		batch, err := svc.TaskMediaSyncBatch(user.ID, c.Param("id"), rule, c.Query("after"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, batch)
	}
}

func handleTaskMediaScopes(users CurrentUserReader, svc TaskMediaPort) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		scopes, err := svc.TaskMediaScopes(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, scopes)
	}
}

func handleTaskMediaSyncRule(users CurrentUserReader, svc TaskMediaPort) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if !sameSiteResourceRequest(c.Request) {
			failService(c, service.Forbidden("禁止跨站修改媒体同步"))
			return
		}
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		update := c.Request.Method == http.MethodPut
		rule := assets.MediaSyncRule{Scope: assets.MediaSyncScope(c.Param("scope")), ID: c.Param("scopeId")}
		if update {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
			var input struct {
				Enabled *bool `json:"enabled"`
			}
			if c.ShouldBindJSON(&input) != nil || input.Enabled == nil {
				failService(c, service.BadAuthRequest("请选择媒体云同步状态"))
				return
			}
			rule.Enabled = *input.Enabled
		}
		enabled, err := svc.TaskMediaSyncRule(user.ID, c.Param("id"), rule, update)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"enabled": enabled})
	}
}

func handleTaskMediaMirror(users CurrentUserReader, svc TaskMediaPort, runtime RuntimePolicyReader) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if !sameSiteResourceRequest(c.Request) {
			failService(c, service.Forbidden("禁止跨站访问媒体副本"))
			return
		}
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		taskID, outputID := c.Param("id"), c.Param("outputId")
		var descriptor *assets.MediaDescriptor
		if c.Request.Method == http.MethodPost {
			policy, available := loadRuntimePolicy(c, runtime)
			if !available {
				return
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, (policy.Resource.ResourceUploadMB+1)<<20)
			file, header, openErr := c.Request.FormFile("file")
			if c.Request.MultipartForm != nil {
				defer c.Request.MultipartForm.RemoveAll()
			}
			if openErr != nil {
				failService(c, service.BadAuthRequest("图片无法读取或超过补传上限"))
				return
			}
			defer file.Close()
			descriptor, err = svc.MirrorTaskMedia(user.ID, taskID, outputID, file, header.Size)
		} else {
			descriptor, err = svc.TaskMediaMirror(user.ID, taskID, outputID, c.Request.Method == http.MethodDelete, c.Query("keepLocal") == "true")
		}
		if err != nil {
			failService(c, err)
			return
		}
		data := gin.H{}
		if descriptor != nil {
			data["mediaDescriptor"] = descriptor
		}
		ok(c, data)
	}
}

func handleTaskListRoute(users CurrentUserReader) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := currentUser(c, users)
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

func handleTaskDetailRoute(users CurrentUserReader) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := currentUser(c, users)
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

func handleTaskMediaKeyRoute(users CurrentUserReader, svc TaskMediaPort) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if !sameSiteResourceRequest(c.Request) {
			failService(c, service.Forbidden("禁止跨站读取资源"))
			return
		}
		user, err := currentUser(c, users)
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
