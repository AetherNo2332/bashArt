package handler

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"yingce/backend/internal/auth"
)

func registerFinanceIdentitySettingRoutes(r *gin.RouterGroup, ports FinancePorts) {
	r.GET("/admin/settings/linuxdo", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		setting, err := ports.IdentitySettings.AdminLinuxDOSetting(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	})
	r.PATCH("/admin/settings/linuxdo", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req auth.LinuxDOSettingRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		setting, err := ports.IdentitySettings.UpdateLinuxDOSetting(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	})
	r.GET("/admin/settings/registration", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		setting, err := ports.IdentitySettings.AdminRegistrationSetting(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	})
	r.PATCH("/admin/settings/registration", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req auth.RegistrationSettingRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		setting, err := ports.IdentitySettings.UpdateRegistrationSetting(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	})
}
