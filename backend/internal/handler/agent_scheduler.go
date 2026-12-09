package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

func RegisterAgentSchedulerAdminRoutes(r *gin.RouterGroup, users CurrentUserReader, svc AgentSchedulerAdminPort, toolCount int) {
	r.GET("/admin/settings/agent-scheduler", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		setting, err := svc.AdminAgentSchedulerSetting(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting, "toolCount": toolCount})
	})
	r.PUT("/admin/settings/agent-scheduler", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
		var input service.AgentSchedulerUpdate
		if err = c.ShouldBindJSON(&input); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		setting, err := svc.UpdateAgentSchedulerSetting(user, input)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	})
	r.GET("/admin/settings/agent-scheduler/status", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		rows, err := svc.AdminAgentSchedulerStatus(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"instances": rows})
	})
}
