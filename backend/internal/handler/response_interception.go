package handler

import (
	"net/http"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings"

	"github.com/gin-gonic/gin"
)

type ResponseInterceptionPort interface {
	CurrentUserReader
	AdminResponseInterceptionSetting(*model.User) (*policysettings.ResponseInterceptionSetting, error)
	UpdateResponseInterceptionSetting(*model.User, policysettings.ResponseInterceptionSetting) (*policysettings.ResponseInterceptionSetting, error)
}

func RegisterResponseInterceptionRoutes(r *gin.RouterGroup, svc ResponseInterceptionPort) {
	r.GET("/admin/settings/response-interception", func(c *gin.Context) {
		if svc == nil {
			failService(c, kernel.NewAppError(http.StatusServiceUnavailable, policysettings.ResponseInterceptionUnavailableMessage))
			return
		}
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		setting, err := svc.AdminResponseInterceptionSetting(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	})

	r.PATCH("/admin/settings/response-interception", func(c *gin.Context) {
		if svc == nil {
			failService(c, kernel.NewAppError(http.StatusServiceUnavailable, policysettings.ResponseInterceptionUnavailableMessage))
			return
		}
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var value policysettings.ResponseInterceptionSetting
		if err := c.ShouldBindJSON(&value); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		setting, err := svc.UpdateResponseInterceptionSetting(user, value)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	})
}
