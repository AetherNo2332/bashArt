package handler

import (
	"net/http"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func RegisterAdminAgentSkillDefaultsRoutes(r *gin.RouterGroup, svc AgentSkillsHTTPPort) {
	r = r.Group("")
	r.Use(step14PortGuard(svc))
	r.GET("/admin/agent/skill-defaults", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		view, err := svc.AdminAgentSkillDefaultsRaw(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	})
	r.PUT("/admin/agent/skill-defaults", func(c *gin.Context) {
		saveAgentSkillDefaults(c, svc)
	})
}

func saveAgentSkillDefaults(c *gin.Context, svc AgentSkillsHTTPPort) {
	if err := step14PortError(svc); err != nil {
		failService(c, err)
		return
	}
	user, err := currentUser(c, svc)
	if err != nil {
		failService(c, err)
		return
	}
	var req struct {
		Revision int64                           `json:"revision"`
		Items    []service.AgentSkillDefaultItem `json:"items"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	revision, err := svc.ReplaceAgentSkillDefaults(user, req.Revision, req.Items)
	if err != nil {
		failService(c, err)
		return
	}
	ok(c, gin.H{"revision": revision})
}
