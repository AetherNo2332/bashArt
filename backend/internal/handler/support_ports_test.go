package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/appearance"
	"yingce/backend/internal/model"
	"yingce/backend/internal/observability"
	"yingce/backend/internal/shortplay"
)

var _ ShortplayPort = (*shortplay.Service)(nil)
var _ DiagnosticPort = (*observability.DiagnosticService)(nil)

type supportTestBrand struct{ appearance *appearance.Service }

func (b supportTestBrand) DiagnosticBrand() (observability.DiagnosticBrand, error) {
	name, slug := b.appearance.DiagnosticBrandIdentity()
	return observability.DiagnosticBrand{Name: name, Slug: slug}, nil
}

func TestSupportRoutesMissingDomainsFailClosed(t *testing.T) {
	users := &agentCurrentUserStub{user: &model.User{ID: "owner", Status: model.UserStatusActive}}
	for _, typedNil := range []bool{false, true} {
		router := gin.New()
		var plays ShortplayPort
		var diagnostics DiagnosticPort
		if typedNil {
			plays = (*shortplay.Service)(nil)
			diagnostics = (*observability.DiagnosticService)(nil)
		}
		registerShortplayRoutes(router.Group("/api"), users, plays)
		RegisterDiagnosticsRoutes(router.Group("/api"), users, diagnostics)
		for _, route := range []struct{ method, path string }{
			{http.MethodGet, "/api/shortplays"},
			{http.MethodPost, "/api/diagnostics/preview"},
			{http.MethodPost, "/api/diagnostics/export"},
		} {
			request := httptest.NewRequest(route.method, route.path, strings.NewReader(`{}`))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != http.StatusInternalServerError {
				t.Fatalf("typedNil=%v %s = %d %s", typedNil, route.path, response.Code, response.Body.String())
			}
			if response.Header().Get("Content-Disposition") != "" || response.Header().Get("X-Diagnostic-Bundle-ID") != "" {
				t.Fatal("failed export sent success headers")
			}
		}
	}
}
