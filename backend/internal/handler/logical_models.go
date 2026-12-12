package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

func RegisterLogicalModelRoutes(r *gin.RouterGroup, svc LogicalModelsHTTPPort) {
	r = r.Group("")
	r.Use(step14PortGuard(svc))
	r.GET("/models", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		models, err := svc.PublicLogicalModelsForUserRaw(user, nil)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"models": models})
	})
	r.POST("/models/available", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var intent json.RawMessage
		if err := c.ShouldBindJSON(&intent); err != nil {
			fail(c, http.StatusBadRequest, errors.New("模型能力请求格式错误"))
			return
		}
		models, err := svc.PublicLogicalModelsForUserRaw(user, intent)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"models": models})
	})
	r.POST("/models/:id/quote", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var intent json.RawMessage
		if err := c.ShouldBindJSON(&intent); err != nil {
			fail(c, http.StatusBadRequest, errors.New("模型报价请求格式错误"))
			return
		}
		quote, err := svc.QuoteLogicalModelRaw(user.ID, c.Param("id"), intent)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"quote": quote})
	})
	r.GET("/admin/logical-models", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		models, err := svc.AdminLogicalModelsRaw(actor)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"models": models})
	})
	r.POST("/admin/logical-models", func(c *gin.Context) {
		saveAdminLogicalModel(c, svc, "")
	})
	r.PATCH("/admin/logical-models/:id", func(c *gin.Context) {
		saveAdminLogicalModel(c, svc, c.Param("id"))
	})
	r.DELETE("/admin/logical-models/:id", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.DeleteAdminLogicalModel(actor, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ok": true})
	})
	r.POST("/admin/logical-models/:id/simulate", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var intent json.RawMessage
		if err := c.ShouldBindJSON(&intent); err != nil {
			fail(c, http.StatusBadRequest, errors.New("路由模拟请求格式错误"))
			return
		}
		result, err := svc.SimulateLogicalModelRouteRaw(actor, c.Param("id"), intent)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
}

func saveAdminLogicalModel(c *gin.Context, svc LogicalModelsHTTPPort, id string) {
	if err := step14PortError(svc); err != nil {
		failService(c, err)
		return
	}
	actor, err := currentUser(c, svc)
	if err != nil {
		failService(c, err)
		return
	}
	var req json.RawMessage
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, errors.New("前台模型参数格式错误"))
		return
	}
	item, err := svc.SaveAdminLogicalModelRaw(actor, id, req)
	if err != nil {
		failService(c, err)
		return
	}
	ok(c, gin.H{"model": item})
}
