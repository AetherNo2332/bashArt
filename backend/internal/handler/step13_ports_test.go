package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestStep13MissingPortsFailBeforeHTTPWork(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, typedNil := range []bool{false, true} {
		var ecommerce EcommercePorts
		var resources ResourcePorts
		if typedNil {
			var missing *testStep13HTTP
			ecommerce = EcommercePorts{Skills: missing, Catalog: missing, Planning: missing, Orchestration: missing, Creative: missing, Knowledge: missing, Review: missing, Projects: missing, Rounds: missing, AgentPlanning: missing, AgentStream: missing, AgentCanvas: missing, AgentTasks: missing}
			resources = ResourcePorts{Uploads: missing, Files: missing, Grants: missing, Guard: missing}
		}
		router := gin.New()
		api := router.Group("/api")
		RegisterEcommerceRoutes(api, ecommerce, nil)
		RegisterEcommerceAgentRoutes(api, ecommerce)
		RegisterChunkedUploadRoutes(api, resources.Uploads, nil)
		RegisterStorageGrantRoutes(api, resources.Grants)
		api.GET("/resources/:id/file", resourceFileHandler(resources.Files))
		for _, route := range []struct{ method, path string }{
			{http.MethodPost, "/api/admin/ecommerce/skills/install"},
			{http.MethodGet, "/api/ecommerce/download"},
			{http.MethodPost, "/api/ecommerce/projects/p/tasks"},
			{http.MethodGet, "/api/ecommerce/agent-setting"},
			{http.MethodPost, "/api/ecommerce/creative-directions"},
			{http.MethodGet, "/api/ecommerce/knowledge/stats"},
			{http.MethodPatch, "/api/ecommerce/knowledge/entries/e/review"},
			{http.MethodGet, "/api/ecommerce/projects"},
			{http.MethodGet, "/api/ecommerce/projects/p/rounds"},
			{http.MethodPost, "/api/agent/generate"},
			{http.MethodPost, "/api/agent/generate/stream"},
			{http.MethodGet, "/api/canvas/p"},
			{http.MethodPost, "/api/task/t/cancel"},
			{http.MethodPost, "/api/resources/uploads"},
			{http.MethodGet, "/api/resources/storage-grants"},
			{http.MethodGet, "/api/resources/r/file"},
		} {
			request := httptest.NewRequest(route.method, route.path, strings.NewReader(`{}`))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != http.StatusServiceUnavailable {
				t.Fatalf("typedNil=%v %s %s: %d %s", typedNil, route.method, route.path, response.Code, response.Body.String())
			}
			if response.Header().Get("Content-Disposition") != "" || strings.HasPrefix(response.Header().Get("Content-Type"), "text/event-stream") {
				t.Fatal("unavailable port started a download or stream")
			}
		}
	}
}

func TestStep13StorageGuardMissingPortBlocksContentWrite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, typedNil := range []bool{false, true} {
		var port StorageGuardPort
		if typedNil {
			port = (*testStep13HTTP)(nil)
		}
		router := gin.New()
		router.Use(StorageReadOnlyGuard(port))
		called := false
		router.POST("/api/content", func(c *gin.Context) { called = true; c.Status(http.StatusNoContent) })
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/content", nil))
		if response.Code != http.StatusServiceUnavailable || called {
			t.Fatalf("typedNil=%v status=%d called=%v", typedNil, response.Code, called)
		}
	}
}

func TestStep13RawResultRetainsWireAndErrorIdentity(t *testing.T) {
	raw, err := testStep13JSON(struct {
		Count int `json:"count"`
	}{Count: 7}, nil)
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/", func(c *gin.Context) { ok(c, raw) })
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	var envelope struct {
		Data struct {
			Count int `json:"count"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil || envelope.Data.Count != 7 {
		t.Fatalf("Raw response changed JSON object shape: %s (%v)", response.Body.String(), err)
	}
	sentinel := errors.New("domain failure")
	if _, err := testStep13JSON(nil, sentinel); err != sentinel {
		t.Fatalf("boundary replaced domain error: %v", err)
	}
}
