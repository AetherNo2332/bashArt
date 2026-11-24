package handler

import (
	"testing"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func TestMembershipRoutesAreRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/api")
	RegisterMembershipRoutes(group, &service.Service{})

	wanted := map[string]bool{
		"GET /api/membership":                    false,
		"GET /api/membership/contents":           false,
		"GET /api/membership/contents/:id":       false,
		"GET /api/admin/membership/contents":     false,
		"POST /api/admin/membership/contents":    false,
		"PUT /api/admin/membership/contents/:id": false,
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
