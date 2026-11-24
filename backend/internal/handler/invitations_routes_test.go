package handler

import (
	"testing"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func TestInvitationAdminRoutesAreRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/api")
	// 只注册路由，不触发任何业务逻辑；这里断言的是四条管理接口确实挂上了。
	registerInvitationRoutes(group, &service.Service{})

	wanted := map[string]bool{
		"GET /api/admin/invitations":             false,
		"POST /api/admin/invitations":            false,
		"GET /api/admin/invitations/:id/uses":    false,
		"POST /api/admin/invitations/:id/revoke": false,
	}
	for _, route := range router.Routes() {
		key := route.Method + " " + route.Path
		if _, exists := wanted[key]; exists {
			wanted[key] = true
		}
	}
	for route, found := range wanted {
		if !found {
			t.Errorf("route %s is not registered", route)
		}
	}
}
