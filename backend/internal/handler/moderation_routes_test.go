package handler

import (
	"testing"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func TestModerationRoutesAreRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/api")
	// 只注册路由，不触发业务逻辑。
	RegisterModerationRoutes(group, &service.Service{})
	registerAdminModerationRoutes(group, &service.Service{})

	wanted := map[string]bool{
		"GET /api/abuse/contact":                                    false,
		"POST /api/abuse/reports":                                   false,
		"GET /api/abuse/my":                                         false,
		"POST /api/abuse/evidence":                                  false,
		"GET /api/admin/moderation/settings":                        false,
		"PUT /api/admin/moderation/settings":                        false,
		"GET /api/admin/moderation/patrols":                         false,
		"POST /api/admin/moderation/patrols":                        false,
		"GET /api/admin/moderation/cases":                           false,
		"GET /api/admin/moderation/cases/:id":                       false,
		"POST /api/admin/moderation/cases/:id/actions":              false,
		"POST /api/admin/moderation/cases/:id/export":               false,
		"GET /api/admin/moderation/cases/:id/resources/:resourceId": false,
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
