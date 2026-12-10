package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/workbench"

	"github.com/gin-gonic/gin"
)

func handleCreateWorkbenchTaskRoute(users CurrentUserReader, ports WorkbenchPorts) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, ports.Runtime)
		if !available || !enforceRateLimit(c, "tasks:"+user.ID, policy.Request.TaskCreatePerMinute, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<20)
		var req workbench.TaskInput
		if err := decodeWorkbenchJSON(c, &req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if strings.TrimSpace(req.IdempotencyKey) == "" {
			req.IdempotencyKey = strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		}
		task, err := ports.Tasks.CreateWorkbenchTask(user.ID, req, TraceID(c), RequestID(c))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, task)
	}
}

func RegisterWorkbenchRoutes(r *gin.RouterGroup, users CurrentUserReader, ports WorkbenchPorts) {
	r.GET("/workbench/tools", func(c *gin.Context) {
		if _, err := currentUser(c, users); err != nil {
			failService(c, err)
			return
		}
		kind := c.Query("kind")
		tools, err := ports.Catalog.PublicTools(kind)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"tools": tools})
	})
	r.GET("/workbench/tasks", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		limit, err := parsePositiveQueryInt(c.Query("pageSize"), 50)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		tasks, err := ports.Tasks.WorkbenchTasks(user.ID, c.Query("kind"), c.Query("activeOnly") == "true", limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, tasks)
	})
	r.POST("/workbench/tasks", handleCreateWorkbenchTaskRoute(users, ports))
	registerWorkbenchAdminRoutes(r.Group("/admin/workbench/tools"), users, ports.Catalog)
}

func registerWorkbenchAdminRoutes(admin *gin.RouterGroup, users CurrentUserReader, catalog WorkbenchCatalogPort) {
	admin.GET("", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		items, err := catalog.AdminTools(user, c.Query("kind"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"tools": items})
	})
	admin.POST("", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		var req workbench.ToolInput
		if err := decodeWorkbenchJSON(c, &req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		item, err := catalog.CreateTool(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"tool": item})
	})
	admin.PATCH("/:id", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		var req workbench.ToolInput
		if err := decodeWorkbenchJSON(c, &req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		item, err := catalog.UpdateTool(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"tool": item})
	})
	admin.POST("/:id/publish", func(c *gin.Context) { setWorkbenchToolState(c, users, catalog, true) })
	admin.POST("/:id/unpublish", func(c *gin.Context) { setWorkbenchToolState(c, users, catalog, false) })
	registerWorkbenchPresetRoutes(admin, users, catalog)
}

func registerWorkbenchPresetRoutes(admin *gin.RouterGroup, users CurrentUserReader, catalog WorkbenchCatalogPort) {
	admin.POST("/:id/presets", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
		var req workbench.PresetInput
		if err := decodeWorkbenchJSON(c, &req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if req.ToolID != c.Param("id") {
			failService(c, kernel.BadAuthRequest("预设所属工具与路径不匹配"))
			return
		}
		item, err := catalog.CreatePreset(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"preset": item})
	})
	admin.PATCH("/:id/presets/:presetId", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		var req workbench.PresetInput
		if err := decodeWorkbenchJSON(c, &req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		item, err := catalog.UpdatePreset(user, c.Param("presetId"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"preset": item})
	})
	admin.POST("/:id/presets/:presetId/publish", func(c *gin.Context) { setWorkbenchPresetState(c, users, catalog, true) })
	admin.POST("/:id/presets/:presetId/unpublish", func(c *gin.Context) { setWorkbenchPresetState(c, users, catalog, false) })
}

func setWorkbenchToolState(c *gin.Context, users CurrentUserReader, catalog WorkbenchCatalogPort, enabled bool) {
	user, err := currentUser(c, users)
	if err != nil {
		failService(c, err)
		return
	}
	if err := catalog.SetToolEnabled(user, c.Param("id"), enabled); err != nil {
		failService(c, err)
		return
	}
	ok(c, gin.H{"id": c.Param("id"), "enabled": enabled})
}
func setWorkbenchPresetState(c *gin.Context, users CurrentUserReader, catalog WorkbenchCatalogPort, enabled bool) {
	user, err := currentUser(c, users)
	if err != nil {
		failService(c, err)
		return
	}
	if err := catalog.SetPresetEnabled(user, c.Param("presetId"), enabled); err != nil {
		failService(c, err)
		return
	}
	ok(c, gin.H{"id": c.Param("presetId"), "enabled": enabled})
}

func decodeWorkbenchJSON(c *gin.Context, target any) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("请求必须只包含一个 JSON 对象")
	}
	return nil
}
